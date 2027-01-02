// 模块职责：WorkBuddy 发布页专用提取（Layer 1）——解析 window.__PUBLISH_BOOTSTRAP__
// 引导数据，定位并抓取静态 conversation-data.json 对话数据或 HTML 成品产物，
// 组装为 UCAS v1.0 文档；同时提供 SPA 空壳 HTML 的拒绝守卫。
// 调用链路：extractFromBody → extractFromWorkBuddyBootstrap →
// parseWorkBuddyBootstrap → collectCandidates → fetchWorkBuddyArtifact →
// buildWorkBuddyUCASResult / buildWorkBuddyHTMLArtifactResult。
// 关键不变量 / 安全边界：产物 URL 必须落在 WorkBuddy 产物域名后缀白名单内，
// 且逐跳重定向复验（withArtifactRedirectPolicy）；下载大小受限
// （conversation-data ≤ 8MiB，HTML ≤ ucas.MaxArtifactBytes）；
// 空壳 SPA HTML 直接拒绝（isWorkBuddySPAShellHTML），避免把登录壳当成品导入；
// 所有候选逐个尝试，单个产物失败只跳过该候选，不中断整体提取。

package linkfetch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"forkcraft/backend/internal/ucas"
)

// ---------------------------------------------------------------------------
// Layer 1：WorkBuddy 发布引导（__PUBLISH_BOOTSTRAP__）+ conversation-data.json 提取
// ---------------------------------------------------------------------------

var workBuddyArtifactHostSuffixes = []string{
	"codebuddy.work",
	"workbuddy.cn",
	"workbuddy.link",
	"codebuddy.cn",
}

func isWorkBuddyArtifactHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return false
	}
	for _, suffix := range workBuddyArtifactHostSuffixes {
		if host == suffix || strings.HasSuffix(host, "."+suffix) {
			return true
		}
	}
	return false
}

// WHY：产物域名白名单比页面白名单更窄（仅静态产物托管域）——引导数据里的
// URL 属于页面作者可控内容，必须按不可信输入做与入口同级的 SSRF 校验
// （共享 checkURLSafety），再叠加产物域名后缀白名单。
func validateWorkBuddyArtifactURL(raw string, allowAnyHostForTest bool) (string, error) {
	u, err := checkURLSafety(raw, allowAnyHostForTest)
	if err != nil {
		return "", err
	}
	if !allowAnyHostForTest {
		host := strings.ToLower(u.Hostname())
		if !isWorkBuddyArtifactHost(host) {
			return "", fmt.Errorf("%w: %s", ErrUnsupportedDomain, host)
		}
	}
	return u.String(), nil
}

type wbBootstrapEntry struct {
	name    string
	url     string
	content string
}

type wbBootstrap struct {
	artifactURL string
	entries     []wbBootstrapEntry
}

func parseWorkBuddyBootstrap(rawHTML string) (wbBootstrap, bool) {
	loc := rePublishBootstrap.FindStringIndex(rawHTML)
	if loc == nil {
		return wbBootstrap{}, false
	}
	jsonText, ok := extractJSONValueAt(rawHTML, loc[1])
	if !ok {
		return wbBootstrap{}, false
	}
	var root any
	if err := json.Unmarshal([]byte(jsonText), &root); err != nil {
		return wbBootstrap{}, false
	}
	artifact := findWorkBuddyArtifactObject(root, 4)
	if artifact == nil {
		return wbBootstrap{}, false
	}
	b := wbBootstrap{
		artifactURL: firstStringField(artifact, "url", "artifact_url", "artifactUrl", "src", "href"),
	}
	if rawArtifacts, exists := artifact["artifacts"]; exists {
		b.entries = append(b.entries, parseWorkBuddyArtifactEntries(rawArtifacts, 0)...)
	}
	if len(b.entries) == 0 {
		if rawFiles, exists := artifact["files"]; exists {
			b.entries = append(b.entries, parseWorkBuddyArtifactEntries(rawFiles, 0)...)
		}
	}
	if b.artifactURL == "" && len(b.entries) == 0 {
		return wbBootstrap{}, false
	}
	return b, true
}

