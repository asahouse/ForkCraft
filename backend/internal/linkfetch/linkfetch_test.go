package linkfetch

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRecognizeURLSupportedPlatforms(t *testing.T) {
	cases := []struct {
		rawURL   string
		platform string
	}{
		{"https://qoder.com/share/1", "qoder"},
		{"https://work.qoder.cn/c/2", "qoder"},
		{"https://www.trae.cn/share/1", "trae"},
		{"https://trae.ai/share/2", "trae"},
		{"https://agent.minimaxi.com/x", "minimax"},
		{"https://minimax.chat/x", "minimax"},
		{"https://www.hailuoai.com/x", "minimax"},
		{"https://chat.deepseek.com/share/abc", "deepseek"},
		{"https://www.doubao.com/thread/1", "doubao"},
		{"https://kimi.moonshot.cn/chat/1", "kimi"},
		{"https://www.kimi.com/chat/1", "kimi"},
		{"https://chat.qwen.ai/c/1", "qwen"},
		{"https://tongyi.aliyun.com/qianwen/1", "qwen"},
		{"https://chatglm.cn/main/detail/1", "zhipu"},
		{"https://chat.z.ai/c/1", "zhipu"},
		{"https://yuanbao.tencent.com/chat/1", "yuanbao"},
		{"https://yb.tencent.com/x", "yuanbao"},
		{"https://meeting.tencent.com/x", "yuanbao"},
		{"https://yiyan.baidu.com/share/1", "wenxin"},
		{"https://yuewen.cn/chat/1", "stepfun"},
		{"https://stepfun.com/x", "stepfun"},
		{"https://chatgpt.com/share/1", "chatgpt"},
		{"https://chat.openai.com/share/1", "chatgpt"},
		{"https://claude.ai/share/1", "claude"},
		{"https://cursor.com/share/1", "cursor"},
		{"https://docs.cursor.sh/x", "cursor"},
		{"https://workbuddy.link/p/mYevincXs9vPI3Yvpyi9ly", "workbuddy"},
		{"https://www.workbuddy.cn/x", "workbuddy"},
		{"https://workbuddy.qq.com/x", "workbuddy"},
		{"https://codebuddy.cn/x", "workbuddy"},
		{"https://codebuddy.ai/x", "workbuddy"},
	}
	for _, tc := range cases {
		t.Run(tc.rawURL, func(t *testing.T) {
			match, err := RecognizeURL(tc.rawURL)
			if err != nil {
				t.Fatalf("RecognizeURL(%q) error: %v", tc.rawURL, err)
			}
			if match.Platform != tc.platform {
				t.Errorf("platform = %q, want %q", match.Platform, tc.platform)
			}
			if match.PlatformLabel == "" || match.ExportGuide == "" || match.Host == "" {
				t.Errorf("match missing label/guide/host: %+v", match)
			}
			if !strings.HasPrefix(match.NormalizedURL, "https://") {
				t.Errorf("normalized url = %q, want https prefix", match.NormalizedURL)
			}
		})
	}
}

func TestRecognizeShareInviteTextWorkBuddy(t *testing.T) {
	input := "【WorkBuddy】制作像素风格类八方旅人游戏\nhttps://workbuddy.link/p/mYevincXs9vPI3Yvpyi9ly?shareId=40dcf1ea-b15a-4ef4-a50b-5a90d8b0f701&ext2=copy_link"
	match, err := RecognizeURL(input)
	if err != nil {
		t.Fatalf("RecognizeURL() error: %v", err)
	}
	wantURL := "https://workbuddy.link/p/mYevincXs9vPI3Yvpyi9ly?shareId=40dcf1ea-b15a-4ef4-a50b-5a90d8b0f701&ext2=copy_link"
	if match.NormalizedURL != wantURL {
		t.Errorf("normalized url = %q, want %q", match.NormalizedURL, wantURL)
	}
	if match.Platform != "workbuddy" {
		t.Errorf("platform = %q, want workbuddy", match.Platform)
	}
	if match.ExtractedTitle != "制作像素风格类八方旅人游戏" {
		t.Errorf("extracted title = %q, want %q", match.ExtractedTitle, "制作像素风格类八方旅人游戏")
	}
	if match.Host != "workbuddy.link" {
		t.Errorf("host = %q", match.Host)
	}
}

