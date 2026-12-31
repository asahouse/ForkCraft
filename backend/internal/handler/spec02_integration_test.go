package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"forkcraft/backend/internal/auth"
	"forkcraft/backend/internal/config"
	"forkcraft/backend/internal/db"
	"forkcraft/backend/internal/httpx"
	"forkcraft/backend/internal/ucas"
)

type spec02Envelope struct {
	Code      int             `json:"code"`
	Message   string          `json:"message"`
	RequestID string          `json:"request_id"`
	Data      json.RawMessage `json:"data"`
}

// TestSpec02IntegrationImportAndVisibilityGate exercises the full SPEC-02 flow
// against a real PostgreSQL database when DATABASE_URL is set (skipped in CI
// environments without a database).
func TestSpec02IntegrationImportAndVisibilityGate(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	pool, err := db.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect database: %v", err)
	}
	if pool == nil {
		t.Fatal("database pool is nil despite DATABASE_URL being set")
	}
	t.Cleanup(func() { pool.Close() })
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("ping database: %v", err)
	}

	rawPool := pool.Raw()
	if rawPool == nil {
		t.Fatal("raw database pool is nil")
	}

	spec02EnsureSchema(t, ctx, rawPool)

	// Isolate test data: purge stale spec02 rows from previous runs and always clean up this run.
	spec02CleanupUsersByEmail(t, ctx, rawPool, "spec02-it-%@example.com")

	inviteCode := "SPEC02-IT-CODE"
	cfg := config.Config{
		JWTSecret:      "spec02-integration-test-jwt-secret-0123456789",
		AppEnv:         config.EnvDevelopment,
		InviteCodes:    map[string]struct{}{inviteCode: {}},
		ModerationMock: true,
	}
	server := spec02NewServer(pool, cfg)
	t.Cleanup(server.Close)
	client := server.Client()

	email := fmt.Sprintf("spec02-it-%d@example.com", time.Now().UnixNano())
	password := "Password123!"

	// 1. Register a fresh test user and capture the fc_token cookie.
	resp, env := spec02Request(t, client, http.MethodPost, server.URL+"/api/v1/auth/register", map[string]string{
		"email":       email,
		"password":    password,
		"invite_code": inviteCode,
	}, nil)
	if resp.StatusCode != http.StatusOK || env.Code != httpx.CodeOK {
		t.Fatalf("register: status=%d code=%d message=%q", resp.StatusCode, env.Code, env.Message)
	}

	var registered struct {
		ID            string `json:"id"`
		Email         string `json:"email"`
		CreditBalance int    `json:"credit_balance"`
	}
	if err := json.Unmarshal(env.Data, &registered); err != nil {
		t.Fatalf("decode register data: %v", err)
	}
	if !isUUID(registered.ID) {
		t.Fatalf("registered user id = %q, want uuid", registered.ID)
	}
	if registered.Email != email {
		t.Errorf("registered email = %q, want %q", registered.Email, email)
	}
	if registered.CreditBalance != 200 {
		t.Errorf("registered credit_balance = %d, want 200", registered.CreditBalance)
	}
	userID := registered.ID
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		spec02DeleteUser(t, cleanupCtx, rawPool, userID)
	})

	tokenCookie := spec02FindCookie(resp, auth.CookieName)
	if tokenCookie == nil || tokenCookie.Value == "" {
		t.Fatalf("register response missing %s cookie", auth.CookieName)
	}
	if !tokenCookie.HttpOnly {
		t.Errorf("%s cookie must be HttpOnly", auth.CookieName)
	}

	// 2. Import a UCAS document with 3 nodes and one complete fenced HTML block.
	htmlSource := strings.Join([]string{
		`<!DOCTYPE html>`,
		`<html lang="zh-CN">`,
		`<head><meta charset="utf-8"><title>太阳系</title></head>`,
		`<body>`,
		`<div id="root"><canvas id="orbit"></canvas></div>`,
		`<script>console.log("solar-system");</script>`,
		`</body>`,
		`</html>`,
	}, "\n")
	rootContent := "请帮我做一个太阳系交互网页，联系邮箱 creator@example.com"
	assistantContent := "好的，以下是完整可运行代码：\n```html\n" + htmlSource + "\n```"
	lastUserContent := "把行星公转速度调慢一些"

	doc := ucas.Document{
		SchemaVersion:      "1.0",
		SourcePlatform:     "deepseek",
		Title:              "Spec02 太阳系演示",
		Category:           "html_app",
		ExportedAt:         time.Now().UTC().Format(time.RFC3339),
		RedactionConfirmed: true,
		Nodes: []ucas.Node{
			{
				ClientID:    "n1",
				BranchLabel: "main",
				Role:        "user",
				Content:     rootContent,
			},
			{
				ClientID:       "n2",
				ParentClientID: spec02StrPtr("n1"),
				BranchLabel:    "main",
				Role:           "assistant",
				Content:        assistantContent,
				ModelName:      spec02StrPtr("deepseek-chat"),
			},
			{
				ClientID:       "n3",
				ParentClientID: spec02StrPtr("n2"),
				BranchLabel:    "main",
				Role:           "user",
				Content:        lastUserContent,
			},
		},
	}

	resp, env = spec02Request(t, client, http.MethodPost, server.URL+"/api/v1/import/ucas", doc, tokenCookie)
	if resp.StatusCode != http.StatusOK || env.Code != httpx.CodeOK {
		t.Fatalf("import #1: status=%d code=%d message=%q data=%s", resp.StatusCode, env.Code, env.Message, string(env.Data))
	}

	var imported struct {
		ProjectID string `json:"project_id"`
		Slug      string `json:"slug"`
	}
	if err := json.Unmarshal(env.Data, &imported); err != nil {
		t.Fatalf("decode import data: %v", err)
	}
	if !isUUID(imported.ProjectID) {
		t.Fatalf("imported project_id = %q, want uuid", imported.ProjectID)
	}
	if strings.TrimSpace(imported.Slug) == "" {
		t.Error("imported slug is empty")
	}

	// SQL assertion: exactly 1 project, private, pending audit.
	var projectCount int
	if err := rawPool.QueryRow(ctx,
		`SELECT COUNT(*) FROM projects WHERE owner_id = $1::uuid`, userID,
	).Scan(&projectCount); err != nil {
		t.Fatalf("count projects: %v", err)
	}
	if projectCount != 1 {
		t.Errorf("projects count = %d, want 1", projectCount)
	}

	var visibility, auditStatus, defaultNodeID string
	if err := rawPool.QueryRow(ctx,
		`SELECT visibility, audit_status, COALESCE(default_node_id::text, '')
		 FROM projects
		 WHERE id = $1::uuid AND owner_id = $2::uuid`,
		imported.ProjectID, userID,
	).Scan(&visibility, &auditStatus, &defaultNodeID); err != nil {
		t.Fatalf("load project %s: %v", imported.ProjectID, err)
	}
	if visibility != "private" {
		t.Errorf("project visibility = %q, want private", visibility)
	}
	if auditStatus != "pending" {
		t.Errorf("project audit_status = %q, want pending", auditStatus)
	}

	// SQL assertion: exactly 3 conversation nodes with a complete parent_id chain.
	type nodeRow struct {
		id         string
		parentID   string
		role       string
		content    string
		artifactID string
	}
	nodeRows := make([]nodeRow, 0, 3)
	rows, err := rawPool.Query(ctx,
		`SELECT id::text, COALESCE(parent_id::text, ''), role, content, COALESCE(artifact_id::text, '')
		 FROM conversation_nodes
		 WHERE project_id = $1::uuid`,
		imported.ProjectID,
	)
	if err != nil {
		t.Fatalf("query conversation_nodes: %v", err)
	}
	for rows.Next() {
		var r nodeRow
		if err := rows.Scan(&r.id, &r.parentID, &r.role, &r.content, &r.artifactID); err != nil {
			rows.Close()
			t.Fatalf("scan conversation node: %v", err)
		}
		nodeRows = append(nodeRows, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		t.Fatalf("iterate conversation nodes: %v", err)
	}
	rows.Close()
	if len(nodeRows) != 3 {
		t.Fatalf("conversation_nodes count = %d, want 3", len(nodeRows))
	}

	var rootNode, assistantNode, lastNode nodeRow
	for _, n := range nodeRows {
		switch {
		case n.role == "assistant":
			assistantNode = n
		case n.content == rootContent:
			rootNode = n
		case n.content == lastUserContent:
			lastNode = n
		}
	}
	if rootNode.id == "" || assistantNode.id == "" || lastNode.id == "" {
		t.Fatalf("failed to identify nodes: %+v", nodeRows)
	}
	if rootNode.parentID != "" {
		t.Errorf("root node parent_id = %q, want empty", rootNode.parentID)
	}
	if assistantNode.parentID != rootNode.id {
		t.Errorf("assistant parent_id = %q, want root %q", assistantNode.parentID, rootNode.id)
	}
	if lastNode.parentID != assistantNode.id {
		t.Errorf("last node parent_id = %q, want assistant %q", lastNode.parentID, assistantNode.id)
	}
	if defaultNodeID != assistantNode.id {
		t.Errorf("default_node_id = %q, want assistant with artifact %q", defaultNodeID, assistantNode.id)
	}

	// SQL assertion: exactly 1 HTML artifact extracted from the fenced block.
	type artifactRow struct {
		id         string
		kind       string
		sourceCode string
	}
	artifacts := make([]artifactRow, 0, 2)
	artRows, err := rawPool.Query(ctx,
		`SELECT id::text, artifact_type, COALESCE(source_code, '')
		 FROM artifacts
		 WHERE project_id = $1::uuid`,
		imported.ProjectID,
	)
	if err != nil {
		t.Fatalf("query artifacts: %v", err)
	}
	for artRows.Next() {
		var a artifactRow
		if err := artRows.Scan(&a.id, &a.kind, &a.sourceCode); err != nil {
			artRows.Close()
			t.Fatalf("scan artifact: %v", err)
		}
		artifacts = append(artifacts, a)
	}
	if err := artRows.Err(); err != nil {
		artRows.Close()
		t.Fatalf("iterate artifacts: %v", err)
	}
	artRows.Close()
	if len(artifacts) != 1 {
		t.Fatalf("artifacts count = %d, want 1", len(artifacts))
	}
	if artifacts[0].kind != "html" {
		t.Errorf("artifact_type = %q, want html", artifacts[0].kind)
	}
	if !strings.Contains(artifacts[0].sourceCode, "<!DOCTYPE html>") || !strings.Contains(artifacts[0].sourceCode, "<canvas") {
		t.Errorf("extracted HTML artifact does not contain the complete document: %q", artifacts[0].sourceCode)
	}
	if assistantNode.artifactID != artifacts[0].id {
		t.Errorf("assistant artifact_id = %q, want %q", assistantNode.artifactID, artifacts[0].id)
	}

	// 3. Import a second private project whose runtime-concatenated key stays unmasked,
	// then verify the public visibility gate rejects it with 40002 and leaves DB unchanged.
	fakeKey := "sk-" + "1234567890abcdef1234567890"
	secretDoc := ucas.Document{
		SchemaVersion:      "1.0",
		SourcePlatform:     "claude",
		Title:              "Spec02 未脱敏密钥项目",
		Category:           "html_app",
		ExportedAt:         time.Now().UTC().Format(time.RFC3339),
		RedactionConfirmed: true,
		Nodes: []ucas.Node{
			{
				ClientID:    "n1",
				BranchLabel: "main",
				Role:        "user",
				Content:     "调试令牌：" + fakeKey,
			},
		},
	}

	resp, env = spec02Request(t, client, http.MethodPost, server.URL+"/api/v1/import/ucas", secretDoc, tokenCookie)
	if resp.StatusCode != http.StatusOK || env.Code != httpx.CodeOK {
		t.Fatalf("import #2: status=%d code=%d message=%q data=%s", resp.StatusCode, env.Code, env.Message, string(env.Data))
	}
	var importedSecret struct {
		ProjectID string `json:"project_id"`
	}
	if err := json.Unmarshal(env.Data, &importedSecret); err != nil {
		t.Fatalf("decode import #2 data: %v", err)
	}
	if !isUUID(importedSecret.ProjectID) || importedSecret.ProjectID == imported.ProjectID {
		t.Fatalf("import #2 project_id = %q, want a new uuid", importedSecret.ProjectID)
	}

	if err := rawPool.QueryRow(ctx,
		`SELECT COUNT(*) FROM projects WHERE owner_id = $1::uuid`, userID,
	).Scan(&projectCount); err != nil {
		t.Fatalf("count projects after import #2: %v", err)
	}
	if projectCount != 2 {
		t.Errorf("projects count after import #2 = %d, want 2", projectCount)
	}

	resp, env = spec02Request(t, client, http.MethodPatch,
		server.URL+"/api/v1/projects/"+importedSecret.ProjectID+"/visibility",
		map[string]string{"visibility": "public"},
		tokenCookie,
	)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("publish status = %d, want 400", resp.StatusCode)
	}
	if env.Code != httpx.CodeHighRiskSecret {
		t.Fatalf("publish code = %d, want %d", env.Code, httpx.CodeHighRiskSecret)
	}
	if strings.Contains(env.Message, fakeKey) || strings.Contains(string(env.Data), fakeKey) {
		t.Error("publish rejection response leaked the raw secret")
	}

	var visibilityAfter, auditAfter string
	if err := rawPool.QueryRow(ctx,
		`SELECT visibility, audit_status FROM projects WHERE id = $1::uuid`, importedSecret.ProjectID,
	).Scan(&visibilityAfter, &auditAfter); err != nil {
		t.Fatalf("load project after publish attempt: %v", err)
	}
	if visibilityAfter != "private" {
		t.Errorf("visibility after rejected publish = %q, want private", visibilityAfter)
	}
	if auditAfter != "pending" {
		t.Errorf("audit_status after rejected publish = %q, want pending", auditAfter)
	}
}

