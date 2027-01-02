// Package linkfetch recognizes supported AI conversation share links and safely
// extracts publicly readable conversation content without bypassing login walls.
package linkfetch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"forkcraft/backend/internal/ucas"
)

var (
	// ErrUnsupportedDomain is returned when a URL host is not in the platform allowlist.
	ErrUnsupportedDomain = errors.New("unsupported domain")
	// ErrInvalidURL is returned for malformed URLs, non-https schemes, userinfo, or bad ports.
	ErrInvalidURL = errors.New("invalid url")
	// ErrBlockedAddress is returned when a host resolves to a non-public IP address.
	ErrBlockedAddress = errors.New("blocked non-public address")
)

const (
	StatusExtracted    = "extracted"
	StatusManualAssist = "manual_assist"

	maxRedirects     = 3
	fetchTimeout     = 10 * time.Second
	maxBodyBytes     = 4 << 20
	minReadableRunes = 120
	maxURLBytes      = 4096

	maxConversationDataBytes int64 = 8 << 20
	maxReasoningBytes              = 16000
	rendererTimeout                = 20 * time.Second
	rendererMaxResponseBytes int64 = 6 << 20
)

// URLMatch describes a recognized supported platform URL.
type URLMatch struct {
	Platform       string `json:"platform"`
	PlatformLabel  string `json:"platform_label"`
	NormalizedURL  string `json:"normalized_url"`
	Host           string `json:"host"`
	ExportGuide    string `json:"export_guide"`
	ExtractedTitle string `json:"extracted_title,omitempty"`
}

// FetchResult is the structured outcome of a share-link fetch attempt.
type FetchResult struct {
	Status           string `json:"status"`
	DetectedPlatform string `json:"detected_platform"`
	PlatformLabel    string `json:"platform_label"`
	NormalizedURL    string `json:"normalized_url"`
	Title            string `json:"title,omitempty"`
	Content          string `json:"content,omitempty"`
	Summary          string `json:"summary,omitempty"`
	TitleHint        string `json:"title_hint,omitempty"`
	Reason           string `json:"reason,omitempty"`
	ExportGuide      string `json:"export_guide,omitempty"`
}

type domainRule struct {
	domain          string
	allowSubdomains bool
}

type platformSpec struct {
	platform string
	label    string
	guide    string
	domains  []domainRule
}

var platformSpecs = []platformSpec{
	{
		platform: "qoder",
		label:    "Qoder",
		guide:    "在 QoderWork 菜单点击「导出对话记录」，或在 CLI 会话中输入 /export 导出 Markdown 文件。",
		domains:  []domainRule{{domain: "qoder.com", allowSubdomains: true}, {domain: "qoder.cn", allowSubdomains: true}},
	},
	{
		platform: "trae",
		label:    "Trae",
		guide:    "在 Trae 中打开 设置 → 账号 →「导出用户数据」，或使用开源导出脚本将对话导出为 .md 文件。",
		domains:  []domainRule{{domain: "trae.cn", allowSubdomains: true}, {domain: "trae.ai", allowSubdomains: true}},
	},
	{
		platform: "minimax",
		label:    "MiniMax",
		guide:    "复制 MiniMax / Code 对话的分享链接，或导出 Markdown 对话记录后导入。",
		domains: []domainRule{
			{domain: "minimaxi.com", allowSubdomains: true},
			{domain: "minimax.chat", allowSubdomains: true},
			{domain: "hailuoai.com", allowSubdomains: true},
		},
	},
	{
		platform: "deepseek",
		label:    "DeepSeek",
		guide:    "在 DeepSeek 对话页点击分享图标复制分享链接，或全选对话内容复制为 Markdown 后导入。",
		domains:  []domainRule{{domain: "deepseek.com", allowSubdomains: true}},
	},
	{
		platform: "doubao",
		label:    "豆包",
		guide:    "在豆包对话页点击分享并复制链接，或将对话内容复制为 Markdown 后导入。",
		domains:  []domainRule{{domain: "doubao.com", allowSubdomains: true}},
	},
	{
		platform: "kimi",
		label:    "Kimi",
		guide:    "在 Kimi 对话页使用分享功能获取公开链接，或复制对话内容为 Markdown 后导入。",
		domains: []domainRule{
			{domain: "kimi.moonshot.cn", allowSubdomains: true},
			{domain: "moonshot.cn", allowSubdomains: true},
			{domain: "kimi.ai", allowSubdomains: true},
			{domain: "kimi.com", allowSubdomains: true},
		},
	},
	{
		platform: "qwen",
		label:    "通义千问",
		guide:    "在通义千问对话页使用分享功能生成公开链接，或复制对话内容为 Markdown 后导入。",
		domains: []domainRule{
			{domain: "qwen.aliyun.com", allowSubdomains: true},
			{domain: "tongyi.aliyun.com", allowSubdomains: true},
			{domain: "qianwen.aliyun.com", allowSubdomains: true},
			{domain: "chat.qwen.ai", allowSubdomains: true},
			{domain: "qwen.ai", allowSubdomains: true},
		},
	},
	{
		platform: "zhipu",
		label:    "智谱清言",
		guide:    "在智谱清言对话页使用分享功能复制链接，或复制对话内容为 Markdown 后导入。",
		domains: []domainRule{
			{domain: "chatglm.cn", allowSubdomains: true},
			{domain: "chat.z.ai", allowSubdomains: true},
			{domain: "zhipuai.cn", allowSubdomains: true},
		},
	},
	{
		platform: "yuanbao",
		label:    "腾讯元宝",
		guide:    "在腾讯元宝对话页点击分享复制链接，或复制对话内容为 Markdown 后导入。",
		domains: []domainRule{
			{domain: "yb.tencent.com", allowSubdomains: false},
			{domain: "yuanbao.tencent.com", allowSubdomains: false},
			{domain: "meeting.tencent.com", allowSubdomains: false},
		},
	},
	{
		platform: "wenxin",
		label:    "文心一言",
		guide:    "在文心一言对话页使用分享功能复制链接，或复制对话内容为 Markdown 后导入。",
		domains:  []domainRule{{domain: "yiyan.baidu.com", allowSubdomains: false}},
	},
	{
		platform: "stepfun",
		label:    "阶跃星辰",
		guide:    "在阶跃星辰/跃问对话页使用分享功能复制链接，或复制对话内容为 Markdown 后导入。",
		domains:  []domainRule{{domain: "yuewen.cn", allowSubdomains: true}, {domain: "stepfun.com", allowSubdomains: true}},
	},
	{
		platform: "chatgpt",
		label:    "ChatGPT",
		guide:    "在对话页点击分享 → 创建公开链接；若已开启公开分享，可直接粘贴该链接。",
		domains:  []domainRule{{domain: "chatgpt.com", allowSubdomains: false}, {domain: "chat.openai.com", allowSubdomains: false}},
	},
	{
		platform: "claude",
		label:    "Claude",
		guide:    "在对话页点击分享 → 发布公开快照（Public snapshot），然后粘贴公开链接。",
		domains:  []domainRule{{domain: "claude.ai", allowSubdomains: false}},
	},
	{
		platform: "cursor",
		label:    "Cursor",
		guide:    "在 Cursor 中导出对话或复制 Chat 内容为 Markdown 后导入。",
		domains:  []domainRule{{domain: "cursor.com", allowSubdomains: true}, {domain: "cursor.sh", allowSubdomains: true}},
	},
	{
		platform: "workbuddy",
		label:    "WorkBuddy",
		guide:    "在 WorkBuddy 任务页面导出成品 HTML / Markdown 文件，或复制对话内容后在上方上传/粘贴导入（当前链接与标题线索已自动保留）",
		domains: []domainRule{
			{domain: "workbuddy.link", allowSubdomains: true},
			{domain: "workbuddy.cn", allowSubdomains: true},
			{domain: "workbuddy.qq.com", allowSubdomains: true},
			{domain: "codebuddy.cn", allowSubdomains: true},
			{domain: "codebuddy.ai", allowSubdomains: true},
			{domain: "codebuddy.work", allowSubdomains: true},
		},
	},
}

const testGenericExportGuide = "该链接暂不支持自动抓取，请手动导出对话为 Markdown 后导入。"

// RecognizeURL validates rawURL against the strict platform allowlist.
// Only https URLs on default port with no userinfo and a valid hostname are accepted.
func RecognizeURL(rawURL string) (URLMatch, error) {
	return recognizeURL(rawURL, false)
}

func recognizeURL(rawInput string, allowAnyHostForTest bool) (URLMatch, error) {
	if rawInput == "" {
		return URLMatch{}, fmt.Errorf("%w: url is empty", ErrInvalidURL)
	}

	rawURL := rawInput
	var extractedTitle string
	trimmedInput := strings.TrimSpace(rawInput)
	lowerTrimmed := strings.ToLower(trimmedInput)
	if !strings.HasPrefix(lowerTrimmed, "https://") && !strings.HasPrefix(lowerTrimmed, "http://") {
		candidate, before, after, ok := extractShareURL(rawInput)
		if !ok {
			return URLMatch{}, fmt.Errorf("%w: no https url found in input", ErrInvalidURL)
		}
		rawURL = candidate
		extractedTitle = cleanShareTitle(before, after)
	}

	if len(rawURL) > maxURLBytes {
		return URLMatch{}, fmt.Errorf("%w: url is too long", ErrInvalidURL)
	}
	for _, r := range rawURL {
		if r <= 0x20 || r == 0x7f || r == '\\' {
			return URLMatch{}, fmt.Errorf("%w: url contains whitespace or illegal characters", ErrInvalidURL)
		}
	}

	u, err := url.Parse(rawURL)
	if err != nil {
		return URLMatch{}, fmt.Errorf("%w: malformed url", ErrInvalidURL)
	}
	scheme := strings.ToLower(u.Scheme)
	if allowAnyHostForTest {
		if scheme != "https" && scheme != "http" {
			return URLMatch{}, fmt.Errorf("%w: only https scheme is allowed", ErrInvalidURL)
		}
	} else if scheme != "https" {
		if scheme == "http" {
			return URLMatch{}, fmt.Errorf("%w: only https scheme is allowed (got http)", ErrInvalidURL)
		}
		return URLMatch{}, fmt.Errorf("%w: only https scheme is allowed", ErrInvalidURL)
	}
	if u.Opaque != "" {
		return URLMatch{}, fmt.Errorf("%w: opaque url is not allowed", ErrInvalidURL)
	}
	if u.User != nil {
		return URLMatch{}, fmt.Errorf("%w: userinfo is not allowed", ErrInvalidURL)
	}
	if u.Host == "" {
		return URLMatch{}, fmt.Errorf("%w: host is required", ErrInvalidURL)
	}

	host := strings.ToLower(u.Hostname())
	if host == "" {
		return URLMatch{}, fmt.Errorf("%w: host is required", ErrInvalidURL)
	}

	if allowAnyHostForTest {
		testURL := *u
		testURL.Scheme = scheme
		testURL.Fragment = ""
		testURL.RawFragment = ""
		return URLMatch{
			Platform:       "manual",
			PlatformLabel:  "手动导入",
			NormalizedURL:  testURL.String(),
			Host:           host,
			ExportGuide:    testGenericExportGuide,
			ExtractedTitle: extractedTitle,
		}, nil
	}

	if port := u.Port(); port != "" && port != "443" {
		return URLMatch{}, fmt.Errorf("%w: non-standard port is not allowed", ErrInvalidURL)
	}
	if strings.Contains(u.Host, ":") && u.Port() != "443" {
		return URLMatch{}, fmt.Errorf("%w: non-standard port is not allowed", ErrInvalidURL)
	}
	if net.ParseIP(host) != nil || !isValidHostname(host) {
		return URLMatch{}, fmt.Errorf("%w: invalid hostname", ErrInvalidURL)
	}

	spec, ok := matchPlatform(host)
	if !ok {
		return URLMatch{}, fmt.Errorf("%w: %s", ErrUnsupportedDomain, host)
	}

	normalized := *u
	normalized.Scheme = "https"
	normalized.Host = host
	normalized.User = nil
	normalized.Fragment = ""
	normalized.RawFragment = ""

	return URLMatch{
		Platform:       spec.platform,
		PlatformLabel:  spec.label,
		NormalizedURL:  normalized.String(),
		Host:           host,
		ExportGuide:    spec.guide,
		ExtractedTitle: extractedTitle,
	}, nil
}

