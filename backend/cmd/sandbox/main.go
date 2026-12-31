package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	slog.SetDefault(logger)

	port := getEnv("SANDBOX_PORT", "8090")
	frameAncestors := getEnv(
		"SANDBOX_FRAME_ANCESTORS",
		"http://localhost http://localhost:3000",
	)

	csp := buildCSP(frameAncestors)

	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"status":  "ok",
			"service": "forkcraft-sandbox",
		})
	})

	// Placeholder render endpoint for SPEC-01.
	// SPEC-03 adds HMAC signed token validation for private artifacts and DB/OSS loading.
	mux.HandleFunc("GET /render/{artifact_id}", func(w http.ResponseWriter, r *http.Request) {
		artifactID := strings.TrimSpace(r.PathValue("artifact_id"))
		if !isSafeArtifactID(artifactID) {
			applySecurityHeaders(w, csp)
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte("<!DOCTYPE html><html lang=\"zh-CN\"><head><meta charset=\"utf-8\"><title>Invalid Artifact</title></head><body><h1>400 Invalid artifact_id</h1></body></html>"))
			return
		}

		applySecurityHeaders(w, csp)
		w.WriteHeader(http.StatusOK)
		safeID := html.EscapeString(artifactID)
		_, _ = fmt.Fprintf(w, `<!DOCTYPE html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <title>ForkCraft Sandbox — %s</title>
  <style>
    body { margin: 0; font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif; background: #0b1020; color: #e2e8f0; display: grid; place-items: center; min-height: 100vh; }
    .card { max-width: 480px; padding: 24px 28px; border: 1px solid #24304a; border-radius: 12px; background: #11182c; }
    h1 { font-size: 16px; margin: 0 0 8px; color: #93c5fd; }
    p { font-size: 13px; line-height: 1.6; margin: 0; color: #94a3b8; }
    code { color: #e2e8f0; background: #1e293b; padding: 2px 6px; border-radius: 4px; }
  </style>
</head>
<body>
  <div class="card">
    <h1>ForkCraft 独立安全沙盒（SPEC-01 占位）</h1>
    <p>Artifact ID: <code>%s</code></p>
    <p style="margin-top:8px;">已强制启用 CSP <code>connect-src 'none'</code>、<code>form-action 'none'</code> 与 <code>nosniff</code> 隔离响应头。</p>
  </div>
</body>
</html>`, safeID, safeID)
	})

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("go-sandbox starting", "addr", srv.Addr)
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

func buildCSP(frameAncestors string) string {
	return fmt.Sprintf(
		"default-src 'none'; script-src 'unsafe-inline' 'unsafe-eval' https://cdn.jsdelivr.net https://unpkg.com https://cdnjs.cloudflare.com https://cdn.staticfile.net; style-src 'unsafe-inline' https://cdn.jsdelivr.net https://cdn.staticfile.net; img-src data: blob: https:; font-src data: https:; connect-src 'none'; form-action 'none'; frame-ancestors %s;",
		frameAncestors,
	)
}

func applySecurityHeaders(w http.ResponseWriter, csp string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", csp)
}

func isSafeArtifactID(id string) bool {
	if len(id) == 0 || len(id) > 64 {
		return false
	}
	for _, c := range id {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
