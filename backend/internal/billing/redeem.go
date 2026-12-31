package billing

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode"

	"forkcraft/backend/internal/db"
)

const (
	redeemCodeLength = 16

	// redeemCodeAlphabet excludes 0/O/1/I to avoid transcription mistakes.
	redeemCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
)

var (
	ErrInvalidCode     = errors.New("invalid redeem code")
	ErrCodeNotFound    = errors.New("redeem code not found")
	ErrCodeAlreadyUsed = errors.New("redeem code already used")
	ErrCodeExpired     = errors.New("redeem code expired")
)

// normalizeCode strips all whitespace and upper-cases the code.
func normalizeCode(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		if unicode.IsSpace(r) {
			continue
		}
		b.WriteRune(unicode.ToUpper(r))
	}
	return b.String()
}

// HashCode returns the SHA-256 hex digest of the normalized raw code.
// Only this digest is ever stored or logged.
func HashCode(raw string) string {
	sum := sha256.Sum256([]byte(normalizeCode(raw)))
	return hex.EncodeToString(sum[:])
}

// GenerateCode returns a cryptographically random 16-character readable code.
func GenerateCode() (string, error) {
	buf := make([]byte, redeemCodeLength)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	out := make([]byte, redeemCodeLength)
	for i, b := range buf {
		// len(redeemCodeAlphabet) == 32, so masking is unbiased.
		out[i] = redeemCodeAlphabet[int(b)&(len(redeemCodeAlphabet)-1)]
	}
	return string(out), nil
}

// RedeemCode atomically consumes rawCode, credits the user and writes a ledger row.
func RedeemCode(ctx context.Context, pool *db.Pool, userID, rawCode string) (creditsAdded int, balanceAfter int, err error) {
	return NewLedger(pool).RedeemCode(ctx, userID, rawCode)
}

// RedeemCode locks the user row, marks the code used via a conditional UPDATE,
// adds the credits and appends a redeem_code ledger entry in one transaction.
func (l *Ledger) RedeemCode(ctx context.Context, userID, rawCode string) (int, int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	normalized := normalizeCode(rawCode)
	if len(normalized) != redeemCodeLength {
		return 0, 0, ErrInvalidCode
	}
	if strings.TrimSpace(userID) == "" {
		return 0, 0, ErrUserNotFound
	}

	codeHash := HashCode(normalized)
	now := time.Now()

	creditsAdded := 0
	balanceAfter := 0
	err := l.store.WithTx(ctx, func(txCtx context.Context, tx Tx) error {
		balance, err := tx.LockBalance(txCtx, userID)
		if err != nil {
			return err
		}
		credits, err := tx.ConsumeRedeemCode(txCtx, codeHash, userID, now)
		if err != nil {
			return err
		}
		if credits <= 0 {
			return ErrInvalidCode
		}
		next := balance + credits
		if err := tx.SetBalance(txCtx, userID, next); err != nil {
			return err
		}
		if err := tx.AppendLedger(txCtx, &LedgerEntry{
			UserID:       userID,
			Delta:        credits,
			BalanceAfter: next,
			Reason:       ReasonRedeemCode,
			RefID:        codeHash,
		}); err != nil {
			return err
		}
		creditsAdded = credits
		balanceAfter = next
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	return creditsAdded, balanceAfter, nil
}
