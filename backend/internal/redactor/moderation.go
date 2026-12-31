package redactor

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"
)

const (
	// ModerationBlockTestMarker triggers rejection in MockModerator.
	ModerationBlockTestMarker = "__MODERATION_BLOCK_TEST__"

	ReasonModerationUnavailable = "moderation_unavailable"
	ReasonModerationMockBlocked = "moderation_mock_blocked"
	ReasonModerationAPIError    = "moderation_api_error"

	defaultAliyunModerationEndpoint = "https://green-cip.cn-shanghai.aliyuncs.com"
	aliyunModerationAction          = "TextModeration"
	aliyunModerationVersion         = "2022-03-02"
	aliyunModerationService         = "comment_detection"
	moderationMaxResponseBytes      = 1 << 20
	moderationHTTPTimeout           = 10 * time.Second
)

// Moderator is the content-safety gate consulted before a project goes public.
// Implementations MUST fail closed: any uncertainty returns allowed=false.
type Moderator interface {
	CheckText(ctx context.Context, text string) (allowed bool, reason string, err error)
}

// MockModerator is used only when MODERATION_MOCK=true. It blocks text
// containing ModerationBlockTestMarker and allows everything else.
type MockModerator struct{}

func (MockModerator) CheckText(_ context.Context, text string) (bool, string, error) {
	if strings.Contains(text, ModerationBlockTestMarker) {
		return false, ReasonModerationMockBlocked, nil
	}
	return true, "", nil
}

// UnconfiguredModerator is the default fail-closed moderator when Aliyun
// credentials are absent: nothing is ever allowed to go public.
type UnconfiguredModerator struct{}

func (UnconfiguredModerator) CheckText(_ context.Context, _ string) (bool, string, error) {
	return false, ReasonModerationUnavailable, nil
}

// AliyunModerator calls Aliyun Green TextModeration (2022-03-02, ACS3-HMAC-SHA256).
type AliyunModerator struct {
	accessKeyID     string
	accessKeySecret string
	endpoint        string
	httpClient      *http.Client
}

func NewAliyunModerator(accessKeyID, accessKeySecret, endpoint string) *AliyunModerator {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		endpoint = defaultAliyunModerationEndpoint
	}
	return &AliyunModerator{
		accessKeyID:     strings.TrimSpace(accessKeyID),
		accessKeySecret: strings.TrimSpace(accessKeySecret),
		endpoint:        endpoint,
		httpClient:      &http.Client{Timeout: moderationHTTPTimeout},
	}
}

func (m *AliyunModerator) CheckText(ctx context.Context, text string) (bool, string, error) {
	if strings.TrimSpace(text) == "" {
		return true, "", nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	target, err := url.Parse(m.endpoint)
	if err != nil || target.Scheme == "" || target.Host == "" {
		return false, ReasonModerationUnavailable, fmt.Errorf("invalid moderation endpoint")
	}

	serviceParams, err := json.Marshal(map[string]string{"content": text})
	if err != nil {
		return false, ReasonModerationAPIError, err
	}
	body, err := json.Marshal(map[string]string{
		"Service":           aliyunModerationService,
		"ServiceParameters": string(serviceParams),
	})
	if err != nil {
		return false, ReasonModerationAPIError, err
	}

	date := time.Now().UTC().Format("2006-01-02T15:04:05Z")
	nonce, err := randomNonce()
	if err != nil {
		return false, ReasonModerationAPIError, err
	}

	canonicalURI := target.EscapedPath()
	if canonicalURI == "" {
		canonicalURI = "/"
	}
	payloadHash := sha256Hex(body)
	headers := map[string]string{
		"content-type":          "application/json",
		"host":                  target.Host,
		"x-acs-action":          aliyunModerationAction,
		"x-acs-content-sha256":  payloadHash,
		"x-acs-date":            date,
		"x-acs-signature-nonce": nonce,
		"x-acs-version":         aliyunModerationVersion,
	}
	signedHeaders, canonicalHeaders := canonicalizeHeaders(headers)

	canonicalRequest := strings.Join([]string{
		http.MethodPost,
		canonicalURI,
		target.RawQuery,
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")
	stringToSign := "ACS3-HMAC-SHA256\n" + sha256Hex([]byte(canonicalRequest))
	signature := hex.EncodeToString(hmacSHA256([]byte(m.accessKeySecret), []byte(stringToSign)))
	authorization := fmt.Sprintf("ACS3-HMAC-SHA256 Credential=%s,SignedHeaders=%s,Signature=%s",
		m.accessKeyID, signedHeaders, signature)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), bytes.NewReader(body))
	if err != nil {
		return false, ReasonModerationAPIError, err
	}
	req.Host = target.Host
	for k, v := range headers {
		if k == "host" {
			continue
		}
		req.Header.Set(k, v)
	}
	req.Header.Set("Authorization", authorization)

	client := m.httpClient
	if client == nil {
		client = &http.Client{Timeout: moderationHTTPTimeout}
	}
	resp, err := client.Do(req)
	if err != nil {
		return false, ReasonModerationAPIError, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, moderationMaxResponseBytes+1))
	if err != nil {
		return false, ReasonModerationAPIError, err
	}
	if len(raw) > moderationMaxResponseBytes || resp.StatusCode != http.StatusOK {
		return false, ReasonModerationAPIError, fmt.Errorf("moderation upstream returned status %d", resp.StatusCode)
	}

	var parsed struct {
		Code int `json:"Code"`
		Data struct {
			RiskLevel string `json:"RiskLevel"`
			Labels    string `json:"Labels"`
		} `json:"Data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return false, ReasonModerationAPIError, err
	}
	risk := strings.ToLower(strings.TrimSpace(parsed.Data.RiskLevel))
	switch risk {
	case "none":
		return true, "", nil
	case "low", "medium", "high":
		return false, "aliyun_risk_" + risk, nil
	default:
		return false, ReasonModerationAPIError, fmt.Errorf("moderation response missing risk level")
	}
}

// NewModerator selects the moderator implementation from configuration.
// Without credentials it returns UnconfiguredModerator so publishing fails closed.
func NewModerator(mock bool, accessKeyID, accessKeySecret, endpoint string) Moderator {
	if mock {
		return MockModerator{}
	}
	if strings.TrimSpace(accessKeyID) != "" && strings.TrimSpace(accessKeySecret) != "" {
		return NewAliyunModerator(accessKeyID, accessKeySecret, endpoint)
	}
	return UnconfiguredModerator{}
}

// NewModeratorFromEnv builds the moderator from environment variables:
// MODERATION_MOCK (via mock), ALIYUN_ACCESS_KEY_ID, ALIYUN_ACCESS_KEY_SECRET
// and optional ALIYUN_MODERATION_ENDPOINT.
func NewModeratorFromEnv(mock bool) Moderator {
	return NewModerator(
		mock,
		os.Getenv("ALIYUN_ACCESS_KEY_ID"),
		os.Getenv("ALIYUN_ACCESS_KEY_SECRET"),
		os.Getenv("ALIYUN_MODERATION_ENDPOINT"),
	)
}

func canonicalizeHeaders(headers map[string]string) (signedHeaders, canonicalHeaders string) {
	names := make([]string, 0, len(headers))
	for k := range headers {
		names = append(names, strings.ToLower(k))
	}
	sort.Strings(names)
	var b strings.Builder
	for _, name := range names {
		b.WriteString(name)
		b.WriteString(":")
		b.WriteString(strings.TrimSpace(headers[name]))
		b.WriteString("\n")
	}
	return strings.Join(names, ";"), b.String()
}

func randomNonce() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key, data []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(data)
	return mac.Sum(nil)
}
