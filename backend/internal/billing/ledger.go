package billing

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"forkcraft/backend/internal/db"
)

const (
	// ReasonReplayHold is written when credits are pre-deducted before a replay.
	ReasonReplayHold = "replay_hold"
	// ReasonReplaySettle is written when held credits are settled after a replay.
	ReasonReplaySettle = "replay_settle"
	// ReasonOptimizeHold is written when credits are pre-deducted before an optimize run.
	ReasonOptimizeHold = "optimize_hold"
	// ReasonOptimizeSettle is written when held credits are settled after an optimize run.
	ReasonOptimizeSettle = "optimize_settle"
	// ReasonRedeemCode is written when a redeem code is consumed.
	ReasonRedeemCode = "redeem_code"

	// LedgerPageSize is the number of ledger entries returned per page.
	LedgerPageSize = 20

	settleTimeout = 5 * time.Second
	maxLedgerPage = 1_000_000
)

var (
	ErrInsufficientCredits = errors.New("insufficient credit balance")
	ErrInvalidAmount       = errors.New("invalid credit amount")
	ErrUserNotFound        = errors.New("user not found")
)

// LedgerEntry is one immutable row of credit_ledger.
type LedgerEntry struct {
	ID           string    `json:"id"`
	UserID       string    `json:"user_id"`
	Delta        int       `json:"delta"`
	BalanceAfter int       `json:"balance_after"`
	Reason       string    `json:"reason"`
	RefID        string    `json:"ref_id,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// RedeemCodeInfo describes a redeem_codes row without exposing any plaintext code.
type RedeemCodeInfo struct {
	Exists  bool
	Used    bool
	Expired bool
	Credits int
}

// Tx is the row-locked transaction surface shared by PostgreSQL and test fakes.
type Tx interface {
	// LockBalance reads the balance with SELECT ... FOR UPDATE semantics.
	LockBalance(ctx context.Context, userID string) (int, error)
	SetBalance(ctx context.Context, userID string, balance int) error
	AppendLedger(ctx context.Context, entry *LedgerEntry) error
	ConsumeRedeemCode(ctx context.Context, codeHash, userID string, now time.Time) (int, error)
	LookupRedeemCode(ctx context.Context, codeHash string, now time.Time) (RedeemCodeInfo, error)
}

// Store abstracts persistence so the ledger state machine can be exercised
// under concurrency against both PostgreSQL and an in-memory lock model.
type Store interface {
	WithTx(ctx context.Context, fn func(ctx context.Context, tx Tx) error) error
	GetBalance(ctx context.Context, userID string) (int, error)
	ListLedgerEntries(ctx context.Context, userID string, limit, offset int) ([]LedgerEntry, error)
}

// Ledger implements atomic hold/settle/redeem operations.
type Ledger struct {
	store         Store
	settleTimeout time.Duration
}

// NewLedger builds a Ledger backed by PostgreSQL.
func NewLedger(pool *db.Pool) *Ledger {
	return NewLedgerWithStore(newPGStore(pool))
}

// NewLedgerWithStore builds a Ledger on a custom Store (used by tests).
func NewLedgerWithStore(store Store) *Ledger {
	return &Ledger{store: store, settleTimeout: settleTimeout}
}

// HoldCredits pre-deducts amount credits atomically from the user's balance.
func HoldCredits(ctx context.Context, pool *db.Pool, userID string, amount int, reason, refID string) (balanceAfter int, err error) {
	return NewLedger(pool).HoldCredits(ctx, userID, amount, reason, refID)
}

// HoldCredits locks the user row, rejects overdraft, deducts amount and appends
// a negative ledger entry in a single transaction.
func (l *Ledger) HoldCredits(ctx context.Context, userID string, amount int, reason, refID string) (int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if amount <= 0 {
		return 0, ErrInvalidAmount
	}
	if strings.TrimSpace(userID) == "" {
		return 0, ErrUserNotFound
	}
	if strings.TrimSpace(reason) == "" {
		reason = "credit_hold"
	}

	balanceAfter := 0
	err := l.store.WithTx(ctx, func(txCtx context.Context, tx Tx) error {
		balance, err := tx.LockBalance(txCtx, userID)
		if err != nil {
			return err
		}
		if balance < amount {
			return ErrInsufficientCredits
		}
		next := balance - amount
		if err := tx.SetBalance(txCtx, userID, next); err != nil {
			return err
		}
		if err := tx.AppendLedger(txCtx, &LedgerEntry{
			UserID:       userID,
			Delta:        -amount,
			BalanceAfter: next,
			Reason:       reason,
			RefID:        refID,
		}); err != nil {
			return err
		}
		balanceAfter = next
		return nil
	})
	if err != nil {
		return 0, err
	}
	return balanceAfter, nil
}

// SettleCredits settles a previous hold for the ledger's pool. It always uses
// an independent context.Background() + 5s timeout so a disconnected client
// can never prevent refunds from being committed.
func SettleCredits(pool *db.Pool, userID string, heldAmount, actualAmount int, refID string) (balanceAfter int, err error) {
	return NewLedger(pool).SettleCredits(userID, heldAmount, actualAmount, refID)
}

// SettleCredits refunds heldAmount-actualAmount, or charges the shortfall when
// actualAmount exceeds heldAmount (never allowing a negative balance).
func (l *Ledger) SettleCredits(userID string, heldAmount, actualAmount int, refID string) (int, error) {
	return l.SettleCreditsWithReason(userID, heldAmount, actualAmount, refID, ReasonReplaySettle)
}

// SettleCreditsWithReason behaves like SettleCredits but records a custom
// ledger reason (e.g. ReasonOptimizeSettle).
func (l *Ledger) SettleCreditsWithReason(userID string, heldAmount, actualAmount int, refID, reason string) (int, error) {
	timeout := l.settleTimeout
	if timeout <= 0 {
		timeout = settleTimeout
	}
	if strings.TrimSpace(reason) == "" {
		reason = ReasonReplaySettle
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return l.settleCredits(ctx, userID, heldAmount, actualAmount, refID, reason)
}

func (l *Ledger) settleCredits(ctx context.Context, userID string, heldAmount, actualAmount int, refID, reason string) (int, error) {
	if heldAmount < 0 || actualAmount < 0 {
		return 0, ErrInvalidAmount
	}
	if strings.TrimSpace(userID) == "" {
		return 0, ErrUserNotFound
	}

	balanceAfter := 0
	err := l.store.WithTx(ctx, func(txCtx context.Context, tx Tx) error {
		balance, err := tx.LockBalance(txCtx, userID)
		if err != nil {
			return err
		}
		delta := heldAmount - actualAmount
		if delta < 0 && balance+delta < 0 {
			delta = -balance
		}
		next := balance + delta
		if delta != 0 {
			if err := tx.SetBalance(txCtx, userID, next); err != nil {
				return err
			}
		}
		if err := tx.AppendLedger(txCtx, &LedgerEntry{
			UserID:       userID,
			Delta:        delta,
			BalanceAfter: next,
			Reason:       reason,
			RefID:        refID,
		}); err != nil {
			return err
		}
		balanceAfter = next
		return nil
	})
	if err != nil {
		return 0, err
	}
	return balanceAfter, nil
}

// ListLedger returns the current balance and one page of ledger entries.
func ListLedger(ctx context.Context, pool *db.Pool, userID string, page int) (balance int, items []LedgerEntry, err error) {
	return NewLedger(pool).ListLedger(ctx, userID, page)
}

// ListLedger returns the current balance and one page of ledger entries,
// newest first.
func (l *Ledger) ListLedger(ctx context.Context, userID string, page int) (int, []LedgerEntry, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(userID) == "" {
		return 0, nil, ErrUserNotFound
	}
	if page < 1 {
		page = 1
	}
	if page > maxLedgerPage {
		page = maxLedgerPage
	}
	balance, err := l.store.GetBalance(ctx, userID)
	if err != nil {
		return 0, nil, err
	}
	offset := (page - 1) * LedgerPageSize
	items, err := l.store.ListLedgerEntries(ctx, userID, LedgerPageSize, offset)
	if err != nil {
		return 0, nil, err
	}
	if items == nil {
		items = []LedgerEntry{}
	}
	return balance, items, nil
}

type pgStore struct {
	pool *db.Pool
}

func newPGStore(pool *db.Pool) pgStore {
	return pgStore{pool: pool}
}

func (s pgStore) WithTx(ctx context.Context, fn func(ctx context.Context, tx Tx) error) error {
	if s.pool == nil || s.pool.Raw() == nil {
		return db.ErrNotConfigured
	}
	raw := s.pool.Raw()
	tx, err := raw.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if err := fn(ctx, pgTx{tx: tx}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s pgStore) GetBalance(ctx context.Context, userID string) (int, error) {
	if s.pool == nil || s.pool.Raw() == nil {
		return 0, db.ErrNotConfigured
	}
	var balance int
	err := s.pool.Raw().QueryRow(ctx,
		`SELECT credit_balance FROM users WHERE id = $1::uuid`,
		userID,
	).Scan(&balance)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) || isInvalidUUIDErr(err) {
			return 0, ErrUserNotFound
		}
		return 0, err
	}
	return balance, nil
}

func (s pgStore) ListLedgerEntries(ctx context.Context, userID string, limit, offset int) ([]LedgerEntry, error) {
	if s.pool == nil || s.pool.Raw() == nil {
		return nil, db.ErrNotConfigured
	}
	rows, err := s.pool.Raw().Query(ctx,
		`SELECT id::text, user_id::text, delta, balance_after, reason, COALESCE(ref_id, ''), created_at
		 FROM credit_ledger
		 WHERE user_id = $1::uuid
		 ORDER BY created_at DESC, id DESC
		 LIMIT $2 OFFSET $3`,
		userID, limit, offset,
	)
	if err != nil {
		if isInvalidUUIDErr(err) {
			return nil, ErrUserNotFound
		}
		return nil, err
	}
	defer rows.Close()

	items := make([]LedgerEntry, 0, limit)
	for rows.Next() {
		var e LedgerEntry
		if err := rows.Scan(&e.ID, &e.UserID, &e.Delta, &e.BalanceAfter, &e.Reason, &e.RefID, &e.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

type pgTx struct {
	tx pgx.Tx
}

func (t pgTx) LockBalance(ctx context.Context, userID string) (int, error) {
	var balance int
	err := t.tx.QueryRow(ctx,
		`SELECT credit_balance FROM users WHERE id = $1::uuid FOR UPDATE`,
		userID,
	).Scan(&balance)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) || isInvalidUUIDErr(err) {
			return 0, ErrUserNotFound
		}
		return 0, err
	}
	return balance, nil
}

func (t pgTx) SetBalance(ctx context.Context, userID string, balance int) error {
	tag, err := t.tx.Exec(ctx,
		`UPDATE users SET credit_balance = $2 WHERE id = $1::uuid`,
		userID, balance,
	)
	if err != nil {
		if isInvalidUUIDErr(err) {
			return ErrUserNotFound
		}
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrUserNotFound
	}
	return nil
}

func (t pgTx) AppendLedger(ctx context.Context, entry *LedgerEntry) error {
	if entry == nil {
		return ErrInvalidAmount
	}
	return t.tx.QueryRow(ctx,
		`INSERT INTO credit_ledger (user_id, delta, balance_after, reason, ref_id)
		 VALUES ($1::uuid, $2, $3, $4, $5)
		 RETURNING id::text, created_at`,
		entry.UserID, entry.Delta, entry.BalanceAfter, entry.Reason, entry.RefID,
	).Scan(&entry.ID, &entry.CreatedAt)
}

func (t pgTx) ConsumeRedeemCode(ctx context.Context, codeHash, userID string, now time.Time) (int, error) {
	var credits int
	err := t.tx.QueryRow(ctx,
		`UPDATE redeem_codes
		 SET used_by = $1::uuid, used_at = NOW()
		 WHERE code_hash = $2
		   AND used_by IS NULL
		   AND (expires_at IS NULL OR expires_at > NOW())
		 RETURNING credits`,
		userID, codeHash,
	).Scan(&credits)
	if err == nil {
		return credits, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		if isInvalidUUIDErr(err) {
			return 0, ErrUserNotFound
		}
		return 0, err
	}
	info, lookupErr := t.LookupRedeemCode(ctx, codeHash, now)
	if lookupErr != nil {
		return 0, lookupErr
	}
	switch {
	case !info.Exists:
		return 0, ErrCodeNotFound
	case info.Used:
		return 0, ErrCodeAlreadyUsed
	case info.Expired:
		return 0, ErrCodeExpired
	default:
		return 0, ErrCodeNotFound
	}
}

func (t pgTx) LookupRedeemCode(ctx context.Context, codeHash string, now time.Time) (RedeemCodeInfo, error) {
	var (
		credits   int
		usedBy    *string
		expiresAt *time.Time
	)
	err := t.tx.QueryRow(ctx,
		`SELECT credits, used_by::text, expires_at FROM redeem_codes WHERE code_hash = $1`,
		codeHash,
	).Scan(&credits, &usedBy, &expiresAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return RedeemCodeInfo{Exists: false}, nil
		}
		return RedeemCodeInfo{}, err
	}
	info := RedeemCodeInfo{
		Exists:  true,
		Used:    usedBy != nil && *usedBy != "",
		Expired: expiresAt != nil && !expiresAt.After(now),
		Credits: credits,
	}
	return info, nil
}

func isInvalidUUIDErr(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "22P02"
}