func findWorkBuddyArtifactObject(v any, depth int) map[string]any {
	if depth <= 0 {
		return nil
	}
	switch t := v.(type) {
	case map[string]any:
		if raw, ok := t["artifact"]; ok {
			switch a := raw.(type) {
			case map[string]any:
				return a
			case string:
				if strings.TrimSpace(a) != "" {
					return map[string]any{"url": a}
				}
			}
		}
		if _, hasArtifacts := t["artifacts"]; hasArtifacts {
			if _, hasURL := t["url"]; hasURL {
				return t
			}
		}
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if found := findWorkBuddyArtifactObject(t[k], depth-1); found != nil {
				return found
			}
		}
	case []any:
		for _, item := range t {
			if found := findWorkBuddyArtifactObject(item, depth-1); found != nil {
				return found
			}
		}
	}
	return nil
}

func parseWorkBuddyArtifactEntries(v any, depth int) []wbBootstrapEntry {
	if depth > 3 {
		return nil
	}
	var out []wbBootstrapEntry
	switch t := v.(type) {
	case []any:
		for _, item := range t {
			switch it := item.(type) {
			case string:
				ref := strings.TrimSpace(it)
				if ref == "" {
					continue
				}
				out = append(out, wbBootstrapEntry{name: artifactNameFromRef(ref), url: ref})
			case map[string]any:
				name := firstStringField(it, "name", "filename", "file_name", "fileName", "path", "filePath", "file_path", "key", "id", "title")
				ref := firstStringField(it, "url", "download_url", "downloadUrl", "src", "href", "public_url", "publicUrl", "link", "path", "file_path", "filePath")
				content := firstStringField(it, "content", "contents", "text", "source_code", "sourceCode", "data")
				if name == "" {
					name = artifactNameFromRef(ref)
				}
				if ref == "" && name != "" && content == "" {
					ref = name
				}
				if ref == "" && content == "" {
					continue
				}
				out = append(out, wbBootstrapEntry{name: name, url: ref, content: content})
			}
		}
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, key := range keys {
			switch vv := t[key].(type) {
			case string:
				out = append(out, wbBootstrapEntry{name: key, url: vv})
			case map[string]any:
				ref := firstStringField(vv, "url", "download_url", "downloadUrl", "src", "href", "public_url", "publicUrl", "link", "path", "file_path", "filePath")
				content := firstStringField(vv, "content", "contents", "text", "source_code", "sourceCode", "data")
				if ref == "" && content == "" {
					continue
				}
				out = append(out, wbBootstrapEntry{name: key, url: ref, content: content})
			}
		}
	}
	return out
}

func normalizeJSONKey(k string) string {
	k = strings.ToLower(strings.TrimSpace(k))
	replacer := strings.NewReplacer("_", "", "-", "", " ", "")
	return replacer.Replace(k)
}

