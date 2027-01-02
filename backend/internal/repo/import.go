// 模块职责：将 UCAS v1.0 导入文档原子落库（项目 + 会话节点树 + 产物快照）。
// 调用链路：handler/import.go（POST 导入接口）→ ImportProject → PostgreSQL
//
//	projects / conversation_nodes / artifacts（单事务，任一步失败整体回滚）。
//
// 关键不变量 / 安全边界：
//   - 新项目强制 visibility='private'、audit_status='pending'（默认私有红线）；
//     转公开须另走服务端 PII 复扫 + 机审的发布事务（见 projects.go）。
//   - 导入产物 safety_checked 一律 FALSE：未经安全审计的内容不得公开展示。
//   - client_id 仅在导入期做父子映射，落库后以数据库 UUID 为准；节点图必须
//     无环、client_id 唯一且父节点先于子节点写入（拓扑排序保证外键可解析）。
//   - source_url 只接受 http(s)，拒绝 javascript:/data: 等协议，防存储型 XSS。
package repo

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"forkcraft/backend/internal/artifact"
	"forkcraft/backend/internal/db"
	"forkcraft/backend/internal/ucas"
)

// sanitizeSourcePlatform normalizes the UCAS source platform for storage.
// 归一化为小写并截断 32 rune；缺省回落到 manual，保证来源列取值可控。
func sanitizeSourcePlatform(raw string) string {
	p := truncateRunes(strings.ToLower(strings.TrimSpace(raw)), 32)
	if p == "" {
		return ucas.PlatformManual
	}
	return p
}

// sanitizeSourceURL only accepts empty values or http(s) URLs up to 2048 bytes;
// anything else (javascript:, data:, oversized, whitespace-bearing) is dropped.
// 白名单式校验而非黑名单：不可信来源链接宁可丢弃也不入库，杜绝可执行协议与超长载荷。
func sanitizeSourceURL(raw string) string {
	u := strings.TrimSpace(raw)
	if u == "" || len(u) > 2048 {
		return ""
	}
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return ""
	}
	if strings.ContainsAny(u, " \t\r\n") {
		return ""
	}
	return u
}

var ErrInvalidNodeGraph = errors.New("invalid node graph")

type importedNode struct {
	clientID    string
	role        string
	hasArtifact bool
}