var (
	reShareURL    = regexp.MustCompile(`(?i)https?://[A-Za-z0-9\-._~:/?#@!$&*+,;=%]+`)
	rePlatformTag = regexp.MustCompile(`【[^】]*】|\[[^\]\r\n]*\]`)
	reShareBoiler = regexp.MustCompile(`(?:分享自|分享于|来自)[^：:\r\n]*[：:]|(?:点击查看|复制打开|复制链接|打开链接|戳此查看|快来看看|立即查看)[：:]?`)
)

const maxExtractedTitleRunes = 120

// extractShareURL pulls the first https:// URL out of a pasted share message.
// A message that only contains an http:// URL is reported as a scheme error.
func extractShareURL(input string) (rawURL, before, after string, ok bool) {
	matches := reShareURL.FindAllStringIndex(input, -1)
	var firstHTTP bool
	var httpBounds []int
	for _, idx := range matches {
		candidate := strings.TrimRight(input[idx[0]:idx[1]], `。，、；：？！）】》」』”’"'.,;:!?)]}`)
		if len(candidate) <= len("http://") {
			continue
		}
		if strings.HasPrefix(strings.ToLower(candidate), "https://") {
			return candidate, input[:idx[0]], input[idx[1]:], true
		}
		if !firstHTTP {
			firstHTTP = true
			httpBounds = idx
		}
	}
	if firstHTTP {
		// Return the http URL so the caller emits the explicit non-https error.
		candidate := strings.TrimRight(input[httpBounds[0]:httpBounds[1]], `。，、；：？！）】》」』”’"'.,;:!?)]}`)
		return candidate, input[:httpBounds[0]], input[httpBounds[1]:], true
	}
	return "", "", "", false
}

func cleanShareTitle(before, after string) string {
	if title := sanitizeShareTitle(before); title != "" {
		return title
	}
	return sanitizeShareTitle(after)
}

func sanitizeShareTitle(text string) string {
	if text == "" {
		return ""
	}
	s := rePlatformTag.ReplaceAllString(text, " ")
	s = reShareBoiler.ReplaceAllString(s, " ")
	s = strings.Join(strings.Fields(s), " ")
	s = strings.Trim(s, " \t\r\n:：,，。;；|｜-—~·")
	if utf8.RuneCountInString(s) > maxExtractedTitleRunes {
		s = string([]rune(s)[:maxExtractedTitleRunes])
	}
	return s
}

func matchPlatform(host string) (platformSpec, bool) {
	for _, spec := range platformSpecs {
		for _, rule := range spec.domains {
			if host == rule.domain {
				return spec, true
			}
			if rule.allowSubdomains && strings.HasSuffix(host, "."+rule.domain) {
				return spec, true
			}
		}
	}
	return platformSpec{}, false
}

func isValidHostname(host string) bool {
	if len(host) == 0 || len(host) > 253 {
		return false
	}
	if strings.Contains(host, "..") || strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") {
		return false
	}
	labels := strings.Split(host, ".")
	if len(labels) < 2 {
		return false
	}
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 {
			return false
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-') {
				return false
			}
		}
	}
	return true
}

func isPublicUnicastIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	if ip.IsUnspecified() || ip.IsLoopback() || ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsMulticast() {
		return false
	}
	if !ip.IsGlobalUnicast() {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		if v4[0] == 0 {
			return false
		}
		// 100.64.0.0/10 carrier-grade NAT.
		if v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127 {
			return false
		}
		// 192.0.0.0/24 protocol assignments and 192.0.2.0/24 documentation.
		if v4[0] == 192 && v4[1] == 0 && (v4[2] == 0 || v4[2] == 2) {
			return false
		}
		// 198.18.0.0/15 benchmarking and 198.51.100.0/24 documentation.
		if v4[0] == 198 && (v4[1] == 18 || v4[1] == 19 || (v4[1] == 51 && v4[2] == 100)) {
			return false
		}
		// 203.0.113.0/24 documentation.
		if v4[0] == 203 && v4[1] == 0 && v4[2] == 113 {
			return false
		}
		// 240.0.0.0/4 reserved and 255.255.255.255 broadcast.
		if v4[0] >= 240 {
			return false
		}
		return true
	}
	// IPv6 documentation range 2001:db8::/32.
	if len(ip) == net.IPv6len && ip[0] == 0x20 && ip[1] == 0x01 && ip[2] == 0x0d && ip[3] == 0xb8 {
		return false
	}
	return true
}

type fetchOptions struct {
	client              *http.Client
	allowAnyHostForTest bool
	rendererURL         string
}

// Fetcher holds optional link extraction dependencies, such as the internal
// headless Chromium renderer sidecar used as a layer-2 fallback for non-SSR pages.
type Fetcher struct {
	RendererURL string
}

// FetchAndExtract fetches a supported share link and extracts public conversation
// content. Login walls, captcha pages, SPA shells, timeouts, and non-2xx responses
// degrade gracefully into Status "manual_assist" instead of returning errors.
func FetchAndExtract(ctx context.Context, rawURL string) (*FetchResult, error) {
	return fetchAndExtract(ctx, rawURL, fetchOptions{})
}

// FetchAndExtractWithRenderer fetches a share link using the three-layer pipeline:
// bootstrap/hydration extraction first, then an optional headless renderer sidecar
// fallback when the page is a non-SSR SPA shell.
func FetchAndExtractWithRenderer(ctx context.Context, rawURL, rendererURL string) (*FetchResult, error) {
	return fetchAndExtract(ctx, rawURL, fetchOptions{rendererURL: strings.TrimSpace(rendererURL)})
}

// FetchAndExtract runs the extraction pipeline using the configured renderer.
func (f *Fetcher) FetchAndExtract(ctx context.Context, rawURL string) (*FetchResult, error) {
	rendererURL := ""
	if f != nil {
		rendererURL = strings.TrimSpace(f.RendererURL)
	}
	return fetchAndExtract(ctx, rawURL, fetchOptions{rendererURL: rendererURL})
}

