package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"forkcraft/backend/internal/auth"
	"forkcraft/backend/internal/config"
	"forkcraft/backend/internal/httpx"
	"forkcraft/backend/internal/repo"
	"forkcraft/backend/internal/sandbox"
)

const (
	publicTestOwnerID    = "44444444-4444-4444-8444-444444444444"
	publicTestOtherID    = "55555555-5555-4555-8555-555555555555"
	publicTestArtifactA  = "66666666-6666-4666-8666-666666666666"
	publicTestArtifactB  = "77777777-7777-4777-8777-777777777777"
	publicTestJWTSecret  = "public-handler-test-jwt-secret-0123456789"
	publicTestSandSecret = "public-handler-test-sandbox-secret-0123456789"
	publicTestSandOrigin = "https://sandbox.example.test"
)

type fakePublicStore struct {
	exploreResult *repo.ExploreResult
	exploreErr    error
	lastFilter    repo.ExploreFilter
	detailResult  *repo.ProjectDetail
	detailErr     error
	lastSlug      string
}

func (f *fakePublicStore) ListExplore(_ context.Context, filter repo.ExploreFilter) (*repo.ExploreResult, error) {
	f.lastFilter = filter
	return f.exploreResult, f.exploreErr
}

func (f *fakePublicStore) GetProjectBySlug(_ context.Context, slug string) (*repo.ProjectDetail, error) {
	f.lastSlug = slug
	return f.detailResult, f.detailErr
}

func publicTestConfig() config.Config {
	return config.Config{
		JWTSecret:     publicTestJWTSecret,
		SandboxSecret: publicTestSandSecret,
		SandboxOrigin: publicTestSandOrigin,
		AppEnv:        config.EnvDevelopment,
	}
}

func sampleDetail(visibility string) *repo.ProjectDetail {
	now := time.Now().UTC()
	return &repo.ProjectDetail{
		ID:            "88888888-8888-4888-8888-888888888888",
		OwnerID:       publicTestOwnerID,
		OwnerNickname: "Demo Creator",
		Slug:          "demo-work",
		Title:         "Demo Work",
		Summary:       "demo summary",
		Category:      "html_app",
		Visibility:    visibility,
		AuditStatus:   "approved",
		IsVerified:    true,
		ViewCount:     10,
		ForkCount:     2,
		DefaultNodeID: "node-2",
		CreatedAt:     now,
		UpdatedAt:     now,
		ConversationNodes: []repo.ProjectNode{
			{ID: "node-1", Role: "user", Content: "make a page", CreatedAt: now},
			{ID: "node-2", Role: "assistant", Content: "done", ModelName: "deepseek-v3", ModelFilingNo: "FILING-001", ArtifactID: publicTestArtifactA, CreatedAt: now.Add(time.Second)},
		},
		Artifacts: []repo.ProjectArtifact{
			{ID: publicTestArtifactA, ArtifactType: "html", Title: "v1", SourceCode: "<html></html>", SafetyChecked: true, CreatedAt: now},
			{ID: publicTestArtifactB, ArtifactType: "html", Title: "v2", SourceCode: "<html>2</html>", SafetyChecked: false, CreatedAt: now.Add(time.Second)},
		},
		ModelFilings: []repo.ModelFiling{
			{ModelName: "deepseek-v3", ModelFilingNo: "FILING-001", Provider: "siliconflow"},
		},
	}
}

type publicDetailEnvelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func decodePublicDetail(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var env publicDetailEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode envelope: %v (body=%s)", err, rec.Body.String())
	}
	if env.Data == nil {
		return nil
	}
	var data map[string]any
	if err := json.Unmarshal(env.Data, &data); err != nil {
		t.Fatalf("decode data: %v", err)
	}
	return data
}