func TestRecognizeShareInviteTextDomesticPlatforms(t *testing.T) {
	cases := []struct {
		name      string
		input     string
		platform  string
		wantURL   string
		wantTitle string
	}{
		{
			name:      "doubao with prefix",
			input:     "【豆包】番茄牛腩详细做法\nhttps://www.doubao.com/thread/abc123",
			platform:  "doubao",
			wantURL:   "https://www.doubao.com/thread/abc123",
			wantTitle: "番茄牛腩详细做法",
		},
		{
			name:      "yuanbao with boilerplate",
			input:     "【腾讯元宝】分享自元宝：帮我写个周报模板\nhttps://yuanbao.tencent.com/chat/1",
			platform:  "yuanbao",
			wantURL:   "https://yuanbao.tencent.com/chat/1",
			wantTitle: "帮我写个周报模板",
		},
		{
			name:      "click to view boilerplate",
			input:     "点击查看：像素风游戏生成记录 https://workbuddy.link/p/xyz。",
			platform:  "workbuddy",
			wantURL:   "https://workbuddy.link/p/xyz",
			wantTitle: "像素风游戏生成记录",
		},
		{
			name:      "bracket tag and trailing punctuation",
			input:     "[WorkBuddy] 旅行手账网页\nhttps://workbuddy.link/p/abc）",
			platform:  "workbuddy",
			wantURL:   "https://workbuddy.link/p/abc",
			wantTitle: "旅行手账网页",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			match, err := RecognizeURL(tc.input)
			if err != nil {
				t.Fatalf("RecognizeURL() error: %v", err)
			}
			if match.Platform != tc.platform {
				t.Errorf("platform = %q, want %q", match.Platform, tc.platform)
			}
			if match.NormalizedURL != tc.wantURL {
				t.Errorf("normalized url = %q, want %q", match.NormalizedURL, tc.wantURL)
			}
			if match.ExtractedTitle != tc.wantTitle {
				t.Errorf("extracted title = %q, want %q", match.ExtractedTitle, tc.wantTitle)
			}
		})
	}
}

func TestRecognizeShareInviteTextRejectsUnsafeLinks(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		wantErr error
	}{
		{
			name:    "non allowlisted domain",
			input:   "【豆包】好玩的游戏\nhttps://evil.example.com/share/1",
			wantErr: ErrUnsupportedDomain,
		},
		{
			name:    "http link in invite text",
			input:   "【元宝】帮我写个文案\nhttp://yuanbao.tencent.com/chat/1",
			wantErr: ErrInvalidURL,
		},
		{
			name:    "no url at all",
			input:   "【WorkBuddy】只是一段没有链接的分享文字",
			wantErr: ErrInvalidURL,
		},
		{
			name:    "userinfo in extracted link",
			input:   "【WorkBuddy】标题\nhttps://user:pass@workbuddy.link/p/abc",
			wantErr: ErrInvalidURL,
		},
		{
			name:    "non standard port in extracted link",
			input:   "【WorkBuddy】标题\nhttps://workbuddy.link:8443/p/abc",
			wantErr: ErrInvalidURL,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := RecognizeURL(tc.input)
			if err == nil {
				t.Fatalf("RecognizeURL(%q) expected error", tc.input)
			}
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("error = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestFetchAndExtractFallsBackToExtractedTitle(t *testing.T) {
	page := `<!DOCTYPE html><html><head></head><body><div id="root"></div><script src="/bundle.js"></script></body></html>`
	var gotExtracted string
	res := doFetchAgainstServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(page))
	}, func(base string) string {
		return "【WorkBuddy】页面无标题时的回退标题\n" + base + "/p/demo"
	})
	gotExtracted = res.TitleHint
	if res.Status != StatusManualAssist {
		t.Fatalf("status = %q, want manual_assist", res.Status)
	}
	if gotExtracted != "页面无标题时的回退标题" {
		t.Errorf("title_hint = %q, want %q", gotExtracted, "页面无标题时的回退标题")
	}
}

