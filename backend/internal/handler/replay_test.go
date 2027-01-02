package handler

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"forkcraft/backend/internal/auth"
	"forkcraft/backend/internal/billing"
	"forkcraft/backend/internal/config"
	"forkcraft/backend/internal/httpx"
	"forkcraft/backend/internal/repo"
)

const (
	replayTestUserID    = "11111111-1111-4111-8111-111111111111"
	replayTestProjectID = "22222222-2222-4222-8222-222222222222"
	replayTestParentID  = "33333333-3333-4333-8333-333333333333"
	replayTestPrunedID  = "44444444-4444-4444-8444-444444444444"
	replayTestSandbox   = "https://sandbox.example.test"
	replayTestSecret    = "replay-handler-test-sandbox-secret-0123456789"
)

type storedArtifact struct {
	ProjectID    string
	ArtifactType string
	Title        string
	SourceCode   string
}

type replayStubStore struct {
	mu            sync.Mutex
	project       *repo.ProjectRecord
	chain         []repo.ChainNode
	lastPruned    []string
	userNodes     []repo.UserReplayNode
	assistantRecs []repo.AssistantReplayNode
	artifacts     []storedArtifact
	seq           int
}

func newReplayStubStore() *replayStubStore {
	return &replayStubStore{
		project: &repo.ProjectRecord{
			ID:       replayTestProjectID,
			OwnerID:  replayTestUserID,
			Category: "html_app",
		},
		chain: []repo.ChainNode{
			{ID: replayTestParentID, Role: "user", Content: "历史用户消息"},
		},
	}
}

func (s *replayStubStore) nextIDLocked() string {
	s.seq++
	return fmt.Sprintf("aaaaaaaa-aaaa-4aaa-8aaa-%012x", s.seq)
}

func (s *replayStubStore) GetProjectForOwner(_ context.Context, projectID, ownerID string) (*repo.ProjectRecord, error) {
	if s.project == nil || s.project.ID != projectID || s.project.OwnerID != ownerID {
		return nil, repo.ErrNotFound
	}
	return s.project, nil
}

func (s *replayStubStore) GetAncestorChain(_ context.Context, _, _ string, prunedNodeIDs []string) ([]repo.ChainNode, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastPruned = append([]string(nil), prunedNodeIDs...)
	return s.chain, nil
}

func (s *replayStubStore) InsertUserReplayNode(_ context.Context, in repo.UserReplayNode) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.userNodes = append(s.userNodes, in)
	return s.nextIDLocked(), nil
}

func (s *replayStubStore) GetUserCreditBalance(_ context.Context, _ string) (int, error) {
	return 200, nil
}

func (s *replayStubStore) InsertAssistantReplayNode(_ context.Context, in repo.AssistantReplayNode) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.assistantRecs = append(s.assistantRecs, in)
	return s.nextIDLocked(), nil
}

func (s *replayStubStore) InsertArtifact(_ context.Context, projectID, artifactType, title, sourceCode string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.artifacts = append(s.artifacts, storedArtifact{
		ProjectID:    projectID,
		ArtifactType: artifactType,
		Title:        title,
		SourceCode:   sourceCode,
	})
	return s.nextIDLocked(), nil
}

func replayTestConfig() config.Config {
	return config.Config{
		SandboxSecret: replayTestSecret,
		SandboxOrigin: replayTestSandbox,
		AppEnv:        config.EnvDevelopment,
	}
}

type parsedSSEEvent struct {
	Event string
	Data  map[string]any
}

func parseSSEFrames(t *testing.T, body string) []parsedSSEEvent {
	t.Helper()
	normalized := strings.ReplaceAll(body, "\r\n", "\n")
	blocks := strings.Split(normalized, "\n\n")
	events := make([]parsedSSEEvent, 0, len(blocks))
	for _, block := range blocks {
		block = strings.TrimSpace(block)
		if block == "" {
			continue
		}
		var evt parsedSSEEvent
		for _, line := range strings.Split(block, "\n") {
			switch {
			case strings.HasPrefix(line, "event:"):
				evt.Event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			case strings.HasPrefix(line, "data:"):
				raw := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
				if err := json.Unmarshal([]byte(raw), &evt.Data); err != nil {
					t.Fatalf("decode SSE data %q: %v", raw, err)
				}
			}
		}
		if evt.Event == "" {
			t.Fatalf("SSE frame missing event line: %q", block)
		}
		events = append(events, evt)
	}
	return events
}

