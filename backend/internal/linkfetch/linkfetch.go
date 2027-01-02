// Package linkfetch 识别受支持的 AI 对话分享链接，并在不绕过登录墙的前提下
// 安全抓取公开可读的对话内容。
//
// 模块职责：本文件是包的核心入口——平台域名白名单、URL 识别与规范化、
// SSRF 防护（拨号期公网 IP 校验 + 逐跳重定向白名单复验）、HTTP 抓取，
// 以及三层提取流水线的编排。
// 调用链路：handler/import_link.go → FetchAndExtract* → recognizeURL →
// buildHTTPClient / safeDialContext → extractFromBody →
// （Layer 1）workbuddy.go 引导提取 / extractors.go 通用解析 →
// （Layer 2）renderer.go 浏览器渲染兜底 →（Layer 3）manualResult 优雅降级。
// 关键不变量 / 安全边界：
//   - 仅允许 https + 443 标准端口 + 白名单域名；拒绝 IP 直连、userinfo、控制字符。
//   - DNS 解析出的每个 IP 都必须是公网单播地址（防 SSRF / DNS rebinding）；
//     每次重定向都重新过 RecognizeURL 白名单校验，重定向跳数 ≤ 3。
//   - 登录墙 / 验证码 / SPA 空壳 / 超时 / 非 200 一律降级为 manual_assist，
//     绝不返回错误或尝试绕过；响应体读取上限 4MiB。
package linkfetch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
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

	u, err := checkURLSafety(rawURL, allowAnyHostForTest)
	if err != nil {
		return URLMatch{}, err
	}
	host := strings.ToLower(u.Hostname())

	if allowAnyHostForTest {
		return URLMatch{
			Platform:       "manual",
			PlatformLabel:  "手动导入",
			NormalizedURL:  u.String(),
			Host:           host,
			ExportGuide:    testGenericExportGuide,
			ExtractedTitle: extractedTitle,
		}, nil
	}

	spec, ok := matchPlatform(host)
	if !ok {
		return URLMatch{}, fmt.Errorf("%w: %s", ErrUnsupportedDomain, host)
	}

	return URLMatch{
		Platform:       spec.platform,
		PlatformLabel:  spec.label,
		NormalizedURL:  u.String(),
		Host:           host,
		ExportGuide:    spec.guide,
		ExtractedTitle: extractedTitle,
	}, nil
}

// checkURLSafety 是入口链接与产物链接共享的 URL 安全校验（SSRF 第一道闸）：
// 长度/控制字符/解析/scheme/opaque/userinfo/host 检查；生产模式再强制
// https + 443 标准端口 + 合法域名（拒绝 IP 直连）。返回规范化 URL（小写
// scheme/host、去 userinfo 与 fragment）。测试模式放宽为 http/https + 任意主机，
// 仅供 httptest 本地服务使用。域名白名单由调用方各自把关（平台/产物白名单不同）。
func checkURLSafety(rawURL string, allowAnyHostForTest bool) (*url.URL, error) {
	if rawURL == "" {
		return nil, fmt.Errorf("%w: url is empty", ErrInvalidURL)
	}
	if len(rawURL) > maxURLBytes {
		return nil, fmt.Errorf("%w: url is too long", ErrInvalidURL)
	}
	for _, r := range rawURL {
		if r <= 0x20 || r == 0x7f || r == '\\' {
			return nil, fmt.Errorf("%w: url contains whitespace or illegal characters", ErrInvalidURL)
		}
	}

	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("%w: malformed url", ErrInvalidURL)
	}
	scheme := strings.ToLower(u.Scheme)
	if allowAnyHostForTest {
		if scheme != "https" && scheme != "http" {
			return nil, fmt.Errorf("%w: only https scheme is allowed", ErrInvalidURL)
		}
	} else if scheme != "https" {
		if scheme == "http" {
			return nil, fmt.Errorf("%w: only https scheme is allowed (got http)", ErrInvalidURL)
		}
		return nil, fmt.Errorf("%w: only https scheme is allowed", ErrInvalidURL)
	}
	if u.Opaque != "" {
		return nil, fmt.Errorf("%w: opaque url is not allowed", ErrInvalidURL)
	}
	if u.User != nil {
		return nil, fmt.Errorf("%w: userinfo is not allowed", ErrInvalidURL)
	}
	if u.Host == "" {
		return nil, fmt.Errorf("%w: host is required", ErrInvalidURL)
	}

	host := strings.ToLower(u.Hostname())
	if host == "" {
		return nil, fmt.Errorf("%w: host is required", ErrInvalidURL)
	}

	if allowAnyHostForTest {
		normalized := *u
		normalized.Scheme = scheme
		normalized.Fragment = ""
		normalized.RawFragment = ""
		return &normalized, nil
	}

	if port := u.Port(); port != "" && port != "443" {
		return nil, fmt.Errorf("%w: non-standard port is not allowed", ErrInvalidURL)
	}
	if strings.Contains(u.Host, ":") && u.Port() != "443" {
		return nil, fmt.Errorf("%w: non-standard port is not allowed", ErrInvalidURL)
	}
	if net.ParseIP(host) != nil || !isValidHostname(host) {
		return nil, fmt.Errorf("%w: invalid hostname", ErrInvalidURL)
	}

	normalized := *u
	normalized.Scheme = "https"
	normalized.Host = host
	normalized.User = nil
	normalized.Fragment = ""
	normalized.RawFragment = ""
	return &normalized, nil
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
	// 步骤 1：识别并规范化 URL（白名单域名 + https + 标准端口 + 合法主机名）。
	match, err := recognizeURL(rawURL, opts.allowAnyHostForTest)
	if err != nil {
		return nil, err
	}

	// 步骤 2：构造带 SSRF 防护的客户端并限时抓取（10s 总超时）。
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

	// 步骤 3：限长读取响应体（4MiB）并提取标题线索；网络/状态码失败一律降级不抛错。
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

	// 步骤 4：按内容类型分发到三层提取流水线（JSON / 引导 / hydration / 渲染 / 降级）。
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

