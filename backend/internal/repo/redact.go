// 模块职责：对 owner 的草稿项目做二次 PII/密钥脱敏（发布前复扫），原地覆写文本并返回命中统计。
// 调用链路：handler/projects.go（发布前复扫入口）→ RedactProjectForOwner → PostgreSQL
//
//	projects / conversation_nodes / artifacts（单事务，失败整体回滚）。
//
// 关键不变量 / 安全边界：
//   - 为什么发布前要重扫：导入时的首次脱敏之后，用户可能继续编辑草稿或回放追加
//     新内容，旧脱敏结果不再可信；公开前必须对最新全文再跑一遍 redactor（服务端
//     兜底，不信任前端）。
//   - 替换的只是命中的敏感片段（密钥/PII → 掩码占位符），其余文本原样保留。
//   - 仅 owner 可触发（WHERE owner_id 匹配 + FOR UPDATE 行锁）；统计只保留计数，
//     原文与掩码结果绝不写日志或额外存储（BYOK/隐私红线的延伸）。
package repo

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"forkcraft/backend/internal/db"
	"forkcraft/backend/internal/redactor"
)

// redactTally aggregates masking results across many text fields.
// Only counts are retained; raw or masked text is never stored here.
// 跨字段累计命中数；ByCategory 惰性初始化，无命中时保持 nil（返回前补空 map）。
type redactTally struct {
	TotalHits  int
	ByCategory map[string]int
}

// mask 返回脱敏后的文本并累计统计。Mask 自带总命中数；分类明细需要再 Scan
// 一次原文，故仅在有命中时才付出这次额外扫描的开销。
func (t *redactTally) mask(text string) string {
	masked, stats := redactor.Mask(text)
	hits := stats.SecretsMasked + stats.PIIMasked
	if hits == 0 {
		return masked
	}
	t.TotalHits += hits
	if t.ByCategory == nil {
		t.ByCategory = make(map[string]int)
	}
	for _, h := range redactor.Scan(text) {
		t.ByCategory[string(h.Category)]++
	}
	return masked
}