func TestRecognizeURLNormalizesHostPortAndFragment(t *testing.T) {
	match, err := RecognizeURL("HTTPS://Chat.DeepSeek.com:443/share/abc?x=1#frag")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if match.NormalizedURL != "https://chat.deepseek.com/share/abc?x=1" {
		t.Errorf("normalized = %q", match.NormalizedURL)
	}
	if match.Host != "chat.deepseek.com" {
		t.Errorf("host = %q", match.Host)
	}
}

func TestRecognizeURLRejectsInvalidURLs(t *testing.T) {
	cases := []struct {
		name    string
		rawURL  string
		wantErr error
	}{
		{"empty", "", ErrInvalidURL},
		{"http scheme", "http://chat.deepseek.com/share/x", ErrInvalidURL},
		{"ftp scheme", "ftp://qoder.com/x", ErrInvalidURL},
		{"javascript scheme", "javascript:alert(1)", ErrInvalidURL},
		{"missing scheme", "chat.deepseek.com/share/x", ErrInvalidURL},
		{"userinfo", "https://user:pass@qoder.com/x", ErrInvalidURL},
		{"username only", "https://user@qoder.com/x", ErrInvalidURL},
		{"non standard port", "https://qoder.com:8443/x", ErrInvalidURL},
		{"empty port", "https://qoder.com:/x", ErrInvalidURL},
		{"leading whitespace", " https://qoder.com/x", ErrInvalidURL},
		{"embedded whitespace", "https://qoder.com/x y", ErrInvalidURL},
		{"newline", "https://qoder.com/x\n", ErrInvalidURL},
		{"backslash", "https://qoder.com\\@evil.com/x", ErrInvalidURL},
		{"ip literal", "https://127.0.0.1/x", ErrInvalidURL},
		{"invalid hostname labels", "https://-bad.qoder.com/x", ErrInvalidURL},
		{"double dot host", "https://qoder..com/x", ErrInvalidURL},
		{"trailing dot host", "https://qoder.com./x", ErrInvalidURL},
		{"unknown domain", "https://evil.example.com/x", ErrUnsupportedDomain},
		{"suffix confusion no dot", "https://evilqoder.com/x", ErrUnsupportedDomain},
		{"domain as subdomain of evil", "https://qoder.com.evil.com/x", ErrUnsupportedDomain},
		{"no parent domain", "https://qoder.org/x", ErrUnsupportedDomain},
		{"yuanbao subdomain not allowed", "https://sub.yuanbao.tencent.com/x", ErrUnsupportedDomain},
		{"wenxin subdomain not allowed", "https://www.yiyan.baidu.com/x", ErrUnsupportedDomain},
		{"chatgpt subdomain not allowed", "https://www.chatgpt.com/x", ErrUnsupportedDomain},
		{"claude subdomain not allowed", "https://www.claude.ai/x", ErrUnsupportedDomain},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := RecognizeURL(tc.rawURL)
			if err == nil {
				t.Fatalf("RecognizeURL(%q) expected error", tc.rawURL)
			}
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("error = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestIsPublicUnicastIP(t *testing.T) {
	cases := []struct {
		ip   string
		want bool
	}{
		{"8.8.8.8", true},
		{"1.1.1.1", true},
		{"93.184.216.34", true},
		{"172.32.0.1", true},
		{"192.169.0.1", true},
		{"2606:4700:4700::1111", true},
		{"127.0.0.1", false},
		{"127.255.255.254", false},
		{"::1", false},
		{"10.0.0.1", false},
		{"10.255.255.254", false},
		{"172.16.0.1", false},
		{"172.31.255.255", false},
		{"192.168.1.1", false},
		{"fc00::1", false},
		{"fd12:3456::1", false},
		{"169.254.169.254", false},
		{"169.254.0.1", false},
		{"fe80::1", false},
		{"0.0.0.0", false},
		{"::", false},
		{"224.0.0.1", false},
		{"239.255.255.250", false},
		{"ff02::1", false},
		{"255.255.255.255", false},
		{"240.0.0.1", false},
		{"100.64.0.1", false},
		{"100.127.255.254", false},
		{"198.18.0.1", false},
		{"192.0.2.1", false},
		{"203.0.113.1", false},
		{"2001:db8::1", false},
		{"::ffff:127.0.0.1", false},
		{"::ffff:10.0.0.1", false},
		{"::ffff:169.254.169.254", false},
	}
	for _, tc := range cases {
		ip := net.ParseIP(tc.ip)
		if ip == nil {
			t.Fatalf("bad test ip %q", tc.ip)
		}
		if got := isPublicUnicastIP(ip); got != tc.want {
			t.Errorf("isPublicUnicastIP(%s) = %v, want %v", tc.ip, got, tc.want)
		}
	}
	if isPublicUnicastIP(nil) {
		t.Error("isPublicUnicastIP(nil) = true, want false")
	}
}

func doFetchAgainstServer(t *testing.T, handler http.HandlerFunc, rawURL func(base string) string) *FetchResult {
	t.Helper()
	srv := httptest.NewServer(handler)
	defer srv.Close()
	res, err := fetchAndExtract(context.Background(), rawURL(srv.URL), fetchOptions{
		client:              srv.Client(),
		allowAnyHostForTest: true,
	})
	if err != nil {
		t.Fatalf("fetchAndExtract error: %v", err)
	}
	if res == nil {
		t.Fatal("fetchAndExtract returned nil result")
	}
	return res
}

func TestFetchAndExtractSSRHTML(t *testing.T) {
	page := `<!DOCTYPE html>
<html>
<head>
  <title>太阳系演示 - 对话分享</title>
  <meta property="og:title" content="太阳系 3D 交互演示">
</head>
<body>
  <nav>首页 登录</nav>
  <main>
    <article>
      <h1>太阳系 3D 交互演示</h1>
      <p>用户：请帮我写一个可以旋转缩放的三维太阳系网页，包含八大行星、轨道和星空背景。</p>
      <p>助手：下面是完整的单文件 HTML 实现，使用 Three.js 加载纹理并支持鼠标拖拽旋转视角，同时提供行星名称标签。</p>
      <pre><code class="language-html">&lt;!DOCTYPE html&gt;
&lt;html&gt;
&lt;body&gt;
  &lt;canvas id="scene"&gt;&lt;/canvas&gt;
&lt;/body&gt;
&lt;/html&gt;</code></pre>
      <p>你还可以调整动画速度、光照强度与相机初始距离，获得更自然的视觉效果。</p>
    </article>
  </main>
  <script src="/static/app.js"></script>
</body>
</html>`
	res := doFetchAgainstServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(page))
	}, func(base string) string { return base + "/share/demo" })

	if res.Status != StatusExtracted {
		t.Fatalf("status = %q, want extracted (reason=%q)", res.Status, res.Reason)
	}
	if res.Title != "太阳系 3D 交互演示" {
		t.Errorf("title = %q", res.Title)
	}
	if res.DetectedPlatform != "manual" || res.PlatformLabel == "" {
		t.Errorf("platform fields = %q / %q", res.DetectedPlatform, res.PlatformLabel)
	}
	if res.NormalizedURL == "" {
		t.Error("normalized url is empty")
	}
	if !strings.Contains(res.Content, "请帮我写一个可以旋转缩放的三维太阳系网页") {
		t.Errorf("content missing conversation text: %q", res.Content)
	}
	if !strings.Contains(res.Content, "```") || !strings.Contains(res.Content, "<canvas id=\"scene\">") {
		t.Errorf("content missing fenced code block: %q", res.Content)
	}
	if strings.Contains(res.Content, "static/app.js") {
		t.Errorf("content leaked script source: %q", res.Content)
	}
	if res.Summary == "" {
		t.Error("summary is empty")
	}
}

