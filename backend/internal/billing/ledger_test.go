package billing

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"forkcraft/backend/internal/db"
)

// memoryStore is an in-memory Store with mutex-serialized transactions.
// Holding the mutex across WithTx models PostgreSQL row locks for tests.
type memoryStore struct {
	mu           sync.Mutex
	balances     map[string]int
	entries      map[string][]LedgerEntry
	codes        map[string]memoryCode
	seq          int
	hasDeadline  bool
	lastDeadline time.Time
}

type memoryCode struct {
	credits   int
	usedBy    string
	usedAt    time.Time
	expiresAt *time.Time
}

func newMemoryStore() *memoryStore {
	return &memoryStore{
		balances: make(map[string]int),
		entries:  make(map[string][]LedgerEntry),
		codes:    make(map[string]memoryCode),
	}
}

func (s *memoryStore) seedBalance(userID string, balance int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.balances[userID] = balance
}

func (s *memoryStore) seedCode(codeHash string, credits int, expiresAt *time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.codes[codeHash] = memoryCode{credits: credits, expiresAt: expiresAt}
}

func (s *memoryStore) balanceOf(userID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.balances[userID]
}

func (s *memoryStore) entriesOf(userID string) []LedgerEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]LedgerEntry(nil), s.entries[userID]...)
}

func (s *memoryStore) usedBy(codeHash string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.codes[codeHash].usedBy
}

type memorySnapshot struct {
	balances map[string]int
	entries  map[string][]LedgerEntry
	codes    map[string]memoryCode
	seq      int
}

func (s *memoryStore) snapshotLocked() memorySnapshot {
	snap := memorySnapshot{
		balances: make(map[string]int, len(s.balances)),
		entries:  make(map[string][]LedgerEntry, len(s.entries)),
		codes:    make(map[string]memoryCode, len(s.codes)),
		seq:      s.seq,
	}
	for k, v := range s.balances {
		snap.balances[k] = v
	}
	for k, v := range s.entries {
		snap.entries[k] = append([]LedgerEntry(nil), v...)
	}
	for k, v := range s.codes {
		snap.codes[k] = v
	}
	return snap
}

func (s *memoryStore) restoreLocked(snap memorySnapshot) {
	s.balances = snap.balances
	s.entries = snap.entries
	s.codes = snap.codes
	s.seq = snap.seq
}

func (s *memoryStore) WithTx(ctx context.Context, fn func(ctx context.Context, tx Tx) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if dl, ok := ctx.Deadline(); ok {
		s.hasDeadline = true
		s.lastDeadline = dl
	}
	snap := s.snapshotLocked()
	if err := fn(ctx, &memoryTx{store: s}); err != nil {
		s.restoreLocked(snap)
		return err
	}
	return nil
}

func (s *memoryStore) GetBalance(ctx context.Context, userID string) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	bal, ok := s.balances[userID]
	if !ok {
		return 0, ErrUserNotFound
	}
	return bal, nil
}

func (s *memoryStore) ListLedgerEntries(ctx context.Context, userID string, limit, offset int) ([]LedgerEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	src := s.entries[userID]
	reversed := make([]LedgerEntry, 0, len(src))
	for i := len(src) - 1; i >= 0; i-- {
		reversed = append(reversed, src[i])
	}
	if offset >= len(reversed) {
		return []LedgerEntry{}, nil
	}
	end := offset + limit
	if end > len(reversed) {
		end = len(reversed)
	}
	return append([]LedgerEntry(nil), reversed[offset:end]...), nil
}

type memoryTx struct {
	store *memoryStore
}

func (t *memoryTx) LockBalance(ctx context.Context, userID string) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	bal, ok := t.store.balances[userID]
	if !ok {
		return 0, ErrUserNotFound
	}
	return bal, nil
}

func (t *memoryTx) SetBalance(ctx context.Context, userID string, balance int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, ok := t.store.balances[userID]; !ok {
		return ErrUserNotFound
	}
	t.store.balances[userID] = balance
	return nil
}

func (t *memoryTx) AppendLedger(ctx context.Context, entry *LedgerEntry) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if entry == nil {
		return ErrInvalidAmount
	}
	t.store.seq++
	entry.ID = fmt.Sprintf("led-%06d", t.store.seq)
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	t.store.entries[entry.UserID] = append(t.store.entries[entry.UserID], *entry)
	return nil
}

func (t *memoryTx) ConsumeRedeemCode(ctx context.Context, codeHash, userID string, now time.Time) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	code, ok := t.store.codes[codeHash]
	if !ok {
		return 0, ErrCodeNotFound
	}
	if code.usedBy != "" {
		return 0, ErrCodeAlreadyUsed
	}
	if code.expiresAt != nil && !code.expiresAt.After(now) {
		return 0, ErrCodeExpired
	}
	if _, ok := t.store.balances[userID]; !ok {
		return 0, ErrUserNotFound
	}
	code.usedBy = userID
	code.usedAt = now
	t.store.codes[codeHash] = code
	return code.credits, nil
}

