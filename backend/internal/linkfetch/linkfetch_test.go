package linkfetch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"forkcraft/backend/internal/ucas"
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
		{"https://cdn.codebuddy.work/artifacts/1", "workbuddy"},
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

func TestWorkBuddyBootstrapConversationDataToUCAS(t *testing.T) {
	var convHit, htmlHit bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/p/game":
			base := "http://" + r.Host
			page := `<!DOCTYPE html><html><head><title>WorkBuddy 分享</title></head><body><div id="root"></div>` +
				`<script>window.__PUBLISH_BOOTSTRAP__={"artifact":{"url":"` + base + `/static/index.html",` +
				`"artifacts":[{"name":"conversation-data.json","url":"` + base + `/static/conversation-data.json"}]}};</script>` +
				`</body></html>`
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(page))
		case "/static/conversation-data.json":
			convHit = true
			longReasoning := strings.Repeat("思", 7000)
			payload := fmt.Sprintf(`{
				"version": "1.0",
				"name": "像素风游戏工坊",
				"assistantName": "WorkBuddy",
				"messages": [
					{"id": "m1", "messageType": "user", "content": [
						{"type": "text", "text": "帮我做一个像素风游戏的 HTML"}
					]},
					{"id": "m2", "messageType": "assistant", "content": [
						{"type": "text", "text": "已为你生成完整游戏页面。"},
						{"type": "reasoning", "text": "先设计画布尺寸与状态机。"},
						{"type": "tool-call", "tool": {
							"name": "Write",
							"args": {"file_path": "/workspace/game.html", "content": "<!DOCTYPE html><html><body><canvas id=\"game\"></canvas></body></html>"},
							"result": "written"
						}}
					]},
					{"id": "m3", "messageType": "assistant", "content": [
						{"type": "tool-call", "tool": {
							"name": "write_file",
							"args": {"path": "C:\\workspace\\only-tool.html", "content": "<html><body>Tool Only</body></html>"}
						}}
					]},
					{"id": "m4", "messageType": "assistant", "content": [
						{"type": "text", "text": "补充说明完成。"},
						{"type": "reasoning", "text": "%s"}
					]}
				]
			}`, longReasoning)
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			_, _ = w.Write([]byte(payload))
		case "/static/index.html":
			htmlHit = true
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!DOCTYPE html><html><body>preview</body></html>`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	res, err := fetchAndExtract(context.Background(), srv.URL+"/p/game", fetchOptions{
		client:              srv.Client(),
		allowAnyHostForTest: true,
	})
	if err != nil {
		t.Fatalf("fetchAndExtract error: %v", err)
	}
	if res.Status != StatusExtracted {
		t.Fatalf("status = %q, want extracted (reason=%q)", res.Status, res.Reason)
	}
	if !convHit {
		t.Error("conversation-data.json was not fetched")
	}
	if htmlHit {
		t.Error("index.html should not be fetched when conversation-data.json is available")
	}
	if res.DetectedPlatform != "workbuddy" || res.PlatformLabel != "WorkBuddy" {
		t.Errorf("platform = %q / %q", res.DetectedPlatform, res.PlatformLabel)
	}
	if res.Title != "像素风游戏工坊" {
		t.Errorf("title = %q", res.Title)
	}
	if res.Summary == "" {
		t.Error("summary is empty")
	}

	var doc ucas.Document
	if err := json.Unmarshal([]byte(res.Content), &doc); err != nil {
		t.Fatalf("content is not valid UCAS JSON: %v", err)
	}
	if errs := ucas.Validate(&doc); len(errs) != 0 {
		t.Fatalf("UCAS validation failed: %+v", errs)
	}
	if doc.SchemaVersion != "1.0" || doc.SourcePlatform != ucas.PlatformWorkBuddy {
		t.Errorf("schema/platform = %q / %q", doc.SchemaVersion, doc.SourcePlatform)
	}
	if !strings.Contains(doc.SourceURL, "/p/game") {
		t.Errorf("source_url = %q", doc.SourceURL)
	}
	if doc.Title != "像素风游戏工坊" || doc.Category != ucas.CategoryHTMLApp {
		t.Errorf("doc title/category = %q / %q", doc.Title, doc.Category)
	}
	if len(doc.Nodes) != 4 {
		t.Fatalf("nodes = %d, want 4", len(doc.Nodes))
	}
	if doc.Nodes[0].Role != ucas.RoleUser || !strings.Contains(doc.Nodes[0].Content, "像素风游戏") {
		t.Errorf("node[0] = %+v", doc.Nodes[0])
	}
	if doc.Nodes[1].Reasoning == nil || !strings.Contains(*doc.Nodes[1].Reasoning, "状态机") {
		t.Errorf("node[1] reasoning = %v", doc.Nodes[1].Reasoning)
	}
	if len(doc.Nodes[1].Artifacts) != 1 {
		t.Fatalf("node[1] artifacts = %+v", doc.Nodes[1].Artifacts)
	}
	art := doc.Nodes[1].Artifacts[0]
	if art.ArtifactType != ucas.ArtifactHTML || art.Title != "game.html" || !strings.Contains(art.SourceCode, `canvas id="game"`) {
		t.Errorf("node[1] artifact = %+v", art)
	}
	if !strings.Contains(doc.Nodes[2].Content, "write_file") {
		t.Errorf("tool-only node content = %q, want tool summary", doc.Nodes[2].Content)
	}
	if len(doc.Nodes[2].Artifacts) != 1 || doc.Nodes[2].Artifacts[0].Title != "only-tool.html" {
		t.Errorf("tool-only node artifacts = %+v", doc.Nodes[2].Artifacts)
	}
	if doc.Nodes[3].Reasoning == nil {
		t.Fatal("node[3] reasoning is nil")
	}
	if len([]byte(*doc.Nodes[3].Reasoning)) > maxReasoningBytes {
		t.Errorf("reasoning bytes = %d, want <= %d", len([]byte(*doc.Nodes[3].Reasoning)), maxReasoningBytes)
	}
	if !strings.Contains(*doc.Nodes[3].Reasoning, "已截断") {
		t.Errorf("reasoning missing truncation note")
	}
}

func TestWorkBuddyArtifactHostAllowlist(t *testing.T) {
	okURLs := []string{
		"https://cdn.codebuddy.work/a/conversation-data.json",
		"https://abc.workbuddy.cn/a.html",
		"https://workbuddy.link/a.html",
		"https://static.codebuddy.cn/a.html",
	}
	for _, raw := range okURLs {
		if _, err := validateWorkBuddyArtifactURL(raw, false); err != nil {
			t.Errorf("validateWorkBuddyArtifactURL(%q) error: %v", raw, err)
		}
	}
	badURLs := []string{
		"http://workbuddy.link/a.html",
		"https://evil.example.com/a.html",
		"https://evilcodebuddy.work/a.html",
		"https://codebuddy.work.evil.com/a.html",
		"https://127.0.0.1/a.html",
	}
	for _, raw := range badURLs {
		if _, err := validateWorkBuddyArtifactURL(raw, false); err == nil {
			t.Errorf("validateWorkBuddyArtifactURL(%q) expected error", raw)
		}
	}
}

func TestFetchAndExtractRendererFallbackExtracted(t *testing.T) {
	var gotReq rendererRequest
	rendererSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/render" {
			t.Errorf("renderer request = %s %s, want POST /render", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&gotReq); err != nil {
			t.Errorf("decode renderer request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"status": "extracted",
			"title": "渲染后的待办应用",
			"content": "### 用户\n\n帮我做一个待办清单\n\n### 助手\n\n这是完整的 HTML 页面代码与说明。",
			"html_artifact": "<!DOCTYPE html><html><head><title>待办清单</title></head><body><div id=\"app\"></div></body></html>",
			"title_hint": "页面标题提示",
			"reason": "",
			"summary": "待办清单应用"
		}`))
	}))
	defer rendererSrv.Close()

	page := `<!DOCTYPE html><html><head><title>SPA 应用</title></head><body><div id="root"></div><script src="/bundle.js"></script></body></html>`
	fetchSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(page))
	}))
	defer fetchSrv.Close()

	res, err := fetchAndExtract(context.Background(), fetchSrv.URL+"/share/spa", fetchOptions{
		client:              fetchSrv.Client(),
		allowAnyHostForTest: true,
		rendererURL:         rendererSrv.URL,
	})
	if err != nil {
		t.Fatalf("fetchAndExtract error: %v", err)
	}
	if res.Status != StatusExtracted {
		t.Fatalf("status = %q, want extracted (reason=%q)", res.Status, res.Reason)
	}
	if !strings.HasSuffix(gotReq.URL, "/share/spa") || gotReq.Platform == "" {
		t.Errorf("renderer request payload = %+v", gotReq)
	}
	if res.Title != "渲染后的待办应用" || res.Summary != "待办清单应用" {
		t.Errorf("title/summary = %q / %q", res.Title, res.Summary)
	}
	var doc ucas.Document
	if err := json.Unmarshal([]byte(res.Content), &doc); err != nil {
		t.Fatalf("renderer content is not UCAS JSON: %v (content=%q)", err, res.Content)
	}
	if errs := ucas.Validate(&doc); len(errs) != 0 {
		t.Fatalf("UCAS validation failed: %+v", errs)
	}
	if doc.Category != ucas.CategoryHTMLApp || len(doc.Nodes) != 1 {
		t.Fatalf("doc category/nodes = %q / %d", doc.Category, len(doc.Nodes))
	}
	if !strings.Contains(doc.Nodes[0].Content, "待办清单") {
		t.Errorf("node content = %q", doc.Nodes[0].Content)
	}
	if len(doc.Nodes[0].Artifacts) != 1 || doc.Nodes[0].Artifacts[0].ArtifactType != ucas.ArtifactHTML {
		t.Fatalf("node artifacts = %+v", doc.Nodes[0].Artifacts)
	}
	if !strings.Contains(doc.Nodes[0].Artifacts[0].SourceCode, `<div id="app">`) {
		t.Errorf("artifact source = %q", doc.Nodes[0].Artifacts[0].SourceCode)
	}
}