func fetchAndExtract(ctx context.Context, rawURL string, opts fetchOptions) (*FetchResult, error) {
	match, err := recognizeURL(rawURL, opts.allowAnyHostForTest)
	if err != nil {
		return nil, err
	}

	client := buildHTTPClient(opts)
	reqCtx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, match.NormalizedURL, nil)
	if err != nil {
		return manualResult(match, "", "链接格式无法请求，请检查链接后重试。"), nil
	}
	req.Header.Set("User-Agent", "ForkCraftLinkFetcher/1.0")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/json;q=0.9,*/*;q=0.5")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.5")

	resp, err := client.Do(req)
	if err != nil {
		return manualResult(match, "", networkFailureReason(err)), nil
	}
	defer resp.Body.Close()

	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	contentType := resp.Header.Get("Content-Type")
	titleHint := extractTitleHint(body, contentType)
	if titleHint == "" {
		titleHint = match.ExtractedTitle
	}
	if readErr != nil {
		return manualResult(match, titleHint, "读取目标页面时连接中断，请稍后重试或按导出指引手动导入。"), nil
	}

	if resp.StatusCode != http.StatusOK {
		return manualResult(match, titleHint, statusFailureReason(resp.StatusCode)), nil
	}

	return extractFromBody(ctx, match, body, contentType, titleHint, client, opts), nil
}

func networkFailureReason(err error) string {
	switch {
	case errors.Is(err, ErrBlockedAddress):
		return "目标地址解析到非公网 IP 地址，出于安全考虑已拒绝抓取。"
	case errors.Is(err, ErrUnsupportedDomain):
		return "链接发生跳转且目标域名不在支持平台白名单内，已中止抓取。"
	case errors.Is(err, ErrInvalidURL):
		return "链接发生跳转且目标地址不符合安全要求（仅允许 https 标准端口），已中止抓取。"
	case errors.Is(err, context.DeadlineExceeded):
		return "抓取链接超时（10 秒），目标平台可能响应缓慢或暂时不可达，请按导出指引手动导入。"
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "抓取链接超时（10 秒），目标平台可能响应缓慢或暂时不可达，请按导出指引手动导入。"
	}
	return "目标链接暂时不可达，可能网络受限或需要登录，请稍后重试或按导出指引手动导入。"
}

func statusFailureReason(code int) string {
	switch code {
	case http.StatusUnauthorized:
		return "该链接需要登录后才能访问（401），已跳过自动抓取，请按导出指引手动导入。"
	case http.StatusForbidden:
		return "目标平台拒绝匿名访问（403），可能触发了登录墙或人机校验，请按导出指引手动导入。"
	case http.StatusTooManyRequests:
		return "目标平台请求过于频繁（429），请稍后再试或按导出指引手动导入。"
	default:
		return fmt.Sprintf("目标平台返回 HTTP %d，无法自动读取公开内容，请按导出指引手动导入。", code)
	}
}

func buildHTTPClient(opts fetchOptions) *http.Client {
	if opts.allowAnyHostForTest {
		if opts.client != nil {
			c := *opts.client
			c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
				if len(via) > maxRedirects {
					return fmt.Errorf("too many redirects (max %d)", maxRedirects)
				}
				return nil
			}
			if c.Timeout == 0 {
				c.Timeout = fetchTimeout
			}
			return &c
		}
		return &http.Client{Timeout: fetchTimeout}
	}
	if opts.client != nil {
		c := *opts.client
		c.CheckRedirect = safeRedirectPolicy
		if c.Timeout == 0 {
			c.Timeout = fetchTimeout
		}
		return &c
	}
	return &http.Client{
		Transport:     newSafeTransport(),
		Timeout:       fetchTimeout,
		CheckRedirect: safeRedirectPolicy,
	}
}

func safeRedirectPolicy(req *http.Request, via []*http.Request) error {
	if len(via) > maxRedirects {
		return fmt.Errorf("too many redirects (max %d)", maxRedirects)
	}
	if _, err := RecognizeURL(req.URL.String()); err != nil {
		return err
	}
	return nil
}

func newSafeTransport() *http.Transport {
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	return &http.Transport{
		Proxy:                 nil,
		DialContext:           safeDialContext(dialer),
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          4,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 8 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
}

func safeDialContext(dialer *net.Dialer) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, fmt.Errorf("invalid dial address: %w", err)
		}
		if port != "443" {
			return nil, fmt.Errorf("%w: unexpected port", ErrInvalidURL)
		}

		var ips []net.IP
		if parsed := net.ParseIP(host); parsed != nil {
			ips = []net.IP{parsed}
		} else {
			addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			for _, a := range addrs {
				ips = append(ips, a.IP)
			}
		}
		if len(ips) == 0 {
			return nil, errors.New("dns lookup returned no addresses")
		}
		for _, ip := range ips {
			if !isPublicUnicastIP(ip) {
				return nil, fmt.Errorf("%w: %s", ErrBlockedAddress, ip.String())
			}
		}

		var lastErr error
		for _, ip := range ips {
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}
		if lastErr == nil {
			lastErr = errors.New("dial failed")
		}
		return nil, lastErr
	}
}

func manualResult(match URLMatch, titleHint, reason string) *FetchResult {
	if titleHint == "" {
		titleHint = match.ExtractedTitle
	}
	return &FetchResult{
		Status:           StatusManualAssist,
		DetectedPlatform: match.Platform,
		PlatformLabel:    match.PlatformLabel,
		NormalizedURL:    match.NormalizedURL,
		TitleHint:        titleHint,
		Reason:           reason,
		ExportGuide:      match.ExportGuide,
	}
}

func extractedResult(match URLMatch, title, content string) *FetchResult {
	title = sanitizeInline(title)
	if title == "" {
		title = match.PlatformLabel + " 对话"
	}
	if title == " 对话" {
		title = "对话内容"
	}
	return &FetchResult{
		Status:           StatusExtracted,
		DetectedPlatform: match.Platform,
		PlatformLabel:    match.PlatformLabel,
		NormalizedURL:    match.NormalizedURL,
		Title:            title,
		Content:          content,
		Summary:          summarize(content),
		ExportGuide:      match.ExportGuide,
	}
}

func extractFromBody(ctx context.Context, match URLMatch, body []byte, contentType, titleHint string, client *http.Client, opts fetchOptions) *FetchResult {
	trimmed := bytes.TrimSpace(body)
	lowerCT := strings.ToLower(contentType)
	isJSON := strings.Contains(lowerCT, "json") ||
		(len(trimmed) > 0 && (trimmed[0] == '{' || trimmed[0] == '['))

	if isJSON {
		title, content, ok := extractFromJSONBytes(trimmed)
		if ok && content != "" {
			if title == "" {
				title = titleHint
			}
			return extractedResult(match, title, content)
		}
		return manualResult(match, titleHint, "目标返回的 JSON 数据中未发现可识别的公开对话结构，可能需要登录或该链接未公开分享，请按导出指引手动导入。")
	}

	rawHTML := string(body)

	// Layer 1: WorkBuddy publish bootstrap + static conversation-data.json.
	if res, ok := extractFromWorkBuddyBootstrap(ctx, match, rawHTML, titleHint, client, opts); ok {
		return res
	}

	// Layer 1: embedded hydration state for SSR/SPA frameworks.
	if nextTitle, nextContent, ok := extractFromHydrationState(rawHTML); ok && nextContent != "" {
		if nextTitle == "" {
			nextTitle = titleHint
		}
		return extractedResult(match, nextTitle, nextContent)
	}

	text := htmlToMarkdownText(rawHTML)
	title := titleHint
	if title == "" {
		title = extractHTMLTitle(rawHTML)
	}

	if isLoginWall(text) {
		return manualResult(match, title, "页面包含登录或人机验证特征，平台未向匿名访问开放该对话内容，请按导出指引手动导入。")
	}

	if isSPAShell(rawHTML, text) {
		if rendererURL := strings.TrimSpace(opts.rendererURL); rendererURL != "" {
			return extractWithRenderer(ctx, match, title, titleHint, rendererURL)
		}
		return manualResult(match, title, "页面为纯前端渲染空壳或未包含公开可读内容（多为 SPA 或需要登录后动态加载），请按导出指引手动导出对话记录。")
	}

	return extractedResult(match, title, text)
}

func isSPAShell(rawHTML, text string) bool {
	if utf8.RuneCountInString(strings.TrimSpace(text)) < minReadableRunes {
		return true
	}
	if reSPARoot.MatchString(rawHTML) && utf8.RuneCountInString(strings.TrimSpace(text)) < minReadableRunes*2 {
		return true
	}
	return false
}

var (
	reTitle        = regexp.MustCompile(`(?is)<title[^>]*>([\s\S]*?)</title>`)
	reMetaTag      = regexp.MustCompile(`(?is)<meta\b[^>]*>`)
	reAttrName     = regexp.MustCompile(`(?is)(?:property|name)\s*=\s*["']([^"']+)["']`)
	reAttrContent  = regexp.MustCompile(`(?is)content\s*=\s*["']([^"']*)["']`)
	reNextData     = regexp.MustCompile(`(?is)<script[^>]*\bid\s*=\s*["']__NEXT_DATA__["'][^>]*>([\s\S]*?)</script>`)
	reComment      = regexp.MustCompile(`(?is)<!--[\s\S]*?-->`)
	reStripContent = regexp.MustCompile(`(?is)<script\b[^>]*>[\s\S]*?</script>|<style\b[^>]*>[\s\S]*?</style>|<noscript\b[^>]*>[\s\S]*?</noscript>|<template\b[^>]*>[\s\S]*?</template>|<svg\b[^>]*>[\s\S]*?</svg>|<head\b[^>]*>[\s\S]*?</head>`)
	rePre          = regexp.MustCompile(`(?is)<pre\b[^>]*>([\s\S]*?)</pre>`)
	reBlockTags    = regexp.MustCompile(`(?is)</?(?:p|div|br|li|ul|ol|tr|td|th|table|section|article|header|footer|main|nav|aside|h[1-6]|blockquote|figure|figcaption|hr|dt|dd)\b[^>]*>`)
	reAnyTag       = regexp.MustCompile(`(?is)<[^>]+>`)
	reSpaces       = regexp.MustCompile(`[ \t\f\v\x{00a0}]+`)
	reBlankLines   = regexp.MustCompile(`\n{3,}`)
)

func extractTitleHint(body []byte, contentType string) string {
	if len(body) == 0 {
		return ""
	}
	if strings.Contains(strings.ToLower(contentType), "json") {
		var obj map[string]any
		if json.Unmarshal(body, &obj) == nil {
			for _, key := range []string{"title", "conversation_title", "chat_title"} {
				if s, ok := obj[key].(string); ok {
					if cleaned := sanitizeInline(s); cleaned != "" {
						return cleaned
					}
				}
			}
		}
		return ""
	}
	return extractHTMLTitle(string(body))
}

func extractHTMLTitle(rawHTML string) string {
	for _, tag := range reMetaTag.FindAllString(rawHTML, -1) {
		nameMatch := reAttrName.FindStringSubmatch(tag)
		if len(nameMatch) < 2 {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(nameMatch[1]))
		if name != "og:title" && name != "twitter:title" {
			continue
		}
		contentMatch := reAttrContent.FindStringSubmatch(tag)
		if len(contentMatch) >= 2 {
			if title := sanitizeInline(contentMatch[1]); title != "" {
				return title
			}
		}
	}
	if m := reTitle.FindStringSubmatch(rawHTML); len(m) >= 2 {
		return sanitizeInline(m[1])
	}
	return ""
}

func sanitizeInline(s string) string {
	s = html.UnescapeString(s)
	s = strings.Join(strings.Fields(s), " ")
	const maxRunes = 200
	if utf8.RuneCountInString(s) > maxRunes {
		s = string([]rune(s)[:maxRunes])
	}
	return s
}

func htmlToMarkdownText(raw string) string {
	s := reComment.ReplaceAllString(raw, " ")
	s = reStripContent.ReplaceAllString(s, " ")

	var codeBlocks []string
	s = rePre.ReplaceAllStringFunc(s, func(match string) string {
		inner := rePre.FindStringSubmatch(match)
		if len(inner) < 2 {
			return " "
		}
		code := reAnyTag.ReplaceAllString(inner[1], "")
		code = html.UnescapeString(code)
		code = strings.Trim(code, "\r\n")
		idx := len(codeBlocks)
		codeBlocks = append(codeBlocks, code)
		return fmt.Sprintf("\n\x00CODEBLOCK%d\x00\n", idx)
	})

	s = reBlockTags.ReplaceAllString(s, "\n")
	s = reAnyTag.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)

	for i, code := range codeBlocks {
		token := fmt.Sprintf("\x00CODEBLOCK%d\x00", i)
		s = strings.Replace(s, token, "```\n"+code+"\n```", 1)
	}
	return normalizeText(s)
}

func normalizeText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		line = reSpaces.ReplaceAllString(line, " ")
		lines[i] = strings.TrimRight(line, " ")
	}
	s = strings.Join(lines, "\n")
	s = reBlankLines.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

var loginWallMarkers = []string{
	"请先登录", "请登录后", "登录后查看", "登录后继续", "登录以继续",
	"验证码", "人机验证", "安全验证", "滑动验证", "滑块验证",
	"captcha", "verify you are human", "checking your browser",
	"just a moment", "enable javascript and cookies to continue",
	"sign in to continue", "log in to continue", "login required",
	"access denied", "please log in", "please sign in",
}

func isLoginWall(text string) bool {
	lower := strings.ToLower(text)
	for _, marker := range loginWallMarkers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func summarize(content string) string {
	collapsed := strings.Join(strings.Fields(content), " ")
	const maxRunes = 140
	if utf8.RuneCountInString(collapsed) <= maxRunes {
		return collapsed
	}
	return string([]rune(collapsed)[:maxRunes]) + "…"
}

func extractFromNextData(rawHTML string) (string, string, bool) {
	m := reNextData.FindStringSubmatch(rawHTML)
	if len(m) < 2 {
		return "", "", false
	}
	return extractFromJSONBytes([]byte(strings.TrimSpace(m[1])))
}

func extractFromJSONBytes(data []byte) (string, string, bool) {
	var root any
	if err := json.Unmarshal(data, &root); err != nil {
		return "", "", false
	}
	msgs := findBestMessages(root)
	if len(msgs) == 0 {
		return "", "", false
	}
	content := formatMessages(msgs)
	if content == "" {
		return "", "", false
	}
	return findTitleInJSON(root), content, true
}

type extractedMessage struct {
	role  string
	text  string
	order float64
}

func findBestMessages(root any) []extractedMessage {
	var best []extractedMessage
	var walk func(v any, depth int)
	walk = func(v any, depth int) {
		if depth > 12 {
			return
		}
		switch t := v.(type) {
		case map[string]any:
			if raw, ok := t["mapping"]; ok {
				if msgs := messagesFromMapping(raw); len(msgs) > len(best) {
					best = msgs
				}
			}
			for _, key := range []string{"messages", "chat_messages", "conversation"} {
				if raw, ok := t[key]; ok {
					if msgs := parseMessageArray(raw); len(msgs) > len(best) {
						best = msgs
					}
				}
			}
			if raw, ok := t["nodes"]; ok {
				if msgs := messagesFromNodes(raw); len(msgs) > len(best) {
					best = msgs
				}
			}
			for _, val := range t {
				walk(val, depth+1)
			}
		case []any:
			for _, val := range t {
				walk(val, depth+1)
			}
		}
	}
	walk(root, 0)
	return best
}

func findTitleInJSON(root any) string {
	for _, key := range []string{"conversation_title", "chat_title", "title"} {
		if s := findStringForKey(root, key, 8); s != "" {
			return sanitizeInline(s)
		}
	}
	return ""
}

func findStringForKey(v any, key string, depth int) string {
	if depth <= 0 {
		return ""
	}
	switch t := v.(type) {
	case map[string]any:
		if val, ok := t[key]; ok {
			if s, ok := val.(string); ok && strings.TrimSpace(s) != "" {
				return s
			}
		}
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if s := findStringForKey(t[k], key, depth-1); s != "" {
				return s
			}
		}
	case []any:
		for _, item := range t {
			if s := findStringForKey(item, key, depth-1); s != "" {
				return s
			}
		}
	}
	return ""
}

func messagesFromNodes(v any) []extractedMessage {
	switch t := v.(type) {
	case []any:
		if msgs := parseMessageArray(t); len(msgs) > 0 {
			return msgs
		}
		return nil
	case map[string]any:
		return messagesFromMapping(t)
	default:
		return nil
	}
}

func messagesFromMapping(v any) []extractedMessage {
	switch t := v.(type) {
	case []any:
		return parseMessageArray(t)
	case map[string]any:
		return messagesFromMappingObject(t)
	default:
		return nil
	}
}

func messagesFromMappingObject(obj map[string]any) []extractedMessage {
	nodes := make(map[string]map[string]any, len(obj))
	for id, raw := range obj {
		if m, ok := raw.(map[string]any); ok {
			nodes[id] = m
		}
	}
	if len(nodes) == 0 {
		return nil
	}

	parentOf := make(map[string]string, len(nodes))
	childrenOf := make(map[string][]string, len(nodes))
	hasParentInfo := false
	for id, node := range nodes {
		if p, ok := node["parent"].(string); ok && p != "" {
			parentOf[id] = p
			hasParentInfo = true
		}
		if children, ok := node["children"].([]any); ok && len(children) > 0 {
			hasParentInfo = true
			for _, c := range children {
				cs, ok := c.(string)
				if !ok || cs == "" {
					continue
				}
				childrenOf[id] = append(childrenOf[id], cs)
				if _, exists := parentOf[cs]; !exists {
					parentOf[cs] = id
				}
			}
		}
	}
	// Also infer parent links from explicit parent fields.
	for id, p := range parentOf {
		if _, valid := nodes[id]; !valid {
			continue
		}
		if _, exists := nodes[p]; !exists {
			continue
		}
		if !containsString(childrenOf[p], id) {
			childrenOf[p] = append(childrenOf[p], id)
		}
	}

	sortIDs := func(ids []string) {
		sort.SliceStable(ids, func(i, j int) bool {
			ti, oki := createTimeOf(nodes[ids[i]])
			tj, okj := createTimeOf(nodes[ids[j]])
			if oki && okj && ti != tj {
				return ti < tj
			}
			if oki != okj {
				return oki
			}
			return ids[i] < ids[j]
		})
	}
	for parent := range childrenOf {
		sortIDs(childrenOf[parent])
	}

	var roots []string
	if hasParentInfo {
		for id := range nodes {
			p, ok := parentOf[id]
			if !ok || p == "" {
				roots = append(roots, id)
				continue
			}
			if _, exists := nodes[p]; !exists {
				roots = append(roots, id)
			}
		}
	} else {
		for id := range nodes {
			roots = append(roots, id)
		}
	}
	sortIDs(roots)

	visited := make(map[string]bool, len(nodes))
	var out []extractedMessage
	var visit func(id string)
	visit = func(id string) {
		if visited[id] {
			return
		}
		visited[id] = true
		node, ok := nodes[id]
		if !ok {
			return
		}
		msgObj := node
		if inner, ok := node["message"].(map[string]any); ok {
			msgObj = inner
		}
		if msg, ok := parseMessageObject(msgObj); ok {
			if t, ok := createTimeOf(node); ok {
				msg.order = t
			} else if t, ok := createTimeOf(msgObj); ok {
				msg.order = t
			}
			out = append(out, msg)
		}
		for _, child := range childrenOf[id] {
			visit(child)
		}
	}
	for _, root := range roots {
		visit(root)
	}
	if len(visited) < len(nodes) {
		var remaining []string
		for id := range nodes {
			if !visited[id] {
				remaining = append(remaining, id)
			}
		}
		sortIDs(remaining)
		for _, id := range remaining {
			visit(id)
		}
	}
	return out
}

func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}

func createTimeOf(node map[string]any) (float64, bool) {
	for _, key := range []string{"create_time", "created_at", "timestamp"} {
		if val, ok := node[key]; ok {
			if f, ok := toFloat(val); ok {
				return f, true
			}
		}
	}
	return 0, false
}

func toFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case float32:
		return float64(t), true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

func parseMessageArray(v any) []extractedMessage {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]extractedMessage, 0, len(arr))
	for _, item := range arr {
		if msg, ok := parseMessageObject(item); ok {
			out = append(out, msg)
		}
	}
	return out
}

func parseMessageObject(v any) (extractedMessage, bool) {
	obj, ok := v.(map[string]any)
	if !ok {
		return extractedMessage{}, false
	}
	role := extractRole(obj)
	text := extractMessageContent(obj)
	text = strings.TrimSpace(text)
	if text == "" {
		return extractedMessage{}, false
	}
	return extractedMessage{role: normalizeRole(role), text: text}, true
}

func extractRole(obj map[string]any) string {
	for _, key := range []string{"role", "sender", "type"} {
		if s, ok := obj[key].(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	if author, ok := obj["author"]; ok {
		switch a := author.(type) {
		case string:
			if strings.TrimSpace(a) != "" {
				return a
			}
		case map[string]any:
			if s, ok := a["role"].(string); ok {
				return s
			}
			if s, ok := a["name"].(string); ok {
				return s
			}
		}
	}
	return ""
}

func extractMessageContent(obj map[string]any) string {
	for _, key := range []string{"content", "text", "message", "parts", "response", "value"} {
		val, ok := obj[key]
		if !ok || val == nil {
			continue
		}
		if s := extractTextValue(val); strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

func extractTextValue(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []any:
		parts := make([]string, 0, len(t))
		for _, item := range t {
			if s := extractTextValue(item); strings.TrimSpace(s) != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "\n")
	case map[string]any:
		for _, key := range []string{"text", "parts", "content", "value"} {
			if val, ok := t[key]; ok {
				if s := extractTextValue(val); strings.TrimSpace(s) != "" {
					return s
				}
			}
		}
		return ""
	default:
		return ""
	}
}

func normalizeRole(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "user", "human", "member", "prompt":
		return "user"
	case "assistant", "ai", "model", "bot", "gpt", "chatbot":
		return "assistant"
	case "system", "developer":
		return "system"
	default:
		return strings.TrimSpace(raw)
	}
}

func formatMessages(msgs []extractedMessage) string {
	var b strings.Builder
	for _, m := range msgs {
		text := strings.TrimSpace(m.text)
		if text == "" {
			continue
		}
		b.WriteString("### ")
		b.WriteString(roleHeading(m.role))
		b.WriteString("\n\n")
		b.WriteString(text)
		b.WriteString("\n\n")
	}
	return strings.TrimSpace(b.String())
}

func roleHeading(role string) string {
	switch normalizeRole(role) {
	case "user":
		return "用户"
	case "assistant":
		return "助手"
	case "system":
		return "系统"
	case "":
		return "消息"
	default:
		return role
	}
}

// ---------------------------------------------------------------------------
// Layer 1: embedded hydration state extraction
// ---------------------------------------------------------------------------

var (
	reSPARoot          = regexp.MustCompile(`(?is)<div\b[^>]*\bid\s*=\s*["'](?:root|app)["'][^>]*>`)
	reHydrationScript  = regexp.MustCompile(`(?is)<script[^>]*\bid\s*=\s*["'](?:__NEXT_DATA__|__INITIAL_STATE__)["'][^>]*>([\s\S]*?)</script>`)
	reHydrationAssign  = regexp.MustCompile(`(?is)(?:window\s*\.\s*)?(?:__INITIAL_STATE__|__NUXT__|__INITIAL_DATA__|_ROUTER_DATA|__APP_STATE__)\s*=\s*`)
	rePublishBootstrap = regexp.MustCompile(`window\s*\.\s*__PUBLISH_BOOTSTRAP__\s*=\s*`)
)

func extractFromHydrationState(rawHTML string) (string, string, bool) {
	for _, m := range reHydrationScript.FindAllStringSubmatch(rawHTML, -1) {
		if len(m) < 2 {
			continue
		}
		if title, content, ok := extractFromJSONBytes([]byte(strings.TrimSpace(m[1]))); ok && content != "" {
			return title, content, true
		}
	}
	for _, loc := range reHydrationAssign.FindAllStringIndex(rawHTML, -1) {
		jsonText, ok := extractJSONValueAt(rawHTML, loc[1])
		if !ok {
			continue
		}
		if title, content, ok := extractFromJSONBytes([]byte(jsonText)); ok && content != "" {
			return title, content, true
		}
	}
	return "", "", false
}

func extractJSONValueAt(s string, start int) (string, bool) {
	for start < len(s) {
		switch s[start] {
		case ' ', '\t', '\r', '\n':
			start++
		default:
			goto parsedStart
		}
	}
	return "", false

parsedStart:
	if start >= len(s) || (s[start] != '{' && s[start] != '[') {
		return "", false
	}
	depth := 0
	inString := false
	escaped := false
	for i := start; i < len(s); i++ {
		c := s[i]
		if inString {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == '"' {
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{', '[':
			depth++
		case '}', ']':
			depth--
			if depth == 0 {
				return s[start : i+1], true
			}
		}
	}
	return "", false
}

// ---------------------------------------------------------------------------
// Layer 1: WorkBuddy publish bootstrap + conversation-data.json extraction
// ---------------------------------------------------------------------------

var workBuddyArtifactHostSuffixes = []string{
	"codebuddy.work",
	"workbuddy.cn",
	"workbuddy.link",
	"codebuddy.cn",
}

func isWorkBuddyArtifactHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return false
	}
	for _, suffix := range workBuddyArtifactHostSuffixes {
		if host == suffix || strings.HasSuffix(host, "."+suffix) {
			return true
		}
	}
	return false
}

func validateWorkBuddyArtifactURL(raw string, allowAnyHostForTest bool) (string, error) {
	if raw == "" {
		return "", fmt.Errorf("%w: artifact url is empty", ErrInvalidURL)
	}
	if len(raw) > maxURLBytes {
		return "", fmt.Errorf("%w: artifact url is too long", ErrInvalidURL)
	}
	for _, r := range raw {
		if r <= 0x20 || r == 0x7f || r == '\\' {
			return "", fmt.Errorf("%w: artifact url contains whitespace or illegal characters", ErrInvalidURL)
		}
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("%w: malformed artifact url", ErrInvalidURL)
	}
	if u.Opaque != "" {
		return "", fmt.Errorf("%w: opaque artifact url is not allowed", ErrInvalidURL)
	}
	if u.User != nil {
		return "", fmt.Errorf("%w: userinfo is not allowed in artifact url", ErrInvalidURL)
	}
	if u.Host == "" {
		return "", fmt.Errorf("%w: artifact host is required", ErrInvalidURL)
	}
	scheme := strings.ToLower(u.Scheme)

	if allowAnyHostForTest {
		if scheme != "https" && scheme != "http" {
			return "", fmt.Errorf("%w: only https scheme is allowed", ErrInvalidURL)
		}
		normalized := *u
		normalized.Scheme = scheme
		normalized.Fragment = ""
		normalized.RawFragment = ""
		return normalized.String(), nil
	}

	if scheme != "https" {
		return "", fmt.Errorf("%w: only https scheme is allowed for artifacts", ErrInvalidURL)
	}
	if port := u.Port(); port != "" && port != "443" {
		return "", fmt.Errorf("%w: non-standard port is not allowed", ErrInvalidURL)
	}
	if strings.Contains(u.Host, ":") && u.Port() != "443" {
		return "", fmt.Errorf("%w: non-standard port is not allowed", ErrInvalidURL)
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || net.ParseIP(host) != nil || !isValidHostname(host) {
		return "", fmt.Errorf("%w: invalid artifact hostname", ErrInvalidURL)
	}
	if !isWorkBuddyArtifactHost(host) {
		return "", fmt.Errorf("%w: %s", ErrUnsupportedDomain, host)
	}
	normalized := *u
	normalized.Scheme = "https"
	normalized.Host = host
	normalized.User = nil
	normalized.Fragment = ""
	normalized.RawFragment = ""
	return normalized.String(), nil
}

type wbBootstrapEntry struct {
	name    string
	url     string
	content string
}

type wbBootstrap struct {
	artifactURL string
	entries     []wbBootstrapEntry
}

func parseWorkBuddyBootstrap(rawHTML string) (wbBootstrap, bool) {
	loc := rePublishBootstrap.FindStringIndex(rawHTML)
	if loc == nil {
		return wbBootstrap{}, false
	}
	jsonText, ok := extractJSONValueAt(rawHTML, loc[1])
	if !ok {
		return wbBootstrap{}, false
	}
	var root any
	if err := json.Unmarshal([]byte(jsonText), &root); err != nil {
		return wbBootstrap{}, false
	}
	artifact := findWorkBuddyArtifactObject(root, 4)
	if artifact == nil {
		return wbBootstrap{}, false
	}
	b := wbBootstrap{
		artifactURL: firstStringField(artifact, "url", "artifact_url", "artifactUrl", "src", "href"),
	}
	if rawArtifacts, exists := artifact["artifacts"]; exists {
		b.entries = append(b.entries, parseWorkBuddyArtifactEntries(rawArtifacts, 0)...)
	}
	if len(b.entries) == 0 {
		if rawFiles, exists := artifact["files"]; exists {
			b.entries = append(b.entries, parseWorkBuddyArtifactEntries(rawFiles, 0)...)
		}
	}
	if b.artifactURL == "" && len(b.entries) == 0 {
		return wbBootstrap{}, false
	}
	return b, true
}

func findWorkBuddyArtifactObject(v any, depth int) map[string]any {
	if depth <= 0 {
		return nil
	}
	switch t := v.(type) {
	case map[string]any:
		if raw, ok := t["artifact"]; ok {
			switch a := raw.(type) {
			case map[string]any:
				return a
			case string:
				if strings.TrimSpace(a) != "" {
					return map[string]any{"url": a}
				}
			}
		}
		if _, hasArtifacts := t["artifacts"]; hasArtifacts {
			if _, hasURL := t["url"]; hasURL {
				return t
			}
		}
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if found := findWorkBuddyArtifactObject(t[k], depth-1); found != nil {
				return found
			}
		}
	case []any:
		for _, item := range t {
			if found := findWorkBuddyArtifactObject(item, depth-1); found != nil {
				return found
			}
		}
	}
	return nil
}

func parseWorkBuddyArtifactEntries(v any, depth int) []wbBootstrapEntry {
	if depth > 3 {
		return nil
	}
	var out []wbBootstrapEntry
	switch t := v.(type) {
	case []any:
		for _, item := range t {
			switch it := item.(type) {
			case string:
				ref := strings.TrimSpace(it)
				if ref == "" {
					continue
				}
				out = append(out, wbBootstrapEntry{name: artifactNameFromRef(ref), url: ref})
			case map[string]any:
				name := firstStringField(it, "name", "filename", "file_name", "fileName", "path", "filePath", "file_path", "key", "id", "title")
				ref := firstStringField(it, "url", "download_url", "downloadUrl", "src", "href", "public_url", "publicUrl", "link", "path", "file_path", "filePath")
				content := firstStringField(it, "content", "contents", "text", "source_code", "sourceCode", "data")
				if name == "" {
					name = artifactNameFromRef(ref)
				}
				if ref == "" && name != "" && content == "" {
					ref = name
				}
				if ref == "" && content == "" {
					continue
				}
				out = append(out, wbBootstrapEntry{name: name, url: ref, content: content})
			}
		}
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, key := range keys {
			switch vv := t[key].(type) {
			case string:
				out = append(out, wbBootstrapEntry{name: key, url: vv})
			case map[string]any:
				ref := firstStringField(vv, "url", "download_url", "downloadUrl", "src", "href", "public_url", "publicUrl", "link", "path", "file_path", "filePath")
				content := firstStringField(vv, "content", "contents", "text", "source_code", "sourceCode", "data")
				if ref == "" && content == "" {
					continue
				}
				out = append(out, wbBootstrapEntry{name: key, url: ref, content: content})
			}
		}
	}
	return out
}

func normalizeJSONKey(k string) string {
	k = strings.ToLower(strings.TrimSpace(k))
	replacer := strings.NewReplacer("_", "", "-", "", " ", "")
	return replacer.Replace(k)
}

func firstStringField(m map[string]any, wanted ...string) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, want := range wanted {
		wnorm := normalizeJSONKey(want)
		for _, k := range keys {
			if normalizeJSONKey(k) != wnorm {
				continue
			}
			if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

func artifactNameFromRef(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	if u, err := url.Parse(ref); err == nil && u.Path != "" {
		base := path.Base(strings.ReplaceAll(u.Path, "\\", "/"))
		if base != "." && base != "/" && base != "" {
			return base
		}
	}
	cleaned := strings.SplitN(ref, "?", 2)[0]
	cleaned = strings.ReplaceAll(cleaned, "\\", "/")
	base := path.Base(cleaned)
	if base == "." || base == "/" {
		return ""
	}
	return base
}

func fileBase(rawPath string) string {
	s := strings.TrimSpace(rawPath)
	if idx := strings.IndexAny(s, "?#"); idx >= 0 {
		s = s[:idx]
	}
	s = strings.ReplaceAll(s, "\\", "/")
	base := path.Base(s)
	if base == "." || base == "/" {
		return ""
	}
	return base
}

func isDirectoryLikeArtifactBase(u *url.URL) bool {
	if u == nil {
		return false
	}
	if strings.HasSuffix(u.Path, "/") {
		return false
	}
	last := path.Base(strings.ReplaceAll(u.Path, "\\", "/"))
	if last == "." || last == "/" || last == "" {
		return true
	}
	return !strings.Contains(last, ".")
}

func resolveBootstrapRef(ref, baseURL, pageURL string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	lower := strings.ToLower(ref)
	if strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") {
		return ref
	}
	var base *url.URL
	if baseURL != "" {
		if parsed, err := url.Parse(baseURL); err == nil && parsed.Host != "" {
			if isDirectoryLikeArtifactBase(parsed) {
				parsed.Path = strings.TrimSuffix(parsed.Path, "/") + "/"
			}
			base = parsed
		}
	}
	if base == nil && pageURL != "" {
		if parsed, err := url.Parse(pageURL); err == nil && parsed.Host != "" {
			base = parsed
		}
	}
	if base == nil {
		return ""
	}
	refURL, err := url.Parse(ref)
	if err != nil || refURL.IsAbs() || refURL.Host != "" {
		return ""
	}
	return base.ResolveReference(refURL).String()
}

func isConversationDataEntry(name, rawRef, resolved string) bool {
	for _, s := range []string{name, rawRef, resolved} {
		if s == "" {
			continue
		}
		if strings.Contains(strings.ToLower(s), "conversation-data.json") {
			return true
		}
	}
	return false
}

func isHTMLArtifactEntry(name, rawRef, resolved string) bool {
	for _, s := range []string{name, rawRef, resolved} {
		if s == "" {
			continue
		}
		p := s
		if u, err := url.Parse(s); err == nil && u.Path != "" {
			p = u.Path
		}
		lower := strings.ToLower(strings.ReplaceAll(p, "\\", "/"))
		if strings.HasSuffix(lower, ".html") || strings.HasSuffix(lower, ".htm") {
			return true
		}
	}
	return false
}

func (b wbBootstrap) collectCandidates(pageURL string) (conv, htmlCandidates []wbBootstrapEntry) {
	seenConv := make(map[string]bool)
	seenHTML := make(map[string]bool)
	addConv := func(entry wbBootstrapEntry) {
		key := entry.url + "|" + entry.name
		if entry.url == "" {
			key = "inline|" + entry.name + "|" + fmt.Sprintf("%d", len(entry.content))
		}
		if seenConv[key] {
			return
		}
		seenConv[key] = true
		conv = append(conv, entry)
	}
	addHTML := func(entry wbBootstrapEntry) {
		key := entry.url + "|" + entry.name
		if entry.url == "" {
			key = "inline|" + entry.name + "|" + fmt.Sprintf("%d", len(entry.content))
		}
		if seenHTML[key] {
			return
		}
		seenHTML[key] = true
		htmlCandidates = append(htmlCandidates, entry)
	}

	if b.artifactURL != "" {
		resolved := resolveBootstrapRef(b.artifactURL, "", pageURL)
		entry := wbBootstrapEntry{name: artifactNameFromRef(b.artifactURL), url: resolved}
		if isConversationDataEntry(entry.name, b.artifactURL, resolved) {
			addConv(entry)
		} else if isHTMLArtifactEntry(entry.name, b.artifactURL, resolved) {
			addHTML(entry)
		}
	}
	for _, entry := range b.entries {
		resolved := resolveBootstrapRef(entry.url, b.artifactURL, pageURL)
		candidate := wbBootstrapEntry{name: entry.name, url: resolved, content: entry.content}
		if isConversationDataEntry(entry.name, entry.url, resolved) {
			addConv(candidate)
			continue
		}
		if isHTMLArtifactEntry(entry.name, entry.url, resolved) {
			addHTML(candidate)
		}
	}
	return conv, htmlCandidates
}

func withArtifactRedirectPolicy(client *http.Client, opts fetchOptions) *http.Client {
	if client == nil {
		return nil
	}
	c := *client
	if opts.allowAnyHostForTest {
		return &c
	}
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > maxRedirects {
			return fmt.Errorf("too many redirects (max %d)", maxRedirects)
		}
		if _, err := validateWorkBuddyArtifactURL(req.URL.String(), false); err != nil {
			return err
		}
		return nil
	}
	return &c
}

func fetchWorkBuddyArtifact(ctx context.Context, client *http.Client, artifactURL string, maxBytes int64, opts fetchOptions) ([]byte, error) {
	normalized, err := validateWorkBuddyArtifactURL(artifactURL, opts.allowAnyHostForTest)
	if err != nil {
		return nil, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, normalized, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "ForkCraftLinkFetcher/1.0")
	req.Header.Set("Accept", "application/json,text/html;q=0.9,*/*;q=0.5")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.5")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("artifact HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > maxBytes {
		return nil, errors.New("artifact exceeds size limit")
	}
	return body, nil
}

