// 模块职责：go-api 主服务入口。装配依赖（PG 连接池、各业务 handler）、按访问级别注册路由、
// 组装全局中间件链，并负责优雅启停与健康检查（/api/v1/health 探测 DB/Redis）。
// 调用链路：Nginx 将 /api/* 直接反向代理到本进程（SSE 流不经过 Nuxt/Nitro）→
// recover → requestID → accessLog → ServeMux → internal/handler/* 与 internal/auth；
// 下游为 PostgreSQL（pgx 池）、Redis（健康探测）以及回放 handler 直连的上游 LLM。
// 关键不变量 / 安全边界：BYOK 密钥头（X-BYOK-Api-Key / X-BYOK-Config）仅瞬态转发，
// 任何日志/panic 恢复路径都不得输出其值；WriteTimeout=0 保障 SSE 长连接；
// 积分变动一律在下游 handler 的 PG 事务内 FOR UPDATE 完成，本入口不做内存读写。

package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"forkcraft/backend/internal/auth"
	"forkcraft/backend/internal/config"
	"forkcraft/backend/internal/db"
	"forkcraft/backend/internal/handler"
	"forkcraft/backend/internal/httpx"
	"forkcraft/backend/internal/redactor"
)

// HealthData holds service and dependency probe states.
type HealthData struct {
	Status string `json:"status"`
	DB     string `json:"db"`
	Redis  string `json:"redis"`
}