func TestFetchAndExtractRendererFallbackDirectContent(t *testing.T) {
	rendererSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"status": "extracted",
			"title": "直接正文",
			"content": "### 用户\n\n写一段测试文字\n\n### 助手\n\n这是渲染侧车直接返回的正文。",
			"summary": ""
		}`))
	}))
	defer rendererSrv.Close()

	page := `<!DOCTYPE html><html><head><title>SPA</title></head><body><div id="app"></div></body></html>`
	fetchSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(page))
	}))
	defer fetchSrv.Close()

	res, err := fetchAndExtract(context.Background(), fetchSrv.URL+"/share/spa2", fetchOptions{
		client:              fetchSrv.Client(),
		allowAnyHostForTest: true,
		rendererURL:         rendererSrv.URL + "/",
	})
	if err != nil {
		t.Fatalf("fetchAndExtract error: %v", err)
	}
	if res.Status != StatusExtracted || res.Title != "直接正文" {
		t.Fatalf("status/title = %q / %q", res.Status, res.Title)
	}
	if !strings.Contains(res.Content, "渲染侧车直接返回的正文") {
		t.Errorf("content = %q", res.Content)
	}
	if res.Summary == "" {
		t.Error("summary is empty")
	}
}

func TestFetchAndExtractRendererManualAssistAndUnreachableDegrade(t *testing.T) {
	page := `<!DOCTYPE html><html><head><title>SPA 应用</title></head><body><div id="root"></div></body></html>`
	fetchSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(page))
	}))
	defer fetchSrv.Close()

	t.Run("manual_assist response", func(t *testing.T) {
		rendererSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"status": "manual_assist",
				"title_hint": "登录后可查看",
				"reason": "页面需要登录后查看完整对话",
				"summary": ""
			}`))
		}))
		defer rendererSrv.Close()

		res, err := fetchAndExtract(context.Background(), fetchSrv.URL+"/share/spa-login", fetchOptions{
			client:              fetchSrv.Client(),
			allowAnyHostForTest: true,
			rendererURL:         rendererSrv.URL,
		})
		if err != nil {
			t.Fatalf("fetchAndExtract error: %v", err)
		}
		if res.Status != StatusManualAssist {
			t.Fatalf("status = %q, want manual_assist", res.Status)
		}
		if res.TitleHint != "登录后可查看" {
			t.Errorf("title_hint = %q, want 登录后可查看", res.TitleHint)
		}
		if !strings.Contains(res.Reason, "登录") || res.ExportGuide == "" {
			t.Errorf("reason/guide = %q / %q", res.Reason, res.ExportGuide)
		}
	})

	t.Run("renderer unreachable", func(t *testing.T) {
		closed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		closedURL := closed.URL
		closed.Close()

		res, err := fetchAndExtract(context.Background(), fetchSrv.URL+"/share/spa-down", fetchOptions{
			client:              fetchSrv.Client(),
			allowAnyHostForTest: true,
			rendererURL:         closedURL,
		})
		if err != nil {
			t.Fatalf("fetchAndExtract error: %v", err)
		}
		if res.Status != StatusManualAssist {
			t.Fatalf("status = %q, want manual_assist", res.Status)
		}
		if res.TitleHint != "SPA 应用" {
			t.Errorf("title_hint = %q, want SPA 应用", res.TitleHint)
		}
		if res.Reason == "" || res.ExportGuide == "" {
			t.Errorf("reason/guide = %q / %q", res.Reason, res.ExportGuide)
		}
	})
}

