package billing

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"forkcraft/backend/internal/db"
)

func TestHashCodeNormalizesWhitespaceAndCase(t *testing.T) {
	sum := sha256.Sum256([]byte("ABCDEFGH2345JKLM"))
	want := hex.EncodeToString(sum[:])

	got := HashCode("  abcd efgh\t2345 jklm ")
	if got != want {
		t.Fatalf("HashCode() = %s, want %s", got, want)
	}
	if len(got) != 64 {
		t.Fatalf("HashCode length = %d, want 64", len(got))
	}
	if got != strings.ToLower(got) {
		t.Errorf("HashCode must be lowercase hex: %s", got)
	}
}

func TestGenerateCodeFormat(t *testing.T) {
	seen := make(map[string]struct{}, 100)
	for i := 0; i < 100; i++ {
		code, err := GenerateCode()
		if err != nil {
			t.Fatalf("GenerateCode(): %v", err)
		}
		if len(code) != redeemCodeLength {
			t.Fatalf("code length = %d, want %d (%q)", len(code), redeemCodeLength, code)
		}
		for _, r := range code {
			if !strings.ContainsRune(redeemCodeAlphabet, r) {
				t.Fatalf("code %q contains disallowed char %q", code, r)
			}
			if strings.ContainsRune("0O1I", r) {
				t.Fatalf("code %q contains ambiguous char %q", code, r)
			}
		}
		if HashCode(code) != HashCode(strings.ToLower(code)) {
			t.Errorf("HashCode is not case-insensitive for %q", code)
		}
		seen[code] = struct{}{}
	}
	if len(seen) < 95 {
		t.Errorf("generated %d unique codes out of 100, expected near-unique randomness", len(seen))
	}
}

func TestRedeemCodeSuccess(t *testing.T) {
	store := newMemoryStore()
	store.seedBalance(ledgerTestUser, 200)
	code, err := GenerateCode()
	if err != nil {
		t.Fatalf("GenerateCode(): %v", err)
	}
	store.seedCode(HashCode(code), 500, nil)
	ledger := NewLedgerWithStore(store)

	// Input with lowercase + spaces must normalize to the same code.
	added, balanceAfter, err := ledger.RedeemCode(context.Background(), ledgerTestUser, " "+strings.ToLower(code)+" ")
	if err != nil {
		t.Fatalf("RedeemCode(): %v", err)
	}
	if added != 500 {
		t.Errorf("creditsAdded = %d, want 500", added)
	}
	if balanceAfter != 700 {
		t.Errorf("balanceAfter = %d, want 700", balanceAfter)
	}
	if bal := store.balanceOf(ledgerTestUser); bal != 700 {
		t.Errorf("stored balance = %d, want 700", bal)
	}
	if used := store.usedBy(HashCode(code)); used != ledgerTestUser {
		t.Errorf("code used_by = %q, want %q", used, ledgerTestUser)
	}

	entries := store.entriesOf(ledgerTestUser)
	if len(entries) != 1 {
		t.Fatalf("ledger entries = %d, want 1", len(entries))
	}
	entry := entries[0]
	if entry.Delta != 500 || entry.BalanceAfter != 700 || entry.Reason != ReasonRedeemCode {
		t.Errorf("ledger entry = %+v", entry)
	}
	if entry.RefID == code || entry.RefID == strings.ToLower(code) {
		t.Errorf("ledger ref_id leaked plaintext code: %q", entry.RefID)
	}
	if entry.RefID != HashCode(code) {
		t.Errorf("ledger ref_id = %q, want code hash", entry.RefID)
	}

	// Reusing the same code must fail without touching the balance.
	if _, _, err := ledger.RedeemCode(context.Background(), ledgerTestUser, code); !errors.Is(err, ErrCodeAlreadyUsed) {
		t.Fatalf("second redeem error = %v, want ErrCodeAlreadyUsed", err)
	}
	if bal := store.balanceOf(ledgerTestUser); bal != 700 {
		t.Errorf("balance after failed redeem = %d, want 700", bal)
	}
}

func TestRedeemCodeConcurrentSingleWinner(t *testing.T) {
	store := newMemoryStore()
	store.seedBalance(ledgerTestUser, 200)
	code, err := GenerateCode()
	if err != nil {
		t.Fatalf("GenerateCode(): %v", err)
	}
	store.seedCode(HashCode(code), 300, nil)
	ledger := NewLedgerWithStore(store)

	const goroutines = 10
	start := make(chan struct{})
	type result struct {
		added int
		err   error
	}
	results := make(chan result, goroutines)
	var wg sync.WaitGroup
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			added, _, err := ledger.RedeemCode(context.Background(), ledgerTestUser, code)
			results <- result{added: added, err: err}
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	success, alreadyUsed, other := 0, 0, 0
	for r := range results {
		switch {
		case r.err == nil:
			success++
			if r.added != 300 {
				t.Errorf("winner credits = %d, want 300", r.added)
			}
		case errors.Is(r.err, ErrCodeAlreadyUsed):
			alreadyUsed++
		default:
			other++
			t.Errorf("unexpected redeem error: %v", r.err)
		}
	}
	if success != 1 {
		t.Fatalf("successful redeems = %d, want 1", success)
	}
	if alreadyUsed != goroutines-1 {
		t.Fatalf("ErrCodeAlreadyUsed count = %d, want %d", alreadyUsed, goroutines-1)
	}
	if other != 0 {
		t.Fatalf("other errors = %d, want 0", other)
	}
	if bal := store.balanceOf(ledgerTestUser); bal != 500 {
		t.Errorf("final balance = %d, want 500", bal)
	}
	if entries := store.entriesOf(ledgerTestUser); len(entries) != 1 {
		t.Errorf("ledger entries = %d, want 1", len(entries))
	}
}