func TestFetchAndExtractJSONMessages(t *testing.T) {
	payload := `{
	  "title": "接口调试对话",
	  "messages": [
	    {"role": "user", "content": "帮我写一个 Go 的 HTTP 服务"},
	    {"role": "assistant", "content": [{"type": "text", "text": "好的，下面给出完整示例代码。"}]}
	  ]
	}`
	res := doFetchAgainstServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(payload))
	}, func(base string) string { return base + "/api/share/1" })

	if res.Status != StatusExtracted {
		t.Fatalf("status = %q, want extracted (reason=%q)", res.Status, res.Reason)
	}
	if res.Title != "接口调试对话" {
		t.Errorf("title = %q", res.Title)
	}
	if !strings.Contains(res.Content, "帮我写一个 Go 的 HTTP 服务") || !strings.Contains(res.Content, "完整示例代码") {
		t.Errorf("content = %q", res.Content)
	}
	if !strings.Contains(res.Content, "### 用户") || !strings.Contains(res.Content, "### 助手") {
		t.Errorf("content missing markdown role headings: %q", res.Content)
	}
}

func TestFetchAndExtractNextDataMapping(t *testing.T) {
	next := `{"props":{"pageProps":{"chat":{"title":"ChatGPT 分享对话","mapping":{
	  "root":{"id":"root","parent":null,"children":["u1"]},
	  "u1":{"id":"u1","parent":"root","children":["a1"],"message":{"author":{"role":"user"},"content":{"parts":["写一个番茄钟网页"]}}},
	  "a1":{"id":"a1","parent":"u1","children":[],"message":{"author":{"role":"assistant"},"content":{"parts":["这是一个番茄钟 HTML 示例。"]}}}
	}}}}}`
	page := `<!DOCTYPE html><html><head><title>ChatGPT</title></head><body>` +
		`<script id="__NEXT_DATA__" type="application/json">` + next + `</script>` +
		`<div id="__next"></div></body></html>`
	res := doFetchAgainstServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(page))
	}, func(base string) string { return base + "/share/next" })

	if res.Status != StatusExtracted {
		t.Fatalf("status = %q, want extracted (reason=%q)", res.Status, res.Reason)
	}
	if res.Title != "ChatGPT 分享对话" {
		t.Errorf("title = %q", res.Title)
	}
	if !strings.Contains(res.Content, "写一个番茄钟网页") || !strings.Contains(res.Content, "番茄钟 HTML 示例") {
		t.Errorf("content = %q", res.Content)
	}
	if strings.Index(res.Content, "写一个番茄钟网页") > strings.Index(res.Content, "番茄钟 HTML 示例") {
		t.Errorf("message order reversed: %q", res.Content)
	}
}

