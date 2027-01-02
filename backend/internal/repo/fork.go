// 模块职责：项目复刻（Fork）深拷贝仓储层——整项目或按节点祖先路径克隆、
// 唯一 slug 分配、节点/产物的旧→新 ID 重映射。
// 调用链路：handler/projects.go（ProjectsHandler.Fork）→ ForkProject / ForkProjectFromNode →
// loadForkSource / allocateForkSlug / loadAndOrderForkNodes / cloneForkArtifacts /
// cloneForkNodes → PostgreSQL projects / conversation_nodes / artifacts。
// 关键不变量 / 安全边界：
//   - 源项目必须 public 或属于请求者本人；新项目一律 private + pending（默认私有原则）；
//   - 整个克隆在单事务内完成：要么全部成功要么整体回滚，绝不出现半克隆状态；
//   - 节点按 BFS 拓扑序插入（父先于子），parent_id / artifact_id 经旧→新 ID 表重映射；
//   - 源项目 fork_count 递增与克隆结果同事务原子提交。

package repo

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"forkcraft/backend/internal/db"
)

const forkTitleSuffix = "（复刻）"

type forkArtifact struct {
	oldID         string
	artifactType  string
	title         string
	sourceCode    string
	ossURL        string
	meta          string
	safetyChecked bool
	createdAt     time.Time
}

type forkNode struct {
	oldID         string
	oldParentID   string
	branchLabel   string
	role          string
	content       string
	reasoning     string
	modelProvider string
	modelName     string
	modelFilingNo string
	tokenIn       int
	tokenOut      int
	costCredits   int
	estCostCNY    string
	ttftMS        int
	latencyMS     int
	evalScores    string
	artifactID    string
	createdAt     time.Time
}

// forkSource 是源项目的可克隆元数据快照（事务内读取）。
type forkSource struct {
	title       string
	summary     string
	category    string
	tags        []string
	defaultNode string
	platform    string
	url         string
}

// ForkProject deep-copies a public project (or one owned by newOwnerID) into a
// new private, pending-audit project inside a single transaction.
func ForkProject(ctx context.Context, pool *db.Pool, sourceProjectID, newOwnerID string) (projectID, slug string, err error) {
	return ForkProjectFromNode(ctx, pool, sourceProjectID, newOwnerID, "")
}

// ancestorPathNodes returns only the nodes on the path [root ... fromNodeID],
// ordered root-first. Parent chains are walked with a cycle guard; a missing
// target yields nil.
func ancestorPathNodes(nodes []forkNode, fromNodeID string) []forkNode {
	byID := make(map[string]int, len(nodes))
	for i, n := range nodes {
		byID[n.oldID] = i
	}
	start, ok := byID[fromNodeID]
	if !ok {
		return nil
	}
	path := make([]forkNode, 0, 8)
	seen := make(map[int]struct{}, 8)
	for idx := start; ; {
		if _, dup := seen[idx]; dup {
			break
		}
		seen[idx] = struct{}{}
		n := nodes[idx]
		path = append(path, n)
		if n.oldParentID == "" || n.oldParentID == n.oldID {
			break
		}
		pi, ok := byID[n.oldParentID]
		if !ok {
			break
		}
		idx = pi
	}
	for i, j := 0, len(path)-1; i < j; i, j = i+1, j-1 {
		path[i], path[j] = path[j], path[i]
	}
	return path
}

