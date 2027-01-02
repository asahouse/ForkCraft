// 模块职责：通用 HTML / JSON / 前端 hydration 状态提取器（Layer 1 的解析后端），
// 覆盖各上游模型平台分享页常见的数据结构（消息数组、mapping 消息树、SSR 注水状态）。
// 调用链路：linkfetch.go 的 fetchAndExtract / extractFromBody →
// extractTitleHint / extractFromJSONBytes / extractFromHydrationState /
// htmlToMarkdownText / isLoginWall；workbuddy.go 与 renderer.go 复用其中的
// sanitizeInline / extractHTMLTitle / summarize 等纯函数工具。
// 关键不变量 / 安全边界：只做纯文本与结构解析，不发起任何网络请求；
// 递归遍历均有深度上限（防恶意深嵌套 JSON 造成栈 / CPU 耗尽）；
// 提取失败一律返回 ok=false 交由调用方降级，绝不 panic。

package linkfetch

import (
	"encoding/json"
	"fmt"
	"html"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// ---------------------------------------------------------------------------
// 通用 HTML 解析：标题线索、正文转 Markdown、登录墙识别
// ---------------------------------------------------------------------------

var (
	reTitle        = regexp.MustCompile(`(?is)<title[^>]*>([\s\S]*?)</title>`)
	reMetaTag      = regexp.MustCompile(`(?is)<meta\b[^>]*>`)
	reAttrName     = regexp.MustCompile(`(?is)(?:property|name)\s*=\s*["']([^"']+)["']`)
	reAttrContent  = regexp.MustCompile(`(?is)content\s*=\s*["']([^"']*)["']`)
	reComment      = regexp.MustCompile(`(?is)<!--[\s\S]*?-->`)
	reStripContent = regexp.MustCompile(`(?is)<script\b[^>]*>[\s\S]*?</script>|<style\b[^>]*>[\s\S]*?</style>|<noscript\b[^>]*>[\s\S]*?</noscript>|<template\b[^>]*>[\s\S]*?</template>|<svg\b[^>]*>[\s\S]*?</svg>|<head\b[^>]*>[\s\S]*?</head>`)
	rePre          = regexp.MustCompile(`(?is)<pre\b[^>]*>([\s\S]*?)</pre>`)
	reBlockTags    = regexp.MustCompile(`(?is)</?(?:p|div|br|li|ul|ol|tr|td|th|table|section|article|header|footer|main|nav|aside|h[1-6]|blockquote|figure|figcaption|hr|dt|dd)\b[^>]*>`)
	reAnyTag       = regexp.MustCompile(`(?is)<[^>]+>`)
	reSpaces       = regexp.MustCompile(`[ \t\f\v\x{00a0}]+`)
	reBlankLines   = regexp.MustCompile(`\n{3,}`)
)

func extractTitleHint(body []byte, contentType string) string {
	if len(body) == 0 {
		return ""
	}
	if strings.Contains(strings.ToLower(contentType), "json") {
		var obj map[string]any
		if json.Unmarshal(body, &obj) == nil {
			for _, key := range []string{"title", "conversation_title", "chat_title"} {
				if s, ok := obj[key].(string); ok {
					if cleaned := sanitizeInline(s); cleaned != "" {
						return cleaned
					}
				}
			}
		}
		return ""
	}
	return extractHTMLTitle(string(body))
}

func extractHTMLTitle(rawHTML string) string {
	for _, tag := range reMetaTag.FindAllString(rawHTML, -1) {
		nameMatch := reAttrName.FindStringSubmatch(tag)
		if len(nameMatch) < 2 {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(nameMatch[1]))
		if name != "og:title" && name != "twitter:title" {
			continue
		}
		contentMatch := reAttrContent.FindStringSubmatch(tag)
		if len(contentMatch) >= 2 {
			if title := sanitizeInline(contentMatch[1]); title != "" {
				return title
			}
		}
	}
	if m := reTitle.FindStringSubmatch(rawHTML); len(m) >= 2 {
		return sanitizeInline(m[1])
	}
	return ""
}

func sanitizeInline(s string) string {
	s = html.UnescapeString(s)
	s = strings.Join(strings.Fields(s), " ")
	const maxRunes = 200
	if utf8.RuneCountInString(s) > maxRunes {
		s = string([]rune(s)[:maxRunes])
	}
	return s
}

// WHY：先把 <pre> 代码块抽出为占位符再做标签剥离，最后回填为 ``` 围栏——
// 否则代码内的缩进/换行会被块级标签清洗逻辑破坏，代码块是导入内容的重要组成。
func htmlToMarkdownText(raw string) string {
	s := reComment.ReplaceAllString(raw, " ")
	s = reStripContent.ReplaceAllString(s, " ")

	var codeBlocks []string
	s = rePre.ReplaceAllStringFunc(s, func(match string) string {
		inner := rePre.FindStringSubmatch(match)
		if len(inner) < 2 {
			return " "
		}
		code := reAnyTag.ReplaceAllString(inner[1], "")
		code = html.UnescapeString(code)
		code = strings.Trim(code, "\r\n")
		idx := len(codeBlocks)
		codeBlocks = append(codeBlocks, code)
		return fmt.Sprintf("\n\x00CODEBLOCK%d\x00\n", idx)
	})

	s = reBlockTags.ReplaceAllString(s, "\n")
	s = reAnyTag.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)

	for i, code := range codeBlocks {
		token := fmt.Sprintf("\x00CODEBLOCK%d\x00", i)
		s = strings.Replace(s, token, "```\n"+code+"\n```", 1)
	}
	return normalizeText(s)
}