func spec02NewServer(pool *db.Pool, cfg config.Config) *httptest.Server {
	authHandler := auth.NewHandler(pool, cfg)
	importHandler := NewImportHandler(pool)
	visibilityHandler := NewVisibilityHandler(pool, cfg)
	requireAuth := auth.RequireAuth([]byte(cfg.JWTSecret))

	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/auth/register", authHandler.Register)
	mux.HandleFunc("POST /api/v1/auth/login", authHandler.Login)
	mux.Handle("POST /api/v1/import/ucas", requireAuth(http.HandlerFunc(importHandler.Import)))
	mux.Handle("PATCH /api/v1/projects/{id}/visibility", requireAuth(http.HandlerFunc(visibilityHandler.Update)))

	root := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(httpx.WithRequestID(r.Context(), "req_spec02_it"))
		mux.ServeHTTP(w, r)
	})
	return httptest.NewServer(root)
}

func spec02Request(t *testing.T, client *http.Client, method, target string, payload any, cookie *http.Cookie) (*http.Response, spec02Envelope) {
	t.Helper()
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal request: %v", err)
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, target, body)
	if err != nil {
		t.Fatalf("new request %s %s: %v", method, target, err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, target, err)
	}
	defer resp.Body.Close()
	rawResp, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	var env spec02Envelope
	if len(bytes.TrimSpace(rawResp)) > 0 {
		if err := json.Unmarshal(rawResp, &env); err != nil {
			t.Fatalf("decode response (status=%d): %v body=%s", resp.StatusCode, err, string(rawResp))
		}
	}
	return resp, env
}