// WHY：字段名按归一化（去 _/-/空格 + 小写）匹配，兼容各平台 snake_case /
// camelCase 混用的导出格式；键先排序保证多候选命中时结果确定。
func firstStringField(m map[string]any, wanted ...string) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, want := range wanted {
		wnorm := normalizeJSONKey(want)
		for _, k := range keys {
			if normalizeJSONKey(k) != wnorm {
				continue
			}
			if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

func artifactNameFromRef(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	if u, err := url.Parse(ref); err == nil && u.Path != "" {
		base := path.Base(strings.ReplaceAll(u.Path, "\\", "/"))
		if base != "." && base != "/" && base != "" {
			return base
		}
	}
	cleaned := strings.SplitN(ref, "?", 2)[0]
	cleaned = strings.ReplaceAll(cleaned, "\\", "/")
	base := path.Base(cleaned)
	if base == "." || base == "/" {
		return ""
	}
	return base
}

func fileBase(rawPath string) string {
	s := strings.TrimSpace(rawPath)
	if idx := strings.IndexAny(s, "?#"); idx >= 0 {
		s = s[:idx]
	}
	s = strings.ReplaceAll(s, "\\", "/")
	base := path.Base(s)
	if base == "." || base == "/" {
		return ""
	}
	return base
}

func isDirectoryLikeArtifactBase(u *url.URL) bool {
	if u == nil {
		return false
	}
	if strings.HasSuffix(u.Path, "/") {
		return false
	}
	last := path.Base(strings.ReplaceAll(u.Path, "\\", "/"))
	if last == "." || last == "/" || last == "" {
		return true
	}
	return !strings.Contains(last, ".")
}

func resolveBootstrapRef(ref, baseURL, pageURL string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	lower := strings.ToLower(ref)
	if strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") {
		return ref
	}
	var base *url.URL
	if baseURL != "" {
		if parsed, err := url.Parse(baseURL); err == nil && parsed.Host != "" {
			if isDirectoryLikeArtifactBase(parsed) {
				parsed.Path = strings.TrimSuffix(parsed.Path, "/") + "/"
			}
			base = parsed
		}
	}
	if base == nil && pageURL != "" {
		if parsed, err := url.Parse(pageURL); err == nil && parsed.Host != "" {
			base = parsed
		}
	}
	if base == nil {
		return ""
	}
	refURL, err := url.Parse(ref)
	if err != nil || refURL.IsAbs() || refURL.Host != "" {
		return ""
	}
	return base.ResolveReference(refURL).String()
}

func isConversationDataEntry(name, rawRef, resolved string) bool {
	for _, s := range []string{name, rawRef, resolved} {
		if s == "" {
			continue
		}
		if strings.Contains(strings.ToLower(s), "conversation-data.json") {
			return true
		}
	}
	return false
}

func isHTMLArtifactEntry(name, rawRef, resolved string) bool {
	for _, s := range []string{name, rawRef, resolved} {
		if s == "" {
			continue
		}
		p := s
		if u, err := url.Parse(s); err == nil && u.Path != "" {
			p = u.Path
		}
		lower := strings.ToLower(strings.ReplaceAll(p, "\\", "/"))
		if strings.HasSuffix(lower, ".html") || strings.HasSuffix(lower, ".htm") {
			return true
		}
	}
	return false
}

func (b wbBootstrap) collectCandidates(pageURL string) (conv, htmlCandidates []wbBootstrapEntry) {
	seenConv := make(map[string]bool)
	seenHTML := make(map[string]bool)
	addConv := func(entry wbBootstrapEntry) {
		key := entry.url + "|" + entry.name
		if entry.url == "" {
			key = "inline|" + entry.name + "|" + fmt.Sprintf("%d", len(entry.content))
		}
		if seenConv[key] {
			return
		}
		seenConv[key] = true
		conv = append(conv, entry)
	}
	addHTML := func(entry wbBootstrapEntry) {
		key := entry.url + "|" + entry.name
		if entry.url == "" {
			key = "inline|" + entry.name + "|" + fmt.Sprintf("%d", len(entry.content))
		}
		if seenHTML[key] {
			return
		}
		seenHTML[key] = true
		htmlCandidates = append(htmlCandidates, entry)
	}

	if b.artifactURL != "" {
		resolved := resolveBootstrapRef(b.artifactURL, "", pageURL)
		entry := wbBootstrapEntry{name: artifactNameFromRef(b.artifactURL), url: resolved}
		if isConversationDataEntry(entry.name, b.artifactURL, resolved) {
			addConv(entry)
		} else if isHTMLArtifactEntry(entry.name, b.artifactURL, resolved) {
			addHTML(entry)
		}
	}
	for _, entry := range b.entries {
		resolved := resolveBootstrapRef(entry.url, b.artifactURL, pageURL)
		candidate := wbBootstrapEntry{name: entry.name, url: resolved, content: entry.content}
		if isConversationDataEntry(entry.name, entry.url, resolved) {
			addConv(candidate)
			continue
		}
		if isHTMLArtifactEntry(entry.name, entry.url, resolved) {
			addHTML(candidate)
		}
	}
	return conv, htmlCandidates
}

// WHY：产物下载同样逐跳复验产物域名白名单——产物服务器可能 302 到任意地址，
// 只校验首跳 URL 会留下 SSRF 缺口；测试模式（httptest 本地服务）除外。
func withArtifactRedirectPolicy(client *http.Client, opts fetchOptions) *http.Client {
	if client == nil {
		return nil
	}
	c := *client
	if opts.allowAnyHostForTest {
		return &c
	}
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > maxRedirects {
			return fmt.Errorf("too many redirects (max %d)", maxRedirects)
		}
		if _, err := validateWorkBuddyArtifactURL(req.URL.String(), false); err != nil {
			return err
		}
		return nil
	}
	return &c
}