// WHY：每一跳重定向都重新过一遍完整白名单校验——首跳合法不代表 Location 合法，
// 否则攻击者可用白名单域名 302 跳转到内网地址，绕过入口处的 SSRF 防护。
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

// WHY：先解析并校验全部 IP，再按已校验的 IP 字面量拨号（而非按域名二次解析拨号），
// 消除“校验时公网、连接时内网”的 DNS rebinding TOCTOU 窗口；
// 任一解析结果为非公网即整体拒绝，防止多条 A/AAAA 记录中混入内网地址。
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
	// 步骤 1：JSON 响应（显式 Content-Type 或首字符嗅探）直接走结构化对话提取。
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

	// 步骤 2（Layer 1）：WorkBuddy 发布引导 __PUBLISH_BOOTSTRAP__ + 静态 conversation-data.json。
	if res, ok := extractFromWorkBuddyBootstrap(ctx, match, rawHTML, titleHint, client, opts); ok {
		return res
	}

	// 步骤 3（Layer 1）：SSR/SPA 框架内嵌 hydration 状态（__NEXT_DATA__ / __NUXT__ 等）。
	if nextTitle, nextContent, ok := extractFromHydrationState(rawHTML); ok && nextContent != "" {
		if nextTitle == "" {
			nextTitle = titleHint
		}
		return extractedResult(match, nextTitle, nextContent)
	}

	// 步骤 4：退化为 HTML→Markdown 纯文本提取；先识别登录墙/人机验证，绝不尝试绕过。
	text := htmlToMarkdownText(rawHTML)
	title := titleHint
	if title == "" {
		title = extractHTMLTitle(rawHTML)
	}

	if isLoginWall(text) {
		return manualResult(match, title, "页面包含登录或人机验证特征，平台未向匿名访问开放该对话内容，请按导出指引手动导入。")
	}

	// 步骤 5（Layer 2/3）：SPA 空壳 → 渲染侧车兜底；未配置侧车则降级 manual_assist。
	if isSPAShell(rawHTML, text) {
		if rendererURL := strings.TrimSpace(opts.rendererURL); rendererURL != "" {
			return extractWithRenderer(ctx, match, title, titleHint, rendererURL)
		}
		return manualResult(match, title, "页面为纯前端渲染空壳或未包含公开可读内容（多为 SPA 或需要登录后动态加载），请按导出指引手动导出对话记录。")
	}

	return extractedResult(match, title, text)
}

// WHY：可读正文字数低于阈值即视为空壳——SPA 页面 HTML 很大但正文几乎为空；
// 命中 root/app 挂载点时阈值加倍，因为骨架屏/导航文案可能凑出少量字符。
func isSPAShell(rawHTML, text string) bool {
	if utf8.RuneCountInString(strings.TrimSpace(text)) < minReadableRunes {
		return true
	}
	if reSPARoot.MatchString(rawHTML) && utf8.RuneCountInString(strings.TrimSpace(text)) < minReadableRunes*2 {
		return true
	}
	return false
}
