// 模块职责：Layer 2 —— 内网 Playwright 渲染侧车（link-renderer:8095）的 HTTP 客户端，
// 为非 SSR 的 SPA 空壳页提供浏览器渲染兜底，并把渲染后的 DOM 正文 / HTML 产物
// 转换为 FetchResult 或 UCAS v1.0 文档。
// 调用链路：extractFromBody 判定 isSPAShell 且配置了 rendererURL →
// extractWithRenderer → POST {rendererURL}/render → buildRendererUCASResult；
// 任一环节失败 → rendererManualFallback（Layer 3 manual_assist 手动导入降级）。
// 关键不变量 / 安全边界：rendererURL 来自服务端配置（可信内网地址），并非用户
// 可控输入，因此本客户端不复用 SSRF 拨号校验；请求超时 20s、响应上限 6MiB；
// 渲染失败绝不向上抛错，统一降级为手动导入，保证单路失败不传染。

package linkfetch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"forkcraft/backend/internal/ucas"
)

// ---------------------------------------------------------------------------
// Layer 2：非 SSR SPA 空壳页的无头浏览器渲染侧车兜底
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

// WHY：内嵌平铺字段 + Data 指针同时解析，兼容侧车两种响应形态
// （直接平铺 JSON 或统一 {code,data:{...}} 信封），Status 为空时取 Data。
type rendererResponseEnvelope struct {
	rendererResponse
	Data *rendererResponse `json:"data"`
}

// WHY：Proxy 显式置 nil——目标是可信内网侧车，必须直连，
// 避免环境代理（HTTP_PROXY 等）把内网渲染流量带出集群。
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
	// 步骤 1：构造侧车 /render 请求（20s 独立超时，不占用直抓的 10s 预算）。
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

	// 步骤 2：调用侧车并限长读取响应（6MiB，多读 1 字节探测超限）。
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

	// 步骤 3：解析响应信封并校验状态；非 extracted 一律带原因降级手动导入。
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

	// 步骤 4：组装结果——UCAS JSON 直通；HTML 产物包装为 UCAS 文档；否则纯文本返回。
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
