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
	artifactID := strings.TrimSpace(r.PathValue("artifact_id"))
	if !isUUID(artifactID) {
		h.writeError(w, http.StatusBadRequest, "400 Invalid artifact_id")
		return
	}

	if h.loader == nil {
		h.writeError(w, http.StatusServiceUnavailable, "503 Sandbox unavailable")
		return
	}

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

	// Public projects with safety-checked artifacts are directly renderable.
	// Everything else (private/unlisted, unchecked artifacts) requires a valid
	// short-lived HMAC token bound to the artifact id and expiry.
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

	body := rec.SourceCode
	if rec.ArtifactType == "svg" {
		body = wrapSVG(rec.SourceCode)
	}

	applySecurityHeaders(w, h.csp)
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, body)
}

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