func (t *memoryTx) LookupRedeemCode(ctx context.Context, codeHash string, now time.Time) (RedeemCodeInfo, error) {
	if err := ctx.Err(); err != nil {
		return RedeemCodeInfo{}, err
	}
	code, ok := t.store.codes[codeHash]
	if !ok {
		return RedeemCodeInfo{Exists: false}, nil
	}
	return RedeemCodeInfo{
		Exists:  true,
		Used:    code.usedBy != "",
		Expired: code.expiresAt != nil && !code.expiresAt.After(now),
		Credits: code.credits,
	}, nil
}

const ledgerTestUser = "11111111-1111-4111-8111-111111111111"

func sumLedgerDeltas(entries []LedgerEntry) int {
	total := 0
	for _, e := range entries {
		total += e.Delta
	}
	return total
}

func TestHoldCreditsConcurrentNoOverdraft(t *testing.T) {
	store := newMemoryStore()
	store.seedBalance(ledgerTestUser, 20)
	ledger := NewLedgerWithStore(store)

	const goroutines = 5
	start := make(chan struct{})
	results := make(chan error, goroutines)
	var wg sync.WaitGroup
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, err := ledger.HoldCredits(context.Background(), ledgerTestUser, 10, ReasonReplayHold, fmt.Sprintf("ref-%d", i))
			results <- err
		}(i)
	}
	close(start)
	wg.Wait()
	close(results)

	success, insufficient := 0, 0
	for err := range results {
		switch {
		case err == nil:
			success++
		case errors.Is(err, ErrInsufficientCredits):
			insufficient++
		default:
			t.Errorf("unexpected hold error: %v", err)
		}
	}
	if success != 2 {
		t.Fatalf("successful holds = %d, want 2", success)
	}
	if insufficient != 3 {
		t.Fatalf("insufficient holds = %d, want 3", insufficient)
	}

	finalBalance := store.balanceOf(ledgerTestUser)
	if finalBalance != 0 {
		t.Fatalf("final balance = %d, want 0", finalBalance)
	}
	entries := store.entriesOf(ledgerTestUser)
	if len(entries) != 2 {
		t.Fatalf("ledger entries = %d, want 2", len(entries))
	}
	for _, e := range entries {
		if e.Delta != -10 {
			t.Errorf("ledger delta = %d, want -10", e.Delta)
		}
		if e.BalanceAfter < 0 {
			t.Errorf("balance_after = %d, must never be negative", e.BalanceAfter)
		}
		if e.Reason != ReasonReplayHold {
			t.Errorf("reason = %q, want %q", e.Reason, ReasonReplayHold)
		}
	}
	if sum := sumLedgerDeltas(entries); sum != -20 {
		t.Fatalf("ledger delta sum = %d, want -20", sum)
	}
	if 20+sumLedgerDeltas(entries) != finalBalance {
		t.Fatalf("initial + ledger sum = %d, balance = %d", 20+sumLedgerDeltas(entries), finalBalance)
	}
}

func TestHoldCreditsInsufficientAndValidation(t *testing.T) {
	store := newMemoryStore()
	store.seedBalance(ledgerTestUser, 20)
	ledger := NewLedgerWithStore(store)

	if _, err := ledger.HoldCredits(context.Background(), ledgerTestUser, 15, ReasonReplayHold, "a"); err != nil {
		t.Fatalf("first hold: %v", err)
	}
	if _, err := ledger.HoldCredits(context.Background(), ledgerTestUser, 6, ReasonReplayHold, "b"); !errors.Is(err, ErrInsufficientCredits) {
		t.Fatalf("overdraft error = %v, want ErrInsufficientCredits", err)
	}
	if bal := store.balanceOf(ledgerTestUser); bal != 5 {
		t.Fatalf("balance after rejected hold = %d, want 5", bal)
	}
	if entries := store.entriesOf(ledgerTestUser); len(entries) != 1 {
		t.Fatalf("ledger entries after rejected hold = %d, want 1", len(entries))
	}

	if _, err := ledger.HoldCredits(context.Background(), ledgerTestUser, 0, ReasonReplayHold, "z"); !errors.Is(err, ErrInvalidAmount) {
		t.Errorf("zero amount error = %v, want ErrInvalidAmount", err)
	}
	if _, err := ledger.HoldCredits(context.Background(), ledgerTestUser, -5, ReasonReplayHold, "z"); !errors.Is(err, ErrInvalidAmount) {
		t.Errorf("negative amount error = %v, want ErrInvalidAmount", err)
	}
	if _, err := ledger.HoldCredits(context.Background(), "99999999-9999-4999-8999-999999999999", 1, ReasonReplayHold, "z"); !errors.Is(err, ErrUserNotFound) {
		t.Errorf("unknown user error = %v, want ErrUserNotFound", err)
	}
}