func encodeBYOKConfig(t *testing.T, cfg map[string]map[string]string) string {
	t.Helper()
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal byok config: %v", err)
	}
	return base64.StdEncoding.EncodeToString(raw)
}

func newMockChatUpstream(t *testing.T, validKeys map[string]struct{}) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		key := strings.TrimPrefix(authHeader, "Bearer ")
		if _, ok := validKeys[key]; !ok {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"error":{"message":"invalid api key"}}`)
			return
		}

		var body struct {
			Stream        bool `json:"stream"`
			StreamOptions struct {
				IncludeUsage bool `json:"include_usage"`
			} `json:"stream_options"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("mock upstream decode request: %v", err)
		}
		if !body.Stream || !body.StreamOptions.IncludeUsage {
			t.Errorf("upstream request missing stream/stream_options: %+v", body)
		}

		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"先规划页面结构\"}}]}\n\n")
		flusher.Flush()
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"```html\\n<!DOCTYPE html><html><body>\"}}]}\n\n")
		flusher.Flush()
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hello</body></html>\\n```\"}}]}\n\n")
		flusher.Flush()
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":120,\"completion_tokens\":60}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
		flusher.Flush()
	}))
}

func TestReplayStreamThreeSlotsWithPartialFailure(t *testing.T) {
	goodKeyA := "sk-" + "byok-valid-a-" + "0123456789abcdef"
	goodKeyB := "sk-" + "byok-valid-b-" + "0123456789abcdef"
	badKey := "sk-" + "byok-WRONG-" + "deadbeefdeadbeef"

	upstream := newMockChatUpstream(t, map[string]struct{}{
		goodKeyA: {},
		goodKeyB: {},
	})
	defer upstream.Close()

	store := newReplayStubStore()
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	h := NewReplayHandlerWithStore(store, replayTestConfig())
	h.logger = logger

	reqPayload := replayRequest{
		ParentNodeID:  replayTestParentID,
		PrunedNodeIDs: []string{replayTestPrunedID},
		BranchLabel:   "compare-v2",
		UserPrompt:    "修改后的当前轮提示词",
		BillingMode:   "credits",
		Targets: []replayTarget{
			{SlotID: "slot_0", Provider: "byok", ModelName: "claude-sonnet-4"},
			{SlotID: "slot_1", Provider: "byok", ModelName: "gpt-4o-mini"},
			{SlotID: "slot_2", Provider: "byok", ModelName: "wrong-key-model"},
		},
	}
	rawBody, err := json.Marshal(reqPayload)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}

	byokHeader := encodeBYOKConfig(t, map[string]map[string]string{
		"slot_0": {"base_url": upstream.URL + "/v1", "api_key": goodKeyA},
		"slot_1": {"base_url": upstream.URL + "/v1", "api_key": goodKeyB},
		"slot_2": {"base_url": upstream.URL + "/v1", "api_key": badKey},
	})

	req := httptest.NewRequest(http.MethodPost,
		"/api/v1/projects/"+replayTestProjectID+"/replay/stream",
		bytes.NewReader(rawBody))
	req.SetPathValue("id", replayTestProjectID)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-BYOK-Config", byokHeader)
	ctx := auth.WithUserID(req.Context(), replayTestUserID)
	ctx = httpx.WithRequestID(ctx, "req_replay_test")
	req = req.WithContext(ctx)

	rec := httptest.NewRecorder()
	h.Replay(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "text/event-stream; charset=utf-8" {
		t.Errorf("Content-Type = %q", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("Cache-Control = %q", got)
	}
	if got := rec.Header().Get("Connection"); got != "keep-alive" {
		t.Errorf("Connection = %q", got)
	}
	if got := rec.Header().Get("X-Accel-Buffering"); got != "no" {
		t.Errorf("X-Accel-Buffering = %q", got)
	}

	events := parseSSEFrames(t, rec.Body.String())
	if len(events) < 8 {
		t.Fatalf("expected many SSE frames, got %d: %s", len(events), rec.Body.String())
	}
	if events[0].Event != "run_start" {
		t.Fatalf("first event = %q, want run_start", events[0].Event)
	}
	if events[0].Data["user_node_id"] == "" {
		t.Errorf("run_start missing user_node_id")
	}
	slots, _ := events[0].Data["slots"].([]any)
	if len(slots) != 3 {
		t.Errorf("run_start slots = %v, want 3", slots)
	}

	counts := map[string]map[string]int{}
	artifactURLs := map[string]string{}
	metrics := map[string]map[string]any{}
	errorsBySlot := map[string]map[string]any{}
	for _, evt := range events {
		if evt.Event == "run_start" || evt.Event == "all_done" {
			continue
		}
		slot, _ := evt.Data["slot_id"].(string)
		if counts[slot] == nil {
			counts[slot] = map[string]int{}
		}
		counts[slot][evt.Event]++
		switch evt.Event {
		case "artifact_extracted":
			if u, _ := evt.Data["sandbox_url"].(string); u != "" {
				artifactURLs[slot] = u
			}
		case "run_metrics":
			metrics[slot] = evt.Data
		case "run_error":
			errorsBySlot[slot] = evt.Data
		}
	}

	for _, slot := range []string{"slot_0", "slot_1"} {
		if counts[slot]["reasoning_delta"] < 1 {
			t.Errorf("%s missing reasoning_delta", slot)
		}
		if counts[slot]["content_delta"] < 1 {
			t.Errorf("%s missing content_delta", slot)
		}
		if counts[slot]["artifact_extracted"] != 1 {
			t.Errorf("%s artifact_extracted = %d, want 1", slot, counts[slot]["artifact_extracted"])
		}
		if !strings.Contains(artifactURLs[slot], "/render/") || !strings.Contains(artifactURLs[slot], "t=") {
			t.Errorf("%s sandbox_url = %q, want signed render URL", slot, artifactURLs[slot])
		}
		if counts[slot]["run_metrics"] != 1 {
			t.Errorf("%s run_metrics = %d, want 1", slot, counts[slot]["run_metrics"])
		}
		m := metrics[slot]
		if m == nil {
			t.Fatalf("%s missing run_metrics payload", slot)
		}
		if m["token_in"].(float64) != 120 || m["token_out"].(float64) != 60 {
			t.Errorf("%s tokens = (%v, %v), want (120, 60)", slot, m["token_in"], m["token_out"])
		}
		if id, _ := m["assistant_node_id"].(string); id == "" {
			t.Errorf("%s missing assistant_node_id", slot)
		}
		if filing, _ := m["model_filing_no"].(string); filing == "" {
			t.Errorf("%s missing model_filing_no", slot)
		}
		if counts[slot]["run_error"] != 0 {
			t.Errorf("%s unexpectedly emitted run_error", slot)
		}
	}

	if counts["slot_2"]["run_error"] != 1 {
		t.Errorf("slot_2 run_error = %d, want 1", counts["slot_2"]["run_error"])
	}
	if errorsBySlot["slot_2"]["code"] != "UPSTREAM_AUTH" {
		t.Errorf("slot_2 error code = %v, want UPSTREAM_AUTH", errorsBySlot["slot_2"]["code"])
	}
	if counts["slot_2"]["content_delta"] != 0 || counts["slot_2"]["run_metrics"] != 0 {
		t.Errorf("slot_2 should not emit content/metrics on failure: %v", counts["slot_2"])
	}

	last := events[len(events)-1]
	if last.Event != "all_done" {
		t.Fatalf("last event = %q, want all_done", last.Event)
	}
	completed := toStringSlice(last.Data["completed_slots"])
	failed := toStringSlice(last.Data["failed_slots"])
	if strings.Join(completed, ",") != "slot_0,slot_1" {
		t.Errorf("completed_slots = %v, want [slot_0 slot_1]", completed)
	}
	if strings.Join(failed, ",") != "slot_2" {
		t.Errorf("failed_slots = %v, want [slot_2]", failed)
	}

	store.mu.Lock()
	assistantCount := len(store.assistantRecs)
	artifactCount := len(store.artifacts)
	userCount := len(store.userNodes)
	lastPruned := append([]string(nil), store.lastPruned...)
	store.mu.Unlock()
	if userCount != 1 {
		t.Errorf("user nodes persisted = %d, want 1", userCount)
	}
	if assistantCount != 2 {
		t.Errorf("assistant nodes persisted = %d, want 2", assistantCount)
	}
	if artifactCount != 2 {
		t.Errorf("artifacts persisted = %d, want 2", artifactCount)
	}
	if len(lastPruned) != 1 || lastPruned[0] != replayTestPrunedID {
		t.Errorf("pruned_node_ids passed to CTE = %v", lastPruned)
	}

	fullBody := rec.Body.String()
	logText := logBuf.String()
	for name, secret := range map[string]string{
		"goodKeyA": goodKeyA,
		"goodKeyB": goodKeyB,
		"badKey":   badKey,
	} {
		if strings.Contains(fullBody, secret) {
			t.Errorf("response body leaked BYOK key %s", name)
		}
		if strings.Contains(logText, secret) {
			t.Errorf("log output leaked BYOK key %s", name)
		}
	}
}

func toStringSlice(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func TestReplayStreamClientCancelAbortsUpstreamWithin200ms(t *testing.T) {
	goodKey := "sk-" + "byok-cancel-" + "0123456789abcdef"
	upstreamCanceled := make(chan time.Time, 1)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher := w.(http.Flusher)
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"first chunk\"}}]}\n\n")
		flusher.Flush()
		<-r.Context().Done()
		select {
		case upstreamCanceled <- time.Now():
		default:
		}
	}))
	defer upstream.Close()

	store := newReplayStubStore()
	h := NewReplayHandlerWithStore(store, replayTestConfig())

	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/projects/{id}/replay/stream", func(w http.ResponseWriter, r *http.Request) {
		ctx := auth.WithUserID(r.Context(), replayTestUserID)
		ctx = httpx.WithRequestID(ctx, "req_replay_cancel")
		h.Replay(w, r.WithContext(ctx))
	})
	api := httptest.NewServer(mux)
	defer api.Close()

	payload, err := json.Marshal(replayRequest{
		ParentNodeID: replayTestParentID,
		UserPrompt:   "请持续生成",
		BillingMode:  "byok",
		Targets: []replayTarget{
			{SlotID: "slot_0", Provider: "byok", ModelName: "slow-model"},
		},
	})
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	byokHeader := encodeBYOKConfig(t, map[string]map[string]string{
		"slot_0": {"base_url": upstream.URL + "/v1", "api_key": goodKey},
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		api.URL+"/api/v1/projects/"+replayTestProjectID+"/replay/stream",
		bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-BYOK-Config", byokHeader)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do request: %v", err)
	}
	defer resp.Body.Close()

	reader := bufio.NewReader(resp.Body)
	var cancelAt time.Time
	deadline := time.Now().Add(3 * time.Second)
	found := false
	for !found {
		lineCh := make(chan string, 1)
		errCh := make(chan error, 1)
		go func() {
			line, err := reader.ReadString('\n')
			if err != nil {
				errCh <- err
				return
			}
			lineCh <- line
		}()
		select {
		case line := <-lineCh:
			if strings.HasPrefix(line, "event: content_delta") {
				found = true
			}
		case err := <-errCh:
			t.Fatalf("read SSE stream: %v", err)
		case <-time.After(time.Until(deadline)):
			t.Fatalf("timed out waiting for content_delta")
		}
	}

	cancelAt = time.Now()
	cancel()
	_ = resp.Body.Close()

	select {
	case doneAt := <-upstreamCanceled:
		if elapsed := doneAt.Sub(cancelAt); elapsed > 200*time.Millisecond {
			t.Fatalf("upstream context canceled after %v, want <= 200ms", elapsed)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("upstream did not observe context cancellation")
	}
}

func TestReplayStreamValidationRejectsTooManyTargets(t *testing.T) {
	store := newReplayStubStore()
	h := NewReplayHandlerWithStore(store, replayTestConfig())

	targets := []replayTarget{
		{SlotID: "slot_0", Provider: "byok", ModelName: "m0"},
		{SlotID: "slot_1", Provider: "byok", ModelName: "m1"},
		{SlotID: "slot_2", Provider: "byok", ModelName: "m2"},
		{SlotID: "slot_3", Provider: "byok", ModelName: "m3"},
	}
	raw, _ := json.Marshal(replayRequest{
		ParentNodeID: replayTestParentID,
		UserPrompt:   "prompt",
		BillingMode:  "byok",
		Targets:      targets,
	})

	req := httptest.NewRequest(http.MethodPost,
		"/api/v1/projects/"+replayTestProjectID+"/replay/stream",
		bytes.NewReader(raw))
	req.SetPathValue("id", replayTestProjectID)
	ctx := auth.WithUserID(req.Context(), replayTestUserID)
	ctx = httpx.WithRequestID(ctx, "req_replay_invalid")
	req = req.WithContext(ctx)

	rec := httptest.NewRecorder()
	h.Replay(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400, body=%s", rec.Code, rec.Body.String())
	}
	var env envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error envelope: %v", err)
	}
	if env.Code != httpx.CodeBadRequest {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeBadRequest)
	}
}

// fakeBillingStore is an in-memory billing.Store with mutex-serialized
// transactions, shared by replay and optimize billing tests.
type fakeBillingStore struct {
	mu       sync.Mutex
	balances map[string]int
	entries  []billing.LedgerEntry
	txCalls  int
	seq      int
}

func newFakeBillingStore() *fakeBillingStore {
	return &fakeBillingStore{balances: make(map[string]int)}
}

func (s *fakeBillingStore) seed(userID string, balance int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.balances[userID] = balance
}

func (s *fakeBillingStore) balance(userID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.balances[userID]
}

func (s *fakeBillingStore) ledgerEntries() []billing.LedgerEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]billing.LedgerEntry(nil), s.entries...)
}

func (s *fakeBillingStore) txCallCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.txCalls
}

func (s *fakeBillingStore) WithTx(ctx context.Context, fn func(ctx context.Context, tx billing.Tx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.txCalls++
	balSnap := make(map[string]int, len(s.balances))
	for k, v := range s.balances {
		balSnap[k] = v
	}
	entSnap := append([]billing.LedgerEntry(nil), s.entries...)
	if err := fn(ctx, fakeBillingTx{store: s}); err != nil {
		s.balances = balSnap
		s.entries = entSnap
		return err
	}
	return nil
}

func (s *fakeBillingStore) GetBalance(_ context.Context, userID string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	bal, ok := s.balances[userID]
	if !ok {
		return 0, billing.ErrUserNotFound
	}
	return bal, nil
}

func (s *fakeBillingStore) ListLedgerEntries(_ context.Context, userID string, limit, offset int) ([]billing.LedgerEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []billing.LedgerEntry
	for _, e := range s.entries {
		if e.UserID == userID {
			out = append(out, e)
		}
	}
	if offset >= len(out) {
		return []billing.LedgerEntry{}, nil
	}
	end := offset + limit
	if end > len(out) {
		end = len(out)
	}
	return out[offset:end], nil
}

type fakeBillingTx struct {
	store *fakeBillingStore
}

func (t fakeBillingTx) LockBalance(_ context.Context, userID string) (int, error) {
	bal, ok := t.store.balances[userID]
	if !ok {
		return 0, billing.ErrUserNotFound
	}
	return bal, nil
}

func (t fakeBillingTx) SetBalance(_ context.Context, userID string, balance int) error {
	if _, ok := t.store.balances[userID]; !ok {
		return billing.ErrUserNotFound
	}
	t.store.balances[userID] = balance
	return nil
}

func (t fakeBillingTx) AppendLedger(_ context.Context, entry *billing.LedgerEntry) error {
	t.store.seq++
	entry.ID = fmt.Sprintf("entry-%d", t.store.seq)
	entry.CreatedAt = time.Now()
	t.store.entries = append(t.store.entries, *entry)
	return nil
}

func (t fakeBillingTx) ConsumeRedeemCode(_ context.Context, _, _ string, _ time.Time) (int, error) {
	return 0, billing.ErrCodeNotFound
}

func (t fakeBillingTx) LookupRedeemCode(_ context.Context, _ string, _ time.Time) (billing.RedeemCodeInfo, error) {
	return billing.RedeemCodeInfo{}, billing.ErrCodeNotFound
}

// verifiedReplayStore adds the optional projectVerifierStore extension.
type verifiedReplayStore struct {
	*replayStubStore
	verifyMu sync.Mutex
	verified []string
}

func (s *verifiedReplayStore) MarkProjectVerified(_ context.Context, projectID string) error {
	s.verifyMu.Lock()
	defer s.verifyMu.Unlock()
	s.verified = append(s.verified, projectID)
	return nil
}

func (s *verifiedReplayStore) verifiedProjects() []string {
	s.verifyMu.Lock()
	defer s.verifyMu.Unlock()
	return append([]string(nil), s.verified...)
}

func newReplayBillingRequest(t *testing.T, payload replayRequest, byokHeader string) *http.Request {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost,
		"/api/v1/projects/"+replayTestProjectID+"/replay/stream",
		bytes.NewReader(raw))
	req.SetPathValue("id", replayTestProjectID)
	req.Header.Set("Content-Type", "application/json")
	if byokHeader != "" {
		req.Header.Set("X-BYOK-Config", byokHeader)
	}
	ctx := auth.WithUserID(req.Context(), replayTestUserID)
	ctx = httpx.WithRequestID(ctx, "req_replay_billing")
	return req.WithContext(ctx)
}

func assertInsufficientCreditsEnvelope(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != http.StatusPaymentRequired {
		t.Fatalf("status = %d, want 402, body=%s", rec.Code, rec.Body.String())
	}
	env := decodeEnvelope(t, rec)
	if env.Code != httpx.CodeInsufficientCredits {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeInsufficientCredits)
	}
	if env.Message != "平台积分余额不足，请先兑换充值卡密或切换为自有 API Key" {
		t.Errorf("message = %q", env.Message)
	}
}

func assertRateLimitedEnvelope(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429, body=%s", rec.Code, rec.Body.String())
	}
	env := decodeEnvelope(t, rec)
	if env.Code != httpx.CodeRateLimited {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeRateLimited)
	}
	if env.Message != "当前已有正在运行的对比任务，请稍候或先停止当前任务" {
		t.Errorf("message = %q", env.Message)
	}
}

func TestReplayCreditsHoldsSettlesAndMarksVerified(t *testing.T) {
	platformKey := "sk-" + "platform-replay-" + "0123456789abcdef"
	upstream := newMockChatUpstream(t, map[string]struct{}{platformKey: {}})
	defer upstream.Close()
	t.Setenv("SILICONFLOW_BASE_URL", upstream.URL+"/v1")
	t.Setenv("SILICONFLOW_API_KEY", platformKey)

	store := &verifiedReplayStore{replayStubStore: newReplayStubStore()}
	fb := newFakeBillingStore()
	fb.seed(replayTestUserID, 100)
	h := NewReplayHandlerWithStore(store, replayTestConfig()).
		WithBilling(billing.NewLedgerWithStore(fb), billing.NewRunLocker(""))

	req := newReplayBillingRequest(t, replayRequest{
		ParentNodeID: replayTestParentID,
		UserPrompt:   "对比两个平台模型",
		BillingMode:  "credits",
		Targets: []replayTarget{
			{SlotID: "slot_0", Provider: "siliconflow", ModelName: "deepseek-ai/DeepSeek-V3"},
			{SlotID: "slot_1", Provider: "siliconflow", ModelName: "Qwen/Qwen2.5-72B-Instruct"},
		},
	}, "")
	rec := httptest.NewRecorder()
	h.Replay(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	if bal := fb.balance(replayTestUserID); bal != 96 {
		t.Errorf("balance = %d, want 96 (hold 4, actual 4)", bal)
	}
	entries := fb.ledgerEntries()
	if len(entries) != 2 {
		t.Fatalf("ledger entries = %d, want 2: %+v", len(entries), entries)
	}
	if entries[0].Reason != billing.ReasonReplayHold || entries[0].Delta != -4 {
		t.Errorf("hold entry = %+v, want replay_hold -4", entries[0])
	}
	if entries[1].Reason != billing.ReasonReplaySettle || entries[1].Delta != 0 {
		t.Errorf("settle entry = %+v, want replay_settle 0", entries[1])
	}
	if entries[0].RefID != "req_replay_billing" || entries[1].RefID != "req_replay_billing" {
		t.Errorf("ledger ref ids = %q / %q", entries[0].RefID, entries[1].RefID)
	}
	verified := store.verifiedProjects()
	if len(verified) != 1 || verified[0] != replayTestProjectID {
		t.Errorf("verified projects = %v, want [%s]", verified, replayTestProjectID)
	}
}

func TestReplayCreditsRefundsFullHoldOnUpstreamError(t *testing.T) {
	platformKey := "sk-" + "platform-replay-fail-" + "0123456789abcdef"
	upstream := newMockChatUpstream(t, map[string]struct{}{}) // rejects every key
	defer upstream.Close()
	t.Setenv("SILICONFLOW_BASE_URL", upstream.URL+"/v1")
	t.Setenv("SILICONFLOW_API_KEY", platformKey)

	store := &verifiedReplayStore{replayStubStore: newReplayStubStore()}
	fb := newFakeBillingStore()
	fb.seed(replayTestUserID, 100)
	h := NewReplayHandlerWithStore(store, replayTestConfig()).
		WithBilling(billing.NewLedgerWithStore(fb), billing.NewRunLocker(""))

	req := newReplayBillingRequest(t, replayRequest{
		ParentNodeID: replayTestParentID,
		UserPrompt:   "全部失败要退款",
		BillingMode:  "credits",
		Targets: []replayTarget{
			{SlotID: "slot_0", Provider: "siliconflow", ModelName: "deepseek-ai/DeepSeek-V3"},
			{SlotID: "slot_1", Provider: "siliconflow", ModelName: "Qwen/Qwen2.5-72B-Instruct"},
		},
	}, "")
	rec := httptest.NewRecorder()
	h.Replay(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 SSE stream, body=%s", rec.Code, rec.Body.String())
	}
	if bal := fb.balance(replayTestUserID); bal != 100 {
		t.Errorf("balance = %d, want full refund to 100", bal)
	}
	entries := fb.ledgerEntries()
	if len(entries) != 2 || entries[0].Delta != -4 || entries[1].Delta != 4 {
		t.Fatalf("entries = %+v, want hold -4 then refund +4", entries)
	}
	if len(store.verifiedProjects()) != 0 {
		t.Errorf("failed run must not mark project verified")
	}
}

func TestReplayCreditsPartialCompletionSettlesActual(t *testing.T) {
	platformKey := "sk-" + "platform-replay-partial-" + "0123456789abcdef"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode upstream request: %v", err)
		}
		if body.Model == "fail-model" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"error":{"message":"invalid api key"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
		flusher.Flush()
	}))
	defer upstream.Close()
	t.Setenv("SILICONFLOW_BASE_URL", upstream.URL+"/v1")
	t.Setenv("SILICONFLOW_API_KEY", platformKey)

	store := &verifiedReplayStore{replayStubStore: newReplayStubStore()}
	fb := newFakeBillingStore()
	fb.seed(replayTestUserID, 100)
	h := NewReplayHandlerWithStore(store, replayTestConfig()).
		WithBilling(billing.NewLedgerWithStore(fb), billing.NewRunLocker(""))

	req := newReplayBillingRequest(t, replayRequest{
		ParentNodeID: replayTestParentID,
		UserPrompt:   "部分成功按实际结算",
		BillingMode:  "credits",
		Targets: []replayTarget{
			{SlotID: "slot_0", Provider: "siliconflow", ModelName: "deepseek-ai/DeepSeek-V3"},
			{SlotID: "slot_1", Provider: "siliconflow", ModelName: "fail-model"},
		},
	}, "")
	rec := httptest.NewRecorder()
	h.Replay(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	if bal := fb.balance(replayTestUserID); bal != 98 {
		t.Errorf("balance = %d, want 98 (hold 4, actual 2)", bal)
	}
	entries := fb.ledgerEntries()
	if len(entries) != 2 || entries[0].Delta != -4 || entries[1].Delta != 2 {
		t.Fatalf("entries = %+v, want hold -4 then settle +2", entries)
	}
	if len(store.verifiedProjects()) != 0 {
		t.Errorf("single successful model must not mark project verified")
	}
}

func TestReplayCreditsInsufficientBalance402(t *testing.T) {
	platformKey := "sk-" + "platform-replay-poor-" + "0123456789abcdef"
	upstream := newMockChatUpstream(t, map[string]struct{}{platformKey: {}})
	defer upstream.Close()
	t.Setenv("SILICONFLOW_BASE_URL", upstream.URL+"/v1")
	t.Setenv("SILICONFLOW_API_KEY", platformKey)

	store := &verifiedReplayStore{replayStubStore: newReplayStubStore()}
	fb := newFakeBillingStore()
	fb.seed(replayTestUserID, 1)
	h := NewReplayHandlerWithStore(store, replayTestConfig()).
		WithBilling(billing.NewLedgerWithStore(fb), billing.NewRunLocker(""))

	req := newReplayBillingRequest(t, replayRequest{
		ParentNodeID: replayTestParentID,
		UserPrompt:   "余额不足",
		BillingMode:  "credits",
		Targets: []replayTarget{
			{SlotID: "slot_0", Provider: "siliconflow", ModelName: "deepseek-ai/DeepSeek-V3"},
		},
	}, "")
	rec := httptest.NewRecorder()
	h.Replay(rec, req)

	assertInsufficientCreditsEnvelope(t, rec)
	if bal := fb.balance(replayTestUserID); bal != 1 {
		t.Errorf("balance = %d, want untouched 1", bal)
	}
	if entries := fb.ledgerEntries(); len(entries) != 0 {
		t.Errorf("insufficient hold must not append ledger entries: %+v", entries)
	}
	store.mu.Lock()
	userNodes := len(store.userNodes)
	store.mu.Unlock()
	if userNodes != 0 {
		t.Errorf("rejected replay must not insert user node, got %d", userNodes)
	}
}

func TestReplayPureBYOKNeverTouchesCredits(t *testing.T) {
	goodKey := "sk-" + "byok-nobill-" + "0123456789abcdef"
	upstream := newMockChatUpstream(t, map[string]struct{}{goodKey: {}})
	defer upstream.Close()

	for _, mode := range []string{"byok", "credits"} {
		t.Run(mode, func(t *testing.T) {
			store := newReplayStubStore()
			fb := newFakeBillingStore()
			fb.seed(replayTestUserID, 0) // zero balance must not matter for pure BYOK
			h := NewReplayHandlerWithStore(store, replayTestConfig()).
				WithBilling(billing.NewLedgerWithStore(fb), billing.NewRunLocker(""))

			byokHeader := encodeBYOKConfig(t, map[string]map[string]string{
				"slot_0": {"base_url": upstream.URL + "/v1", "api_key": goodKey},
			})
			req := newReplayBillingRequest(t, replayRequest{
				ParentNodeID: replayTestParentID,
				UserPrompt:   "纯 BYOK 不扣积分",
				BillingMode:  mode,
				Targets: []replayTarget{
					{SlotID: "slot_0", Provider: "byok", ModelName: "my-byok-model"},
				},
			}, byokHeader)
			rec := httptest.NewRecorder()
			h.Replay(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
			}
			if calls := fb.txCallCount(); calls != 0 {
				t.Errorf("billing transactions = %d, want 0 for pure BYOK", calls)
			}
			if entries := fb.ledgerEntries(); len(entries) != 0 {
				t.Errorf("pure BYOK appended ledger entries: %+v", entries)
			}
			if bal := fb.balance(replayTestUserID); bal != 0 {
				t.Errorf("balance = %d, want untouched 0", bal)
			}
		})
	}
}

func TestReplayConcurrentSecondRequest429AndCleanRelease(t *testing.T) {
	goodKey := "sk-" + "byok-lock-" + "0123456789abcdef"
	started := make(chan struct{})
	finish := make(chan struct{})
	var reqCount atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if reqCount.Add(1) == 1 {
			close(started)
			<-finish
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
		flusher.Flush()
	}))
	defer upstream.Close()

	store := newReplayStubStore()
	h := NewReplayHandlerWithStore(store, replayTestConfig()).
		WithBilling(nil, billing.NewRunLocker(""))

	byokHeader := encodeBYOKConfig(t, map[string]map[string]string{
		"slot_0": {"base_url": upstream.URL + "/v1", "api_key": goodKey},
	})
	payload := replayRequest{
		ParentNodeID: replayTestParentID,
		UserPrompt:   "并发锁测试",
		BillingMode:  "byok",
		Targets: []replayTarget{
			{SlotID: "slot_0", Provider: "byok", ModelName: "locked-model"},
		},
	}

	firstDone := make(chan struct{})
	rec1 := httptest.NewRecorder()
	go func() {
		defer close(firstDone)
		h.Replay(rec1, newReplayBillingRequest(t, payload, byokHeader))
	}()

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("first replay did not reach upstream")
	}

	rec2 := httptest.NewRecorder()
	h.Replay(rec2, newReplayBillingRequest(t, payload, byokHeader))
	assertRateLimitedEnvelope(t, rec2)

	close(finish)
	select {
	case <-firstDone:
	case <-time.After(3 * time.Second):
		t.Fatal("first replay did not finish")
	}
	if rec1.Code != http.StatusOK {
		t.Fatalf("first replay status = %d, want 200, body=%s", rec1.Code, rec1.Body.String())
	}

	rec3 := httptest.NewRecorder()
	h.Replay(rec3, newReplayBillingRequest(t, payload, byokHeader))
	if rec3.Code != http.StatusOK {
		t.Fatalf("post-release status = %d, want 200 (lock must be released), body=%s", rec3.Code, rec3.Body.String())
	}
}
