// 模块职责：兑换码（充值卡密）的生成、规范化、哈希与原子核销充值。
// 调用链路：POST /api/v1/billing/redeem → handler/billing.go Redeem → Ledger.RedeemCode →
// 同一 PostgreSQL 事务内：pgTx.LockBalance（FOR UPDATE）→ ConsumeRedeemCode（条件 UPDATE 核销）
// → SetBalance（加积分）→ AppendLedger（redeem_code 流水）。
// 关键不变量 / 安全边界：
//   - 明文卡密永不落库、落日志：数据库与流水 ref_id 只出现 SHA-256 哈希（见 HashCode）。
//   - 一码一次：核销依赖 used_by IS NULL 的条件 UPDATE，并发重复兑换只有一个事务成功。
//   - 核销与加积分同事务、同生共死：任一步失败整体回滚，不会出现「码被消耗但积分未到账」。
//   - 加积分同样遵守账本铁律：FOR UPDATE 行锁 + 整数积分（100 积分 = ¥1.00），与预扣/结算共用。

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
// WHY：先规范化再哈希，容忍用户抄写时的大小写/空格差异，同一卡密只对应一个哈希。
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
		// 字母表恰为 2^5=32 个字符，&31 等价于均匀取模，无随机偏差；crypto/rand 保证不可预测。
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
		// 步骤 1：FOR UPDATE 锁用户行，把同一用户的并发充值/预扣/结算串行化。
		balance, err := tx.LockBalance(txCtx, userID)
		if err != nil {
			return err
		}
		// 步骤 2：条件 UPDATE 原子核销卡密（未用且未过期才命中）；失败返回具体业务原因。
		credits, err := tx.ConsumeRedeemCode(txCtx, codeHash, userID, now)
		if err != nil {
			return err
		}
		if credits <= 0 {
			return ErrInvalidCode
		}
		// 步骤 3：整数加法写回新余额。
		next := balance + credits
		if err := tx.SetBalance(txCtx, userID, next); err != nil {
			return err
		}
		// 步骤 4：追加 redeem_code 流水；ref_id 用码哈希，可审计对账但不泄露明文。
		// 以上任一步失败整个事务回滚，卡密核销随余额变更一起撤销。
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
