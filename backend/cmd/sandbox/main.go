// 模块职责：独立沙盒渲染服务（go-sandbox）。把用户生成/上传的 HTML/SVG 产物以 text/html
// 输出给浏览器 iframe，并对每个响应（含错误页）强制施加 CSP 等安全头。
// 调用链路：主站 go-api（internal/handler/public.go、replay.go）用共享签名密钥签发
// 短时预览 URL（环境变量 SANDBOX_SIGNING_SECRET，兼容旧名 SANDBOX_SECRET）→
// 浏览器 iframe 直接访问本服务 GET /render/{artifact_id}?t=..&exp=.. →
// pgArtifactLoader 联查 artifacts + projects（可见性/审核态）→ internal/sandbox.VerifyArtifactToken 验签。
// 关键不变量 / 安全边界：
//   - 物理域名隔离：本服务必须绑定与主站完全不同的根域名。产物内恶意 JS 即便执行，
//     也因 Origin 不同而读不到主站 cookie/localStorage；主站 iframe 的 sandbox 属性不含 allow-same-origin。
//   - CSP 阻断外联：default-src 'none' 起步，connect-src 'none' 封死 fetch/XHR/WebSocket 外传，
//     form-action 'none' 封死表单外传；nosniff 防 MIME 混淆，no-referrer 防 URL 中的令牌泄漏给第三方。
//   - 两种访问模式：public + safety_checked 的产物可永久公开直访；其余（私有/未过机审）
//     必须携带绑定 artifactID+exp 的短时 HMAC 令牌，供所有者预览未审核内容，无状态、不落库。

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"

	"forkcraft/backend/internal/config"
	"forkcraft/backend/internal/db"
	"forkcraft/backend/internal/sandbox"
)

var ErrArtifactNotFound = errors.New("artifact not found")

// ArtifactRecord is the minimum artifact metadata needed to authorize and render.
type ArtifactRecord struct {
	ID            string
	Visibility    string
	AuditStatus   string
	SafetyChecked bool
	ArtifactType  string
	SourceCode    string
}

// ArtifactLoader loads an artifact and its parent project visibility/audit state.
type ArtifactLoader interface {
	LoadArtifact(ctx context.Context, artifactID string) (*ArtifactRecord, error)
}

// pgArtifactLoader 一次 JOIN 取回产物源码与父项目的 visibility/audit_status：
// 授权判定（能否直访）依赖项目级状态，必须与产物同一查询原子读取，避免两次查询间的竞态。
type pgArtifactLoader struct {
	pool *db.Pool
}

func (l pgArtifactLoader) LoadArtifact(ctx context.Context, artifactID string) (*ArtifactRecord, error) {
	raw := l.pool.Raw()
	if raw == nil {
		return nil, db.ErrNotConfigured
	}

	var rec ArtifactRecord
	err := raw.QueryRow(ctx,
		`SELECT a.id::text, p.visibility, p.audit_status, a.safety_checked, a.artifact_type,
		        COALESCE(a.source_code, '')
		 FROM artifacts a
		 INNER JOIN projects p ON p.id = a.project_id
		 WHERE a.id = $1::uuid`,
		artifactID,
	).Scan(&rec.ID, &rec.Visibility, &rec.AuditStatus, &rec.SafetyChecked, &rec.ArtifactType, &rec.SourceCode)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrArtifactNotFound
		}
		return nil, err
	}
	return &rec, nil
}

type RenderHandler struct {
	loader  ArtifactLoader
	secret  string
	csp     string
	nowFunc func() time.Time
}

func NewRenderHandler(loader ArtifactLoader, secret, frameAncestors string) *RenderHandler {
	return &RenderHandler{
		loader:  loader,
		secret:  secret,
		csp:     buildCSP(frameAncestors),
		nowFunc: time.Now,
	}
}

func (h *RenderHandler) now() time.Time {
	if h.nowFunc != nil {
		return h.nowFunc()
	}
	return time.Now()
}

// Render handles GET /render/{artifact_id}.
func (h *RenderHandler) Render(w http.ResponseWriter, r *http.Request) {
	// 步骤 1：路径参数必须是合法 UUID，非法直接 400，杜绝畸形输入进入 SQL 层。
	artifactID := strings.TrimSpace(r.PathValue("artifact_id"))
	if !isUUID(artifactID) {
		h.writeError(w, http.StatusBadRequest, "400 Invalid artifact_id")
		return
	}

	if h.loader == nil {
		h.writeError(w, http.StatusServiceUnavailable, "503 Sandbox unavailable")
		return
	}

	// 步骤 2：加载产物及父项目状态；存储未配置/不可用返回 503，与 404（产物不存在）明确区分。
	rec, err := h.loader.LoadArtifact(r.Context(), artifactID)
	if err != nil {
		switch {
		case errors.Is(err, ErrArtifactNotFound):
			h.writeError(w, http.StatusNotFound, "404 Artifact not found")
		case errors.Is(err, db.ErrNotConfigured):
			h.writeError(w, http.StatusServiceUnavailable, "503 Sandbox storage unconfigured")
		default:
			h.writeError(w, http.StatusInternalServerError, "500 Sandbox render failed")
		}
		return
	}
	if rec == nil {
		h.writeError(w, http.StatusNotFound, "404 Artifact not found")
		return
	}

	// 步骤 3：授权判定。
	// Public projects with safety-checked artifacts are directly renderable.
	// Everything else (private/unlisted, unchecked artifacts) requires a valid
	// short-lived HMAC token bound to the artifact id and expiry.
	// 为什么用 HMAC 令牌而非会话/查表：沙盒在另一个根域名上，拿不到主站登录 cookie；
	// HMAC(artifactID:exp) 无状态验签即可放行所有者预览，令牌过期即失效，无需撤销存储。
	directAccess := rec.Visibility == "public" && rec.SafetyChecked
	if !directAccess {
		query := r.URL.Query()
		token := strings.TrimSpace(query.Get("t"))
		expRaw := strings.TrimSpace(query.Get("exp"))
		exp, parseErr := strconv.ParseInt(expRaw, 10, 64)
		if parseErr != nil || token == "" ||
			!sandbox.VerifyArtifactToken(h.secret, artifactID, token, exp, h.now()) {
			h.writeError(w, http.StatusForbidden, "403 Forbidden")
			return
		}
	}

	// 步骤 4：SVG 产物包一层居中展示的 HTML 壳；HTML 产物原样输出。
	body := rec.SourceCode
	if rec.ArtifactType == "svg" {
		body = wrapSVG(rec.SourceCode)
	}

	// 步骤 5：先写安全头再写正文，确保产物脚本在受限 CSP 下运行。
	applySecurityHeaders(w, h.csp)
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, body)
}

