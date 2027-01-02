// 模块职责：服务端 PII / 密钥脱敏引擎（SPEC 4.1）。基于 patterns.go 中按优先级排序的
// 正则规则集，提供命中扫描（Scan / ScanHighRisk）、占位符替换（Mask）与 UCAS 文档级
// 深拷贝脱敏（MaskUCAS）。规则与占位符文案和前端 useRedactor 镜像，保证两端结果一致。
// 调用链路：
//   - repo/redact.go（redactTally.mask → Mask + Scan）← handler.ProjectsHandler.Redact
//     （POST /api/v1/projects/{id}/redact）：草稿一键重脱敏，在单个事务内逐字段改写落库；
//   - handler/visibility.go（highRiskCategories → ScanHighRisk）：切换 public 前的高危
//     阻断门禁，通过后还要经 moderation.go 的 Moderator 机审才允许公开；
//   - MaskUCAS 是整份 UCAS 文档的脱敏入口（当前落库主链路按字段调用 Mask）。
// 关键不变量 / 安全边界：
//   - 纵深防御 + 默认私有：导入时前端已按同一套规则脱敏（import 接口强制
//     redaction_confirmed=true），但服务端不信任客户端产物——提供 /redact 服务端重脱敏，
//     且公开前必定重扫高危残留，任一环节缺失都不会放行 public；
//   - 幂等性：占位符文本（如 [已脱敏_API_KEY]、Bearer [已脱敏_TOKEN]）不匹配任何规则，
//     对已脱敏文本再次 Mask 输出不变、统计为 0，多次重脱敏安全；
//   - Hit.Start/End 是字节偏移（非 rune 下标），与 regexp.FindAllStringIndex 语义一致；
//   - 对外只暴露命中类别与计数，原始命中文本绝不回传调用方或写入日志。

package redactor

import (
	"encoding/json"
	"sort"
	"strings"

	"forkcraft/backend/internal/ucas"
)

type Hit struct {
	Category    Category `json:"category"`
	Severity    Severity `json:"severity"`
	Placeholder string   `json:"placeholder"`
	Start       int      `json:"start"`
	End         int      `json:"end"`
}

type Stats struct {
	SecretsMasked int `json:"secrets_masked"`
	PIIMasked     int `json:"pii_masked"`
}

// Scan finds all non-overlapping sensitive hits, sorted by position.
// 三阶段流水线：候选收集 → 优先级排序 → 贪心去重叠。
func Scan(text string) []Hit {
	if text == "" {
		return nil
	}
	// 1. 遍历规则集收集全部候选命中。digitBoundary 手工检查命中两侧是否紧邻数字：
	// Go RE2 不支持环视断言，只能匹配后补检，避免从长数字串（订单号等）中间
	// 截出"手机号/身份证"造成误报。
	var candidates []Hit
	for _, r := range rules {
		for _, loc := range r.re.FindAllStringIndex(text, -1) {
			start, end := loc[0], loc[1]
			if start >= end {
				continue
			}
			if r.digitBoundary {
				if start > 0 && isDigit(text[start-1]) {
					continue
				}
				if end < len(text) && isDigit(text[end]) {
					continue
				}
			}
			candidates = append(candidates, Hit{
				Category:    r.category,
				Severity:    r.severity,
				Placeholder: r.placeholder,
				Start:       start,
				End:         end,
			})
		}
	}
	if len(candidates) == 0 {
		return nil
	}

	// 2. 稳定排序确定重叠时的取舍优先级：起点升序 → 同起点更长者胜 →
	// 完全同区间时高危（密钥/身份证）胜过中危（手机号等）。SliceStable 保证
	// 平局时保留 rules 声明顺序（高危规则在前），结果可复现。
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].Start != candidates[j].Start {
			return candidates[i].Start < candidates[j].Start
		}
		if candidates[i].End != candidates[j].End {
			return candidates[i].End > candidates[j].End
		}
		return candidates[i].Severity == SeverityHigh && candidates[j].Severity != SeverityHigh
	})

	// 3. 贪心选取不重叠区间：与已选命中重叠的候选直接丢弃。产出的有序不重叠
	// 序列是 Mask 单遍替换的前提，也保证同一段文本不会被两个占位符重复改写。
	selected := make([]Hit, 0, len(candidates))
	lastEnd := -1
	for _, h := range candidates {
		if h.Start < lastEnd {
			continue
		}
		selected = append(selected, h)
		lastEnd = h.End
	}
	return selected
}