func TestFetchAndExtractSPAShellDegradesToManualAssist(t *testing.T) {
	page := `<!DOCTYPE html><html><head><title>DeepSeek - 分享</title></head>` +
		`<body><div id="root"></div><div id="app"></div><script src="/bundle.js"></script></body></html>`
	res := doFetchAgainstServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(page))
	}, func(base string) string { return base + "/share/spa" })

	if res.Status != StatusManualAssist {
		t.Fatalf("status = %q, want manual_assist", res.Status)
	}
	if res.TitleHint != "DeepSeek - 分享" {
		t.Errorf("title_hint = %q", res.TitleHint)
	}
	if res.Reason == "" || res.ExportGuide == "" {
		t.Errorf("missing reason/guide: %+v", res)
	}
	if res.Content != "" || res.Title != "" {
		t.Errorf("manual_assist should not carry extracted content: %+v", res)
	}
}

func TestFetchAndExtractLoginWallDegradesToManualAssist(t *testing.T) {
	body := strings.Repeat("该页面需要完成安全验证后才能继续访问，请先登录后查看完整对话记录。", 6)
	page := `<!DOCTYPE html><html><head><title>安全验证</title></head><body><div>` + body + `</div><p>请先登录</p></body></html>`
	res := doFetchAgainstServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(page))
	}, func(base string) string { return base + "/share/login" })

	if res.Status != StatusManualAssist {
		t.Fatalf("status = %q, want manual_assist", res.Status)
	}
	if !strings.Contains(res.Reason, "登录") && !strings.Contains(res.Reason, "验证") {
		t.Errorf("reason = %q, want login/captcha hint", res.Reason)
	}
	if res.TitleHint != "安全验证" {
		t.Errorf("title_hint = %q", res.TitleHint)
	}
}