func fetchWorkBuddyArtifact(ctx context.Context, client *http.Client, artifactURL string, maxBytes int64, opts fetchOptions) ([]byte, error) {
	normalized, err := validateWorkBuddyArtifactURL(artifactURL, opts.allowAnyHostForTest)
	if err != nil {
		return nil, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, normalized, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "ForkCraftLinkFetcher/1.0")
	req.Header.Set("Accept", "application/json,text/html;q=0.9,*/*;q=0.5")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.5")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("artifact HTTP %d", resp.StatusCode)
	}
	// WHY：多读 1 字节用于区分“恰好等于上限”与“超限”，超限整体拒绝而非截断，
	// 避免把截断的半个 JSON / HTML 当成完整产物导入。
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > maxBytes {
		return nil, errors.New("artifact exceeds size limit")
	}
	return body, nil
}

type wbConversation struct {
	Version       json.RawMessage `json:"version"`
	Name          string          `json:"name"`
	AssistantName string          `json:"assistantName"`
	Messages      []wbMessage     `json:"messages"`
}

type wbMessage struct {
	ID          string          `json:"id"`
	MessageType string          `json:"messageType"`
	Role        string          `json:"role"`
	Content     []wbContentPart `json:"content"`
}

type wbContentPart struct {
	Type string  `json:"type"`
	Text string  `json:"text"`
	Tool *wbTool `json:"tool"`
}

type wbTool struct {
	Name   string          `json:"name"`
	Args   json.RawMessage `json:"args"`
	Result json.RawMessage `json:"result"`
}

func extractFromWorkBuddyBootstrap(ctx context.Context, match URLMatch, rawHTML, titleHint string, client *http.Client, opts fetchOptions) (*FetchResult, bool) {
	// 步骤 1：解析发布引导；无引导则返回 false，交回通用提取流水线。
	bootstrap, ok := parseWorkBuddyBootstrap(rawHTML)
	if !ok {
		return nil, false
	}
	// 步骤 2：收集去重后的候选（conversation-data 优先，HTML 成品兜底），
	// 并为产物下载换上逐跳白名单复验的重定向策略。
	convCandidates, htmlCandidates := bootstrap.collectCandidates(match.NormalizedURL)
	artifactClient := withArtifactRedirectPolicy(client, opts)

	// 步骤 3：逐个尝试对话数据候选；下载失败可回退引导内联 content，
	// 单个候选失败只跳过，不中断整体提取。
	for _, entry := range convCandidates {
		var data []byte
		if entry.url != "" {
			body, err := fetchWorkBuddyArtifact(ctx, artifactClient, entry.url, maxConversationDataBytes, opts)
			if err == nil {
				data = body
			} else if entry.content == "" {
				continue
			}
		}
		if len(data) == 0 && entry.content != "" {
			data = []byte(entry.content)
		}
		if len(data) == 0 || int64(len(data)) > maxConversationDataBytes || !utf8.Valid(data) {
			continue
		}
		var conv wbConversation
		if err := json.Unmarshal(data, &conv); err != nil {
			continue
		}
		if res, ok := buildWorkBuddyUCASResult(&conv, match, titleHint); ok {
			return res, true
		}
	}

	// 步骤 4：无可用对话数据时，尝试 HTML 成品产物（同样限长 + UTF-8 校验）。
	for _, entry := range htmlCandidates {
		var data []byte
		if entry.url != "" {
			body, err := fetchWorkBuddyArtifact(ctx, artifactClient, entry.url, ucas.MaxArtifactBytes, opts)
			if err == nil {
				data = body
			} else if entry.content == "" {
				continue
			}
		}
		if len(data) == 0 && entry.content != "" {
			if len(entry.content) > ucas.MaxArtifactBytes {
				continue
			}
			data = []byte(entry.content)
		}
		if len(data) == 0 || len(data) > ucas.MaxArtifactBytes || !utf8.Valid(data) {
			continue
		}
		if res, ok := buildWorkBuddyHTMLArtifactResult(string(data), entry.name, match, titleHint); ok {
			return res, true
		}
	}
	return nil, false
}