// ScanHighRisk returns only hits that block public publishing.
// 高危 = API Key / Bearer Token / 云密钥 / 身份证（见 patterns.go 的 severity）。
// 发布门禁只阻断高危残留；中危（手机号/邮箱/内网IP）靠 Mask 替换兜底而非拒绝发布。
func ScanHighRisk(text string) []Hit {
	all := Scan(text)
	if len(all) == 0 {
		return nil
	}
	var high []Hit
	for _, h := range all {
		if h.Severity == SeverityHigh {
			high = append(high, h)
		}
	}
	return high
}

// Mask replaces every sensitive hit with its placeholder and returns stats.
// 幂等：占位符本身不命中任何规则，因此"导入时前端脱敏 + 服务端重脱敏"两次执行
// 结果稳定，第二次统计为 0，不会重复计数或二次改写。
func Mask(text string) (string, Stats) {
	var stats Stats
	hits := Scan(text)
	if len(hits) == 0 {
		return text, stats
	}

	// hits 已按位置排序且互不重叠：单遍顺序拼接"原文间隙 + 占位符"即可，
	// 无需回退或二次扫描；统计口径见 isSecretCategory。
	var b strings.Builder
	b.Grow(len(text))
	last := 0
	for _, h := range hits {
		b.WriteString(text[last:h.Start])
		b.WriteString(h.Placeholder)
		last = h.End
		if isSecretCategory(h.Category) {
			stats.SecretsMasked++
		} else {
			stats.PIIMasked++
		}
	}
	b.WriteString(text[last:])
	return b.String(), stats
}

// MaskUCAS deep-copies a UCAS document and masks conversation content, reasoning,
// and artifact fields. The input document is never mutated.
// 深拷贝语义：Nodes 切片、各指针字段（ParentClientID/Reasoning/ModelName）、
// Artifacts 及其 Meta（json.RawMessage）全部复制后再脱敏，调用方可安全保留原文
// 用于私有视图。RedactionStats 采用累加（+=）而非覆盖，保留导入阶段已报告的计数。
func MaskUCAS(doc *ucas.Document) (*ucas.Document, Stats) {
	if doc == nil {
		return nil, Stats{}
	}
	out := *doc
	out.Nodes = make([]ucas.Node, len(doc.Nodes))
	var total Stats

	maskField := func(s string) string {
		masked, st := Mask(s)
		total.SecretsMasked += st.SecretsMasked
		total.PIIMasked += st.PIIMasked
		return masked
	}

	for i, node := range doc.Nodes {
		nn := node
		nn.Content = maskField(node.Content)
		if node.ParentClientID != nil {
			p := *node.ParentClientID
			nn.ParentClientID = &p
		}
		if node.Reasoning != nil {
			r := maskField(*node.Reasoning)
			nn.Reasoning = &r
		}
		if node.ModelName != nil {
			m := *node.ModelName
			nn.ModelName = &m
		}
		if node.Artifacts != nil {
			arts := make([]ucas.Artifact, len(node.Artifacts))
			for j, art := range node.Artifacts {
				aa := art
				aa.Title = maskField(art.Title)
				aa.SourceCode = maskField(art.SourceCode)
				if art.Meta != nil {
					aa.Meta = append(json.RawMessage(nil), art.Meta...)
				}
				arts[j] = aa
			}
			nn.Artifacts = arts
		}
		out.Nodes[i] = nn
	}

	out.RedactionStats.SecretsMasked += total.SecretsMasked
	out.RedactionStats.PIIMasked += total.PIIMasked
	return &out, total
}

func isDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

// isSecretCategory 划分统计口径：三类密钥计入 SecretsMasked，
// 其余（含高危的身份证）计入 PIIMasked——severity 决定是否阻断发布，与统计分类无关。
func isSecretCategory(c Category) bool {
	switch c {
	case CategoryAPIKey, CategoryBearerToken, CategoryCloudKey:
		return true
	default:
		return false
	}
}
