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
	"strconv"
	"strings"
	"syscall"
	"time"

	"forkcraft/backend/internal/auth"
	"forkcraft/backend/internal/config"
	"forkcraft/backend/internal/db"
	"forkcraft/backend/internal/handler"
	"forkcraft/backend/internal/httpx"
)

// HealthData holds service and dependency probe states.
type HealthData struct {
	Status string `json:"status"`
	DB     string `json:"db"`
	Redis  string `json:"redis"`
}

// ExploreItem is a placeholder item shape for Nuxt 3 SSR integration.
type ExploreItem struct {
	ID            string `json:"id"`
	Slug          string `json:"slug"`
	Title         string `json:"title"`
	Summary       string `json:"summary"`
	Category      string `json:"category"`
	CoverImageURL string `json:"cover_image_url,omitempty"`
	IsVerified    bool   `json:"is_verified"`
	ViewCount     int    `json:"view_count"`
	ForkCount     int    `json:"fork_count"`
}

// ExploreResponse is returned by GET /api/v1/public/explore.
type ExploreResponse struct {
	Items    []ExploreItem `json:"items"`
	Total    int           `json:"total"`
	Page     int           `json:"page"`
	PageSize int           `json:"page_size"`
	Category string        `json:"category,omitempty"`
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

	cfg, err := config.Load()
	if err != nil {
		// Config errors are safe: config.Load never echoes secret values.
		logger.Error("go-api config error", "error", err.Error())
		os.Exit(1)
	}

	pool, err := db.New(context.Background(), cfg.DatabaseURL)
	if err != nil {
		logger.Error("go-api database setup failed", "error", err.Error())
		os.Exit(1)
	}
	if pool != nil {
		defer pool.Close()
	}

	authHandler := auth.NewHandler(pool, cfg)
	importHandler := handler.NewImportHandler(pool)
	visibilityHandler := handler.NewVisibilityHandler(pool, cfg)
	requireAuth := auth.RequireAuth([]byte(cfg.JWTSecret))

	mux := http.NewServeMux()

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

	mux.HandleFunc("POST /api/v1/auth/register", authHandler.Register)
	mux.HandleFunc("POST /api/v1/auth/login", authHandler.Login)

	mux.Handle("POST /api/v1/import/ucas", requireAuth(http.HandlerFunc(importHandler.Import)))
	mux.Handle("PATCH /api/v1/projects/{id}/visibility", requireAuth(http.HandlerFunc(visibilityHandler.Update)))

	// Placeholder public explore endpoint for Nuxt 3 SSR integration.
	mux.HandleFunc("GET /api/v1/public/explore", func(w http.ResponseWriter, r *http.Request) {
		category := strings.TrimSpace(r.URL.Query().Get("category"))
		page := parsePositiveInt(r.URL.Query().Get("page"), 1)
		pageSize := 20

		httpx.WriteJSON(w, http.StatusOK, httpx.RequestIDFromContext(r.Context()), ExploreResponse{
			Items:    []ExploreItem{},
			Total:    0,
			Page:     page,
			PageSize: pageSize,
			Category: category,
		})
	})

	handler := recoverMiddleware(logger)(requestIDMiddleware(accessLogMiddleware(logger)(mux)))

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		// WriteTimeout is intentionally 0 to allow long-lived SSE streams in SPEC-04.
		WriteTimeout: 0,
	}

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

func hasSensitiveHeader(h http.Header, name string) bool {
	if _, forbidden := sensitiveHeaderNames[strings.ToLower(name)]; forbidden {
		return h.Get(name) != ""
	}
	return h.Get(name) != ""
}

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

func parsePositiveInt(raw string, fallback int) int {
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return fallback
	}
	return n
}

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
// SPEC-07 replaces/augments this with go-redis/v9.
func checkRedis(ctx context.Context, rawAddr string) string {
	rawAddr = strings.TrimSpace(rawAddr)
	if rawAddr == "" {
		return "unconfigured"
	}

	host := rawAddr
	if strings.Contains(rawAddr, "://") {
		u, err := url.Parse(rawAddr)
		if err != nil || u.Host == "" {
			return "disconnected"
		}
		host = u.Host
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
	if _, err := conn.Write([]byte("*1\r\n$4\r\nPING\r\n")); err != nil {
		return "disconnected"
	}
	line, err := reader.ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "+PONG") {
		return "disconnected"
	}
	return "connected"
}