func spec02FindCookie(resp *http.Response, name string) *http.Cookie {
	for _, c := range resp.Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func spec02EnsureSchema(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	var hasUsers bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('public.users') IS NOT NULL`).Scan(&hasUsers); err != nil {
		t.Fatalf("check schema: %v", err)
	}
	if !hasUsers {
		for _, name := range []string{"0001_init.sql", "0002_auth_password.sql"} {
			migrationPath := filepath.Join("..", "..", "migrations", name)
			sqlBytes, err := os.ReadFile(migrationPath)
			if err != nil {
				t.Fatalf("read migration %s: %v", migrationPath, err)
			}
			if _, err := pool.Exec(ctx, string(sqlBytes)); err != nil {
				t.Fatalf("apply migration %s: %v", name, err)
			}
		}
		return
	}
	if _, err := pool.Exec(ctx, `ALTER TABLE users ADD COLUMN IF NOT EXISTS password_hash VARCHAR(255)`); err != nil {
		t.Fatalf("ensure password_hash column: %v", err)
	}
}

func spec02CleanupUsersByEmail(t *testing.T, ctx context.Context, pool *pgxpool.Pool, pattern string) {
	t.Helper()
	rows, err := pool.Query(ctx, `SELECT id::text FROM users WHERE email LIKE $1`, pattern)
	if err != nil {
		t.Fatalf("query stale spec02 users: %v", err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			t.Fatalf("scan stale spec02 user: %v", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		t.Fatalf("iterate stale spec02 users: %v", err)
	}
	rows.Close()
	for _, id := range ids {
		spec02DeleteUser(t, ctx, pool, id)
	}
}

func spec02DeleteUser(t *testing.T, ctx context.Context, pool *pgxpool.Pool, userID string) {
	t.Helper()
	if !isUUID(userID) {
		return
	}
	if _, err := pool.Exec(ctx, `DELETE FROM projects WHERE owner_id = $1::uuid`, userID); err != nil {
		t.Errorf("cleanup projects for %s: %v", userID, err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM credit_ledger WHERE user_id = $1::uuid`, userID); err != nil {
		t.Errorf("cleanup credit_ledger for %s: %v", userID, err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM users WHERE id = $1::uuid`, userID); err != nil {
		t.Errorf("cleanup user %s: %v", userID, err)
	}
}

func spec02StrPtr(s string) *string {
	return &s
}