func TestPublicExploreReturnsEnvelopeAndParsesFilters(t *testing.T) {
	store := &fakePublicStore{
		exploreResult: &repo.ExploreResult{
			Items: []repo.ExploreItem{{
				ID:             "id-1",
				Slug:           "slug-1",
				Title:          "Title 1",
				Summary:        "Summary",
				Category:       "html_app",
				IsVerified:     true,
				PrimaryModel:   "deepseek-v3",
				PrimaryCostCNY: 0.015,
				HasHTML:        true,
				HasCompare:     true,
				Excerpt:        "prompt excerpt",
			}},
			Total:    1,
			Page:     2,
			PageSize: 12,
		},
	}
	h := NewPublicHandlerWithStore(store, publicTestConfig())
	req := httptest.NewRequest(http.MethodGet, "/api/v1/public/explore?category=html_app&model=deepseek&q=solar&sort=hot&page=2", nil)
	req = req.WithContext(httpx.WithRequestID(req.Context(), testRequestID))
	rec := httptest.NewRecorder()
	h.Explore(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	env := decodeEnvelope(t, rec)
	if env.Code != httpx.CodeOK {
		t.Fatalf("code = %d, want 0", env.Code)
	}
	if store.lastFilter.Category != "html_app" || store.lastFilter.Model != "deepseek" ||
		store.lastFilter.Query != "solar" || store.lastFilter.Sort != "hot" || store.lastFilter.Page != 2 ||
		store.lastFilter.PageSize != 12 {
		t.Errorf("filter = %+v", store.lastFilter)
	}
	var payload struct {
		Items    []map[string]any `json:"items"`
		Total    int              `json:"total"`
		Page     int              `json:"page"`
		PageSize int              `json:"page_size"`
	}
	if err := json.Unmarshal(env.Data, &payload); err != nil {
		t.Fatalf("decode explore data: %v", err)
	}
	if payload.Total != 1 || payload.Page != 2 || payload.PageSize != 12 || len(payload.Items) != 1 {
		t.Errorf("payload = %+v", payload)
	}
	if payload.Items[0]["primary_model"] != "deepseek-v3" {
		t.Errorf("primary_model = %v", payload.Items[0]["primary_model"])
	}
}

func TestPublicExplorePaginationDefaultsAndClamps(t *testing.T) {
	cases := []struct {
		name         string
		query        string
		wantPage     int
		wantPageSize int
	}{
		{name: "defaults", query: "", wantPage: 1, wantPageSize: 12},
		{name: "explicit values", query: "page=3&page_size=24", wantPage: 3, wantPageSize: 24},
		{name: "clamps oversized page_size", query: "page=2&page_size=999", wantPage: 2, wantPageSize: 48},
		{name: "invalid non-positive values", query: "page=0&page_size=0", wantPage: 1, wantPageSize: 12},
		{name: "negative values", query: "page=-4&page_size=-1", wantPage: 1, wantPageSize: 12},
		{name: "non numeric values", query: "page=abc&page_size=xyz", wantPage: 1, wantPageSize: 12},
		{name: "minimum page size", query: "page=1&page_size=1", wantPage: 1, wantPageSize: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakePublicStore{exploreResult: &repo.ExploreResult{Items: []repo.ExploreItem{}}}
			h := NewPublicHandlerWithStore(store, publicTestConfig())
			req := httptest.NewRequest(http.MethodGet, "/api/v1/public/explore?"+tc.query, nil)
			req = req.WithContext(httpx.WithRequestID(req.Context(), testRequestID))
			rec := httptest.NewRecorder()
			h.Explore(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			if store.lastFilter.Page != tc.wantPage || store.lastFilter.PageSize != tc.wantPageSize {
				t.Errorf("filter page = %d, page_size = %d; want %d, %d",
					store.lastFilter.Page, store.lastFilter.PageSize, tc.wantPage, tc.wantPageSize)
			}
		})
	}
}

func TestPublicExploreRejectsInvalidCategory(t *testing.T) {
	h := NewPublicHandlerWithStore(&fakePublicStore{}, publicTestConfig())
	req := httptest.NewRequest(http.MethodGet, "/api/v1/public/explore?category=bad", nil)
	rec := httptest.NewRecorder()
	h.Explore(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if env := decodeEnvelope(t, rec); env.Code != httpx.CodeBadRequest {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeBadRequest)
	}
}

func TestPublicExploreNoDatabaseReturnsInternal(t *testing.T) {
	h := NewPublicHandler(nil, publicTestConfig())
	req := httptest.NewRequest(http.MethodGet, "/api/v1/public/explore", nil)
	rec := httptest.NewRecorder()
	h.Explore(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if env := decodeEnvelope(t, rec); env.Code != httpx.CodeInternal {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeInternal)
	}
}

func newDetailRequest(slug string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/public/projects/test", nil)
	req.SetPathValue("slug", slug)
	return req.WithContext(httpx.WithRequestID(req.Context(), testRequestID))
}

func addAuthCookie(req *http.Request, userID string) {
	token, err := auth.Sign([]byte(publicTestJWTSecret), userID, time.Hour, time.Now())
	if err != nil {
		panic(err)
	}
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
}

func TestPublicProjectPublicAllowsAndSignsUnchecked(t *testing.T) {
	store := &fakePublicStore{detailResult: sampleDetail(repo.VisibilityPublic)}
	h := NewPublicHandlerWithStore(store, publicTestConfig())
	rec := httptest.NewRecorder()
	h.ProjectDetail(rec, newDetailRequest("demo-work"))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	data := decodePublicDetail(t, rec)
	if data["is_owner"] != false {
		t.Errorf("is_owner = %v, want false", data["is_owner"])
	}
	if data["default_artifact_id"] != publicTestArtifactA {
		t.Errorf("default_artifact_id = %v, want %s", data["default_artifact_id"], publicTestArtifactA)
	}
	artifacts, ok := data["artifacts"].([]any)
	if !ok || len(artifacts) != 2 {
		t.Fatalf("artifacts = %v", data["artifacts"])
	}

	first := artifacts[0].(map[string]any)
	firstURL, _ := first["sandbox_url"].(string)
	if want := publicTestSandOrigin + "/render/" + publicTestArtifactA; firstURL != want {
		t.Errorf("checked artifact url = %q, want %q", firstURL, want)
	}

	second := artifacts[1].(map[string]any)
	secondURL, _ := second["sandbox_url"].(string)
	u, err := url.Parse(secondURL)
	if err != nil {
		t.Fatalf("parse sandbox_url: %v", err)
	}
	token := u.Query().Get("t")
	expStr := u.Query().Get("exp")
	if token == "" || expStr == "" {
		t.Fatalf("unchecked artifact url missing token: %q", secondURL)
	}
	exp, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil {
		t.Fatalf("parse exp: %v", err)
	}
	if !sandbox.VerifyArtifactToken(publicTestSandSecret, publicTestArtifactB, token, exp, time.Now()) {
		t.Error("sandbox_url signature does not verify")
	}
	if exp <= time.Now().Unix() || exp > time.Now().Add(time.Hour+time.Minute).Unix() {
		t.Errorf("exp = %d, want within 1 hour", exp)
	}

	nodes, ok := data["nodes"].([]any)
	if !ok || len(nodes) != 2 {
		t.Fatalf("nodes = %v", data["nodes"])
	}
	convNodes, ok := data["conversation_nodes"].([]any)
	if !ok || len(convNodes) != 2 {
		t.Fatalf("conversation_nodes = %v", data["conversation_nodes"])
	}
	filings, ok := data["model_filings"].([]any)
	if !ok || len(filings) != 1 {
		t.Fatalf("model_filings = %v", data["model_filings"])
	}
	filing := filings[0].(map[string]any)
	if filing["model_name"] != "deepseek-v3" || filing["model_filing_no"] != "FILING-001" {
		t.Errorf("filing = %v", filing)
	}
	if _, exists := filing["provider"]; exists {
		t.Errorf("model_filings should only expose model_name/model_filing_no, got %v", filing)
	}
}

func TestPublicProjectPrivateHiddenWithoutOwnerCookie(t *testing.T) {
	store := &fakePublicStore{detailResult: sampleDetail(repo.VisibilityPrivate)}
	h := NewPublicHandlerWithStore(store, publicTestConfig())
	rec := httptest.NewRecorder()
	h.ProjectDetail(rec, newDetailRequest("demo-work"))

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	env := decodeEnvelope(t, rec)
	if env.Code != httpx.CodeNotFound {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeNotFound)
	}
	if strings.Contains(rec.Body.String(), "Demo Work") {
		t.Error("private project leaked metadata")
	}
}