type wbConversation struct {
	Version       json.RawMessage `json:"version"`
	Name          string          `json:"name"`
	AssistantName string          `json:"assistantName"`
	Messages      []wbMessage     `json:"messages"`
}

type wbMessage struct {
	ID          string          `json:"id"`
	MessageType string          `json:"messageType"`
	Role        string          `json:"role"`
	Content     []wbContentPart `json:"content"`
}

type wbContentPart struct {
	Type string  `json:"type"`
	Text string  `json:"text"`
	Tool *wbTool `json:"tool"`
}

type wbTool struct {
	Name   string          `json:"name"`
	Args   json.RawMessage `json:"args"`
	Result json.RawMessage `json:"result"`
}

func extractFromWorkBuddyBootstrap(ctx context.Context, match URLMatch, rawHTML, titleHint string, client *http.Client, opts fetchOptions) (*FetchResult, bool) {
	bootstrap, ok := parseWorkBuddyBootstrap(rawHTML)
	if !ok {
		return nil, false
	}
	convCandidates, htmlCandidates := bootstrap.collectCandidates(match.NormalizedURL)
	artifactClient := withArtifactRedirectPolicy(client, opts)

	for _, entry := range convCandidates {
		var data []byte
		if entry.url != "" {
			body, err := fetchWorkBuddyArtifact(ctx, artifactClient, entry.url, maxConversationDataBytes, opts)
			if err == nil {
				data = body
			} else if entry.content == "" {
				continue
			}
		}
		if len(data) == 0 && entry.content != "" {
			data = []byte(entry.content)
		}
		if len(data) == 0 || int64(len(data)) > maxConversationDataBytes || !utf8.Valid(data) {
			continue
		}
		var conv wbConversation
		if err := json.Unmarshal(data, &conv); err != nil {
			continue
		}
		if res, ok := buildWorkBuddyUCASResult(&conv, match, titleHint); ok {
			return res, true
		}
	}

	for _, entry := range htmlCandidates {
		var data []byte
		if entry.url != "" {
			body, err := fetchWorkBuddyArtifact(ctx, artifactClient, entry.url, ucas.MaxArtifactBytes, opts)
			if err == nil {
				data = body
			} else if entry.content == "" {
				continue
			}
		}
		if len(data) == 0 && entry.content != "" {
			if len(entry.content) > ucas.MaxArtifactBytes {
				continue
			}
			data = []byte(entry.content)
		}
		if len(data) == 0 || len(data) > ucas.MaxArtifactBytes || !utf8.Valid(data) {
			continue
		}
		if res, ok := buildWorkBuddyHTMLArtifactResult(string(data), entry.name, match, titleHint); ok {
			return res, true
		}
	}
	return nil, false
}

