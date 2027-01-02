// 模块职责：会话节点树的读取（fork 祖先链上下文）与回放/优化过程中的增量写入。
// 调用链路：handler/replay.go、handler/optimize.go → 本文件 → PostgreSQL
//
//	conversation_nodes / artifacts（单条 INSERT 自动提交；结算事务在 handler 侧）。
//
// 关键不变量 / 安全边界：
//   - 节点树以 parent_id 组织分支，branch_label 缺省 'main'；祖先链锚点强制
//     project_id 匹配，防止用他项目的节点 ID 拼接上下文（跨项目泄露）。
//   - fork 的项目级血缘在 projects.forked_from_id 维护（见 public.go 详情查询），
//     本文件只负责节点级父子关系；default_node_id（详情页默认聚焦节点）由
//     导入与项目更新流程回填（import.go / projects.go），本文件不改动它。
//   - 新写入 artifacts.safety_checked 一律 FALSE，过审标记只能在发布事务中翻转。
//   - 空串统一经 nullable* 助手转 NULL，避免空字符串撞 UUID/数值列的类型校验（22P02）。
package repo

import (
	"context"
	"strconv"
	"strings"

	"forkcraft/backend/internal/db"
)

// ChainNode is one ancestor message on the fork path.
// fork 路径上的一条祖先消息（回放时按序拼进 LLM 上下文）。
type ChainNode struct {
	ID       string
	ParentID string
	Role     string
	Content  string
}

type UserReplayNode struct {
	ProjectID    string
	ParentNodeID string
	BranchLabel  string
	Content      string
}

type AssistantReplayNode struct {
	ProjectID     string
	ParentNodeID  string
	BranchLabel   string
	Content       string
	Reasoning     string
	ModelProvider string
	ModelName     string
	ModelFilingNo string
	TokenIn       int
	TokenOut      int
	CostCredits   int
	EstCostCNY    float64
	TTFTMs        int64
	LatencyMs     int64
	ArtifactID    string
}