func TestPublicProjectPrivateHiddenForOtherUser(t *testing.T) {
	store := &fakePublicStore{detailResult: sampleDetail(repo.VisibilityPrivate)}
	h := NewPublicHandlerWithStore(store, publicTestConfig())
	req := newDetailRequest("demo-work")
	addAuthCookie(req, publicTestOtherID)
	rec := httptest.NewRecorder()
	h.ProjectDetail(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	if env := decodeEnvelope(t, rec); env.Code != httpx.CodeNotFound {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeNotFound)
	}
}

func TestPublicProjectPrivateVisibleToOwnerWithSignedURLs(t *testing.T) {
	store := &fakePublicStore{detailResult: sampleDetail(repo.VisibilityPrivate)}
	h := NewPublicHandlerWithStore(store, publicTestConfig())
	req := newDetailRequest("demo-work")
	addAuthCookie(req, publicTestOwnerID)
	rec := httptest.NewRecorder()
	h.ProjectDetail(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	data := decodePublicDetail(t, rec)
	if data["is_owner"] != true {
		t.Errorf("is_owner = %v, want true", data["is_owner"])
	}
	artifacts := data["artifacts"].([]any)
	for _, raw := range artifacts {
		art := raw.(map[string]any)
		artURL := art["sandbox_url"].(string)
		u, err := url.Parse(artURL)
		if err != nil {
			t.Fatalf("parse artifact url: %v", err)
		}
		token := u.Query().Get("t")
		expStr := u.Query().Get("exp")
		exp, err := strconv.ParseInt(expStr, 10, 64)
		if err != nil || token == "" {
			t.Fatalf("private artifact missing signed query: %q", artURL)
		}
		if !sandbox.VerifyArtifactToken(publicTestSandSecret, art["id"].(string), token, exp, time.Now()) {
			t.Errorf("invalid signature for %s", art["id"])
		}
	}
}

func TestPublicProjectUnlistedVisibleWithoutCookie(t *testing.T) {
	store := &fakePublicStore{detailResult: sampleDetail(repo.VisibilityUnlisted)}
	h := NewPublicHandlerWithStore(store, publicTestConfig())
	rec := httptest.NewRecorder()
	h.ProjectDetail(rec, newDetailRequest("demo-work"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}

func TestPublicProjectNotFoundAndInvalidSlug(t *testing.T) {
	store := &fakePublicStore{detailErr: repo.ErrNotFound}
	h := NewPublicHandlerWithStore(store, publicTestConfig())

	rec := httptest.NewRecorder()
	h.ProjectDetail(rec, newDetailRequest("missing-slug"))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	if env := decodeEnvelope(t, rec); env.Code != httpx.CodeNotFound {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeNotFound)
	}

	rec = httptest.NewRecorder()
	h.ProjectDetail(rec, newDetailRequest("bad slug!"))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("invalid slug status = %d, want 404", rec.Code)
	}
}

func TestPublicProjectNoDatabaseReturnsInternal(t *testing.T) {
	h := NewPublicHandler(nil, publicTestConfig())
	rec := httptest.NewRecorder()
	h.ProjectDetail(rec, newDetailRequest("demo-work"))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if env := decodeEnvelope(t, rec); env.Code != httpx.CodeInternal {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeInternal)
	}
}