func TestSettleCreditsRefundAndIndependentTimeout(t *testing.T) {
	store := newMemoryStore()
	store.seedBalance(ledgerTestUser, 100)
	ledger := NewLedgerWithStore(store)

	if _, err := ledger.HoldCredits(context.Background(), ledgerTestUser, 30, ReasonReplayHold, "replay-1"); err != nil {
		t.Fatalf("hold: %v", err)
	}
	if store.hasDeadline {
		t.Fatal("hold used caller context without deadline; expected no deadline recorded yet")
	}

	before := time.Now()
	balanceAfter, err := ledger.SettleCredits(ledgerTestUser, 30, 12, "replay-1")
	if err != nil {
		t.Fatalf("settle: %v", err)
	}
	if balanceAfter != 88 {
		t.Fatalf("balance after settle = %d, want 88", balanceAfter)
	}
	if !store.hasDeadline {
		t.Fatal("settle must run with its own timeout context")
	}
	deadline := store.lastDeadline
	if deadline.Before(before.Add(4*time.Second)) || deadline.After(time.Now().Add(6*time.Second)) {
		t.Fatalf("settle deadline = %v, want ~5s from now", deadline)
	}

	entries := store.entriesOf(ledgerTestUser)
	if len(entries) != 2 {
		t.Fatalf("ledger entries = %d, want 2", len(entries))
	}
	if entries[1].Reason != ReasonReplaySettle || entries[1].Delta != 18 || entries[1].BalanceAfter != 88 {
		t.Errorf("settle entry = %+v, want delta=18 balance_after=88 reason=%s", entries[1], ReasonReplaySettle)
	}
	if sum := sumLedgerDeltas(entries); sum != -12 {
		t.Errorf("ledger delta sum = %d, want -12", sum)
	}
	if 100+sumLedgerDeltas(entries) != store.balanceOf(ledgerTestUser) {
		t.Errorf("ledger sum mismatch: balance=%d", store.balanceOf(ledgerTestUser))
	}
}

func TestSettleCreditsExtraChargeAndClamp(t *testing.T) {
	store := newMemoryStore()
	store.seedBalance(ledgerTestUser, 100)
	ledger := NewLedgerWithStore(store)

	// Held 30 (balance 70), actual 45 -> extra 15 charged, balance 70-15=55.
	if _, err := ledger.HoldCredits(context.Background(), ledgerTestUser, 30, ReasonReplayHold, "extra"); err != nil {
		t.Fatalf("hold: %v", err)
	}
	if _, err := ledger.SettleCredits(ledgerTestUser, 30, 45, "extra"); err != nil {
		t.Fatalf("settle extra: %v", err)
	}
	if bal := store.balanceOf(ledgerTestUser); bal != 55 {
		t.Fatalf("balance = %d, want 55", bal)
	}
	if sum := sumLedgerDeltas(store.entriesOf(ledgerTestUser)); sum != -45 {
		t.Errorf("ledger delta sum = %d, want -45", sum)
	}

	// Never overdraft even if actual exceeds held + balance.
	store.seedBalance(ledgerTestUser, 5)
	bal, err := ledger.SettleCredits(ledgerTestUser, 20, 30, "clamp")
	if err != nil {
		t.Fatalf("settle clamp: %v", err)
	}
	if bal != 0 || store.balanceOf(ledgerTestUser) != 0 {
		t.Fatalf("clamped balance = %d, want 0", bal)
	}

	if _, err := ledger.SettleCredits(ledgerTestUser, -1, 0, "bad"); !errors.Is(err, ErrInvalidAmount) {
		t.Errorf("negative settle error = %v, want ErrInvalidAmount", err)
	}
}

