package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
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
)

// Envelope is the unified REST response wrapper required by SPEC Section 2.1.
type Envelope struct {
	Code      int    `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id"`
	Data      any    `json:"data"`
}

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

type contextKey string

const requestIDKey contextKey = "request_id"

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

	port := getEnv("PORT", "8080")
	dbURL := os.Getenv("DATABASE_URL")
	redisURL := os.Getenv("REDIS_URL")

	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		dbStatus := checkPostgres(ctx, dbURL)
		redisStatus := checkRedis(ctx, redisURL)

		overall := "ok"
		if dbStatus != "connected" || redisStatus != "connected" {
			overall = "degraded"
		}

		writeJSON(w, http.StatusOK, Envelope{
			Code:      0,
			Message:   "ok",
			RequestID: getRequestID(r.Context()),
			Data: HealthData{
				Status: overall,
				DB:     dbStatus,
				Redis:  redisStatus,
			},
		})
	})

	// Placeholder public explore endpoint for Nuxt 3 SSR integration.
	mux.HandleFunc("GET /api/v1/public/explore", func(w http.ResponseWriter, r *http.Request) {
		category := strings.TrimSpace(r.URL.Query().Get("category"))
		page := parsePositiveInt(r.URL.Query().Get("page"), 1)
		pageSize := 20

		writeJSON(w, http.StatusOK, Envelope{
			Code:      0,
			Message:   "ok",
			RequestID: getRequestID(r.Context()),
			Data: ExploreResponse{
				Items:    []ExploreItem{},
				Total:    0,
				Page:     page,
				PageSize: pageSize,
				Category: category,
			},
		})
	})

	handler := recoverMiddleware(logger)(requestIDMiddleware(accessLogMiddleware(logger)(mux)))

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		// WriteTimeout is intentionally 0 to allow long-lived SSE streams in SPEC-04.
		WriteTimeout: 0,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("go-api starting", "addr", srv.Addr)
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
		ctx := context.WithValue(r.Context(), requestIDKey, reqID)
		next.ServeHTTP(w, r.WithContext(ctx))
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
				"request_id", getRequestID(r.Context()),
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
						"request_id", getRequestID(r.Context()),
						"method", r.Method,
						"path", r.URL.Path,
					)
					writeJSON(w, http.StatusInternalServerError, Envelope{
						Code:      50000,
						Message:   "internal server error",
						RequestID: getRequestID(r.Context()),
						Data:      nil,
					})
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

func getRequestID(ctx context.Context) string {
	if v, ok := ctx.Value(requestIDKey).(string); ok {
		return v
	}
	return ""
}

func writeJSON(w http.ResponseWriter, status int, payload Envelope) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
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

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

// checkPostgres performs a lightweight PostgreSQL v3 SSLRequest handshake probe
// without external dependencies. SPEC-02 replaces/augments this with pgxpool.Ping.
func checkPostgres(ctx context.Context, rawURL string) string {
	if strings.TrimSpace(rawURL) == "" {
		return "unconfigured"
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return "disconnected"
	}
	host := u.Host
	if _, _, err := net.SplitHostPort(host); err != nil {
		host = net.JoinHostPort(host, "5432")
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

	// PostgreSQL SSLRequest message: length=8, code=80877103.
	sslReq := []byte{0x00, 0x00, 0x00, 0x08, 0x04, 0xd2, 0x16, 0x2f}
	if _, err := conn.Write(sslReq); err != nil {
		return "disconnected"
	}
	resp := make([]byte, 1)
	if _, err := conn.Read(resp); err != nil {
		return "disconnected"
	}
	if resp[0] == 'N' || resp[0] == 'S' {
		return "connected"
	}
	return "disconnected"
}

// checkRedis performs a minimal RESP PING (and optional AUTH) check.
// SPEC-07 replaces/augments this with go-redis/v9.
func checkRedis(ctx context.Context, rawURL string) string {
	if strings.TrimSpace(rawURL) == "" {
		return "unconfigured"
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return "disconnected"
	}
	host := u.Host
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
	if u.User != nil {
		if password, hasPass := u.User.Password(); hasPass && password != "" {
			authCmd := fmt.Sprintf("*2\r\n$4\r\nAUTH\r\n$%d\r\n%s\r\n", len(password), password)
			if _, err := conn.Write([]byte(authCmd)); err != nil {
				return "disconnected"
			}
			line, err := reader.ReadString('\n')
			if err != nil || !strings.HasPrefix(line, "+OK") {
				return "disconnected"
			}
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