func buildWorkBuddyUCASResult(conv *wbConversation, match URLMatch, titleHint string) (*FetchResult, bool) {
	if conv == nil {
		return nil, false
	}
	nodes := buildWorkBuddyNodes(conv)
	if len(nodes) == 0 {
		return nil, false
	}
	if len(nodes) > ucas.MaxNodes {
		nodes = nodes[:ucas.MaxNodes]
	}
	title := firstNonEmptyString(
		sanitizeInline(conv.Name),
		sanitizeInline(titleHint),
		sanitizeInline(match.ExtractedTitle),
		"WorkBuddy 对话",
	)
	title = truncateRunes(title, ucas.MaxTitleRunes)
	if strings.TrimSpace(title) == "" {
		title = "WorkBuddy 对话"
	}
	doc := &ucas.Document{
		SchemaVersion:      ucas.SchemaVersion,
		SourcePlatform:     ucas.PlatformWorkBuddy,
		SourceURL:          match.NormalizedURL,
		Title:              title,
		Category:           detectUCASCategory(nodes),
		ExportedAt:         time.Now().UTC().Format(time.RFC3339),
		RedactionConfirmed: false,
		RedactionStats:     ucas.RedactionStats{},
		Nodes:              nodes,
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, false
	}
	return &FetchResult{
		Status:           StatusExtracted,
		DetectedPlatform: "workbuddy",
		PlatformLabel:    "WorkBuddy",
		NormalizedURL:    match.NormalizedURL,
		Title:            title,
		Content:          string(raw),
		Summary:          summarizeNodes(nodes),
		ExportGuide:      match.ExportGuide,
	}, true
}

func buildWorkBuddyHTMLArtifactResult(htmlBody, name string, match URLMatch, titleHint string) (*FetchResult, bool) {
	if strings.TrimSpace(htmlBody) == "" {
		return nil, false
	}
	if isWorkBuddySPAShellHTML(htmlBody) {
		return nil, false
	}
	htmlTitle := sanitizeInline(extractHTMLTitle(htmlBody))
	genericTitle := isGenericWorkBuddyHTMLTitle(htmlTitle)
	if genericTitle {
		htmlTitle = ""
	}
	fallbackName := sanitizeInline(artifactNameFromRef(name))
	titleCandidates := []string{htmlTitle}
	if genericTitle {
		titleCandidates = append(titleCandidates,
			sanitizeInline(titleHint),
			sanitizeInline(match.ExtractedTitle),
			fallbackName,
		)
	} else {
		titleCandidates = append(titleCandidates,
			fallbackName,
			sanitizeInline(titleHint),
			sanitizeInline(match.ExtractedTitle),
		)
	}
	titleCandidates = append(titleCandidates, "WorkBuddy 分享")
	title := firstNonEmptyString(titleCandidates...)
	title = truncateRunes(title, ucas.MaxTitleRunes)
	artifactTitle := truncateRunes(firstNonEmptyString(
		fallbackName,
		htmlTitle,
		title,
		"HTML 产物",
	), 200)
	nodeContent := "已从 WorkBuddy 分享页解析到静态 HTML 产物。"
	if visible := strings.TrimSpace(htmlToMarkdownText(htmlBody)); visible != "" {
		if utf8.RuneCountInString(visible) > 600 {
			visible = string([]rune(visible)[:600]) + "…"
		}
		nodeContent = "WorkBuddy 分享的 HTML 产物页面正文：\n\n" + visible
	}
	nodes := []ucas.Node{{
		ClientID:    "n1",
		BranchLabel: "main",
		Role:        ucas.RoleAssistant,
		Content:     nodeContent,
		Artifacts: []ucas.Artifact{{
			ArtifactType: ucas.ArtifactHTML,
			Title:        artifactTitle,
			SourceCode:   htmlBody,
		}},
	}}
	doc := &ucas.Document{
		SchemaVersion:      ucas.SchemaVersion,
		SourcePlatform:     ucas.PlatformWorkBuddy,
		SourceURL:          match.NormalizedURL,
		Title:              title,
		Category:           ucas.CategoryHTMLApp,
		ExportedAt:         time.Now().UTC().Format(time.RFC3339),
		RedactionConfirmed: false,
		RedactionStats:     ucas.RedactionStats{},
		Nodes:              nodes,
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, false
	}
	return &FetchResult{
		Status:           StatusExtracted,
		DetectedPlatform: "workbuddy",
		PlatformLabel:    "WorkBuddy",
		NormalizedURL:    match.NormalizedURL,
		Title:            title,
		Content:          string(raw),
		Summary:          summarizeNodes(nodes),
		ExportGuide:      match.ExportGuide,
	}, true
}