func TestListLedgerPagination(t *testing.T) {
	store := newMemoryStore()
	store.seedBalance(ledgerTestUser, 1000)
	ledger := NewLedgerWithStore(store)

	for i := 0; i < 25; i++ {
		if _, err := ledger.HoldCredits(context.Background(), ledgerTestUser, 1, ReasonReplayHold, fmt.Sprintf("r-%d", i)); err != nil {
			t.Fatalf("hold %d: %v", i, err)
		}
	}

	balance, page1, err := ledger.ListLedger(context.Background(), ledgerTestUser, 1)
	if err != nil {
		t.Fatalf("list page 1: %v", err)
	}
	if balance != 975 {
		t.Fatalf("balance = %d, want 975", balance)
	}
	if len(page1) != LedgerPageSize {
		t.Fatalf("page 1 len = %d, want %d", len(page1), LedgerPageSize)
	}
	if page1[0].BalanceAfter != 975 || page1[0].Delta != -1 {
		t.Errorf("first (newest) entry = %+v, want balance_after=975 delta=-1", page1[0])
	}

	_, page2, err := ledger.ListLedger(context.Background(), ledgerTestUser, 2)
	if err != nil {
		t.Fatalf("list page 2: %v", err)
	}
	if len(page2) != 5 {
		t.Fatalf("page 2 len = %d, want 5", len(page2))
	}

	// page < 1 falls back to page 1.
	_, fallback, err := ledger.ListLedger(context.Background(), ledgerTestUser, 0)
	if err != nil {
		t.Fatalf("list page 0: %v", err)
	}
	if len(fallback) != LedgerPageSize {
		t.Fatalf("page 0 len = %d, want %d", len(fallback), LedgerPageSize)
	}

	if _, _, err := ledger.ListLedger(context.Background(), "99999999-9999-4999-8999-999999999999", 1); !errors.Is(err, ErrUserNotFound) {
		t.Errorf("unknown user list error = %v, want ErrUserNotFound", err)
	}
}

func TestLedgerNilPoolReturnsNotConfigured(t *testing.T) {
	ctx := context.Background()
	if _, err := HoldCredits(ctx, nil, ledgerTestUser, 10, ReasonReplayHold, "x"); !errors.Is(err, db.ErrNotConfigured) {
		t.Errorf("HoldCredits(nil pool) error = %v, want ErrNotConfigured", err)
	}
	if _, _, err := ListLedger(ctx, nil, ledgerTestUser, 1); !errors.Is(err, db.ErrNotConfigured) {
		t.Errorf("ListLedger(nil pool) error = %v, want ErrNotConfigured", err)
	}
	if _, err := SettleCredits(nil, ledgerTestUser, 10, 5, "x"); !errors.Is(err, db.ErrNotConfigured) {
		t.Errorf("SettleCredits(nil pool) error = %v, want ErrNotConfigured", err)
	}
}

func ensureBillingSchema(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	var hasUsers bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('public.users') IS NOT NULL`).Scan(&hasUsers); err != nil {
		t.Fatalf("check schema: %v", err)
	}
	if hasUsers {
		return
	}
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
}

// TestLedgerPostgresIntegration exercises real FOR UPDATE row locking when
// DATABASE_URL is set (skipped otherwise).
func TestLedgerPostgresIntegration(t *testing.T) {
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
	t.Cleanup(pool.Close)
	raw := pool.Raw()
	ensureBillingSchema(t, ctx, raw)

	var userID string
	email := fmt.Sprintf("billing-ledger-it-%d@example.com", time.Now().UnixNano())
	if err := raw.QueryRow(ctx,
		`INSERT INTO users (email, nickname, credit_balance) VALUES ($1, 'billing-it', 20) RETURNING id::text`,
		email,
	).Scan(&userID); err != nil {
		t.Fatalf("insert test user: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		_, _ = raw.Exec(cleanupCtx, `DELETE FROM credit_ledger WHERE user_id = $1::uuid`, userID)
		_, _ = raw.Exec(cleanupCtx, `DELETE FROM users WHERE id = $1::uuid`, userID)
	})

	const goroutines = 5
	start := make(chan struct{})
	results := make(chan error, goroutines)
	var wg sync.WaitGroup
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, err := HoldCredits(ctx, pool, userID, 10, ReasonReplayHold, fmt.Sprintf("pg-ref-%d", i))
			results <- err
		}(i)
	}
	close(start)
	wg.Wait()
	close(results)

	success, insufficient := 0, 0
	for err := range results {
		switch {
		case err == nil:
			success++
		case errors.Is(err, ErrInsufficientCredits):
			insufficient++
		default:
			t.Errorf("unexpected PG hold error: %v", err)
		}
	}
	if success != 2 || insufficient != 3 {
		t.Fatalf("success=%d insufficient=%d, want 2 and 3", success, insufficient)
	}

	var balance, ledgerCount, ledgerSum int
	if err := raw.QueryRow(ctx, `SELECT credit_balance FROM users WHERE id = $1::uuid`, userID).Scan(&balance); err != nil {
		t.Fatalf("read balance: %v", err)
	}
	if balance != 0 {
		t.Errorf("final balance = %d, want 0", balance)
	}
	if err := raw.QueryRow(ctx,
		`SELECT COUNT(*), COALESCE(SUM(delta), 0) FROM credit_ledger WHERE user_id = $1::uuid`, userID,
	).Scan(&ledgerCount, &ledgerSum); err != nil {
		t.Fatalf("read ledger: %v", err)
	}
	if ledgerCount != 2 || ledgerSum != -20 {
		t.Errorf("ledger count=%d sum=%d, want 2 and -20", ledgerCount, ledgerSum)
	}
}