// RedactProjectForOwner re-runs PII/secret masking over the owner's draft
// project (title, summary, node content/reasoning, artifact title/source)
// inside a single transaction and returns aggregate hit counts.
// 事务保证"要么全部字段完成复扫，要么维持原状"，不会出现半脱敏的草稿被发布。
func RedactProjectForOwner(ctx context.Context, pool *db.Pool, projectID, ownerID string) (int, map[string]int, error) {
	raw := pool.Raw()
	if raw == nil {
		return 0, nil, db.ErrNotConfigured
	}

	tx, err := raw.Begin(ctx)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// 步骤 1：锁定项目行并校验归属。FOR UPDATE 防止并发编辑/重复复扫与本事务
	// 交错写；非 owner、不存在或非法 UUID（22P02）统一 ErrNotFound，不泄露存在性。
	var title string
	var summary *string
	err = tx.QueryRow(ctx,
		`SELECT title, summary FROM projects
		 WHERE id = $1::uuid AND owner_id = $2::uuid
		 FOR UPDATE`,
		projectID, ownerID,
	).Scan(&title, &summary)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) || isInvalidTextRepresentation(err) {
			return 0, nil, ErrNotFound
		}
		return 0, nil, err
	}

	// 步骤 2：先在内存脱敏标题/摘要（暂不回写，projects 行最后统一 UPDATE）。
	var tally redactTally
	newTitle := tally.mask(title)
	var newSummary *string
	if summary != nil {
		s := tally.mask(*summary)
		newSummary = &s
	}

	// 步骤 3：遍历全部会话节点，收集 content/reasoning 有实际变化的更新。
	// pgx 事务绑定单条连接，结果集未读完并 Close 前不能在同连接上 Exec，
	// 因此必须"先读完攒批、关闭 rows、再逐条 UPDATE"。
	nodeRows, err := tx.Query(ctx,
		`SELECT id::text, content, reasoning FROM conversation_nodes WHERE project_id = $1::uuid`,
		projectID,
	)
	if err != nil {
		return 0, nil, err
	}
	type nodeUpdate struct {
		id        string
		content   string
		reasoning *string
	}
	nodeUpdates := make([]nodeUpdate, 0)
	for nodeRows.Next() {
		var id, content string
		var reasoning *string
		if err := nodeRows.Scan(&id, &content, &reasoning); err != nil {
			nodeRows.Close()
			return 0, nil, err
		}
		newContent := tally.mask(content)
		var newReasoning *string
		if reasoning != nil {
			r := tally.mask(*reasoning)
			newReasoning = &r
		}
		contentChanged := newContent != content
		reasoningChanged := reasoning != nil && newReasoning != nil && *newReasoning != *reasoning
		if contentChanged || reasoningChanged {
			nodeUpdates = append(nodeUpdates, nodeUpdate{id: id, content: newContent, reasoning: newReasoning})
		}
	}
	if err := nodeRows.Err(); err != nil {
		nodeRows.Close()
		return 0, nil, err
	}
	nodeRows.Close()

	// 步骤 4：只回写有差异的节点行，避免全量 UPDATE 的写放大与无谓行版本膨胀。
	for _, u := range nodeUpdates {
		if _, err := tx.Exec(ctx,
			`UPDATE conversation_nodes SET content = $1, reasoning = $2 WHERE id = $3::uuid`,
			u.content, u.reasoning, u.id,
		); err != nil {
			return 0, nil, err
		}
	}

	// 步骤 5：同样"读完攒批再写"处理产物 title/source_code——源码中硬编码的
	// 密钥/内网地址是导入文档最常见的泄露点，必须与正文一起复扫。
	artRows, err := tx.Query(ctx,
		`SELECT id::text, title, source_code FROM artifacts WHERE project_id = $1::uuid`,
		projectID,
	)
	if err != nil {
		return 0, nil, err
	}
	type artifactUpdate struct {
		id         string
		title      *string
		sourceCode *string
	}
	artUpdates := make([]artifactUpdate, 0)
	for artRows.Next() {
		var id string
		var artTitle, sourceCode *string
		if err := artRows.Scan(&id, &artTitle, &sourceCode); err != nil {
			artRows.Close()
			return 0, nil, err
		}
		var newArtTitle, newSourceCode *string
		if artTitle != nil {
			t := tally.mask(*artTitle)
			newArtTitle = &t
		}
		if sourceCode != nil {
			c := tally.mask(*sourceCode)
			newSourceCode = &c
		}
		titleChanged := artTitle != nil && newArtTitle != nil && *newArtTitle != *artTitle
		codeChanged := sourceCode != nil && newSourceCode != nil && *newSourceCode != *sourceCode
		if titleChanged || codeChanged {
			artUpdates = append(artUpdates, artifactUpdate{id: id, title: newArtTitle, sourceCode: newSourceCode})
		}
	}
	if err := artRows.Err(); err != nil {
		artRows.Close()
		return 0, nil, err
	}
	artRows.Close()

	// 步骤 6：回写有差异的产物行。
	for _, u := range artUpdates {
		if _, err := tx.Exec(ctx,
			`UPDATE artifacts SET title = $1, source_code = $2 WHERE id = $3::uuid`,
			u.title, u.sourceCode, u.id,
		); err != nil {
			return 0, nil, err
		}
	}

	// 步骤 7：回写项目标题/摘要；若命中只发生在子表（节点/产物），也 touch
	// updated_at，让前端能感知"复扫已执行且草稿已变更"。
	titleChanged := newTitle != title
	summaryChanged := summary != nil && newSummary != nil && *newSummary != *summary
	if titleChanged || summaryChanged {
		if _, err := tx.Exec(ctx,
			`UPDATE projects SET title = $1, summary = $2, updated_at = NOW() WHERE id = $3::uuid`,
			newTitle, newSummary, projectID,
		); err != nil {
			return 0, nil, err
		}
	} else if tally.TotalHits > 0 {
		if _, err := tx.Exec(ctx,
			`UPDATE projects SET updated_at = NOW() WHERE id = $1::uuid`,
			projectID,
		); err != nil {
			return 0, nil, err
		}
	}

	// 步骤 8：提交，全部脱敏结果一次性生效；此前任何失败都已整体回滚。
	if err := tx.Commit(ctx); err != nil {
		return 0, nil, err
	}
	if tally.ByCategory == nil {
		tally.ByCategory = map[string]int{}
	}
	return tally.TotalHits, tally.ByCategory, nil
}