func buildWorkBuddyUCASResult(conv *wbConversation, match URLMatch, titleHint string) (*FetchResult, bool) {
	if conv == nil {
		return nil, false
	}
	nodes := buildWorkBuddyNodes(conv)
	if len(nodes) == 0 {
		return nil, false
	}
	if len(nodes) > ucas.MaxNodes {
		nodes = nodes[:ucas.MaxNodes]
	}
	title := firstNonEmptyString(
		sanitizeInline(conv.Name),
		sanitizeInline(titleHint),
		sanitizeInline(match.ExtractedTitle),
		"WorkBuddy 对话",
	)
	title = truncateRunes(title, ucas.MaxTitleRunes)
	if strings.TrimSpace(title) == "" {
		title = "WorkBuddy 对话"
	}
	doc := &ucas.Document{
		SchemaVersion:      ucas.SchemaVersion,
		SourcePlatform:     ucas.PlatformWorkBuddy,
		SourceURL:          match.NormalizedURL,
		Title:              title,
		Category:           detectUCASCategory(nodes),
		ExportedAt:         time.Now().UTC().Format(time.RFC3339),
		RedactionConfirmed: false,
		RedactionStats:     ucas.RedactionStats{},
		Nodes:              nodes,
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, false
	}
	return &FetchResult{
		Status:           StatusExtracted,
		DetectedPlatform: "workbuddy",
		PlatformLabel:    "WorkBuddy",
		NormalizedURL:    match.NormalizedURL,
		Title:            title,
		Content:          string(raw),
		Summary:          summarizeNodes(nodes),
		ExportGuide:      match.ExportGuide,
	}, true
}

