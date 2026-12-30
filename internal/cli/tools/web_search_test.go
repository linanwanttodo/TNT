// WebSearch 工具测试：DuckDuckGo lite 与 Exa 文本解析、结果格式化、域名过滤、
// 配置的 JSON 端点（计数上限、空结果、失败、鉴权头）以及取消传播。
//
// 来源：extensions/cli/src/tools/webSearch.test.ts
//
// 移植说明：TS 用 vi.mock 替换 urlGuard 后打真实 loopback 服务；Go 的 URL 守卫会拒绝
// loopback/私网地址且工具没有 fetch 注入缝，因此这里把 http.DefaultTransport 指向
// 本地 httptest 代理，端点 URL 用公网 IP 字面量（93.184.216.34）通过守卫，请求经
// 代理送回本地处理器。依赖 DNS 的 Exa / DuckDuckGo 用例离线无法重放，按 skip 注明。
package tools_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

const ws1714PublicHost = "93.184.216.34"

type ws1714SearchState struct {
	mu                sync.Mutex
	lastURL           *url.URL
	lastAuthorization string
	calls             int
}

func (s *ws1714SearchState) record(r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	copied := *r.URL
	s.lastURL = &copied
	s.lastAuthorization = r.Header.Get("Authorization")
	s.calls++
}

func (s *ws1714SearchState) snapshot() (lastURL *url.URL, authorization string, calls int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastURL, s.lastAuthorization, s.calls
}

func ws1714SearchResponse(t *testing.T, state *ws1714SearchState, hang bool) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state.record(r)
		if hang {
			<-r.Context().Done()
			return
		}
		if r.URL.Path == "/fail" {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("no"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/empty":
			_, _ = w.Write([]byte(`{"results":[]}`))
			return
		case "/mixed":
			_, _ = w.Write([]byte(`{"results":[` +
				`{"title":"TS on example","url":"https://example.com/ts","description":"Not the one asked for."},` +
				`{"title":"Python typing","url":"https://docs.python.org/3/library/typing.html","description":"The one asked for."}` +
				`]}`))
			return
		}
		_, _ = w.Write([]byte(`{"results":[` +
			`{"title":"TS handbook","url":"https://example.com/ts","description":"The language reference."},` +
			`{"title":"TS release notes","url":"https://example.com/releases","description":"What changed."}` +
			`]}`))
	}))
	t.Cleanup(server.Close)
	original := http.DefaultTransport
	proxyURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	http.DefaultTransport = &http.Transport{Proxy: http.ProxyURL(proxyURL)}
	t.Cleanup(func() { http.DefaultTransport = original })
	return server
}

func ws1714ConfigureEndpoint(t *testing.T, path string) {
	t.Helper()
	t.Setenv("TNT_WEB_SEARCH_URL", "http://"+ws1714PublicHost+path)
	t.Setenv("TNT_WEB_SEARCH_HOSTS", ws1714PublicHost)
}

func TestParseDuckDuckGoLite(t *testing.T) {
	t.Run("reads titles, resolved links and snippets", func(t *testing.T) {
		html := strings.Join([]string{
			`<a rel="nofollow" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fexample.com%2Fa&amp;rut=x" class="result-link">Example <b>A</b></a>`,
			`<td class="result-snippet">A &amp; B</td>`,
			`<a rel="nofollow" href="https://example.com/b" class="result-link">Example B</a>`,
			`<td class="result-snippet">Second</td>`,
		}, "\n")
		got := tools.ParseDuckDuckGoLite(html, 2)
		want := []tools.SearchResult{
			{Title: "Example A", URL: "https://example.com/a", Snippet: "A & B"},
			{Title: "Example B", URL: "https://example.com/b", Snippet: "Second"},
		}
		if len(got) != len(want) {
			t.Fatalf("got %d results, want %d: %+v", len(got), len(want), got)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("result %d = %+v, want %+v", i, got[i], want[i])
			}
		}
	})

	t.Run("returns nothing for a page with no result links", func(t *testing.T) {
		if got := tools.ParseDuckDuckGoLite("<html><body>no results</body></html>", 0); len(got) != 0 {
			t.Errorf("got %+v, want empty", got)
		}
	})

	t.Run("keeps a snippet with the result it followed", func(t *testing.T) {
		// lite 页面只在有内容时发 result-snippet 单元格，因此链接与摘要可能数量不等；
		// 按索引配对两个列表会把后面结果的摘要错挂到前面结果上。
		html := strings.Join([]string{
			`<a href="https://example.com/a" class="result-link">First</a>`,
			`<td class="result-snippet">One</td>`,
			`<a href="https://example.com/b" class="result-link">Second</a>`,
			`<a href="https://example.com/c" class="result-link">Third</a>`,
			`<td class="result-snippet">Three</td>`,
		}, "\n")
		got := tools.ParseDuckDuckGoLite(html, 3)
		want := []tools.SearchResult{
			{Title: "First", URL: "https://example.com/a", Snippet: "One"},
			{Title: "Second", URL: "https://example.com/b", Snippet: ""},
			{Title: "Third", URL: "https://example.com/c", Snippet: "Three"},
		}
		if len(got) != len(want) {
			t.Fatalf("got %d results, want %d: %+v", len(got), len(want), got)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("result %d = %+v, want %+v", i, got[i], want[i])
			}
		}
	})
}