func TestFetchAndExtractHydrationStateVariants(t *testing.T) {
	cases := []struct {
		name   string
		prefix string
	}{
		{"window __NUXT__", "window.__NUXT__"},
		{"window __INITIAL_DATA__", "window.__INITIAL_DATA__"},
		{"window _ROUTER_DATA", "window._ROUTER_DATA"},
		{"window __APP_STATE__", "window.__APP_STATE__"},
		{"window __INITIAL_STATE__", "window.__INITIAL_STATE__"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state := `{"data":{"title":"` + tc.name + `","messages":[` +
				`{"role":"user","content":"水合问题内容"},` +
				`{"role":"assistant","content":"水合回答内容"}]}}`
			page := `<!DOCTYPE html><html><head><title>SPA</title></head><body><div id="root"></div>` +
				`<script>` + tc.prefix + `=` + state + `;</script></body></html>`
			res := doFetchAgainstServer(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = w.Write([]byte(page))
			}, func(base string) string { return base + "/share/hydrate" })
			if res.Status != StatusExtracted {
				t.Fatalf("status = %q, want extracted (reason=%q)", res.Status, res.Reason)
			}
			if !strings.Contains(res.Content, "水合问题内容") || !strings.Contains(res.Content, "水合回答内容") {
				t.Errorf("content = %q", res.Content)
			}
			if res.Title != tc.name {
				t.Errorf("title = %q, want %q", res.Title, tc.name)
			}
		})
	}
}

