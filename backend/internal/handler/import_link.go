// 模块职责：分享链接识别 HTTP 入口——把用户粘贴的各上游模型平台分享链接交给
// linkfetch 三层流水线抽取，返回 UCAS 预览结果或手动导入指引。
// 调用链路：POST /api/v1/import/fetch-link → ImportLinkHandler.FetchLink
//
//	→ linkfetch.FetchAndExtractWithRenderer：
//	  ①直连抓取 + bootstrap/hydration 数据抽取
//	  → ②无头浏览器渲染侧车（非 SSR SPA 页面的兜底抽取）
//	  → ③manual_assist 优雅降级（仍返回 200，附导出指引文案）。
//
// 关键不变量 / 安全边界：
//   - 匿名可访问（登录前即可预览识别效果），因此用每 IP 固定窗口限流 20 次/分
//     + 8KB 体上限兜底防滥用。
//   - SSRF 防护全部下沉在 linkfetch：仅 https + 标准端口 + 无 userinfo + 平台域名
//     白名单；dial 层只放行公网单播 IP（拒绝私网/环回/链路本地等），重定向逐跳复检。
//   - 抽取失败不抛 5xx：降级为 manual_assist，保证导入流程永远有路可走。

package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"forkcraft/backend/internal/httpx"
	"forkcraft/backend/internal/linkfetch"
)

const (
	linkFetchMaxBodyBytes = 8 << 10
	linkFetchRateLimit    = 20
	linkFetchRateWindow   = time.Minute
)

type linkFetcherFunc func(ctx context.Context, rawURL string) (*linkfetch.FetchResult, error)

type rateBucket struct {
	windowStart time.Time
	count       int
}

// ImportLinkHandler handles POST /api/v1/import/fetch-link.
// It is intentionally available to anonymous visitors with a lightweight
// per-IP rate limit so users can preview link recognition before signing in.
type ImportLinkHandler struct {
	fetch  linkFetcherFunc
	limit  int
	window time.Duration
	now    func() time.Time

	mu      sync.Mutex
	clients map[string]*rateBucket
}

// NewImportLinkHandler creates the handler with an optional internal renderer
// sidecar URL used for non-SSR SPA fallback extraction.
func NewImportLinkHandler(rendererURL ...string) *ImportLinkHandler {
	renderer := ""
	if len(rendererURL) > 0 {
		renderer = strings.TrimSpace(rendererURL[0])
	}
	return newImportLinkHandler(func(ctx context.Context, rawURL string) (*linkfetch.FetchResult, error) {
		return linkfetch.FetchAndExtractWithRenderer(ctx, rawURL, renderer)
	})
}

func newImportLinkHandler(fetch linkFetcherFunc) *ImportLinkHandler {
	if fetch == nil {
		fetch = linkfetch.FetchAndExtract
	}
	return &ImportLinkHandler{
		fetch:   fetch,
		limit:   linkFetchRateLimit,
		window:  linkFetchRateWindow,
		now:     time.Now,
		clients: make(map[string]*rateBucket),
	}
}

type fetchLinkRequest struct {
	URL string `json:"url"`
}

// FetchLink handles POST /api/v1/import/fetch-link.
func (h *ImportLinkHandler) FetchLink(w http.ResponseWriter, r *http.Request) {
	// 步骤 1：每 IP 限流（匿名接口，先于任何解析开销执行）。
	reqID := httpx.RequestIDFromContext(r.Context())
	if !h.allow(clientIPForRequest(r)) {
		httpx.WriteErrorWithMessage(w, http.StatusTooManyRequests, httpx.CodeRateLimited, reqID, "rate limit exceeded: max 20 requests per minute per IP")
		return
	}

	// 步骤 2：8KB 体限额 + URL 非空/长度粗校验；协议、域名白名单等深度校验
	// 由 linkfetch.RecognizeURL 统一执行，避免两处规则漂移。
	r.Body = http.MaxBytesReader(w, r.Body, linkFetchMaxBodyBytes)
	var req fetchLinkRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "request body is too large")
			return
		}
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "invalid JSON body")
		return
	}

	rawURL := strings.TrimSpace(req.URL)
	if rawURL == "" {
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "url is required")
		return
	}
	if len(rawURL) > 4096 {
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "url is too long")
		return
	}

	// 步骤 3：执行三层抽取流水线。只有 URL 本身非法（非 https/非白名单域名）
	// 才返回 4xx；抓取/解析失败在 linkfetch 内部降级，不会走到错误分支。
	result, err := h.fetch(r.Context(), rawURL)
	if err != nil {
		switch {
		case errors.Is(err, linkfetch.ErrUnsupportedDomain):
			httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "unsupported platform domain")
		case errors.Is(err, linkfetch.ErrInvalidURL):
			httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "invalid url: only https links are supported")
		default:
			httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "invalid or unsupported url")
		}
		return
	}
	// 防御性兜底：即使 fetcher 返回 nil 也降级为 manual_assist，
	// 绝不让前端拿到无操作路径的空结果。
	if result == nil {
		result = &linkfetch.FetchResult{
			Status: linkfetch.StatusManualAssist,
			Reason: "暂时无法解析该链接，请按导出指引手动导入对话记录。",
		}
	}

	httpx.WriteJSON(w, http.StatusOK, reqID, result)
}

// allow 实现固定窗口限流：map 超过 2048 项才惰性清理过期桶，防匿名流量撑爆内存。
// 纯进程内存实现，多副本各自计数——目标是防滥用而非精确配额，无需引入 Redis。
func (h *ImportLinkHandler) allow(ip string) bool {
	if ip == "" {
		ip = "unknown"
	}
	now := h.now()
	h.mu.Lock()
	defer h.mu.Unlock()

	if len(h.clients) > 2048 {
		for key, bucket := range h.clients {
			if now.Sub(bucket.windowStart) >= h.window {
				delete(h.clients, key)
			}
		}
	}
	bucket, ok := h.clients[ip]
	if !ok || now.Sub(bucket.windowStart) >= h.window {
		h.clients[ip] = &rateBucket{windowStart: now, count: 1}
		return true
	}
	if bucket.count >= h.limit {
		return false
	}
	bucket.count++
	return true
}

// clientIPForRequest 依次取 X-Forwarded-For 首段、X-Real-IP、RemoteAddr；
// 前两者仅在可信反向代理（Nginx）之后才可采信，直连暴露时会被伪造绕过限流。
func clientIPForRequest(r *http.Request) string {
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		parts := strings.Split(xff, ",")
		return strings.TrimSpace(parts[0])
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