// sensitiveHeaderNames lists headers that MUST NEVER appear in any logs or traces.
var sensitiveHeaderNames = map[string]struct{}{
	"x-byok-api-key": {},
	"x-byok-config":  {},
	"authorization":  {},
	"cookie":         {},
	"set-cookie":     {},
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	slog.SetDefault(logger)

	// 步骤 1：加载配置。config.Load 的报错信息不含密钥原文，可安全落日志。
	cfg, err := config.Load()
	if err != nil {
		// Config errors are safe: config.Load never echoes secret values.
		logger.Error("go-api config error", "error", err.Error())
		os.Exit(1)
	}

	// 步骤 2：建立 PG 连接池（未配置 DATABASE_URL 时 pool 可为 nil，服务降级运行）。
	pool, err := db.New(context.Background(), cfg.DatabaseURL)
	if err != nil {
		logger.Error("go-api database setup failed", "error", err.Error())
		os.Exit(1)
	}
	if pool != nil {
		defer pool.Close()
	}

	// 步骤 3：装配业务 handler。所有依赖（池、配置、JWT 密钥）在此显式注入，
	// requireAuth 是登录态守卫，按路由粒度包裹（见下方三级路由分层）。
	authHandler := auth.NewHandler(pool, cfg)
	importHandler := handler.NewImportHandler(pool)
	importLinkHandler := handler.NewImportLinkHandler(strings.TrimSpace(os.Getenv("LINK_RENDERER_URL")))
	moderator := redactor.NewModeratorFromEnv(cfg.ModerationMock)
	visibilityHandler := handler.NewVisibilityHandlerWithModerator(pool, cfg, moderator)
	publicHandler := handler.NewPublicHandler(pool, cfg)
	extensionHandler := handler.NewExtensionHandler()
	replayHandler := handler.NewReplayHandler(pool, cfg)
	optimizeHandler := handler.NewOptimizeHandler(pool, cfg)
	billingHandler := handler.NewBillingHandler(pool)
	projectsHandler := handler.NewProjectsHandler(pool)
	favoritesHandler := handler.NewFavoritesHandler(pool, []byte(cfg.JWTSecret))
	requireAuth := auth.RequireAuth([]byte(cfg.JWTSecret))

	// 步骤 4：注册路由。按访问级别分三层：
	//   Public（无鉴权）：health、public/*、register/login/logout、fetch-link；
	//   Optional-Auth（可选鉴权，handler 内部自行解析 cookie，游客也返回 200）：
	//     auth/session、GET projects/{id}/favorite；
	//   RequireAuth（requireAuth 包裹，未登录统一 401）：其余全部写操作与个人数据接口。
	mux := http.NewServeMux()

	// Public：健康检查，2s 超时探测 DB 与 Redis，任一断连即整体 degraded。
	mux.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		dbStatus := "unconfigured"
		if pool != nil {
			if err := pool.Ping(ctx); err == nil {
				dbStatus = "connected"
			} else {
				dbStatus = "disconnected"
			}
		}
		redisStatus := checkRedis(ctx, cfg.RedisAddr)

		overall := "ok"
		if dbStatus != "connected" || redisStatus != "connected" {
			overall = "degraded"
		}

		httpx.WriteJSON(w, http.StatusOK, httpx.RequestIDFromContext(r.Context()), HealthData{
			Status: overall,
			DB:     dbStatus,
			Redis:  redisStatus,
		})
	})

	// 认证路由：me 是唯一走 requireAuth 的（严格 401 语义）；session 为可选鉴权探测，
	// 游客返回 200 + authenticated:false，避免公开页每次探测都产生 401 噪音（详见 auth/handler.go）。
	mux.HandleFunc("POST /api/v1/auth/register", authHandler.Register)
	mux.HandleFunc("POST /api/v1/auth/login", authHandler.Login)
	mux.Handle("GET /api/v1/auth/me", requireAuth(http.HandlerFunc(authHandler.Me)))
	mux.HandleFunc("GET /api/v1/auth/session", authHandler.Session)
	mux.HandleFunc("POST /api/v1/auth/logout", authHandler.Logout)

	// 项目路由：写操作与个人列表必须登录；GET favorite 状态为可选鉴权
	// （FavoritesHandler.Status 自行验签 cookie，游客得到 favorited:false + 公共计数）。
	mux.Handle("GET /api/v1/projects", requireAuth(http.HandlerFunc(projectsHandler.List)))
	mux.Handle("PATCH /api/v1/projects/{id}", requireAuth(http.HandlerFunc(projectsHandler.Update)))
	mux.Handle("DELETE /api/v1/projects/{id}", requireAuth(http.HandlerFunc(projectsHandler.Delete)))
	mux.Handle("POST /api/v1/projects/{id}/fork", requireAuth(http.HandlerFunc(projectsHandler.Fork)))
	mux.Handle("POST /api/v1/projects/{id}/redact", requireAuth(http.HandlerFunc(projectsHandler.Redact)))
	mux.Handle("POST /api/v1/projects/{id}/favorite", requireAuth(http.HandlerFunc(favoritesHandler.Toggle)))
	mux.HandleFunc("GET /api/v1/projects/{id}/favorite", favoritesHandler.Status)
	mux.Handle("GET /api/v1/favorites", requireAuth(http.HandlerFunc(favoritesHandler.List)))

	// 导入 / 回放 / 优化 / 计费：均为登录态接口。replay/stream 是 SSE 长连接，
	// 依赖下方 WriteTimeout=0 与 statusRecorder.Flush 透传。fetch-link 为公开抓取入口。
	mux.Handle("POST /api/v1/import/ucas", requireAuth(http.HandlerFunc(importHandler.Import)))
	mux.HandleFunc("POST /api/v1/import/fetch-link", importLinkHandler.FetchLink)
	mux.Handle("PATCH /api/v1/projects/{id}/visibility", requireAuth(http.HandlerFunc(visibilityHandler.Update)))
	mux.Handle("POST /api/v1/projects/{id}/replay/stream", requireAuth(http.HandlerFunc(replayHandler.Replay)))
	mux.Handle("POST /api/v1/projects/{id}/optimize/compress", requireAuth(http.HandlerFunc(optimizeHandler.Compress)))
	mux.Handle("POST /api/v1/projects/{id}/optimize/judge", requireAuth(http.HandlerFunc(optimizeHandler.Judge)))
	mux.Handle("POST /api/v1/billing/redeem", requireAuth(http.HandlerFunc(billingHandler.Redeem)))
	mux.Handle("GET /api/v1/billing/ledger", requireAuth(http.HandlerFunc(billingHandler.Ledger)))

	// Public：公开流量页（explore / 项目详情 / 创作者主页 / 插件适配器清单）所需的只读接口。
	mux.HandleFunc("GET /api/v1/public/explore", publicHandler.Explore)
	mux.HandleFunc("GET /api/v1/public/projects/{slug}", publicHandler.ProjectDetail)
	mux.HandleFunc("GET /api/v1/public/creators/{id}", publicHandler.Creator)
	mux.HandleFunc("GET /api/v1/public/extension/adapters", extensionHandler.Adapters)

	// 步骤 5：组装中间件链。包裹顺序即执行顺序（外→内）：recover → requestID → accessLog → mux。
	// recover 在最外层兜住内层所有 panic；requestID 先注入 context，
	// 使 accessLog 与业务 handler / 错误信封共享同一个 request_id；accessLog 在响应结束后记录耗时与状态码。
	handler := recoverMiddleware(logger)(requestIDMiddleware(accessLogMiddleware(logger)(mux)))

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		// WriteTimeout 必须为 0：任何写超时会强杀 SPEC-04 的 SSE 长连接（多模型回放可持续数分钟），
		// 单请求的生命周期改由 handler 内部 context 超时/取消控制。
		// WriteTimeout is intentionally 0 to allow long-lived SSE streams in SPEC-04.
		WriteTimeout: 0,
	}

	// 步骤 6：后台启动监听，主 goroutine 等待 SIGINT/SIGTERM 或启动失败，
	// 收到信号后给 10s 宽限期优雅排空在途请求（含 SSE）。
	errCh := make(chan error, 1)
	go func() {
		logger.Info("go-api starting", "addr", srv.Addr, "env", cfg.AppEnv)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-stop:
		logger.Info("go-api shutting down", "signal", sig.String())
	case err := <-errCh:
		logger.Error("go-api server failed", "error", err.Error())
		os.Exit(1)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("go-api graceful shutdown failed", "error", err.Error())
		os.Exit(1)
	}
}