func TestWorkBuddyBootstrapNumericVersionConversationToUCAS(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/p/pixel-rpg/static/conversation-data.json" {
			http.NotFound(w, r)
			return
		}
		payload := `{
			"version": 1,
			"name": "制作像素风格类八方旅人游戏",
			"assistantName": "WorkBuddy",
			"messages": [
				{"id": "m1", "messageType": "user", "content": [
					{"type": "text", "text": "帮我制作一个像素风格类八方旅人游戏"}
				]},
				{"id": "m2", "messageType": "assistant", "content": [
					{"type": "reasoning", "text": "先规划地图与回合制战斗系统。"},
					{"type": "text", "text": "已生成完整的像素风格 RPG 页面。"},
					{"type": "tool-call", "tool": {
						"name": "Write",
						"args": {"file_path": "/workspace/pixel-rpg.html", "content": "<!DOCTYPE html><html><body><canvas id=\"rpg\"></canvas></body></html>"},
						"result": "ok"
					}}
				]}
			]
		}`
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write([]byte(payload))
	}))
	defer srv.Close()

	pageHTML := `<!DOCTYPE html><html><head><title>Task Share</title>` +
		`<script src="/page/page_comm/conversation/index.js"></script></head><body><div id="root"></div>` +
		`<script>window.__PUBLISH_BOOTSTRAP__={"artifact":{"url":"` + srv.URL + `/p/pixel-rpg/static/index.html",` +
		`"artifacts":[{"name":"conversation-data.json","url":"` + srv.URL + `/p/pixel-rpg/static/conversation-data.json"}]}};</script>` +
		`</body></html>`

	match := URLMatch{
		Platform:      "workbuddy",
		PlatformLabel: "WorkBuddy",
		NormalizedURL: srv.URL + "/p/pixel-rpg",
		ExportGuide:   "export guide",
	}
	res, ok := extractFromWorkBuddyBootstrap(context.Background(), match, pageHTML, "Task Share", srv.Client(), fetchOptions{
		client:              srv.Client(),
		allowAnyHostForTest: true,
	})
	if !ok || res == nil {
		t.Fatal("extractFromWorkBuddyBootstrap() = false, want multi-turn conversation extracted")
	}
	if res.Status != StatusExtracted {
		t.Fatalf("status = %q, want extracted (reason=%q)", res.Status, res.Reason)
	}
	if res.Title != "制作像素风格类八方旅人游戏" {
		t.Errorf("title = %q, want %q", res.Title, "制作像素风格类八方旅人游戏")
	}
	if res.Title == "Task Share" {
		t.Errorf("title = %q, must not be generic shell title", res.Title)
	}
	var doc ucas.Document
	if err := json.Unmarshal([]byte(res.Content), &doc); err != nil {
		t.Fatalf("content is not valid UCAS JSON: %v", err)
	}
	if errs := ucas.Validate(&doc); len(errs) != 0 {
		t.Fatalf("UCAS validation failed: %+v", errs)
	}
	if len(doc.Nodes) < 2 {
		t.Fatalf("nodes = %d, want >= 2", len(doc.Nodes))
	}
	if doc.Title != "制作像素风格类八方旅人游戏" {
		t.Errorf("doc title = %q", doc.Title)
	}
	if doc.Nodes[0].Role != ucas.RoleUser || !strings.Contains(doc.Nodes[0].Content, "像素风格类八方旅人游戏") {
		t.Errorf("node[0] = %+v", doc.Nodes[0])
	}
	if doc.Nodes[1].Role != ucas.RoleAssistant || doc.Nodes[1].Reasoning == nil || !strings.Contains(*doc.Nodes[1].Reasoning, "回合制战斗") {
		t.Errorf("node[1] = %+v", doc.Nodes[1])
	}
	if len(doc.Nodes[1].Artifacts) != 1 || doc.Nodes[1].Artifacts[0].Title != "pixel-rpg.html" {
		t.Errorf("node[1] artifacts = %+v", doc.Nodes[1].Artifacts)
	}
}

