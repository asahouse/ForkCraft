// 模块职责：项目公开（visibility=public）前的内容安全机审门禁。封装阿里云内容安全
// TextModeration API（2022-03-02 版，ACS3-HMAC-SHA256 签名），并提供 Mock（联调）
// 与 Unconfigured（缺凭证）两种替代实现，统一为 Moderator 接口。
// 调用链路：cmd/api/main.go 及 handler/visibility.go 经 NewModeratorFromEnv 构造；
// VisibilityHandler 先跑 ScanHighRisk 高危阻断，通过后对每段项目文本逐一调用
// CheckText，任一拒绝即返回 403（CodeModerationRejected），全部通过才落库 public。
// 关键不变量 / 安全边界：
//   - fail-closed（宁拒不放）：endpoint 非法、签名/网络/解析错误、非 200、响应超
//     1MiB、RiskLevel 缺失、凭证未配置——一律 allowed=false。默认私有原则下，
//     审核不可用绝不放行未审内容，与"降级放行"（fail-open）相反；
//   - 唯一放行路径是 RiskLevel=="none"：low/medium/high 也拒绝，策略从严；
//     空白文本无内容可审，直接放行（唯一的例外短路）；
//   - 使用的是平台级环境变量凭证（非用户 BYOK），仅驻内存；本文件不写任何日志或存储；
//   - 响应经 io.LimitReader 限额读取、HTTP 客户端 10s 超时、请求绑定 ctx，
//     防止恶意/慢速上游拖垮发布请求。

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
// reason 为机器可读的拒绝原因码（透传给 403 响应），err 表示审核过程本身出错；
// 调用方对 err != nil 与 allowed == false 同等处理——都拒绝发布。
type Moderator interface {
	CheckText(ctx context.Context, text string) (allowed bool, reason string, err error)
}

// MockModerator is used only when MODERATION_MOCK=true. It blocks text
// containing ModerationBlockTestMarker and allows everything else.
// 用途：本地/联调环境无真实凭证时，用标记串确定性地演练"机审拒绝"分支。
type MockModerator struct{}

func (MockModerator) CheckText(_ context.Context, text string) (bool, string, error) {
	if strings.Contains(text, ModerationBlockTestMarker) {
		return false, ReasonModerationMockBlocked, nil
	}
	return true, "", nil
}

// UnconfiguredModerator is the default fail-closed moderator when Aliyun
// credentials are absent: nothing is ever allowed to go public.
// 注意缺凭证不是 fail-open：宁可让公开功能整体不可用，也不放行未经机审的内容。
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
	// 1. 短路：空白文本无内容可审，直接放行（fail-closed 的唯一例外）。
	if strings.TrimSpace(text) == "" {
		return true, "", nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	// 2. 校验 endpoint：配置非法按不可用处理，fail-closed。
	target, err := url.Parse(m.endpoint)
	if err != nil || target.Scheme == "" || target.Host == "" {
		return false, ReasonModerationUnavailable, fmt.Errorf("invalid moderation endpoint")
	}

	// 3. 构造双层 JSON：API 约定 ServiceParameters 是"字符串化的内层 JSON"，
	// 故先 Marshal content 再作为字符串嵌入外层。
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

	// 4. 生成 UTC 时间戳与加密随机 nonce（签名防重放）；随机源失败同样 fail-closed。
	date := time.Now().UTC().Format("2006-01-02T15:04:05Z")
	nonce, err := randomNonce()
	if err != nil {
		return false, ReasonModerationAPIError, err
	}

	// 5. 计算 ACS3-HMAC-SHA256 签名：规范化请求 = METHOD\nURI\nQuery\n规范化头\n
	// 签名头列表\n载荷 SHA256；再对 "ACS3-HMAC-SHA256\n" + SHA256(规范化请求)
	// 以 AccessKeySecret 做 HMAC。参与签名的头必须与实际发送的头逐字节一致。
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

	// 6. 发送 POST：绑定 ctx，客户端断连即取消上游请求。host 参与签名但由
	// req.Host 单独承载（Go 不会把 Header 里的 host 发到线上），故循环中跳过。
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

	// 7. 限额读取响应：LimitReader(max+1) 多读 1 字节用于探测超限；
	// 非 200、超 1MiB、读失败均按 API 错误拒绝（fail-closed）。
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
	// 8. 白名单式判定：仅 RiskLevel=="none" 放行；low/medium/high 一律拒绝
	// （策略从严，low 也不放过）；未知/缺失值视为 API 错误拒绝，绝不默认放行。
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
// 选择优先级：mock 开关 > 凭证齐全（真实 API）> Unconfigured（永远拒绝）。
// 缺任一凭证即视为未配置，不会带残缺凭证去调上游。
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

// canonicalizeHeaders 按 ACS3 签名规范生成两个产物：分号连接的签名头名列表，
// 以及每行 "name:value\n" 的规范化头串（名小写、字典序、值 TrimSpace）。
// 注意：实现用小写名回查 map，调用方必须传入全小写 key（CheckText 的字面量即如此）。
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

// randomNonce 生成 16 字节加密随机数的 hex 串，作为签名 nonce 防重放；
// 随机源失败向上返回错误，由 CheckText 走 fail-closed。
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