// requestIDMiddleware 复用上游（Nginx/前端）传入的 X-Request-ID，非法则重新生成，
// 并写回响应头 + 注入 context，贯穿日志与统一响应信封，便于端到端追踪一次请求。
func requestIDMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqID := strings.TrimSpace(r.Header.Get("X-Request-ID"))
		if !isSafeRequestID(reqID) {
			reqID = generateRequestID()
		}
		w.Header().Set("X-Request-ID", reqID)
		next.ServeHTTP(w, r.WithContext(httpx.WithRequestID(r.Context(), reqID)))
	})
}

// statusRecorder 包装 ResponseWriter 以捕获状态码供访问日志使用；
// 必须透传 Flush，否则 SSE handler 拿不到 http.Flusher，流式帧会被缓冲而无法实时下发。
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

// Flush supports SSE streaming handlers while preserving status tracking.
func (sr *statusRecorder) Flush() {
	if flusher, ok := sr.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

// accessLogMiddleware logs basic request metadata without ever logging sensitive headers
// (strictly excluding X-BYOK-Api-Key, X-BYOK-Config, Authorization, Cookie).
// 为什么只记 has_byok_header 布尔值：BYOK 零存储零日志红线要求密钥值不落任何日志，
// 但排障时又需要知道"该请求是否走了 BYOK 通道"，故仅记录存在性，绝不记录 header 内容。
func accessLogMiddleware(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(rec, r)

			logger.Info("http_request",
				"request_id", httpx.RequestIDFromContext(r.Context()),
				"method", r.Method,
				"path", r.URL.Path,
				"status", rec.status,
				"duration_ms", time.Since(start).Milliseconds(),
				"client_ip", clientIP(r),
				"has_byok_header", hasSensitiveHeader(r.Header, "X-BYOK-Config") || hasSensitiveHeader(r.Header, "X-BYOK-Api-Key"),
			)
		})
	}
}

// recoverMiddleware 是最外层兜底：把 panic 转为统一 500 信封而非断连。
// 刻意不打印 panic 对象与请求头——它们可能携带 BYOK 密钥或堆栈中的敏感值。
func recoverMiddleware(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					// Never dump request headers or raw panic objects containing BYOK secrets.
					logger.Error("http_panic",
						"request_id", httpx.RequestIDFromContext(r.Context()),
						"method", r.Method,
						"path", r.URL.Path,
					)
					httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, httpx.RequestIDFromContext(r.Context()))
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// hasSensitiveHeader 只回答"该头是否存在"，任何调用方都拿不到头的值，从 API 形状上杜绝密钥泄漏。
// sensitiveHeaderNames 枚举了全部禁入日志的头，供审计对照；本函数对任意头都只探测存在性。
func hasSensitiveHeader(h http.Header, name string) bool {
	return h.Get(name) != ""
}

// isSafeRequestID 白名单校验外部传入的 request_id（仅字母数字_-，≤64 字符）：
// 该值会回写响应头并进入日志，必须防 header 注入与日志伪造（换行/控制字符一律拒绝）。
func isSafeRequestID(id string) bool {
	if len(id) == 0 || len(id) > 64 {
		return false
	}
	for _, c := range id {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func generateRequestID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("req_%d", time.Now().UnixNano())
	}
	return "req_" + hex.EncodeToString(b)
}

// clientIP 优先取 X-Forwarded-For 首段 / X-Real-IP（部署形态下由可信 Nginx 覆写），
// 仅用于访问日志展示，不参与任何鉴权或风控决策，因此可接受客户端伪造的可能。
func clientIP(r *http.Request) string {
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

// checkRedis performs a minimal RESP PING probe against REDIS_ADDR (host:port or redis:// URL).
// 为什么手写 RESP 而不引客户端库：健康检查只需 AUTH+PING 两条命令，
// 裸 TCP 往返即可判活，避免为探活引入完整连接池依赖。
func checkRedis(ctx context.Context, rawAddr string) string {
	rawAddr = strings.TrimSpace(rawAddr)
	if rawAddr == "" {
		return "unconfigured"
	}

	host := rawAddr
	password := ""
	if strings.Contains(rawAddr, "://") {
		u, err := url.Parse(rawAddr)
		if err != nil || u.Host == "" {
			return "disconnected"
		}
		host = u.Host
		if u.User != nil {
			password, _ = u.User.Password()
		}
	}
	if _, _, err := net.SplitHostPort(host); err != nil {
		host = net.JoinHostPort(host, "6379")
	}

	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", host)
	if err != nil {
		return "disconnected"
	}
	defer conn.Close()

	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}

	reader := bufio.NewReader(conn)
	if password != "" {
		cmd := fmt.Sprintf("*2\r\n$4\r\nAUTH\r\n$%d\r\n%s\r\n", len(password), password)
		if _, err := conn.Write([]byte(cmd)); err != nil {
			return "disconnected"
		}
		authLine, err := reader.ReadString('\n')
		if err != nil || !strings.HasPrefix(authLine, "+OK") {
			return "disconnected"
		}
	}
	if _, err := conn.Write([]byte("*1\r\n$4\r\nPING\r\n")); err != nil {
		return "disconnected"
	}
	line, err := reader.ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "+PONG") {
		return "disconnected"
	}
	return "connected"
}