func TestRedeemCodeErrorCases(t *testing.T) {
	store := newMemoryStore()
	store.seedBalance(ledgerTestUser, 200)
	ledger := NewLedgerWithStore(store)

	for _, raw := range []string{"", "SHORT", strings.Repeat("A", 17)} {
		if _, _, err := ledger.RedeemCode(context.Background(), ledgerTestUser, raw); !errors.Is(err, ErrInvalidCode) {
			t.Errorf("RedeemCode(%q) error = %v, want ErrInvalidCode", raw, err)
		}
	}

	unknown, _ := GenerateCode()
	if _, _, err := ledger.RedeemCode(context.Background(), ledgerTestUser, unknown); !errors.Is(err, ErrCodeNotFound) {
		t.Errorf("unknown code error = %v, want ErrCodeNotFound", err)
	}

	expiredCode, _ := GenerateCode()
	expiredAt := time.Now().Add(-time.Minute)
	store.seedCode(HashCode(expiredCode), 100, &expiredAt)
	if _, _, err := ledger.RedeemCode(context.Background(), ledgerTestUser, expiredCode); !errors.Is(err, ErrCodeExpired) {
		t.Errorf("expired code error = %v, want ErrCodeExpired", err)
	}
	if used := store.usedBy(HashCode(expiredCode)); used != "" {
		t.Errorf("expired code was marked used by %q", used)
	}

	validCode, _ := GenerateCode()
	store.seedCode(HashCode(validCode), 100, nil)
	if _, _, err := ledger.RedeemCode(context.Background(), "99999999-9999-4999-8999-999999999999", validCode); !errors.Is(err, ErrUserNotFound) {
		t.Errorf("unknown user error = %v, want ErrUserNotFound", err)
	}
	if used := store.usedBy(HashCode(validCode)); used != "" {
		t.Error("tx rollback failed: code was marked used even though user was missing")
	}
	if bal := store.balanceOf(ledgerTestUser); bal != 200 {
		t.Errorf("balance changed on failed redeems: %d", bal)
	}
}

func TestRedeemCodeNilPoolReturnsNotConfigured(t *testing.T) {
	code, err := GenerateCode()
	if err != nil {
		t.Fatalf("GenerateCode(): %v", err)
	}
	if _, _, err := RedeemCode(context.Background(), nil, ledgerTestUser, code); !errors.Is(err, db.ErrNotConfigured) {
		t.Errorf("RedeemCode(nil pool) error = %v, want ErrNotConfigured", err)
	}
}

// TestRedeemCodePostgresConcurrentIntegration verifies that the conditional
// UPDATE ... WHERE used_by IS NULL prevents double-spend under real PostgreSQL
// row locks when DATABASE_URL is set.
func TestRedeemCodePostgresConcurrentIntegration(t *testing.T) {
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
	email := fmt.Sprintf("billing-redeem-it-%d@example.com", time.Now().UnixNano())
	if err := raw.QueryRow(ctx,
		`INSERT INTO users (email, nickname, credit_balance) VALUES ($1, 'redeem-it', 200) RETURNING id::text`,
		email,
	).Scan(&userID); err != nil {
		t.Fatalf("insert test user: %v", err)
	}
	code, err := GenerateCode()
	if err != nil {
		t.Fatalf("GenerateCode(): %v", err)
	}
	codeHash := HashCode(code)
	if _, err := raw.Exec(ctx,
		`INSERT INTO redeem_codes (code_hash, credits, batch_tag) VALUES ($1, 300, 'billing-it')`,
		codeHash,
	); err != nil {
		t.Fatalf("insert redeem code: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		_, _ = raw.Exec(cleanupCtx, `DELETE FROM credit_ledger WHERE user_id = $1::uuid`, userID)
		_, _ = raw.Exec(cleanupCtx, `DELETE FROM redeem_codes WHERE code_hash = $1`, codeHash)
		_, _ = raw.Exec(cleanupCtx, `DELETE FROM users WHERE id = $1::uuid`, userID)
	})

	const goroutines = 10
	start := make(chan struct{})
	results := make(chan error, goroutines)
	var wg sync.WaitGroup
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, _, err := RedeemCode(ctx, pool, userID, code)
			results <- err
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	success, alreadyUsed := 0, 0
	for err := range results {
		switch {
		case err == nil:
			success++
		case errors.Is(err, ErrCodeAlreadyUsed):
			alreadyUsed++
		default:
			t.Errorf("unexpected PG redeem error: %v", err)
		}
	}
	if success != 1 || alreadyUsed != goroutines-1 {
		t.Fatalf("success=%d alreadyUsed=%d, want 1 and %d", success, alreadyUsed, goroutines-1)
	}

	var balance, ledgerCount int
	if err := raw.QueryRow(ctx, `SELECT credit_balance FROM users WHERE id = $1::uuid`, userID).Scan(&balance); err != nil {
		t.Fatalf("read balance: %v", err)
	}
	if balance != 500 {
		t.Errorf("final balance = %d, want 500", balance)
	}
	if err := raw.QueryRow(ctx,
		`SELECT COUNT(*) FROM credit_ledger WHERE user_id = $1::uuid`, userID,
	).Scan(&ledgerCount); err != nil {
		t.Fatalf("count ledger: %v", err)
	}
	if ledgerCount != 1 {
		t.Errorf("ledger count = %d, want 1", ledgerCount)
	}
}