func buildWorkBuddyHTMLArtifactResult(htmlBody, name string, match URLMatch, titleHint string) (*FetchResult, bool) {
	if strings.TrimSpace(htmlBody) == "" {
		return nil, false
	}
	if isWorkBuddySPAShellHTML(htmlBody) {
		return nil, false
	}
	htmlTitle := sanitizeInline(extractHTMLTitle(htmlBody))
	genericTitle := isGenericWorkBuddyHTMLTitle(htmlTitle)
	if genericTitle {
		htmlTitle = ""
	}
	fallbackName := sanitizeInline(artifactNameFromRef(name))
	titleCandidates := []string{htmlTitle}
	if genericTitle {
		titleCandidates = append(titleCandidates,
			sanitizeInline(titleHint),
			sanitizeInline(match.ExtractedTitle),
			fallbackName,
		)
	} else {
		titleCandidates = append(titleCandidates,
			fallbackName,
			sanitizeInline(titleHint),
			sanitizeInline(match.ExtractedTitle),
		)
	}
	titleCandidates = append(titleCandidates, "WorkBuddy 分享")
	title := firstNonEmptyString(titleCandidates...)
	title = truncateRunes(title, ucas.MaxTitleRunes)
	artifactTitle := truncateRunes(firstNonEmptyString(
		fallbackName,
		htmlTitle,
		title,
		"HTML 产物",
	), 200)
	nodeContent := "已从 WorkBuddy 分享页解析到静态 HTML 产物。"
	if visible := strings.TrimSpace(htmlToMarkdownText(htmlBody)); visible != "" {
		if utf8.RuneCountInString(visible) > 600 {
			visible = string([]rune(visible)[:600]) + "…"
		}
		nodeContent = "WorkBuddy 分享的 HTML 产物页面正文：\n\n" + visible
	}
	nodes := []ucas.Node{{
		ClientID:    "n1",
		BranchLabel: "main",
		Role:        ucas.RoleAssistant,
		Content:     nodeContent,
		Artifacts: []ucas.Artifact{{
			ArtifactType: ucas.ArtifactHTML,
			Title:        artifactTitle,
			SourceCode:   htmlBody,
		}},
	}}
	doc := &ucas.Document{
		SchemaVersion:      ucas.SchemaVersion,
		SourcePlatform:     ucas.PlatformWorkBuddy,
		SourceURL:          match.NormalizedURL,
		Title:              title,
		Category:           ucas.CategoryHTMLApp,
		ExportedAt:         time.Now().UTC().Format(time.RFC3339),
		RedactionConfirmed: false,
		RedactionStats:     ucas.RedactionStats{},
		Nodes:              nodes,
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, false
	}
	return &FetchResult{
		Status:           StatusExtracted,
		DetectedPlatform: "workbuddy",
		PlatformLabel:    "WorkBuddy",
		NormalizedURL:    match.NormalizedURL,
		Title:            title,
		Content:          string(raw),
		Summary:          summarizeNodes(nodes),
		ExportGuide:      match.ExportGuide,
	}, true
}

