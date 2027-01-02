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
	reqID := httpx.RequestIDFromContext(r.Context())
	if !h.allow(clientIPForRequest(r)) {
		httpx.WriteErrorWithMessage(w, http.StatusTooManyRequests, httpx.CodeRateLimited, reqID, "rate limit exceeded: max 20 requests per minute per IP")
		return
	}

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
	if result == nil {
		result = &linkfetch.FetchResult{
			Status: linkfetch.StatusManualAssist,
			Reason: "暂时无法解析该链接，请按导出指引手动导入对话记录。",
		}
	}

	httpx.WriteJSON(w, http.StatusOK, reqID, result)
}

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