// ForkProjectFromNode clones a project. When fromNodeID is empty the entire
// project is deep-copied; otherwise only the ancestor path [root ... fromNodeID]
// and the artifacts referenced by those nodes are cloned, and the new project's
// default_node_id points at the cloned fromNodeID.
// 本函数只做事务编排（目录式流程），各阶段实现见下方 phase helpers。
func ForkProjectFromNode(ctx context.Context, pool *db.Pool, sourceProjectID, newOwnerID, fromNodeID string) (projectID, slug string, err error) {
	raw := pool.Raw()
	if raw == nil {
		return "", "", db.ErrNotConfigured
	}

	tx, err := raw.Begin(ctx)
	if err != nil {
		return "", "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// 步骤 1：读取源项目并校验可见性（public 或本人）；按节点复刻时校验 fromNode 归属。
	src, err := loadForkSource(ctx, tx, sourceProjectID, newOwnerID, fromNodeID)
	if err != nil {
		return "", "", err
	}

	// 步骤 2：生成带「（复刻）」后缀的标题并分配唯一 slug。
	title := strings.TrimSpace(src.title)
	if !strings.HasSuffix(title, forkTitleSuffix) {
		title = truncateRunes(title, 200-utf8.RuneCountInString(forkTitleSuffix)) + forkTitleSuffix
	}
	newSlug, err := allocateForkSlug(ctx, tx, title)
	if err != nil {
		return "", "", err
	}

	// 步骤 3：插入新项目——一律 private + pending（默认私有原则），
	// forked_from_id 记录血缘，来源平台/URL 经清洗后写入。
	var newProjectID string
	err = tx.QueryRow(ctx,
		`INSERT INTO projects (owner_id, forked_from_id, slug, title, summary, category, tags, visibility, audit_status, source_platform, source_url)
		 VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7, 'private', 'pending', $8, $9)
		 RETURNING id::text`,
		newOwnerID, sourceProjectID, newSlug, title, src.summary, src.category, src.tags,
		sanitizeSourcePlatform(src.platform), sanitizeSourceURL(src.url),
	).Scan(&newProjectID)
	if err != nil {
		return "", "", err
	}

	// 步骤 4：读取源节点（按节点复刻仅保留祖先路径）并做 BFS 拓扑排序。
	nodes, order, err := loadAndOrderForkNodes(ctx, tx, sourceProjectID, fromNodeID)
	if err != nil {
		return "", "", err
	}

	// 步骤 5：先克隆产物建立旧→新 ID 映射，再按拓扑序插入节点并重映射引用。
	artifactIDs, err := cloneForkArtifacts(ctx, tx, sourceProjectID, newProjectID, nodes, fromNodeID)
	if err != nil {
		return "", "", err
	}
	nodeIDs, err := cloneForkNodes(ctx, tx, newProjectID, nodes, order, artifactIDs)
	if err != nil {
		return "", "", err
	}

	// 步骤 6：设置默认展示节点——按节点复刻指向克隆后的 fromNode，否则沿用源项目。
	defaultSource := src.defaultNode
	if fromNodeID != "" {
		defaultSource = fromNodeID
	}
	if defaultSource != "" {
		if newDefault, ok := nodeIDs[defaultSource]; ok {
			if _, err := tx.Exec(ctx,
				`UPDATE projects SET default_node_id = $1::uuid, updated_at = NOW() WHERE id = $2::uuid`,
				newDefault, newProjectID,
			); err != nil {
				return "", "", err
			}
		}
	}

	// 步骤 7：源项目 fork_count +1 并提交——计数与克隆同事务，失败一起回滚。
	if _, err := tx.Exec(ctx,
		`UPDATE projects SET fork_count = fork_count + 1 WHERE id = $1::uuid`,
		sourceProjectID,
	); err != nil {
		return "", "", err
	}

	if err := tx.Commit(ctx); err != nil {
		return "", "", err
	}
	return newProjectID, newSlug, nil
}

// loadForkSource 在事务内读取源项目并校验可见性——必须 public 或属于请求者本人；
// 按节点复刻时额外校验 fromNode 真实存在且属于源项目（防跨项目引用）。
// 不可见/不存在/坏 UUID 统一 ErrNotFound，不泄露私有项目存在性。
func loadForkSource(ctx context.Context, tx pgx.Tx, sourceProjectID, newOwnerID, fromNodeID string) (*forkSource, error) {
	var src forkSource
	err := tx.QueryRow(ctx,
		`SELECT title, COALESCE(summary, ''), category, COALESCE(tags, '{}'),
		        COALESCE(default_node_id::text, ''),
		        COALESCE(NULLIF(source_platform, ''), 'manual'), COALESCE(source_url, '')
		 FROM projects
		 WHERE id = $1::uuid AND (visibility = 'public' OR owner_id = $2::uuid)`,
		sourceProjectID, newOwnerID,
	).Scan(&src.title, &src.summary, &src.category, &src.tags, &src.defaultNode, &src.platform, &src.url)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) || isInvalidTextRepresentation(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if src.tags == nil {
		src.tags = []string{}
	}

	if fromNodeID != "" {
		var exists bool
		if err := tx.QueryRow(ctx,
			`SELECT EXISTS(SELECT 1 FROM conversation_nodes WHERE id = $1::uuid AND project_id = $2::uuid)`,
			fromNodeID, sourceProjectID,
		).Scan(&exists); err != nil {
			if isInvalidTextRepresentation(err) {
				return nil, ErrNotFound
			}
			return nil, err
		}
		if !exists {
			return nil, ErrNotFound
		}
	}
	return &src, nil
}

// loadAndOrderForkNodes 读取源项目全部节点；按节点复刻时仅保留 [根 ... fromNode]
// 祖先路径，再做 BFS 拓扑排序保证父节点先于子节点插入（parent_id 外键依赖）。
// 孤儿节点视为根，环内节点最后补录——克隆永不因脏数据失败。
func loadAndOrderForkNodes(ctx context.Context, tx pgx.Tx, sourceProjectID, fromNodeID string) ([]forkNode, []int, error) {
	nodeRows, err := tx.Query(ctx,
		`SELECT id::text, COALESCE(parent_id::text, ''), COALESCE(branch_label, 'main'), role, content,
		        COALESCE(reasoning, ''), COALESCE(model_provider, ''), COALESCE(model_name, ''),
		        COALESCE(model_filing_no, ''), COALESCE(token_in, 0), COALESCE(token_out, 0),
		        COALESCE(cost_credits, 0), COALESCE(est_cost_cny, 0)::text,
		        COALESCE(ttft_ms, 0), COALESCE(latency_ms, 0), COALESCE(eval_scores::text, ''),
		        COALESCE(artifact_id::text, ''), created_at
		 FROM conversation_nodes
		 WHERE project_id = $1::uuid
		 ORDER BY created_at ASC, id ASC`,
		sourceProjectID,
	)
	if err != nil {
		return nil, nil, err
	}
	nodes := make([]forkNode, 0, 16)
	for nodeRows.Next() {
		var n forkNode
		if err := nodeRows.Scan(
			&n.oldID, &n.oldParentID, &n.branchLabel, &n.role, &n.content,
			&n.reasoning, &n.modelProvider, &n.modelName, &n.modelFilingNo,
			&n.tokenIn, &n.tokenOut, &n.costCredits, &n.estCostCNY,
			&n.ttftMS, &n.latencyMS, &n.evalScores, &n.artifactID, &n.createdAt,
		); err != nil {
			nodeRows.Close()
			return nil, nil, err
		}
		nodes = append(nodes, n)
	}
	if err := nodeRows.Err(); err != nil {
		nodeRows.Close()
		return nil, nil, err
	}
	nodeRows.Close()

	if fromNodeID != "" {
		nodes = ancestorPathNodes(nodes, fromNodeID)
		if len(nodes) == 0 {
			return nil, nil, ErrNotFound
		}
	}

	byOldID := make(map[string]int, len(nodes))
	for i, n := range nodes {
		byOldID[n.oldID] = i
	}
	children := make([][]int, len(nodes))
	roots := make([]int, 0)
	for i, n := range nodes {
		if n.oldParentID == "" || n.oldParentID == n.oldID {
			roots = append(roots, i)
			continue
		}
		pi, ok := byOldID[n.oldParentID]
		if !ok {
			// Orphan whose parent is missing: treat as a root.
			roots = append(roots, i)
			continue
		}
		children[pi] = append(children[pi], i)
	}
	order := make([]int, 0, len(nodes))
	visited := make([]bool, len(nodes))
	queue := append([]int{}, roots...)
	for head := 0; head < len(queue); head++ {
		i := queue[head]
		if visited[i] {
			continue
		}
		visited[i] = true
		order = append(order, i)
		queue = append(queue, children[i]...)
	}
	// Remaining nodes (cycles) fall back to orphan roots so the clone never fails.
	for i := range nodes {
		if !visited[i] {
			visited[i] = true
			order = append(order, i)
		}
	}
	return nodes, order, nil
}

// cloneForkArtifacts 读取源项目产物（按节点复刻仅保留被引用者），先于节点插入
// 并返回旧→新 ID 映射。坏 JSON meta / 空标题 / 空 oss_url 置 NULL，绝不因脏数据失败。
func cloneForkArtifacts(ctx context.Context, tx pgx.Tx, sourceProjectID, newProjectID string, nodes []forkNode, fromNodeID string) (map[string]string, error) {
	referencedArtifacts := make(map[string]struct{}, len(nodes))
	for _, n := range nodes {
		if n.artifactID != "" {
			referencedArtifacts[n.artifactID] = struct{}{}
		}
	}

	artRows, err := tx.Query(ctx,
		`SELECT id::text, artifact_type, COALESCE(title, ''), COALESCE(source_code, ''),
		        COALESCE(oss_url, ''), COALESCE(meta::text, ''), safety_checked, created_at
		 FROM artifacts
		 WHERE project_id = $1::uuid
		 ORDER BY created_at ASC, id ASC`,
		sourceProjectID,
	)
	if err != nil {
		return nil, err
	}
	artifacts := make([]forkArtifact, 0, 8)
	for artRows.Next() {
		var a forkArtifact
		if err := artRows.Scan(
			&a.oldID, &a.artifactType, &a.title, &a.sourceCode,
			&a.ossURL, &a.meta, &a.safetyChecked, &a.createdAt,
		); err != nil {
			artRows.Close()
			return nil, err
		}
		if fromNodeID != "" {
			if _, ok := referencedArtifacts[a.oldID]; !ok {
				continue
			}
		}
		artifacts = append(artifacts, a)
	}
	if err := artRows.Err(); err != nil {
		artRows.Close()
		return nil, err
	}
	artRows.Close()

	artifactIDs := make(map[string]string, len(artifacts))
	for _, a := range artifacts {
		var titleParam, ossParam, metaParam any
		if t := truncateRunes(strings.TrimSpace(a.title), 200); t != "" {
			titleParam = t
		}
		if strings.TrimSpace(a.ossURL) != "" {
			ossParam = a.ossURL
		}
		if a.meta != "" && json.Valid([]byte(a.meta)) {
			metaParam = a.meta
		}
		var newArtID string
		err := tx.QueryRow(ctx,
			`INSERT INTO artifacts (project_id, artifact_type, title, source_code, oss_url, meta, safety_checked, created_at)
			 VALUES ($1::uuid, $2, $3, $4, $5, $6::jsonb, $7, $8)
			 RETURNING id::text`,
			newProjectID, a.artifactType, titleParam, a.sourceCode, ossParam, metaParam, a.safetyChecked, a.createdAt,
		).Scan(&newArtID)
		if err != nil {
			return nil, err
		}
		artifactIDs[a.oldID] = newArtID
	}
	return artifactIDs, nil
}

// cloneForkNodes 按拓扑序插入节点，parent_id / artifact_id 经映射表重指向新 ID；
// 映射缺失（孤儿/环）时置 NULL 而非报错。返回旧→新节点 ID 映射。
func cloneForkNodes(ctx context.Context, tx pgx.Tx, newProjectID string, nodes []forkNode, order []int, artifactIDs map[string]string) (map[string]string, error) {
	nodeIDs := make(map[string]string, len(nodes))
	for _, idx := range order {
		n := nodes[idx]
		var parentParam any
		if n.oldParentID != "" {
			if mapped, ok := nodeIDs[n.oldParentID]; ok {
				parentParam = mapped
			}
		}
		var artifactParam any
		if n.artifactID != "" {
			if mapped, ok := artifactIDs[n.artifactID]; ok {
				artifactParam = mapped
			}
		}
		var evalParam any
		if n.evalScores != "" && json.Valid([]byte(n.evalScores)) {
			evalParam = n.evalScores
		}
		branch := truncateRunes(strings.TrimSpace(n.branchLabel), 64)
		if branch == "" {
			branch = "main"
		}
		var newNodeID string
		err := tx.QueryRow(ctx,
			`INSERT INTO conversation_nodes
			 (project_id, parent_id, branch_label, role, content, reasoning,
			  model_provider, model_name, model_filing_no,
			  token_in, token_out, cost_credits, est_cost_cny, ttft_ms, latency_ms,
			  eval_scores, artifact_id, created_at)
			 VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7, $8, $9,
			         $10, $11, $12, $13::numeric, $14, $15, $16::jsonb, $17::uuid, $18)
			 RETURNING id::text`,
			newProjectID, parentParam, branch, n.role, n.content,
			nullableString(n.reasoning), nullableString(n.modelProvider),
			nullableString(n.modelName), nullableString(n.modelFilingNo),
			n.tokenIn, n.tokenOut, n.costCredits, n.estCostCNY,
			nullableInt(int64(n.ttftMS)), nullableInt(int64(n.latencyMS)),
			evalParam, artifactParam, n.createdAt,
		).Scan(&newNodeID)
		if err != nil {
			return nil, err
		}
		nodeIDs[n.oldID] = newNodeID
	}
	return nodeIDs, nil
}

// WHY：随机后缀而非递增序号——避免 slug 被枚举探测，也降低并发碰撞概率；
// 事务内查重 + 最多 5 次重试兜底唯一性。
func allocateForkSlug(ctx context.Context, tx pgx.Tx, title string) (string, error) {
	base := slugBase(title)
	if base == "" {
		base = defaultSlugBase
	}
	for attempt := 0; attempt < 5; attempt++ {
		slug := base + "-fork-" + randomForkHex()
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

// WHY：crypto/rand 失败时用时间种子 LCG 兜底——熵源故障不应让复刻整体失败，
// slug 唯一性仍由 allocateForkSlug 的查重重试保证（此处只需低碰撞概率）。
func randomForkHex() string {
	buf := make([]byte, 3)
	if _, err := rand.Read(buf); err != nil {
		seed := uint64(time.Now().UnixNano())
		for i := range buf {
			seed = seed*6364136223846793005 + 1442695040888963407
			buf[i] = byte(seed >> 33)
		}
	}
	return hex.EncodeToString(buf)
}