func normalizeText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		line = reSpaces.ReplaceAllString(line, " ")
		lines[i] = strings.TrimRight(line, " ")
	}
	s = strings.Join(lines, "\n")
	s = reBlankLines.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

var loginWallMarkers = []string{
	"请先登录", "请登录后", "登录后查看", "登录后继续", "登录以继续",
	"验证码", "人机验证", "安全验证", "滑动验证", "滑块验证",
	"captcha", "verify you are human", "checking your browser",
	"just a moment", "enable javascript and cookies to continue",
	"sign in to continue", "log in to continue", "login required",
	"access denied", "please log in", "please sign in",
}

func isLoginWall(text string) bool {
	lower := strings.ToLower(text)
	for _, marker := range loginWallMarkers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func summarize(content string) string {
	collapsed := strings.Join(strings.Fields(content), " ")
	const maxRunes = 140
	if utf8.RuneCountInString(collapsed) <= maxRunes {
		return collapsed
	}
	return string([]rune(collapsed)[:maxRunes]) + "…"
}

// ---------------------------------------------------------------------------
// JSON 对话结构提取：消息数组 / mapping 消息树 / 标题探测
// ---------------------------------------------------------------------------

func extractFromJSONBytes(data []byte) (string, string, bool) {
	var root any
	if err := json.Unmarshal(data, &root); err != nil {
		return "", "", false
	}
	msgs := findBestMessages(root)
	if len(msgs) == 0 {
		return "", "", false
	}
	content := formatMessages(msgs)
	if content == "" {
		return "", "", false
	}
	return findTitleInJSON(root), content, true
}

type extractedMessage struct {
	role  string
	text  string
	order float64
}

// WHY：分享页 JSON 常同时包含预览摘要与完整对话等多种候选结构，
// 取“消息条数最多”的候选最接近完整对话；深度上限 12 防恶意深嵌套耗尽资源。
func findBestMessages(root any) []extractedMessage {
	var best []extractedMessage
	var walk func(v any, depth int)
	walk = func(v any, depth int) {
		if depth > 12 {
			return
		}
		switch t := v.(type) {
		case map[string]any:
			if raw, ok := t["mapping"]; ok {
				if msgs := messagesFromMapping(raw); len(msgs) > len(best) {
					best = msgs
				}
			}
			for _, key := range []string{"messages", "chat_messages", "conversation"} {
				if raw, ok := t[key]; ok {
					if msgs := parseMessageArray(raw); len(msgs) > len(best) {
						best = msgs
					}
				}
			}
			if raw, ok := t["nodes"]; ok {
				if msgs := messagesFromNodes(raw); len(msgs) > len(best) {
					best = msgs
				}
			}
			for _, val := range t {
				walk(val, depth+1)
			}
		case []any:
			for _, val := range t {
				walk(val, depth+1)
			}
		}
	}
	walk(root, 0)
	return best
}

func findTitleInJSON(root any) string {
	for _, key := range []string{"conversation_title", "chat_title", "title"} {
		if s := findStringForKey(root, key, 8); s != "" {
			return sanitizeInline(s)
		}
	}
	return ""
}

func findStringForKey(v any, key string, depth int) string {
	if depth <= 0 {
		return ""
	}
	switch t := v.(type) {
	case map[string]any:
		if val, ok := t[key]; ok {
			if s, ok := val.(string); ok && strings.TrimSpace(s) != "" {
				return s
			}
		}
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if s := findStringForKey(t[k], key, depth-1); s != "" {
				return s
			}
		}
	case []any:
		for _, item := range t {
			if s := findStringForKey(item, key, depth-1); s != "" {
				return s
			}
		}
	}
	return ""
}

func messagesFromNodes(v any) []extractedMessage {
	switch t := v.(type) {
	case []any:
		if msgs := parseMessageArray(t); len(msgs) > 0 {
			return msgs
		}
		return nil
	case map[string]any:
		return messagesFromMapping(t)
	default:
		return nil
	}
}