func TestParseExaSearchText(t *testing.T) {
	t.Run("turns Exa's text blocks into citable results", func(t *testing.T) {
		text := strings.Join([]string{
			"Title: Node.js proxy support",
			"URL: https://nodejs.org/api/http.html",
			"Published: N/A",
			"Author: N/A",
			"Highlights:",
			"Use the environment proxy settings.",
			"",
			"Title: Enterprise networking",
			"URL: https://nodejs.org/learn/http/enterprise-network-configuration",
			"Highlights: Proxy configuration.",
		}, "\n")
		got := tools.ParseExaSearchText(text, 2)
		want := []tools.SearchResult{
			{Title: "Node.js proxy support", URL: "https://nodejs.org/api/http.html", Snippet: "Use the environment proxy settings."},
			{Title: "Enterprise networking", URL: "https://nodejs.org/learn/http/enterprise-network-configuration", Snippet: "Proxy configuration."},
		}
		if len(got) != len(want) {
			t.Fatalf("got %d results, want %d: %+v", len(got), len(want), got)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("result %d = %+v, want %+v", i, got[i], want[i])
			}
		}
	})
}

func TestWebSearchTool(t *testing.T) {
	t.Run("uses Exa before DuckDuckGo and falls back when Exa fails", func(t *testing.T) {
		t.Skip("skip: Exa/DuckDuckGo URL 是常量且走 DNS 解析的 URL 守卫，离线测试无法注入 fetch")
	})

	t.Run("surfaces a DuckDuckGo challenge instead of reporting no results", func(t *testing.T) {
		t.Skip("skip: html.duckduckgo.com 需要真实 DNS/网络，Go 侧没有 fetch 注入缝")
	})

	t.Run("returns Exa results without requiring a configured endpoint", func(t *testing.T) {
		t.Skip("skip: mcp.exa.ai 需要真实 DNS/网络，Go 侧没有 fetch 注入缝")
	})

	t.Run("is read-only", func(t *testing.T) {
		if !tools.WebSearchTool.Readonly {
			t.Error("WebSearch should be read-only")
		}
	})

	t.Run("ends the search wait on abort and does not fall back", func(t *testing.T) {
		state := &ws1714SearchState{}
		ws1714SearchResponse(t, state, true)
		ws1714ConfigureEndpoint(t, "/search")
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		result := make(chan error, 1)
		go func() {
			_, err := tools.WebSearchTool.Run(map[string]any{"query": "proxy"}, &tools.ToolRunContext{
				ToolCallID:            "call-1",
				ParallelToolCallCount: 1,
				Signal:                ctx,
			})
			result <- err
		}()
		deadline := time.After(3 * time.Second)
		for {
			_, _, calls := state.snapshot()
			if calls >= 1 {
				break
			}
			select {
			case <-deadline:
				t.Fatal("request never reached the endpoint")
			case <-time.After(5 * time.Millisecond):
			}
		}
		cancel()
		select {
		case err := <-result:
			if err == nil {
				t.Error("expected an abort error")
			}
		case <-time.After(3 * time.Second):
			t.Fatal("search wait did not end on abort")
		}
		if _, _, calls := state.snapshot(); calls != 1 {
			t.Errorf("calls = %d, want 1 (abort must not fall back)", calls)
		}
	})

	t.Run("uses the configured JSON endpoint and formats its results", func(t *testing.T) {
		state := &ws1714SearchState{}
		ws1714SearchResponse(t, state, false)
		ws1714ConfigureEndpoint(t, "/search")
		t.Setenv("TNT_WEB_SEARCH_KEY", "secret")
		result, err := tools.WebSearchTool.Run(map[string]any{"query": "typescript", "count": 2}, nil)
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		text := tools.ToolResultContent(result)
		for _, want := range []string{`Web results for "typescript":`, "1. TS handbook", "https://example.com/ts", "The language reference."} {
			if !strings.Contains(text, want) {
				t.Errorf("text missing %q:\n%s", want, text)
			}
		}
		lastURL, authorization, _ := state.snapshot()
		if lastURL == nil {
			t.Fatal("endpoint was not called")
		}
		if got := lastURL.Query().Get("q"); got != "typescript" {
			t.Errorf("q = %q, want typescript", got)
		}
		if got := lastURL.Query().Get("count"); got != "2" {
			t.Errorf("count = %q, want 2", got)
		}
		if authorization != "Bearer secret" {
			t.Errorf("authorization = %q, want Bearer secret", authorization)
		}
	})

	t.Run("caps the requested count at ten", func(t *testing.T) {
		state := &ws1714SearchState{}
		ws1714SearchResponse(t, state, false)
		ws1714ConfigureEndpoint(t, "/search")
		if _, err := tools.WebSearchTool.Run(map[string]any{"query": "typescript", "count": 50}, nil); err != nil {
			t.Fatalf("run: %v", err)
		}
		lastURL, _, _ := state.snapshot()
		if lastURL == nil {
			t.Fatal("endpoint was not called")
		}
		if got := lastURL.Query().Get("count"); got != "10" {
			t.Errorf("count = %q, want 10", got)
		}
	})

	t.Run("says when the endpoint returned nothing", func(t *testing.T) {
		state := &ws1714SearchState{}
		ws1714SearchResponse(t, state, false)
		ws1714ConfigureEndpoint(t, "/empty")
		result, err := tools.WebSearchTool.Run(map[string]any{"query": "nothing"}, nil)
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		if text := tools.ToolResultContent(result); !strings.Contains(text, `No web results for "nothing"`) {
			t.Errorf("text = %q", text)
		}
	})

	t.Run("reports an endpoint failure", func(t *testing.T) {
		state := &ws1714SearchState{}
		ws1714SearchResponse(t, state, false)
		ws1714ConfigureEndpoint(t, "/fail")
		_, err := tools.WebSearchTool.Run(map[string]any{"query": "typescript"}, nil)
		if err == nil || !strings.Contains(err.Error(), "Web search failed: 500") {
			t.Fatalf("want Web search failed: 500, got %v", err)
		}
	})

	t.Run("refuses an empty query", func(t *testing.T) {
		_, err := tools.WebSearchTool.Run(map[string]any{"query": "  "}, nil)
		if err == nil || !strings.Contains(err.Error(), "needs a query") {
			t.Fatalf("want needs a query error, got %v", err)
		}
	})

	t.Run("previews the query", func(t *testing.T) {
		processed, err := tools.WebSearchTool.Preprocess(map[string]any{"query": "typescript"})
		if err != nil {
			t.Fatalf("preprocess: %v", err)
		}
		if len(processed.Preview) == 0 || !strings.Contains(processed.Preview[0].Content, "typescript") {
			t.Fatalf("preview = %+v", processed.Preview)
		}
	})
}