var workBuddyGenericHTMLTitles = map[string]bool{
	"task share":      true,
	"workbuddy":       true,
	"workbuddy share": true,
	"workbuddy 分享":    true,
}

func isGenericWorkBuddyHTMLTitle(title string) bool {
	normalized := strings.ToLower(strings.TrimSpace(title))
	if normalized == "" {
		return false
	}
	return workBuddyGenericHTMLTitles[normalized]
}

func isWorkBuddySPAShellHTML(htmlBody string) bool {
	lower := strings.ToLower(htmlBody)
	if strings.EqualFold(strings.TrimSpace(extractHTMLTitle(htmlBody)), "Task Share") &&
		strings.Contains(lower, "/page/page_comm/conversation/") {
		return true
	}
	if reSPARoot.MatchString(htmlBody) {
		visible := strings.TrimSpace(htmlToMarkdownText(htmlBody))
		if utf8.RuneCountInString(visible) < minReadableRunes {
			return true
		}
	}
	return false
}

func buildWorkBuddyNodes(conv *wbConversation) []ucas.Node {
	var nodes []ucas.Node
	assistantName := strings.TrimSpace(conv.AssistantName)
	for _, msg := range conv.Messages {
		if len(nodes) >= ucas.MaxNodes {
			break
		}
		role := mapWorkBuddyRole(msg.MessageType, msg.Role)
		var textParts []string
		var reasoningParts []string
		var toolLines []string
		artifacts := make([]ucas.Artifact, 0)
		for _, part := range msg.Content {
			switch strings.ToLower(strings.TrimSpace(part.Type)) {
			case "text":
				if t := strings.TrimSpace(part.Text); t != "" {
					textParts = append(textParts, t)
				}
			case "reasoning":
				if t := strings.TrimSpace(part.Text); t != "" {
					reasoningParts = append(reasoningParts, t)
				}
			case "tool-call":
				if part.Tool == nil {
					continue
				}
				artifact, extracted, line := handleWorkBuddyToolCall(part.Tool)
				if line != "" {
					toolLines = append(toolLines, "- "+line)
				}
				if extracted {
					artifacts = append(artifacts, artifact)
				}
			}
		}
		content := strings.TrimSpace(strings.Join(textParts, "\n\n"))
		if content == "" && len(toolLines) > 0 {
			content = "#### 工具调用\n\n" + strings.Join(toolLines, "\n")
		}
		if content == "" && len(reasoningParts) > 0 {
			content = "（该消息仅包含推理过程，详见 reasoning 字段）"
		}
		if content == "" {
			continue
		}

		var reasoningPtr *string
		if reasoningFull := strings.TrimSpace(strings.Join(reasoningParts, "\n\n")); reasoningFull != "" {
			truncated := truncateUTF8BytesWithNote(reasoningFull, maxReasoningBytes, "\n…（推理内容超过 16000 字节，已截断）")
			reasoningPtr = &truncated
		}

		clientID := fmt.Sprintf("n%d", len(nodes)+1)
		var parentID *string
		if len(nodes) > 0 {
			prev := nodes[len(nodes)-1].ClientID
			parentID = &prev
		}
		var modelName *string
		if role == ucas.RoleAssistant && assistantName != "" {
			m := assistantName
			modelName = &m
		}
		nodes = append(nodes, ucas.Node{
			ClientID:       clientID,
			ParentClientID: parentID,
			BranchLabel:    "main",
			Role:           role,
			Content:        content,
			Reasoning:      reasoningPtr,
			ModelName:      modelName,
			Artifacts:      artifacts,
		})
	}
	return nodes
}

func mapWorkBuddyRole(messageType, fallbackRole string) string {
	raw := strings.ToLower(strings.TrimSpace(messageType))
	if raw == "" {
		raw = strings.ToLower(strings.TrimSpace(fallbackRole))
	}
	switch {
	case raw == "user" || strings.Contains(raw, "user") || raw == "human" || raw == "prompt":
		return ucas.RoleUser
	case raw == "system" || strings.Contains(raw, "system") || raw == "developer":
		return ucas.RoleSystem
	case raw == "assistant" || strings.Contains(raw, "assistant") || raw == "ai" || raw == "model" || raw == "bot":
		return ucas.RoleAssistant
	default:
		if raw == "" {
			return ucas.RoleAssistant
		}
		return ucas.RoleAssistant
	}
}

func detectUCASCategory(nodes []ucas.Node) string {
	hasImage := false
	for _, node := range nodes {
		for _, art := range node.Artifacts {
			switch art.ArtifactType {
			case ucas.ArtifactHTML:
				return ucas.CategoryHTMLApp
			case ucas.ArtifactImage:
				hasImage = true
			case ucas.ArtifactSVG:
				hasImage = true
			}
		}
		lower := strings.ToLower(node.Content)
		if strings.Contains(lower, "<!doctype html") || strings.Contains(lower, "<html") || strings.Contains(lower, "```html") {
			return ucas.CategoryHTMLApp
		}
		if strings.Contains(lower, "<svg") || (strings.Contains(lower, "![") && strings.Contains(lower, "](")) {
			hasImage = true
		}
	}
	if hasImage {
		return ucas.CategoryImageGallery
	}
	return ucas.CategoryDocReport
}

func summarizeNodes(nodes []ucas.Node) string {
	parts := make([]string, 0, len(nodes))
	for _, n := range nodes {
		if s := strings.TrimSpace(n.Content); s != "" {
			parts = append(parts, s)
		}
	}
	joined := strings.Join(parts, " ")
	if joined == "" {
		return "WorkBuddy 对话记录"
	}
	return summarize(joined)
}

func isHTMLWriteTool(lowerName string) bool {
	switch lowerName {
	case "write", "write_file", "write_to_file", "create_file", "writefile", "createfile", "write_text_file", "save_file":
		return true
	default:
		return false
	}
}

func isHTMLFilePath(rawPath string) bool {
	base := strings.ToLower(fileBase(rawPath))
	return strings.HasSuffix(base, ".html") || strings.HasSuffix(base, ".htm")
}

func looksLikeHTML(s string) bool {
	if strings.TrimSpace(s) == "" {
		return false
	}
	lower := strings.ToLower(s)
	return strings.Contains(lower, "<!doctype html") || strings.Contains(lower, "<html")
}

func decodeToolPayload(raw json.RawMessage) any {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil
	}
	var v any
	if err := json.Unmarshal(trimmed, &v); err != nil {
		return nil
	}
	if s, ok := v.(string); ok {
		nested := strings.TrimSpace(s)
		if strings.HasPrefix(nested, "{") || strings.HasPrefix(nested, "[") {
			var parsed any
			if json.Unmarshal([]byte(nested), &parsed) == nil {
				return parsed
			}
		}
		return s
	}
	return v
}

var (
	wbToolPathKeys    = []string{"file_path", "filepath", "path", "filename", "file_name", "file", "target_file", "uri", "destination", "output_file"}
	wbToolContentKeys = []string{"content", "contents", "file_content", "new_content", "code", "body", "source", "html", "text"}
)

func lookupToolString(v any, wantedKeys []string) string {
	return lookupToolStringDepth(v, wantedKeys, 4)
}

func lookupToolStringDepth(v any, wantedKeys []string, depth int) string {
	if depth <= 0 {
		return ""
	}
	switch t := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, want := range wantedKeys {
			wnorm := normalizeJSONKey(want)
			for _, k := range keys {
				if normalizeJSONKey(k) != wnorm {
					continue
				}
				if s, ok := t[k].(string); ok && strings.TrimSpace(s) != "" {
					return s
				}
			}
		}
		for _, k := range keys {
			if s := lookupToolStringDepth(t[k], wantedKeys, depth-1); s != "" {
				return s
			}
		}
	case []any:
		for _, item := range t {
			if s := lookupToolStringDepth(item, wantedKeys, depth-1); s != "" {
				return s
			}
		}
	}
	return ""
}

func handleWorkBuddyToolCall(tool *wbTool) (ucas.Artifact, bool, string) {
	name := strings.TrimSpace(tool.Name)
	if name == "" {
		name = "tool"
	}
	lowerName := strings.ToLower(name)
	args := decodeToolPayload(tool.Args)
	result := decodeToolPayload(tool.Result)
	pathValue := lookupToolString(args, wbToolPathKeys)
	if pathValue == "" {
		pathValue = lookupToolString(result, wbToolPathKeys)
	}

	var artifact ucas.Artifact
	extracted := false
	if isHTMLWriteTool(lowerName) {
		contentValue := lookupToolString(args, wbToolContentKeys)
		if contentValue == "" {
			contentValue = lookupToolString(result, wbToolContentKeys)
		}
		if contentValue == "" {
			if s, ok := result.(string); ok && looksLikeHTML(s) {
				contentValue = s
			}
		}
		if pathValue != "" && isHTMLFilePath(pathValue) && looksLikeHTML(contentValue) && len([]byte(contentValue)) <= ucas.MaxArtifactBytes {
			artifactTitle := truncateRunes(firstNonEmptyString(
				sanitizeInline(fileBase(pathValue)),
				sanitizeInline(extractHTMLTitle(contentValue)),
				"HTML 产物",
			), 200)
			artifact = ucas.Artifact{
				ArtifactType: ucas.ArtifactHTML,
				Title:        artifactTitle,
				SourceCode:   contentValue,
			}
			extracted = true
		}
	}

	safeName := sanitizeInline(name)
	if extracted {
		return artifact, true, fmt.Sprintf("调用工具 `%s` 写入 `%s`（%s，已提取为 HTML 产物）", safeName, artifact.Title, formatByteSize(len(artifact.SourceCode)))
	}
	if isHTMLWriteTool(lowerName) && pathValue != "" {
		return artifact, false, fmt.Sprintf("调用工具 `%s` 写入 `%s`", safeName, truncateRunes(sanitizeInline(fileBase(pathValue)), 120))
	}
	if pathValue != "" {
		return artifact, false, fmt.Sprintf("调用工具 `%s` 处理 `%s`", safeName, truncateRunes(sanitizeInline(fileBase(pathValue)), 120))
	}
	return artifact, false, fmt.Sprintf("调用工具 `%s`", safeName)
}

