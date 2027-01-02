// 模块职责：积分账本核心。实现「预扣(Hold) → 结算(Settle) → 差额退款」状态机与流水查询，
// 每次余额变更都同事务向 credit_ledger 追加不可变流水（delta / balance_after / reason / ref_id）。
// 调用链路：handler/replay.go 与 handler/optimize.go 在 SSE 回放/优化前调用 HoldCredits 预扣，
// 结束时（含 defer 兜底）调用 SettleCredits* 按实际用量结算；handler/billing.go 的兑换接口
// 经 redeem.go 复用本文件的事务与行锁；流水查询走 ListLedger。
// 关键不变量 / 安全边界：
//   - 积分为整数（100 积分 = ¥1.00），全程禁止浮点，避免精度误差造成资金差错。
//   - 任何 credit_balance 变更必须在 PostgreSQL 事务内先 SELECT ... FOR UPDATE 锁行（见 pgTx.LockBalance）。
//     严禁在内存中「先读后写」：并发请求会基于同一旧余额各自计算，后写覆盖先写，产生丢失更新。
//   - 结算/退款使用独立的 context.Background() + 5s 超时（见 SettleCreditsWithReason）：
//     客户端断连时请求 ctx 已取消（断连即停），但退款事务必须仍能提交（退款兜底）。
//   - ref_id 记录 request_id，把预扣与结算流水关联到同一次请求便于对账；
//     每请求仅结算一次由调用方的 sync.Once 保证（DB 层不做结算幂等去重）。
//   - 余额永不为负：预扣拒绝透支，结算补扣被截断到当前余额。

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
	// 流水 reason 语义：*_hold 为预扣（delta 为负）；*_settle 为结算（退款为正、补扣为负、
	// 恰好用满为 0 但仍留痕）；redeem_code 为卡密充值（delta 为正）。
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

	// settleTimeout 是结算/退款事务的独立超时：与请求生命周期解耦，保证断连后退款仍能提交。
	settleTimeout = 5 * time.Second
	// maxLedgerPage 钳制页码上限，防止恶意超大页码造成整型溢出与深分页扫描。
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
		// 步骤 1：FOR UPDATE 锁定用户行并读余额，并发扣减在此串行化，杜绝丢失更新。
		balance, err := tx.LockBalance(txCtx, userID)
		if err != nil {
			return err
		}
		// 步骤 2：余额不足直接拒绝（整个事务回滚），预扣不允许透支。
		if balance < amount {
			return ErrInsufficientCredits
		}
		// 步骤 3：写回扣减后的整数余额。
		next := balance - amount
		if err := tx.SetBalance(txCtx, userID, next); err != nil {
			return err
		}
		// 步骤 4：追加负 delta 流水，与余额变更同事务提交，保证账实一致。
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
	// WHY：结算通常在 handler 的 defer 中执行，此时客户端可能已断连、请求 ctx 已被取消。
	// 若复用请求 ctx，退款事务会随取消而失败，用户被预扣的积分将永久丢失。
	// 因此刻意使用 context.Background() + 超时：上游请求「断连即停」，但退款必须兜底提交。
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
		// 步骤 1：与预扣/充值共用同一把 FOR UPDATE 行锁，避免并发写互相覆盖余额。
		balance, err := tx.LockBalance(txCtx, userID)
		if err != nil {
			return err
		}
		// 步骤 2：delta = 预扣 - 实际。>0 退款（多扣少用）；<0 补扣（少扣多用）；=0 恰好用满。
		delta := heldAmount - actualAmount
		// 补扣时截断到当前余额：宁可少收，也不允许出现负余额（余额可能已被其他请求消耗）。
		if delta < 0 && balance+delta < 0 {
			delta = -balance
		}
		next := balance + delta
		// 步骤 3：delta==0 时跳过 UPDATE 减少无谓写放大，但流水仍会写入。
		if delta != 0 {
			if err := tx.SetBalance(txCtx, userID, next); err != nil {
				return err
			}
		}
		// 步骤 4：即使 delta==0 也追加流水，留下「本次请求已结算」的审计凭证。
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
	// WHY：Rollback 用 Background，即使请求 ctx 已取消也要确保回滚、释放 FOR UPDATE 行锁；
	// Commit 成功后再 Rollback 是 pgx 的无害空操作。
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
	// FOR UPDATE 行锁是积分原子性的核心：读到的余额在本事务提交/回滚前不会被其他事务修改，
	// 并发的 Hold/Settle/Redeem 在同一用户行上排队，等价于数据库级的 per-user 互斥量。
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
	// 防御性校验：影响 0 行说明用户行不存在（正常路径 LockBalance 已先行报错）。
	if tag.RowsAffected() == 0 {
		return ErrUserNotFound
	}
	return nil
}

func (t pgTx) AppendLedger(ctx context.Context, entry *LedgerEntry) error {
	if entry == nil {
		return ErrInvalidAmount
	}
	// 流水只 INSERT 不 UPDATE/DELETE（不可变账本）；RETURNING 回填数据库生成的 id 与 created_at。
	return t.tx.QueryRow(ctx,
		`INSERT INTO credit_ledger (user_id, delta, balance_after, reason, ref_id)
		 VALUES ($1::uuid, $2, $3, $4, $5)
		 RETURNING id::text, created_at`,
		entry.UserID, entry.Delta, entry.BalanceAfter, entry.Reason, entry.RefID,
	).Scan(&entry.ID, &entry.CreatedAt)
}

func (t pgTx) ConsumeRedeemCode(ctx context.Context, codeHash, userID string, now time.Time) (int, error) {
	// WHY：单条条件 UPDATE 即原子的「验票 + 核销」：used_by IS NULL 保证一码只能兑换一次，
	// 并发重复提交时 PostgreSQL 行锁使只有一个事务能命中 WHERE 条件，其余得到 ErrNoRows。
	// 无需先 SELECT 再 UPDATE（那样会有竞态窗口）。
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
	// UPDATE 未命中行：再查一次仅用于区分失败原因（不存在 / 已用 / 过期），不影响原子性。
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

// isInvalidUUIDErr 识别 PG 错误码 22P02（非法文本表示）：畸形 UUID 视同「用户不存在」，
// 返回业务错误而非 500，避免把非法输入当成服务端故障。
func isInvalidUUIDErr(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "22P02"
}