func messagesFromMapping(v any) []extractedMessage {
	switch t := v.(type) {
	case []any:
		return parseMessageArray(t)
	case map[string]any:
		return messagesFromMappingObject(t)
	default:
		return nil
	}
}

// WHY：mapping 是以消息 ID 为键、parent/children 关联的消息树（支持分支对话）。
// 重建顺序：先补齐父子双向链接 → 按 create_time 稳定排序 → 从根 DFS 展开；
// visited 集合防环；DFS 后仍不可达的节点按时间序补录，保证不静默丢消息。
func messagesFromMappingObject(obj map[string]any) []extractedMessage {
	nodes := make(map[string]map[string]any, len(obj))
	for id, raw := range obj {
		if m, ok := raw.(map[string]any); ok {
			nodes[id] = m
		}
	}
	if len(nodes) == 0 {
		return nil
	}

	parentOf := make(map[string]string, len(nodes))
	childrenOf := make(map[string][]string, len(nodes))
	hasParentInfo := false
	for id, node := range nodes {
		if p, ok := node["parent"].(string); ok && p != "" {
			parentOf[id] = p
			hasParentInfo = true
		}
		if children, ok := node["children"].([]any); ok && len(children) > 0 {
			hasParentInfo = true
			for _, c := range children {
				cs, ok := c.(string)
				if !ok || cs == "" {
					continue
				}
				childrenOf[id] = append(childrenOf[id], cs)
				if _, exists := parentOf[cs]; !exists {
					parentOf[cs] = id
				}
			}
		}
	}
	// Also infer parent links from explicit parent fields.
	for id, p := range parentOf {
		if _, valid := nodes[id]; !valid {
			continue
		}
		if _, exists := nodes[p]; !exists {
			continue
		}
		if !containsString(childrenOf[p], id) {
			childrenOf[p] = append(childrenOf[p], id)
		}
	}

	sortIDs := func(ids []string) {
		sort.SliceStable(ids, func(i, j int) bool {
			ti, oki := createTimeOf(nodes[ids[i]])
			tj, okj := createTimeOf(nodes[ids[j]])
			if oki && okj && ti != tj {
				return ti < tj
			}
			if oki != okj {
				return oki
			}
			return ids[i] < ids[j]
		})
	}
	for parent := range childrenOf {
		sortIDs(childrenOf[parent])
	}

	var roots []string
	if hasParentInfo {
		for id := range nodes {
			p, ok := parentOf[id]
			if !ok || p == "" {
				roots = append(roots, id)
				continue
			}
			if _, exists := nodes[p]; !exists {
				roots = append(roots, id)
			}
		}
	} else {
		for id := range nodes {
			roots = append(roots, id)
		}
	}
	sortIDs(roots)

	visited := make(map[string]bool, len(nodes))
	var out []extractedMessage
	var visit func(id string)
	visit = func(id string) {
		if visited[id] {
			return
		}
		visited[id] = true
		node, ok := nodes[id]
		if !ok {
			return
		}
		msgObj := node
		if inner, ok := node["message"].(map[string]any); ok {
			msgObj = inner
		}
		if msg, ok := parseMessageObject(msgObj); ok {
			if t, ok := createTimeOf(node); ok {
				msg.order = t
			} else if t, ok := createTimeOf(msgObj); ok {
				msg.order = t
			}
			out = append(out, msg)
		}
		for _, child := range childrenOf[id] {
			visit(child)
		}
	}
	for _, root := range roots {
		visit(root)
	}
	if len(visited) < len(nodes) {
		var remaining []string
		for id := range nodes {
			if !visited[id] {
				remaining = append(remaining, id)
			}
		}
		sortIDs(remaining)
		for _, id := range remaining {
			visit(id)
		}
	}
	return out
}

func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}

func createTimeOf(node map[string]any) (float64, bool) {
	for _, key := range []string{"create_time", "created_at", "timestamp"} {
		if val, ok := node[key]; ok {
			if f, ok := toFloat(val); ok {
				return f, true
			}
		}
	}
	return 0, false
}

func toFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case float32:
		return float64(t), true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

func parseMessageArray(v any) []extractedMessage {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]extractedMessage, 0, len(arr))
	for _, item := range arr {
		if msg, ok := parseMessageObject(item); ok {
			out = append(out, msg)
		}
	}
	return out
}

func parseMessageObject(v any) (extractedMessage, bool) {
	obj, ok := v.(map[string]any)
	if !ok {
		return extractedMessage{}, false
	}
	role := extractRole(obj)
	text := extractMessageContent(obj)
	text = strings.TrimSpace(text)
	if text == "" {
		return extractedMessage{}, false
	}
	return extractedMessage{role: normalizeRole(role), text: text}, true
}