func TestPublicExploreParsesTagFilter(t *testing.T) {
	store := &fakePublicStore{exploreResult: &repo.ExploreResult{Items: []repo.ExploreItem{}}}
	h := NewPublicHandlerWithStore(store, publicTestConfig())
	req := httptest.NewRequest(http.MethodGet, "/api/v1/public/explore?tag=%20%233D%E7%BD%91%E9%A1%B5%20", nil)
	req = req.WithContext(httpx.WithRequestID(req.Context(), testRequestID))
	rec := httptest.NewRecorder()
	h.Explore(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if store.lastFilter.Tag != "3D网页" {
		t.Errorf("tag filter = %q, want %q", store.lastFilter.Tag, "3D网页")
	}
}

func TestPublicProjectExposesTags(t *testing.T) {
	detail := sampleDetail(repo.VisibilityPublic)
	detail.Tags = []string{"AI", "看板"}
	store := &fakePublicStore{detailResult: detail}
	h := NewPublicHandlerWithStore(store, publicTestConfig())
	rec := httptest.NewRecorder()
	h.ProjectDetail(rec, newDetailRequest("demo-work"))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	data := decodePublicDetail(t, rec)
	tags, ok := data["tags"].([]any)
	if !ok || len(tags) != 2 || tags[0] != "AI" || tags[1] != "看板" {
		t.Errorf("tags = %v", data["tags"])
	}
}

func TestPublicProjectExposesOwnerFieldsWithoutEmail(t *testing.T) {
	store := &fakePublicStore{detailResult: sampleDetail(repo.VisibilityPublic)}
	h := NewPublicHandlerWithStore(store, publicTestConfig())
	rec := httptest.NewRecorder()
	h.ProjectDetail(rec, newDetailRequest("demo-work"))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	data := decodePublicDetail(t, rec)
	if data["owner_id"] != publicTestOwnerID {
		t.Errorf("owner_id = %v, want %s", data["owner_id"], publicTestOwnerID)
	}
	if data["owner_nickname"] != "Demo Creator" {
		t.Errorf("owner_nickname = %v, want Demo Creator", data["owner_nickname"])
	}
	if _, exists := data["email"]; exists {
		t.Errorf("response must not expose email field: %v", data)
	}
	if strings.Contains(rec.Body.String(), `"email"`) {
		t.Errorf("response body must not contain email key: %s", rec.Body.String())
	}
}

type fakeViewCountStore struct {
	*fakePublicStore
	incrementedIDs []string
	incrementErr   error
}

func (f *fakeViewCountStore) IncrementProjectViews(_ context.Context, projectID string) error {
	if f.incrementErr != nil {
		return f.incrementErr
	}
	f.incrementedIDs = append(f.incrementedIDs, projectID)
	return nil
}

func viewTestRequest(ip string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/public/projects/demo-work", nil)
	if ip != "" {
		req.Header.Set("X-Real-IP", ip)
	}
	return req
}

func TestShouldCountViewDeduplicatesWithinFiveMinutes(t *testing.T) {
	h := NewPublicHandlerWithStore(&fakePublicStore{}, publicTestConfig())
	now := time.Now()
	h.nowFunc = func() time.Time { return now }
	req := viewTestRequest("203.0.113.7")

	if !h.shouldCountView("proj-1", req) {
		t.Fatal("first view must count")
	}
	if h.shouldCountView("proj-1", req) {
		t.Fatal("same (project, IP) within 5 minutes must be deduplicated")
	}
	if !h.shouldCountView("proj-2", req) {
		t.Fatal("same IP on a different project must count")
	}

	now = now.Add(4*time.Minute + 59*time.Second)
	if h.shouldCountView("proj-1", req) {
		t.Fatal("view at 4m59s must still be deduplicated")
	}
	now = now.Add(2 * time.Second)
	if !h.shouldCountView("proj-1", req) {
		t.Fatal("view after 5 minutes must count again")
	}
}

func TestShouldCountViewDifferentIPsBothCount(t *testing.T) {
	h := NewPublicHandlerWithStore(&fakePublicStore{}, publicTestConfig())
	if !h.shouldCountView("proj-1", viewTestRequest("203.0.113.1")) {
		t.Fatal("first IP must count")
	}
	if !h.shouldCountView("proj-1", viewTestRequest("203.0.113.2")) {
		t.Fatal("second IP must count")
	}
	if h.shouldCountView("proj-1", viewTestRequest("203.0.113.1")) {
		t.Fatal("repeat of first IP must be deduplicated")
	}
}

func TestShouldCountViewIPSourceFallbacks(t *testing.T) {
	h := NewPublicHandlerWithStore(&fakePublicStore{}, publicTestConfig())

	xff := viewTestRequest("")
	xff.Header.Set("X-Forwarded-For", "198.51.100.9, 10.0.0.1")
	if !h.shouldCountView("proj-1", xff) {
		t.Fatal("X-Forwarded-For first hop must count")
	}
	if h.shouldCountView("proj-1", xff) {
		t.Fatal("same X-Forwarded-For client must be deduplicated")
	}

	realIP := viewTestRequest("198.51.100.9")
	if h.shouldCountView("proj-1", realIP) {
		t.Fatal("X-Real-IP must share the dedup key with the same X-Forwarded-For client")
	}

	remote := httptest.NewRequest(http.MethodGet, "/api/v1/public/projects/demo-work", nil)
	remote.RemoteAddr = "192.0.2.55:4711"
	if !h.shouldCountView("proj-1", remote) {
		t.Fatal("RemoteAddr fallback must count")
	}
	if h.shouldCountView("proj-1", remote) {
		t.Fatal("same RemoteAddr host must be deduplicated regardless of port")
	}
}

func TestShouldCountViewTruncatesIPTo64Bytes(t *testing.T) {
	h := NewPublicHandlerWithStore(&fakePublicStore{}, publicTestConfig())
	prefix := strings.Repeat("a", 64)
	if !h.shouldCountView("proj-1", viewTestRequest(prefix+"1")) {
		t.Fatal("first long IP must count")
	}
	if h.shouldCountView("proj-1", viewTestRequest(prefix+"2")) {
		t.Fatal("IPs sharing the first 64 bytes must collide after truncation")
	}
	if !h.shouldCountView("proj-1", viewTestRequest(strings.Repeat("b", 64)+"1")) {
		t.Fatal("IP differing within the first 64 bytes must count")
	}
	for key := range h.viewSeen {
		if len(key) > len("proj-1|")+64 {
			t.Fatalf("dedup key %q exceeds 64-byte IP cap", key)
		}
	}
}

func TestShouldCountViewHardCapUnderFlood(t *testing.T) {
	h := NewPublicHandlerWithStore(&fakePublicStore{}, publicTestConfig())
	now := time.Now()
	h.nowFunc = func() time.Time { return now }

	for i := 0; i < 8192; i++ {
		h.viewSeen[fmt.Sprintf("flood-%d", i)] = now
	}
	if h.shouldCountView("proj-1", viewTestRequest("203.0.113.99")) {
		t.Fatal("fresh IP beyond the 8192 hard cap must be rejected")
	}
	if len(h.viewSeen) != 8192 {
		t.Fatalf("map size = %d, want capped at 8192", len(h.viewSeen))
	}
}

func TestShouldCountViewSweepsExpiredEntriesAtCapacity(t *testing.T) {
	h := NewPublicHandlerWithStore(&fakePublicStore{}, publicTestConfig())
	now := time.Now()
	h.nowFunc = func() time.Time { return now }

	stale := now.Add(-10 * time.Minute)
	for i := 0; i < 8192; i++ {
		h.viewSeen[fmt.Sprintf("stale-%d", i)] = stale
	}
	if !h.shouldCountView("proj-1", viewTestRequest("203.0.113.99")) {
		t.Fatal("expired entries must be swept so a fresh view counts")
	}
	if len(h.viewSeen) != 1 {
		t.Fatalf("map size = %d, want 1 after sweep", len(h.viewSeen))
	}
}

func TestProjectDetailIncrementsPublicViewCountOnce(t *testing.T) {
	store := &fakeViewCountStore{fakePublicStore: &fakePublicStore{detailResult: sampleDetail(repo.VisibilityPublic)}}
	h := NewPublicHandlerWithStore(store, publicTestConfig())

	rec := httptest.NewRecorder()
	h.ProjectDetail(rec, newDetailRequest("demo-work"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	data := decodePublicDetail(t, rec)
	if data["view_count"] != float64(11) {
		t.Errorf("view_count = %v, want 11 after one increment", data["view_count"])
	}
	if len(store.incrementedIDs) != 1 || store.incrementedIDs[0] != store.detailResult.ID {
		t.Fatalf("incrementedIDs = %v, want one call for %s", store.incrementedIDs, store.detailResult.ID)
	}

	rec = httptest.NewRecorder()
	h.ProjectDetail(rec, newDetailRequest("demo-work"))
	if rec.Code != http.StatusOK {
		t.Fatalf("second status = %d, want 200", rec.Code)
	}
	data = decodePublicDetail(t, rec)
	if data["view_count"] != float64(11) {
		t.Errorf("view_count = %v, want 11 (deduplicated repeat visit)", data["view_count"])
	}
	if len(store.incrementedIDs) != 1 {
		t.Fatalf("incrementedIDs = %v, want still one call after repeat visit", store.incrementedIDs)
	}
}

func TestProjectDetailDoesNotIncrementPrivateOrUnlistedViews(t *testing.T) {
	store := &fakeViewCountStore{fakePublicStore: &fakePublicStore{detailResult: sampleDetail(repo.VisibilityPrivate)}}
	h := NewPublicHandlerWithStore(store, publicTestConfig())
	req := newDetailRequest("demo-work")
	addAuthCookie(req, publicTestOwnerID)
	rec := httptest.NewRecorder()
	h.ProjectDetail(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("owner status = %d, want 200", rec.Code)
	}
	data := decodePublicDetail(t, rec)
	if data["view_count"] != float64(10) {
		t.Errorf("private view_count = %v, want unchanged 10", data["view_count"])
	}
	if len(store.incrementedIDs) != 0 {
		t.Fatalf("private project must not increment views, got %v", store.incrementedIDs)
	}

	store = &fakeViewCountStore{fakePublicStore: &fakePublicStore{detailResult: sampleDetail(repo.VisibilityUnlisted)}}
	h = NewPublicHandlerWithStore(store, publicTestConfig())
	rec = httptest.NewRecorder()
	h.ProjectDetail(rec, newDetailRequest("demo-work"))
	if rec.Code != http.StatusOK {
		t.Fatalf("unlisted status = %d, want 200", rec.Code)
	}
	if len(store.incrementedIDs) != 0 {
		t.Fatalf("unlisted project must not increment views, got %v", store.incrementedIDs)
	}
}

func TestProjectDetailIncrementErrorKeepsOriginalCount(t *testing.T) {
	store := &fakeViewCountStore{
		fakePublicStore: &fakePublicStore{detailResult: sampleDetail(repo.VisibilityPublic)},
		incrementErr:    errors.New("db down"),
	}
	h := NewPublicHandlerWithStore(store, publicTestConfig())
	rec := httptest.NewRecorder()
	h.ProjectDetail(rec, newDetailRequest("demo-work"))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 despite increment failure", rec.Code)
	}
	data := decodePublicDetail(t, rec)
	if data["view_count"] != float64(10) {
		t.Errorf("view_count = %v, want unchanged 10 on increment error", data["view_count"])
	}
}