func formatByteSize(n int) string {
	if n >= 1024 {
		return fmt.Sprintf("%.1f KB", float64(n)/1024.0)
	}
	return fmt.Sprintf("%d B", n)
}

func truncateUTF8BytesWithNote(s string, maxBytes int, note string) string {
	if len(s) <= maxBytes {
		return s
	}
	budget := maxBytes - len(note)
	if budget < 0 {
		budget = 0
	}
	b := []byte(s)
	for budget > 0 && budget < len(b) && !utf8.RuneStart(b[budget]) {
		budget--
	}
	return string(b[:budget]) + note
}

func truncateRunes(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max])
}

func firstNonEmptyString(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// ---------------------------------------------------------------------------
// Layer 2: headless renderer sidecar fallback for non-SSR SPA shells
// ---------------------------------------------------------------------------

type rendererRequest struct {
	URL      string `json:"url"`
	Platform string `json:"platform"`
}

type rendererResponse struct {
	Status       string `json:"status"`
	Title        string `json:"title"`
	Content      string `json:"content"`
	HTMLArtifact string `json:"html_artifact"`
	TitleHint    string `json:"title_hint"`
	Reason       string `json:"reason"`
	Summary      string `json:"summary"`
}

type rendererResponseEnvelope struct {
	rendererResponse
	Data *rendererResponse `json:"data"`
}

func buildRendererHTTPClient() *http.Client {
	return &http.Client{
		Timeout: rendererTimeout,
		Transport: &http.Transport{
			Proxy:                 nil,
			MaxIdleConns:          4,
			IdleConnTimeout:       30 * time.Second,
			ResponseHeaderTimeout: rendererTimeout,
		},
	}
}

func extractWithRenderer(ctx context.Context, match URLMatch, pageTitle, titleHint, rendererURL string) *FetchResult {
	endpoint := strings.TrimRight(strings.TrimSpace(rendererURL), "/") + "/render"
	payload, err := json.Marshal(rendererRequest{URL: match.NormalizedURL, Platform: match.Platform})
	if err != nil {
		return rendererManualFallback(match, pageTitle, titleHint, "", "浏览器渲染侧车请求构造失败，已降级为手动导入。")
	}
	reqCtx, cancel := context.WithTimeout(ctx, rendererTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return rendererManualFallback(match, pageTitle, titleHint, "", "浏览器渲染侧车地址无效，已降级为手动导入。")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "ForkCraftLinkFetcher/1.0")

	resp, err := buildRendererHTTPClient().Do(req)
	if err != nil {
		return rendererManualFallback(match, pageTitle, titleHint, "", rendererFailureReason(err))
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return rendererManualFallback(match, pageTitle, titleHint, "", fmt.Sprintf("浏览器渲染侧车返回 HTTP %d，已降级为手动导入。", resp.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, rendererMaxResponseBytes+1))
	if err != nil {
		return rendererManualFallback(match, pageTitle, titleHint, "", "浏览器渲染侧车响应读取失败，已降级为手动导入。")
	}
	if int64(len(body)) > rendererMaxResponseBytes {
		return rendererManualFallback(match, pageTitle, titleHint, "", "浏览器渲染侧车响应超出大小上限，已降级为手动导入。")
	}

	var parsed rendererResponseEnvelope
	if err := json.Unmarshal(body, &parsed); err != nil {
		return rendererManualFallback(match, pageTitle, titleHint, "", "浏览器渲染侧车返回了无法解析的数据，已降级为手动导入。")
	}
	rr := parsed.rendererResponse
	if strings.TrimSpace(rr.Status) == "" && parsed.Data != nil {
		rr = *parsed.Data
	}

	if strings.ToLower(strings.TrimSpace(rr.Status)) != StatusExtracted {
		reason := strings.TrimSpace(rr.Reason)
		if reason == "" {
			reason = "浏览器渲染侧车未能提取公开内容，请按导出指引手动导入。"
		}
		return rendererManualFallback(match, pageTitle, titleHint, rr.TitleHint, reason)
	}

	content := strings.TrimSpace(rr.Content)
	htmlArtifact := rr.HTMLArtifact
	if htmlArtifact != "" && len([]byte(htmlArtifact)) > ucas.MaxArtifactBytes {
		htmlArtifact = ""
	}
	if content == "" && htmlArtifact == "" {
		reason := strings.TrimSpace(rr.Reason)
		if reason == "" {
			reason = "浏览器渲染侧车未返回可用正文或 HTML 产物，请按导出指引手动导入。"
		}
		return rendererManualFallback(match, pageTitle, titleHint, rr.TitleHint, reason)
	}

	title := firstNonEmptyString(
		sanitizeInline(rr.Title),
		sanitizeInline(rr.TitleHint),
		sanitizeInline(extractHTMLTitle(htmlArtifact)),
		sanitizeInline(titleHint),
		sanitizeInline(pageTitle),
		match.PlatformLabel+" 对话",
		"对话内容",
	)
	title = truncateRunes(title, ucas.MaxTitleRunes)

	if content != "" && isUCASJSONContent(content) {
		summary := strings.TrimSpace(rr.Summary)
		if summary == "" {
			summary = summarizeExtractedContent(content)
		}
		return &FetchResult{
			Status:           StatusExtracted,
			DetectedPlatform: match.Platform,
			PlatformLabel:    match.PlatformLabel,
			NormalizedURL:    match.NormalizedURL,
			Title:            title,
			Content:          content,
			Summary:          summary,
			ExportGuide:      match.ExportGuide,
		}
	}

	if htmlArtifact != "" {
		return buildRendererUCASResult(match, rr, content, htmlArtifact, title)
	}

	summary := strings.TrimSpace(rr.Summary)
	if summary == "" {
		summary = summarize(content)
	}
	return &FetchResult{
		Status:           StatusExtracted,
		DetectedPlatform: match.Platform,
		PlatformLabel:    match.PlatformLabel,
		NormalizedURL:    match.NormalizedURL,
		Title:            title,
		Content:          content,
		Summary:          summary,
		ExportGuide:      match.ExportGuide,
	}
}

func buildRendererUCASResult(match URLMatch, rr rendererResponse, content, htmlArtifact, title string) *FetchResult {
	platform := match.Platform
	if _, ok := ucas.ValidSourcePlatforms[platform]; !ok {
		platform = ucas.PlatformManual
	}
	nodeContent := strings.TrimSpace(content)
	if nodeContent == "" {
		nodeContent = "已通过浏览器渲染提取到页面正文与 HTML 产物。"
	}
	artifactTitle := truncateRunes(firstNonEmptyString(
		sanitizeInline(extractHTMLTitle(htmlArtifact)),
		title,
		"HTML 产物",
	), 200)
	nodes := []ucas.Node{{
		ClientID:    "n1",
		BranchLabel: "main",
		Role:        ucas.RoleAssistant,
		Content:     nodeContent,
		Artifacts: []ucas.Artifact{{
			ArtifactType: ucas.ArtifactHTML,
			Title:        artifactTitle,
			SourceCode:   htmlArtifact,
		}},
	}}
	doc := &ucas.Document{
		SchemaVersion:      ucas.SchemaVersion,
		SourcePlatform:     platform,
		SourceURL:          match.NormalizedURL,
		Title:              title,
		Category:           ucas.CategoryHTMLApp,
		ExportedAt:         time.Now().UTC().Format(time.RFC3339),
		RedactionConfirmed: false,
		RedactionStats:     ucas.RedactionStats{},
		Nodes:              nodes,
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return rendererManualFallback(match, "", title, rr.TitleHint, "组装 UCAS 文档失败，已降级为手动导入。")
	}
	summary := strings.TrimSpace(rr.Summary)
	if summary == "" {
		summary = summarize(nodeContent)
	}
	return &FetchResult{
		Status:           StatusExtracted,
		DetectedPlatform: match.Platform,
		PlatformLabel:    match.PlatformLabel,
		NormalizedURL:    match.NormalizedURL,
		Title:            title,
		Content:          string(raw),
		Summary:          summary,
		ExportGuide:      match.ExportGuide,
	}
}

func rendererManualFallback(match URLMatch, pageTitle, titleHint, rendererTitleHint, reason string) *FetchResult {
	hint := firstNonEmptyString(
		sanitizeInline(rendererTitleHint),
		sanitizeInline(titleHint),
		sanitizeInline(pageTitle),
		sanitizeInline(match.ExtractedTitle),
	)
	return &FetchResult{
		Status:           StatusManualAssist,
		DetectedPlatform: match.Platform,
		PlatformLabel:    match.PlatformLabel,
		NormalizedURL:    match.NormalizedURL,
		TitleHint:        hint,
		Reason:           reason,
		ExportGuide:      match.ExportGuide,
	}
}

func rendererFailureReason(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "浏览器渲染侧车请求超时（20 秒），已降级为手动导入。"
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "浏览器渲染侧车请求超时（20 秒），已降级为手动导入。"
	}
	return "浏览器渲染侧车暂不可用，已降级为手动导入。"
}

func isUCASJSONContent(content string) bool {
	trimmed := strings.TrimSpace(content)
	if !strings.HasPrefix(trimmed, "{") {
		return false
	}
	var probe struct {
		SchemaVersion string            `json:"schema_version"`
		Nodes         []json.RawMessage `json:"nodes"`
	}
	if json.Unmarshal([]byte(trimmed), &probe) != nil {
		return false
	}
	return probe.SchemaVersion == ucas.SchemaVersion && len(probe.Nodes) > 0
}

func summarizeExtractedContent(content string) string {
	trimmed := strings.TrimSpace(content)
	if isUCASJSONContent(trimmed) {
		var doc struct {
			Nodes []ucas.Node `json:"nodes"`
		}
		if json.Unmarshal([]byte(trimmed), &doc) == nil && len(doc.Nodes) > 0 {
			return summarizeNodes(doc.Nodes)
		}
	}
	return summarize(content)
}