func TestWorkBuddyHTMLArtifactRejectsTaskShareSPAShell(t *testing.T) {
	match := URLMatch{
		Platform:       "workbuddy",
		PlatformLabel:  "WorkBuddy",
		NormalizedURL:  "https://workbuddy.link/p/spa-demo",
		ExportGuide:    "export guide",
		ExtractedTitle: "制作像素风格类八方旅人游戏",
	}
	cases := []struct {
		name string
		html string
	}{
		{
			name: "task share conversation shell",
			html: `<!DOCTYPE html><html><head><title>Task Share</title>` +
				`<script type="module" src="/page/page_comm/conversation/index.js"></script></head>` +
				`<body><div id="root"></div></body></html>`,
		},
		{
			name: "empty root div shell",
			html: `<!DOCTYPE html><html><head></head><body><div id="root"></div><script src="/bundle.js"></script></body></html>`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, ok := buildWorkBuddyHTMLArtifactResult(tc.html, "index.html", match, "制作像素风格类八方旅人游戏")
			if ok || res != nil {
				t.Fatalf("buildWorkBuddyHTMLArtifactResult() = (%+v, %v), want (nil, false) for SPA shell", res, ok)
			}
		})
	}
}

func TestWorkBuddyHTMLArtifactPrefersTitleHintOverGenericTitle(t *testing.T) {
	body := strings.Repeat("这是一个可以直接运行的像素风格 RPG 游戏页面，包含地图、角色移动和回合制战斗循环。", 4)
	htmlBody := `<!DOCTYPE html><html><head><title>Task Share</title></head><body><main><p>` + body + `</p></main></body></html>`
	match := URLMatch{
		Platform:       "workbuddy",
		PlatformLabel:  "WorkBuddy",
		NormalizedURL:  "https://workbuddy.link/p/game",
		ExportGuide:    "export guide",
		ExtractedTitle: "分享文字标题",
	}
	res, ok := buildWorkBuddyHTMLArtifactResult(htmlBody, "index.html", match, "制作像素风格类八方旅人游戏")
	if !ok || res == nil {
		t.Fatal("buildWorkBuddyHTMLArtifactResult() = false, want real HTML artifact accepted")
	}
	if res.Title != "制作像素风格类八方旅人游戏" {
		t.Errorf("title = %q, want titleHint %q", res.Title, "制作像素风格类八方旅人游戏")
	}
	if res.Title == "Task Share" {
		t.Error("title must not be generic Task Share")
	}
}