// ImportProject persists a UCAS document atomically.
// The project is always created private + pending audit; any failure rolls back
// the entire transaction so no partial project/tree/artifact remains.
// 单事务边界：项目、节点树、产物要么全部可见要么全不存在，导入接口无需补偿清理。
func ImportProject(ctx context.Context, pool *db.Pool, ownerID string, doc *ucas.Document) (string, string, error) {
	if doc == nil || len(doc.Nodes) == 0 {
		return "", "", ErrInvalidNodeGraph
	}
	raw := pool.Raw()
	if raw == nil {
		return "", "", db.ErrNotConfigured
	}

	// 步骤 1：事务外先做图校验 + 拓扑排序（父先于子）；环、重复/缺失 client_id
	// 直接拒绝，避免为非法文档白开事务。
	order, err := topoOrderNodes(doc.Nodes)
	if err != nil {
		return "", "", err
	}

	// 步骤 2：开启事务；defer Rollback 在 Commit 成功后是无害空操作，
	// 中途任何 return 都触发整体回滚。
	tx, err := raw.Begin(ctx)
	if err != nil {
		return "", "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// 步骤 3：事务内分配唯一 slug（随机后缀 + 冲突探测重试）。
	slug, err := allocateSlug(ctx, tx, doc.Title)
	if err != nil {
		return "", "", err
	}

	// 步骤 4：写入项目主记录。'private'/'pending' 是 SQL 字面量而非参数，
	// 调用方无法通过 UCAS 文档绕过默认私有；标题截断、来源字段先消毒。
	var projectID string
	err = tx.QueryRow(ctx,
		`INSERT INTO projects (owner_id, slug, title, category, visibility, audit_status, source_platform, source_url)
		 VALUES ($1::uuid, $2, $3, $4, 'private', 'pending', $5, $6)
		 RETURNING id::text`,
		ownerID, slug, truncateRunes(strings.TrimSpace(doc.Title), ucas.MaxTitleRunes), doc.Category,
		sanitizeSourcePlatform(doc.SourcePlatform), sanitizeSourceURL(doc.SourceURL),
	).Scan(&projectID)
	if err != nil {
		return "", "", err
	}

	nodeIDs := make(map[string]string, len(doc.Nodes))
	refs := make([]importedNode, len(doc.Nodes))

	// 步骤 5：按拓扑序逐节点写入产物与节点行；nodeIDs 维护 client_id→UUID
	// 映射，保证写 parent_id 时父行已存在（外键即时可解析）。
	for _, idx := range order {
		node := doc.Nodes[idx]

		var parentParam any
		if node.ParentClientID != nil && *node.ParentClientID != "" {
			parentID, ok := nodeIDs[*node.ParentClientID]
			if !ok {
				return "", "", ErrInvalidNodeGraph
			}
			parentParam = parentID
		}

		arts := node.Artifacts
		// assistant 节点未显式携带产物时，从正文抽取代码块兜底，保证导入后即可预览。
		if len(arts) == 0 && node.Role == ucas.RoleAssistant {
			arts = artifact.ExtractFromContent(node.Content, doc.Category)
		}

		var artifactID any
		written := 0
		for i, art := range arts {
			var titleParam any
			if t := truncateRunes(strings.TrimSpace(art.Title), 200); t != "" {
				titleParam = t
			}
			var metaParam any
			if len(art.Meta) > 0 && json.Valid(art.Meta) {
				metaParam = string(art.Meta)
			}
			var id string
			err := tx.QueryRow(ctx,
				`INSERT INTO artifacts (project_id, artifact_type, title, source_code, meta, safety_checked)
				 VALUES ($1::uuid, $2, $3, $4, $5::jsonb, FALSE)
				 RETURNING id::text`,
				projectID, art.ArtifactType, titleParam, art.SourceCode, metaParam,
			).Scan(&id)
			if err != nil {
				return "", "", err
			}
			written++
			// 节点只挂首个产物作为主产物引用（artifact_id 单值外键）；
			// 其余产物仍归属项目，可在产物列表中访问。
			if i == 0 {
				artifactID = id
			}
		}

		branch := truncateRunes(strings.TrimSpace(node.BranchLabel), 64)
		if branch == "" {
			branch = "main"
		}
		var reasoningParam any
		if node.Reasoning != nil {
			reasoningParam = *node.Reasoning
		}
		var modelParam any
		if node.ModelName != nil {
			if m := truncateRunes(strings.TrimSpace(*node.ModelName), 128); m != "" {
				modelParam = m
			}
		}

		var nodeID string
		err = tx.QueryRow(ctx,
			`INSERT INTO conversation_nodes
			 (project_id, parent_id, branch_label, role, content, reasoning, model_name, artifact_id)
			 VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8)
			 RETURNING id::text`,
			projectID, parentParam, branch, node.Role, node.Content, reasoningParam, modelParam, artifactID,
		).Scan(&nodeID)
		if err != nil {
			return "", "", err
		}

		nodeIDs[node.ClientID] = nodeID
		refs[idx] = importedNode{clientID: node.ClientID, role: node.Role, hasArtifact: written > 0}
	}

	// 步骤 6：回填 default_node_id（详情页/工作台默认聚焦的节点），
	// 与树写入同事务，避免出现"有项目但无默认节点"的中间态。
	if defaultNodeID := pickDefaultNode(refs, nodeIDs); defaultNodeID != "" {
		if _, err := tx.Exec(ctx,
			`UPDATE projects SET default_node_id = $1::uuid, updated_at = NOW() WHERE id = $2::uuid`,
			defaultNodeID, projectID,
		); err != nil {
			return "", "", err
		}
	}

	// 步骤 7：提交，项目 / 节点树 / 产物同时对外可见。
	if err := tx.Commit(ctx); err != nil {
		return "", "", err
	}
	return projectID, slug, nil
}

// allocateSlug 依赖 GenerateSlug 的随机后缀降低碰撞概率；最多探测 5 次，
// 仍冲突则报错而非无限重试（防止极端并发下拖长事务持锁时间）。
func allocateSlug(ctx context.Context, tx pgx.Tx, title string) (string, error) {
	for attempt := 0; attempt < 5; attempt++ {
		slug := GenerateSlug(title)
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM projects WHERE slug = $1)`, slug).Scan(&exists); err != nil {
			return "", err
		}
		if !exists {
			return slug, nil
		}
	}
	return "", errors.New("failed to allocate unique slug")
}

// topoOrderNodes returns node indices in parent-before-child order.
// 三色 DFS：state 0=未访问、1=在当前递归栈上、2=已完成；再次遇到 1 即判定成环。
// 同时校验 client_id 非空且唯一、父引用必须存在，否则整份文档拒绝导入。
func topoOrderNodes(nodes []ucas.Node) ([]int, error) {
	index := make(map[string]int, len(nodes))
	for i, node := range nodes {
		if strings.TrimSpace(node.ClientID) == "" {
			return nil, ErrInvalidNodeGraph
		}
		if _, dup := index[node.ClientID]; dup {
			return nil, ErrInvalidNodeGraph
		}
		index[node.ClientID] = i
	}

	state := make([]uint8, len(nodes))
	order := make([]int, 0, len(nodes))

	var visit func(i int) error
	visit = func(i int) error {
		switch state[i] {
		case 2:
			return nil
		case 1:
			return ErrInvalidNodeGraph
		}
		state[i] = 1
		if parent := nodes[i].ParentClientID; parent != nil && *parent != "" {
			pi, ok := index[*parent]
			if !ok {
				return ErrInvalidNodeGraph
			}
			if err := visit(pi); err != nil {
				return err
			}
		}
		state[i] = 2
		order = append(order, i)
		return nil
	}

	for i := range nodes {
		if state[i] == 0 {
			if err := visit(i); err != nil {
				return nil, err
			}
		}
	}
	return order, nil
}

// pickDefaultNode prefers the last assistant node with artifacts, then the last
// assistant node, then the last node in document order.
// 优先"最后一个带产物的 assistant 节点"：让详情页打开即有可渲染结果，
// 而不是停在用户的提问上；refs 按文档顺序遍历，"最后"即对话最新进展。
func pickDefaultNode(refs []importedNode, nodeIDs map[string]string) string {
	var lastAny, lastAssistant, lastAssistantWithArtifact string
	for _, ref := range refs {
		id, ok := nodeIDs[ref.clientID]
		if !ok || id == "" {
			continue
		}
		lastAny = id
		if ref.role == ucas.RoleAssistant {
			lastAssistant = id
			if ref.hasArtifact {
				lastAssistantWithArtifact = id
			}
		}
	}
	if lastAssistantWithArtifact != "" {
		return lastAssistantWithArtifact
	}
	if lastAssistant != "" {
		return lastAssistant
	}
	return lastAny
}

// truncateRunes 按 rune（而非字节）截断，避免把中文等多字节 UTF-8 字符截成乱码。
func truncateRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}