var workBuddyGenericHTMLTitles = map[string]bool{
	"task share":      true,
	"workbuddy":       true,
	"workbuddy share": true,
	"workbuddy 分享":    true,
}

func isGenericWorkBuddyHTMLTitle(title string) bool {
	normalized := strings.ToLower(strings.TrimSpace(title))
	if normalized == "" {
		return false
	}
	return workBuddyGenericHTMLTitles[normalized]
}

// WHY：SPA 空壳拒绝守卫——“Task Share”标题 + 会话路由脚本是任务分享登录壳的
// 指纹；root/app 挂载点 + 正文不足阈值同样判空壳，避免把登录壳当成品 HTML 导入。
func isWorkBuddySPAShellHTML(htmlBody string) bool {
	lower := strings.ToLower(htmlBody)
	if strings.EqualFold(strings.TrimSpace(extractHTMLTitle(htmlBody)), "Task Share") &&
		strings.Contains(lower, "/page/page_comm/conversation/") {
		return true
	}
	if reSPARoot.MatchString(htmlBody) {
		visible := strings.TrimSpace(htmlToMarkdownText(htmlBody))
		if utf8.RuneCountInString(visible) < minReadableRunes {
			return true
		}
	}
	return false
}

func buildWorkBuddyNodes(conv *wbConversation) []ucas.Node {
	var nodes []ucas.Node
	assistantName := strings.TrimSpace(conv.AssistantName)
	for _, msg := range conv.Messages {
		if len(nodes) >= ucas.MaxNodes {
			break
		}
		role := mapWorkBuddyRole(msg.MessageType, msg.Role)
		var textParts []string
		var reasoningParts []string
		var toolLines []string
		artifacts := make([]ucas.Artifact, 0)
		for _, part := range msg.Content {
			switch strings.ToLower(strings.TrimSpace(part.Type)) {
			case "text":
				if t := strings.TrimSpace(part.Text); t != "" {
					textParts = append(textParts, t)
				}
			case "reasoning":
				if t := strings.TrimSpace(part.Text); t != "" {
					reasoningParts = append(reasoningParts, t)
				}
			case "tool-call":
				if part.Tool == nil {
					continue
				}
				artifact, extracted, line := handleWorkBuddyToolCall(part.Tool)
				if line != "" {
					toolLines = append(toolLines, "- "+line)
				}
				if extracted {
					artifacts = append(artifacts, artifact)
				}
			}
		}
		content := strings.TrimSpace(strings.Join(textParts, "\n\n"))
		if content == "" && len(toolLines) > 0 {
			content = "#### 工具调用\n\n" + strings.Join(toolLines, "\n")
		}
		if content == "" && len(reasoningParts) > 0 {
			content = "（该消息仅包含推理过程，详见 reasoning 字段）"
		}
		if content == "" {
			continue
		}

		var reasoningPtr *string
		if reasoningFull := strings.TrimSpace(strings.Join(reasoningParts, "\n\n")); reasoningFull != "" {
			truncated := truncateUTF8BytesWithNote(reasoningFull, maxReasoningBytes, "\n…（推理内容超过 16000 字节，已截断）")
			reasoningPtr = &truncated
		}

		clientID := fmt.Sprintf("n%d", len(nodes)+1)
		var parentID *string
		if len(nodes) > 0 {
			prev := nodes[len(nodes)-1].ClientID
			parentID = &prev
		}
		var modelName *string
		if role == ucas.RoleAssistant && assistantName != "" {
			m := assistantName
			modelName = &m
		}
		nodes = append(nodes, ucas.Node{
			ClientID:       clientID,
			ParentClientID: parentID,
			BranchLabel:    "main",
			Role:           role,
			Content:        content,
			Reasoning:      reasoningPtr,
			ModelName:      modelName,
			Artifacts:      artifacts,
		})
	}
	return nodes
}