// GetAncestorChain returns the ordered upstream context from root to
// parentNodeID (inclusive) with prunedNodeIDs removed, using a single
// recursive CTE (depth guard < 200 prevents cycles).
// 关键设计：
//   - depth < 200 是防御性护栏：即使数据意外成环，递归 CTE 也会终止而非打满连接；
//   - ORDER BY depth DESC 把"根在前、目标节点在后"排成可直接投喂 LLM 的时序；
//   - 剪枝过滤放在 CTE 外的最终 SELECT：被剪节点仍参与链路遍历（保持祖先连通），
//     只是不出现在结果里，不会把其上游一并截断；
//   - 锚点行限定 project_id，杜绝跨项目取上下文。
func GetAncestorChain(ctx context.Context, pool *db.Pool, projectID, parentNodeID string, prunedNodeIDs []string) ([]ChainNode, error) {
	raw := pool.Raw()
	if raw == nil {
		return nil, db.ErrNotConfigured
	}
	if strings.TrimSpace(parentNodeID) == "" {
		return []ChainNode{}, nil
	}
	if prunedNodeIDs == nil {
		prunedNodeIDs = []string{}
	}

	rows, err := raw.Query(ctx,
		`WITH RECURSIVE ancestor_chain AS (
			SELECT id, parent_id, role, content, 0 AS depth
			FROM conversation_nodes
			WHERE id = $1::uuid AND project_id = $2::uuid
			UNION ALL
			SELECT n.id, n.parent_id, n.role, n.content, ac.depth + 1
			FROM conversation_nodes n
			INNER JOIN ancestor_chain ac ON n.id = ac.parent_id
			WHERE ac.depth < 200
		)
		SELECT id::text, COALESCE(parent_id::text, ''), role, content
		FROM ancestor_chain
		WHERE NOT (id::text = ANY($3::text[]))
		ORDER BY depth DESC`,
		parentNodeID, projectID, prunedNodeIDs,
	)
	if err != nil {
		if isInvalidTextRepresentation(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	defer rows.Close()

	chain := make([]ChainNode, 0, 16)
	for rows.Next() {
		var n ChainNode
		if err := rows.Scan(&n.ID, &n.ParentID, &n.Role, &n.Content); err != nil {
			return nil, err
		}
		chain = append(chain, n)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return chain, nil
}

// InsertUserReplayNode persists a new user turn on the fork.
// 回放的用户轮先落库拿到 UUID，作为随后各模型 assistant 节点共同的 parent_id，
// 形成"一问多答"的分支扇出；单条 INSERT 自动提交，无需显式事务。
func InsertUserReplayNode(ctx context.Context, pool *db.Pool, in UserReplayNode) (string, error) {
	raw := pool.Raw()
	if raw == nil {
		return "", db.ErrNotConfigured
	}
	branch := truncateRunes(strings.TrimSpace(in.BranchLabel), 64)
	if branch == "" {
		branch = "main"
	}
	var id string
	err := raw.QueryRow(ctx,
		`INSERT INTO conversation_nodes (project_id, parent_id, branch_label, role, content)
		 VALUES ($1::uuid, $2::uuid, $3, 'user', $4)
		 RETURNING id::text`,
		in.ProjectID, nullableUUID(in.ParentNodeID), branch, in.Content,
	).Scan(&id)
	if err != nil {
		return "", err
	}
	return id, nil
}

// InsertAssistantReplayNode persists a model response with usage and timing metrics.
// 计量字段随节点一次性落库：cost_credits 为整数积分（余额铁律禁止浮点），
// est_cost_cny 仅是展示用估算，格式化成 6 位小数字符串再写 numeric，
// 避免 float64 二进制误差直接进入金额列；积分扣减/退款事务在 handler 侧完成，
// 此处只记录结算结果。
func InsertAssistantReplayNode(ctx context.Context, pool *db.Pool, in AssistantReplayNode) (string, error) {
	raw := pool.Raw()
	if raw == nil {
		return "", db.ErrNotConfigured
	}
	branch := truncateRunes(strings.TrimSpace(in.BranchLabel), 64)
	if branch == "" {
		branch = "main"
	}
	var id string
	err := raw.QueryRow(ctx,
		`INSERT INTO conversation_nodes
		 (project_id, parent_id, branch_label, role, content, reasoning,
		  model_provider, model_name, model_filing_no,
		  token_in, token_out, cost_credits, est_cost_cny, ttft_ms, latency_ms, artifact_id)
		 VALUES ($1::uuid, $2::uuid, $3, 'assistant', $4, $5,
		         $6, $7, $8, $9, $10, $11, $12::numeric, $13, $14, $15::uuid)
		 RETURNING id::text`,
		in.ProjectID,
		nullableUUID(in.ParentNodeID),
		branch,
		in.Content,
		nullableString(in.Reasoning),
		nullableString(in.ModelProvider),
		nullableString(in.ModelName),
		nullableString(in.ModelFilingNo),
		in.TokenIn,
		in.TokenOut,
		in.CostCredits,
		strconv.FormatFloat(in.EstCostCNY, 'f', 6, 64),
		nullableInt(in.TTFTMs),
		nullableInt(in.LatencyMs),
		nullableUUID(in.ArtifactID),
	).Scan(&id)
	if err != nil {
		return "", err
	}
	return id, nil
}

// InsertArtifact persists an extracted artifact snapshot.
// safety_checked 硬编码 FALSE：回放新产物默认未过审，翻 TRUE 只能发生在
// 发布事务（内容与审计标记同事务提交）；title 截断 200 rune，空串转 NULL。
func InsertArtifact(ctx context.Context, pool *db.Pool, projectID, artifactType, title, sourceCode string) (string, error) {
	raw := pool.Raw()
	if raw == nil {
		return "", db.ErrNotConfigured
	}
	var id string
	err := raw.QueryRow(ctx,
		`INSERT INTO artifacts (project_id, artifact_type, title, source_code, safety_checked)
		 VALUES ($1::uuid, $2, $3, $4, FALSE)
		 RETURNING id::text`,
		projectID, artifactType, nullableString(truncateRunes(strings.TrimSpace(title), 200)), sourceCode,
	).Scan(&id)
	if err != nil {
		return "", err
	}
	return id, nil
}

// nullableString / nullableUUID：空白串写 NULL 而非空字符串，
// 否则 UUID 列会抛 22P02，文本列也会把"缺失"与"空值"混为一谈。
func nullableString(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

func nullableUUID(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

// nullableInt 把 <=0 视为"未测到"写 NULL，与真实的 0 值区分开
// （如 TTFT/延迟缺失时不应显示为 0ms）。
func nullableInt(v int64) any {
	if v <= 0 {
		return nil
	}
	return int(v)
}