func extractRole(obj map[string]any) string {
	for _, key := range []string{"role", "sender", "type"} {
		if s, ok := obj[key].(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	if author, ok := obj["author"]; ok {
		switch a := author.(type) {
		case string:
			if strings.TrimSpace(a) != "" {
				return a
			}
		case map[string]any:
			if s, ok := a["role"].(string); ok {
				return s
			}
			if s, ok := a["name"].(string); ok {
				return s
			}
		}
	}
	return ""
}

func extractMessageContent(obj map[string]any) string {
	for _, key := range []string{"content", "text", "message", "parts", "response", "value"} {
		val, ok := obj[key]
		if !ok || val == nil {
			continue
		}
		if s := extractTextValue(val); strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

func extractTextValue(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []any:
		parts := make([]string, 0, len(t))
		for _, item := range t {
			if s := extractTextValue(item); strings.TrimSpace(s) != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "\n")
	case map[string]any:
		for _, key := range []string{"text", "parts", "content", "value"} {
			if val, ok := t[key]; ok {
				if s := extractTextValue(val); strings.TrimSpace(s) != "" {
					return s
				}
			}
		}
		return ""
	default:
		return ""
	}
}

func normalizeRole(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "user", "human", "member", "prompt":
		return "user"
	case "assistant", "ai", "model", "bot", "gpt", "chatbot":
		return "assistant"
	case "system", "developer":
		return "system"
	default:
		return strings.TrimSpace(raw)
	}
}

func formatMessages(msgs []extractedMessage) string {
	var b strings.Builder
	for _, m := range msgs {
		text := strings.TrimSpace(m.text)
		if text == "" {
			continue
		}
		b.WriteString("### ")
		b.WriteString(roleHeading(m.role))
		b.WriteString("\n\n")
		b.WriteString(text)
		b.WriteString("\n\n")
	}
	return strings.TrimSpace(b.String())
}

func roleHeading(role string) string {
	switch normalizeRole(role) {
	case "user":
		return "用户"
	case "assistant":
		return "助手"
	case "system":
		return "系统"
	case "":
		return "消息"
	default:
		return role
	}
}

// ---------------------------------------------------------------------------
// Layer 1：前端 hydration 注水状态提取（__NEXT_DATA__ / __NUXT__ 等）
// ---------------------------------------------------------------------------

var (
	reSPARoot          = regexp.MustCompile(`(?is)<div\b[^>]*\bid\s*=\s*["'](?:root|app)["'][^>]*>`)
	reHydrationScript  = regexp.MustCompile(`(?is)<script[^>]*\bid\s*=\s*["'](?:__NEXT_DATA__|__INITIAL_STATE__)["'][^>]*>([\s\S]*?)</script>`)
	reHydrationAssign  = regexp.MustCompile(`(?is)(?:window\s*\.\s*)?(?:__INITIAL_STATE__|__NUXT__|__INITIAL_DATA__|_ROUTER_DATA|__APP_STATE__)\s*=\s*`)
	rePublishBootstrap = regexp.MustCompile(`window\s*\.\s*__PUBLISH_BOOTSTRAP__\s*=\s*`)
)

func extractFromHydrationState(rawHTML string) (string, string, bool) {
	for _, m := range reHydrationScript.FindAllStringSubmatch(rawHTML, -1) {
		if len(m) < 2 {
			continue
		}
		if title, content, ok := extractFromJSONBytes([]byte(strings.TrimSpace(m[1]))); ok && content != "" {
			return title, content, true
		}
	}
	for _, loc := range reHydrationAssign.FindAllStringIndex(rawHTML, -1) {
		jsonText, ok := extractJSONValueAt(rawHTML, loc[1])
		if !ok {
			continue
		}
		if title, content, ok := extractFromJSONBytes([]byte(jsonText)); ok && content != "" {
			return title, content, true
		}
	}
	return "", "", false
}

// WHY：赋值语句右侧的 JSON 无法用正则截取（嵌套括号不可配对），
// 这里用括号深度扫描器并正确跳过字符串字面量与转义，找到完整 JSON 值边界。
func extractJSONValueAt(s string, start int) (string, bool) {
	for start < len(s) {
		switch s[start] {
		case ' ', '\t', '\r', '\n':
			start++
		default:
			goto parsedStart
		}
	}
	return "", false

parsedStart:
	if start >= len(s) || (s[start] != '{' && s[start] != '[') {
		return "", false
	}
	depth := 0
	inString := false
	escaped := false
	for i := start; i < len(s); i++ {
		c := s[i]
		if inString {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == '"' {
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{', '[':
			depth++
		case '}', ']':
			depth--
			if depth == 0 {
				return s[start : i+1], true
			}
		}
	}
	return "", false
}