func mapWorkBuddyRole(messageType, fallbackRole string) string {
	raw := strings.ToLower(strings.TrimSpace(messageType))
	if raw == "" {
		raw = strings.ToLower(strings.TrimSpace(fallbackRole))
	}
	switch {
	case raw == "user" || strings.Contains(raw, "user") || raw == "human" || raw == "prompt":
		return ucas.RoleUser
	case raw == "system" || strings.Contains(raw, "system") || raw == "developer":
		return ucas.RoleSystem
	case raw == "assistant" || strings.Contains(raw, "assistant") || raw == "ai" || raw == "model" || raw == "bot":
		return ucas.RoleAssistant
	default:
		return ucas.RoleAssistant
	}
}

func detectUCASCategory(nodes []ucas.Node) string {
	hasImage := false
	for _, node := range nodes {
		for _, art := range node.Artifacts {
			switch art.ArtifactType {
			case ucas.ArtifactHTML:
				return ucas.CategoryHTMLApp
			case ucas.ArtifactImage:
				hasImage = true
			case ucas.ArtifactSVG:
				hasImage = true
			}
		}
		lower := strings.ToLower(node.Content)
		if strings.Contains(lower, "<!doctype html") || strings.Contains(lower, "<html") || strings.Contains(lower, "```html") {
			return ucas.CategoryHTMLApp
		}
		if strings.Contains(lower, "<svg") || (strings.Contains(lower, "![") && strings.Contains(lower, "](")) {
			hasImage = true
		}
	}
	if hasImage {
		return ucas.CategoryImageGallery
	}
	return ucas.CategoryDocReport
}

func summarizeNodes(nodes []ucas.Node) string {
	parts := make([]string, 0, len(nodes))
	for _, n := range nodes {
		if s := strings.TrimSpace(n.Content); s != "" {
			parts = append(parts, s)
		}
	}
	joined := strings.Join(parts, " ")
	if joined == "" {
		return "WorkBuddy 对话记录"
	}
	return summarize(joined)
}

func isHTMLWriteTool(lowerName string) bool {
	switch lowerName {
	case "write", "write_file", "write_to_file", "create_file", "writefile", "createfile", "write_text_file", "save_file":
		return true
	default:
		return false
	}
}

func isHTMLFilePath(rawPath string) bool {
	base := strings.ToLower(fileBase(rawPath))
	return strings.HasSuffix(base, ".html") || strings.HasSuffix(base, ".htm")
}

func looksLikeHTML(s string) bool {
	if strings.TrimSpace(s) == "" {
		return false
	}
	lower := strings.ToLower(s)
	return strings.Contains(lower, "<!doctype html") || strings.Contains(lower, "<html")
}

func decodeToolPayload(raw json.RawMessage) any {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil
	}
	var v any
	if err := json.Unmarshal(trimmed, &v); err != nil {
		return nil
	}
	if s, ok := v.(string); ok {
		nested := strings.TrimSpace(s)
		if strings.HasPrefix(nested, "{") || strings.HasPrefix(nested, "[") {
			var parsed any
			if json.Unmarshal([]byte(nested), &parsed) == nil {
				return parsed
			}
		}
		return s
	}
	return v
}