func TestWebSearchDomainFilter(t *testing.T) {
	t.Run("treats a host as its domain and the subdomains under it", func(t *testing.T) {
		cases := []struct {
			rawURL string
			domain string
			want   bool
		}{
			{"https://example.com/a", "example.com", true},
			{"https://docs.example.com/a", "example.com", true},
			{"https://notexample.com/a", "example.com", false},
			{"https://example.com.evil.test/a", "example.com", false},
			{"not a url", "example.com", false},
		}
		for _, c := range cases {
			if got := tools.MatchesDomain(c.rawURL, c.domain); got != c.want {
				t.Errorf("MatchesDomain(%q, %q) = %v, want %v", c.rawURL, c.domain, got, c.want)
			}
		}
	})

	t.Run("sends at most three site: terms, and none for an empty list", func(t *testing.T) {
		if got := tools.QueryWithDomains("ts", []string{"a.com", "b.com", "c.com", "d.com"}); got != "ts site:a.com site:b.com site:c.com" {
			t.Errorf("got %q", got)
		}
		if got := tools.QueryWithDomains("ts", []string{}); got != "ts" {
			t.Errorf("got %q", got)
		}
	})

	t.Run("keeps only the results from the named domains", func(t *testing.T) {
		state := &ws1714SearchState{}
		ws1714SearchResponse(t, state, false)
		ws1714ConfigureEndpoint(t, "/mixed")
		result, err := tools.WebSearchTool.Run(map[string]any{
			"query":   "ts",
			"domains": []any{"docs.python.org"},
		}, nil)
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		lastURL, _, _ := state.snapshot()
		if lastURL == nil {
			t.Fatal("endpoint was not called")
		}
		if got := lastURL.Query().Get("q"); got != "ts site:docs.python.org" {
			t.Errorf("q = %q", got)
		}
		text := tools.ToolResultContent(result)
		if !strings.Contains(text, "docs.python.org") {
			t.Errorf("text missing docs.python.org:\n%s", text)
		}
		if strings.Contains(text, "example.com") {
			t.Errorf("text leaked filtered domain:\n%s", text)
		}
		if !strings.Contains(text, `Web results for "ts" on docs.python.org:`) {
			t.Errorf("text missing scoped header:\n%s", text)
		}
	})

	t.Run("says when nothing matched the domains", func(t *testing.T) {
		state := &ws1714SearchState{}
		ws1714SearchResponse(t, state, false)
		ws1714ConfigureEndpoint(t, "/mixed")
		result, err := tools.WebSearchTool.Run(map[string]any{
			"query":   "ts",
			"domains": []any{"nowhere.test"},
		}, nil)
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		if text := tools.ToolResultContent(result); text != `No web results for "ts" on nowhere.test.` {
			t.Errorf("text = %q", text)
		}
	})
}