// writeError 的错误页同样施加全套安全头：错误响应也是本 Origin 的 HTML，
// 不能成为绕过 CSP/nosniff 的缺口。
func (h *RenderHandler) writeError(w http.ResponseWriter, status int, title string) {
	applySecurityHeaders(w, h.csp)
	w.WriteHeader(status)
	_, _ = io.WriteString(w, `<!DOCTYPE html><html lang="zh-CN"><head><meta charset="utf-8"><title>`+
		title+`</title></head><body><h1>`+title+`</h1></body></html>`)
}

func wrapSVG(svg string) string {
	return `<!DOCTYPE html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <title>ForkCraft SVG Preview</title>
  <style>
    html, body { margin: 0; height: 100%; background: #ffffff; }
    body { display: flex; align-items: center; justify-content: center; padding: 16px; box-sizing: border-box; }
    svg { max-width: 100%; max-height: 100%; width: auto; height: auto; }
  </style>
</head>
<body>
` + svg + `
</body>
</html>`
}

func healthHandler(pool *db.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		dbStatus := "unconfigured"
		if pool != nil && pool.Raw() != nil {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			if err := pool.Ping(ctx); err == nil {
				dbStatus = "connected"
			} else {
				dbStatus = "disconnected"
			}
		}

		status := "ok"
		if dbStatus == "disconnected" {
			status = "degraded"
		}

		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"status":  status,
			"service": "forkcraft-sandbox",
			"db":      dbStatus,
		})
	}
}

func newMux(loader ArtifactLoader, secret, frameAncestors string, pool *db.Pool) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", healthHandler(pool))
	render := NewRenderHandler(loader, secret, frameAncestors)
	mux.HandleFunc("GET /render/{artifact_id}", render.Render)
	return mux
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	slog.SetDefault(logger)

	cfg, err := config.LoadSandbox()
	if err != nil {
		logger.Error("go-sandbox config error", "error", err.Error())
		os.Exit(1)
	}

	pool, err := db.New(context.Background(), cfg.DatabaseURL)
	if err != nil {
		logger.Error("go-sandbox database setup failed", "error", err.Error())
		os.Exit(1)
	}
	if pool != nil {
		defer pool.Close()
	}

	loader := pgArtifactLoader{pool: pool}
	mux := newMux(loader, cfg.Secret, cfg.FrameAncestors, pool)

	// 与主服务不同，本服务无 SSE 长连接，响应是一次性 HTML，
	// 因此可以放心设置 Read/WriteTimeout 抵御慢速读写攻击。
	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("go-sandbox starting", "addr", srv.Addr, "env", cfg.AppEnv)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-stop:
		logger.Info("go-sandbox shutting down", "signal", sig.String())
	case err := <-errCh:
		logger.Error("go-sandbox server failed", "error", err.Error())
		os.Exit(1)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("go-sandbox graceful shutdown failed", "error", err.Error())
		os.Exit(1)
	}
}

// buildCSP 构造产物页的 CSP。为什么允许 unsafe-inline/unsafe-eval 脚本与白名单 CDN：
// 产物是单文件 HTML，内联脚本与图表/3D 库是核心功能，禁掉即不可用；
// 安全模型不靠禁脚本，而靠 connect-src 'none' + form-action 'none' 封死数据外传通道，
// 再叠加物理域名隔离兜底。frame-ancestors 限定谁有权嵌入本页，
// 未配置时取 'none'（fail-closed：宁可拒绝嵌入也不默认放开）。
func buildCSP(frameAncestors string) string {
	frameAncestors = strings.TrimSpace(frameAncestors)
	if frameAncestors == "" {
		frameAncestors = "'none'"
	}
	return fmt.Sprintf(
		"default-src 'none'; script-src 'unsafe-inline' 'unsafe-eval' https://cdn.jsdelivr.net https://unpkg.com https://cdnjs.cloudflare.com https://cdn.staticfile.net; style-src 'unsafe-inline' https://cdn.jsdelivr.net https://cdn.staticfile.net; img-src data: blob: https:; font-src data: https:; connect-src 'none'; form-action 'none'; frame-ancestors %s;",
		frameAncestors,
	)
}

// applySecurityHeaders 是所有响应（成功与错误）的统一出口：
// nosniff 禁止浏览器把响应嗅探成其他类型；no-referrer 防止带 HMAC 令牌的 URL
// 通过 Referer 泄漏给产物内引用的第三方资源。
func applySecurityHeaders(w http.ResponseWriter, csp string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", csp)
}

func isUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
				return false
			}
		}
	}
	return true
}