var (
	wbToolPathKeys    = []string{"file_path", "filepath", "path", "filename", "file_name", "file", "target_file", "uri", "destination", "output_file"}
	wbToolContentKeys = []string{"content", "contents", "file_content", "new_content", "code", "body", "source", "html", "text"}
)

func lookupToolString(v any, wantedKeys []string) string {
	return lookupToolStringDepth(v, wantedKeys, 4)
}

func lookupToolStringDepth(v any, wantedKeys []string, depth int) string {
	if depth <= 0 {
		return ""
	}
	switch t := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, want := range wantedKeys {
			wnorm := normalizeJSONKey(want)
			for _, k := range keys {
				if normalizeJSONKey(k) != wnorm {
					continue
				}
				if s, ok := t[k].(string); ok && strings.TrimSpace(s) != "" {
					return s
				}
			}
		}
		for _, k := range keys {
			if s := lookupToolStringDepth(t[k], wantedKeys, depth-1); s != "" {
				return s
			}
		}
	case []any:
		for _, item := range t {
			if s := lookupToolStringDepth(item, wantedKeys, depth-1); s != "" {
				return s
			}
		}
	}
	return ""
}

func handleWorkBuddyToolCall(tool *wbTool) (ucas.Artifact, bool, string) {
	name := strings.TrimSpace(tool.Name)
	if name == "" {
		name = "tool"
	}
	lowerName := strings.ToLower(name)
	args := decodeToolPayload(tool.Args)
	result := decodeToolPayload(tool.Result)
	pathValue := lookupToolString(args, wbToolPathKeys)
	if pathValue == "" {
		pathValue = lookupToolString(result, wbToolPathKeys)
	}

	var artifact ucas.Artifact
	extracted := false
	if isHTMLWriteTool(lowerName) {
		contentValue := lookupToolString(args, wbToolContentKeys)
		if contentValue == "" {
			contentValue = lookupToolString(result, wbToolContentKeys)
		}
		if contentValue == "" {
			if s, ok := result.(string); ok && looksLikeHTML(s) {
				contentValue = s
			}
		}
		if pathValue != "" && isHTMLFilePath(pathValue) && looksLikeHTML(contentValue) && len([]byte(contentValue)) <= ucas.MaxArtifactBytes {
			artifactTitle := truncateRunes(firstNonEmptyString(
				sanitizeInline(fileBase(pathValue)),
				sanitizeInline(extractHTMLTitle(contentValue)),
				"HTML 产物",
			), 200)
			artifact = ucas.Artifact{
				ArtifactType: ucas.ArtifactHTML,
				Title:        artifactTitle,
				SourceCode:   contentValue,
			}
			extracted = true
		}
	}

	safeName := sanitizeInline(name)
	if extracted {
		return artifact, true, fmt.Sprintf("调用工具 `%s` 写入 `%s`（%s，已提取为 HTML 产物）", safeName, artifact.Title, formatByteSize(len(artifact.SourceCode)))
	}
	if isHTMLWriteTool(lowerName) && pathValue != "" {
		return artifact, false, fmt.Sprintf("调用工具 `%s` 写入 `%s`", safeName, truncateRunes(sanitizeInline(fileBase(pathValue)), 120))
	}
	if pathValue != "" {
		return artifact, false, fmt.Sprintf("调用工具 `%s` 处理 `%s`", safeName, truncateRunes(sanitizeInline(fileBase(pathValue)), 120))
	}
	return artifact, false, fmt.Sprintf("调用工具 `%s`", safeName)
}

func formatByteSize(n int) string {
	if n >= 1024 {
		return fmt.Sprintf("%.1f KB", float64(n)/1024.0)
	}
	return fmt.Sprintf("%d B", n)
}

func truncateUTF8BytesWithNote(s string, maxBytes int, note string) string {
	if len(s) <= maxBytes {
		return s
	}
	budget := maxBytes - len(note)
	if budget < 0 {
		budget = 0
	}
	b := []byte(s)
	for budget > 0 && budget < len(b) && !utf8.RuneStart(b[budget]) {
		budget--
	}
	return string(b[:budget]) + note
}

func truncateRunes(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max])
}

func firstNonEmptyString(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