func TestFetchAndExtractHTTPStatusDegradesGracefully(t *testing.T) {
	cases := []struct {
		code       int
		wantReason string
	}{
		{http.StatusUnauthorized, "401"},
		{http.StatusForbidden, "403"},
		{http.StatusTooManyRequests, "429"},
		{http.StatusNotFound, "404"},
		{http.StatusInternalServerError, "500"},
	}
	for _, tc := range cases {
		t.Run(http.StatusText(tc.code), func(t *testing.T) {
			res := doFetchAgainstServer(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(tc.code)
				_, _ = w.Write([]byte(`<html><head><title>受限页面</title></head><body>denied</body></html>`))
			}, func(base string) string { return base + "/share/error" })

			if res.Status != StatusManualAssist {
				t.Fatalf("status = %q, want manual_assist", res.Status)
			}
			if !strings.Contains(res.Reason, tc.wantReason) {
				t.Errorf("reason = %q, want mention %s", res.Reason, tc.wantReason)
			}
			if res.TitleHint != "受限页面" {
				t.Errorf("title_hint = %q", res.TitleHint)
			}
			if res.ExportGuide == "" {
				t.Error("export_guide is empty")
			}
		})
	}
}

func TestFetchAndExtractTimeoutDegradesToManualAssist(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(300 * time.Millisecond):
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	res, err := fetchAndExtract(ctx, srv.URL+"/share/slow", fetchOptions{
		client:              srv.Client(),
		allowAnyHostForTest: true,
	})
	if err != nil {
		t.Fatalf("fetchAndExtract unexpected error: %v", err)
	}
	if res.Status != StatusManualAssist {
		t.Fatalf("status = %q, want manual_assist", res.Status)
	}
	if res.Reason == "" || res.ExportGuide == "" {
		t.Errorf("missing reason/guide: %+v", res)
	}
}

func TestFetchAndExtractUnsupportedDomainReturnsError(t *testing.T) {
	_, err := FetchAndExtract(context.Background(), "https://evil.example.com/share/1")
	if !errors.Is(err, ErrUnsupportedDomain) {
		t.Fatalf("error = %v, want ErrUnsupportedDomain", err)
	}
	_, err = FetchAndExtract(context.Background(), "http://chat.deepseek.com/share/1")
	if !errors.Is(err, ErrInvalidURL) {
		t.Fatalf("error = %v, want ErrInvalidURL", err)
	}
}

func TestSafeRedirectPolicyRevalidatesEachHop(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "https://chat.deepseek.com/share/ok", nil)
	if err := safeRedirectPolicy(req, nil); err != nil {
		t.Errorf("valid redirect rejected: %v", err)
	}

	httpReq := httptest.NewRequest(http.MethodGet, "http://chat.deepseek.com/share/ok", nil)
	if err := safeRedirectPolicy(httpReq, nil); !errors.Is(err, ErrInvalidURL) {
		t.Errorf("http redirect error = %v, want ErrInvalidURL", err)
	}

	evilReq := httptest.NewRequest(http.MethodGet, "https://metadata.google.internal/x", nil)
	if err := safeRedirectPolicy(evilReq, nil); !errors.Is(err, ErrUnsupportedDomain) {
		t.Errorf("evil redirect error = %v, want ErrUnsupportedDomain", err)
	}

	tooMany := []*http.Request{req, req, req, req}
	if err := safeRedirectPolicy(req, tooMany); err == nil {
		t.Error("expected error when redirects exceed 3")
	}
}

func TestSafeDialContextRejectsPrivateResolution(t *testing.T) {
	dial := safeDialContext(&net.Dialer{Timeout: time.Second})
	_, err := dial(context.Background(), "tcp", "127.0.0.1:443")
	if !errors.Is(err, ErrBlockedAddress) {
		t.Errorf("dial 127.0.0.1 error = %v, want ErrBlockedAddress", err)
	}
	_, err = dial(context.Background(), "tcp", "[::1]:443")
	if !errors.Is(err, ErrBlockedAddress) {
		t.Errorf("dial ::1 error = %v, want ErrBlockedAddress", err)
	}
}
