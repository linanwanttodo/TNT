// 文件用途：WebSearch 工具：Exa（MCP 端点）优先、DuckDuckGo lite HTML 为无密钥兜底，
// 也支持 TNT_WEB_SEARCH_URL 配置的 JSON 端点；结果解析、域名过滤与站点限定词。
//
// 来源：core/tools/webSearch.ts
package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

const (
	defaultSearchURL   = "https://html.duckduckgo.com/html/"
	exaSearchURL       = "https://mcp.exa.ai/mcp"
	defaultCount       = 5
	maxSearchCount     = 10
	searchTimeoutMs    = 25_000
	maxSearchBodyChars = 500_000
)

// SearchResult 是一条网页搜索结果。
type SearchResult struct {
	Title   string
	URL     string
	Snippet string
}

var (
	entityNumberRE   = regexp.MustCompile(`&#(\d+);`)
	entityHexRE      = regexp.MustCompile(`(?i)&#x([0-9a-f]+);`)
	htmlTagRE        = regexp.MustCompile(`<[^>]*>`)
	whitespaceRE     = regexp.MustCompile(`\s+`)
	duckResultRE     = regexp.MustCompile(`(?i)<a\b[^>]*>[\s\S]*?</a>|<td\b[^>]*class=['"]result-snippet['"][^>]*>[\s\S]*?</td>`)
	duckResultLinkRE = regexp.MustCompile(`(?i)class=['"]result-link['"]`)
	duckHrefRE       = regexp.MustCompile(`(?i)href=['"]([^'"]+)['"]`)
	anchorOpenRE     = regexp.MustCompile(`(?i)^<a\b[^>]*>`)
	anchorCloseRE    = regexp.MustCompile(`(?i)</a>$`)
	cellOpenRE       = regexp.MustCompile(`(?i)^<td\b[^>]*>`)
	cellCloseRE      = regexp.MustCompile(`(?i)</td>$`)
	exaTitleRE       = regexp.MustCompile(`(?m)^Title:\s*`)
	lineBreakRE      = regexp.MustCompile(`\r?\n`)
	highlightsRE     = regexp.MustCompile(`(?i)^Highlights:\s*`)
	metaLineRE       = regexp.MustCompile(`(?i)^(Published|Author):`)
	httpURLRE        = regexp.MustCompile(`(?i)^https?://`)
)

var entityReplacer = strings.NewReplacer(
	"&amp;", "&",
	"&lt;", "<",
	"&gt;", ">",
	"&quot;", `"`,
	"&#39;", "'",
	"&apos;", "'",
	"&nbsp;", " ",
)

func decodeEntities(text string) string {
	text = entityReplacer.Replace(text)
	text = entityNumberRE.ReplaceAllStringFunc(text, func(match string) string {
		code, _ := strconv.Atoi(match[2 : len(match)-1])
		return string(rune(code))
	})
	text = entityHexRE.ReplaceAllStringFunc(text, func(match string) string {
		code, err := strconv.ParseInt(match[3:len(match)-1], 16, 32)
		if err != nil {
			return match
		}
		return string(rune(code))
	})
	return text
}

func cleanText(html string) string {
	withoutTags := htmlTagRE.ReplaceAllString(html, " ")
	return strings.TrimSpace(whitespaceRE.ReplaceAllString(decodeEntities(withoutTags), " "))
}

// resolveResultURL：DuckDuckGo 把结果链接包在重定向里，真实目标在 uddg 参数。
func resolveResultURL(href string) string {
	decoded := decodeEntities(href)
	base, err := url.Parse(defaultSearchURL)
	if err != nil {
		return decoded
	}
	parsed, err := url.Parse(decoded)
	if err != nil {
		return decoded
	}
	resolved := base.ResolveReference(parsed)
	target := resolved.Query().Get("uddg")
	if target != "" {
		if unescaped, err := url.PathUnescape(target); err == nil {
			return unescaped
		}
		return target
	}
	return resolved.String()
}

// ParseDuckDuckGoLite 解析 DuckDuckGo lite HTML 结果页。
// lite 页面是表格：结果链接后面跟自己的摘要单元格，没有摘要的结果不发单元格。
// 因此按文档顺序单次扫描，摘要只能挂到它前面那个仍欠摘要的链接上；把链接与摘要
// 分成两个列表按索引配对，一旦有缺失就会把后面所有摘要错配到别处。
func ParseDuckDuckGoLite(html string, count int) []SearchResult {
	if count <= 0 {
		count = defaultCount
	}
	results := make([]SearchResult, 0)
	var owed *SearchResult
	for _, tag := range duckResultRE.FindAllString(html, -1) {
		if anchorOpenRE.MatchString(tag) {
			if !duckResultLinkRE.MatchString(tag) {
				continue
			}
			match := duckHrefRE.FindStringSubmatch(tag)
			if match == nil {
				continue
			}
			href := match[1]
			if len(results) >= count {
				break
			}
			title := cleanText(anchorCloseRE.ReplaceAllString(anchorOpenRE.ReplaceAllString(tag, ""), ""))
			results = append(results, SearchResult{Title: title, URL: resolveResultURL(href), Snippet: ""})
			owed = &results[len(results)-1]
			continue
		}
		// 最近一个仍欠摘要的链接；已有摘要的链接不会收第二个单元格。
		if owed == nil || owed.Snippet != "" {
			continue
		}
		owed.Snippet = cleanText(cellCloseRE.ReplaceAllString(cellOpenRE.ReplaceAllString(tag, ""), ""))
	}
	return results
}

// ParseExaSearchText 解析 Exa 搜索结果文本。
func ParseExaSearchText(text string, count int) []SearchResult {
	if count <= 0 {
		count = defaultCount
	}
	results := make([]SearchResult, 0)
	blocks := exaTitleRE.Split(text, -1)
	if len(blocks) > 1 {
		blocks = blocks[1:]
	} else {
		blocks = nil
	}
	for _, block := range blocks {
		lines := lineBreakRE.Split(block, -1)
		title := ""
		if len(lines) > 0 {
			title = strings.TrimSpace(lines[0])
			lines = lines[1:]
		}
		urlLine := -1
		for i, line := range lines {
			if strings.HasPrefix(line, "URL:") {
				urlLine = i
				break
			}
		}
		if title == "" || urlLine < 0 {
			continue
		}
		targetURL := strings.TrimSpace(strings.TrimPrefix(lines[urlLine], "URL:"))
		if !httpURLRE.MatchString(targetURL) {
			continue
		}
		snippetLines := make([]string, 0)
		for _, line := range lines[urlLine+1:] {
			cleaned := highlightsRE.ReplaceAllString(line, "")
			trimmed := strings.TrimSpace(cleaned)
			if trimmed == "" || metaLineRE.MatchString(trimmed) {
				continue
			}
			snippetLines = append(snippetLines, cleaned)
		}
		results = append(results, SearchResult{Title: title, URL: targetURL, Snippet: strings.TrimSpace(strings.Join(snippetLines, "\n"))})
		if len(results) >= count {
			break
		}
	}
	return results
}

func exaTextFromResponse(body string) string {
	texts := make([]string, 0)
	for _, line := range lineBreakRE.Split(body, -1) {
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var parsed struct {
			Result struct {
				Content []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			} `json:"result"`
		}
		if json.Unmarshal([]byte(payload), &parsed) != nil {
			continue
		}
		for _, item := range parsed.Result.Content {
			if item.Type == "text" && item.Text != "" {
				texts = append(texts, item.Text)
			}
		}
	}
	return strings.Join(texts, "\n\n")
}

// MatchesDomain 判断结果是否属于某个域：主机等于该域或为其子域。
func MatchesDomain(rawURL, domain string) bool {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Hostname() == "" {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	wanted := strings.ToLower(strings.TrimPrefix(domain, "."))
	return host == wanted || strings.HasSuffix(host, "."+wanted)
}

// QueryWithDomains 把域名附加为 site: 限定词（最多三个，再多就不再像查询）。
func QueryWithDomains(query string, domains []string) string {
	limit := len(domains)
	if limit > 3 {
		limit = 3
	}
	parts := make([]string, 0, 1+limit)
	parts = append(parts, query)
	for _, domain := range domains[:limit] {
		parts = append(parts, "site:"+domain)
	}
	return strings.Join(parts, " ")
}

func searchContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithTimeout(ctx, searchTimeoutMs*time.Millisecond)
}

func boundedCount(value any) int {
	var parsed float64
	switch v := value.(type) {
	case float64:
		parsed = v
	case float32:
		parsed = float64(v)
	case int:
		parsed = float64(v)
	case int64:
		parsed = float64(v)
	case json.Number:
		parsed, _ = v.Float64()
	case string:
		parsed, _ = strconv.ParseFloat(strings.TrimSpace(v), 64)
	default:
		return defaultCount
	}
	if math.IsNaN(parsed) || math.IsInf(parsed, 0) || parsed <= 0 {
		return defaultCount
	}
	result := int(math.Floor(parsed))
	if result > maxSearchCount {
		result = maxSearchCount
	}
	return result
}

func readBodyText(response *http.Response, maxChars int) string {
	if response.Body == nil {
		return ""
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		return ""
	}
	runes := []rune(string(data))
	if len(runes) > maxChars {
		runes = runes[:maxChars]
	}
	return string(runes)
}

func statusText(code int) string {
	return http.StatusText(code)
}

func searchJSONEndpoint(ctx context.Context, query string, count int) ([]SearchResult, error) {
	endpoint, err := util.ResolveConfiguredSearchEndpoint()
	if err != nil {
		return nil, err
	}
	params := endpoint.Query()
	params.Set("q", query)
	params.Set("count", strconv.Itoa(count))
	endpoint.RawQuery = params.Encode()

	headers := http.Header{}
	headers.Set("Accept", "application/json")
	if key := os.Getenv("TNT_WEB_SEARCH_KEY"); key != "" {
		headers.Set("Authorization", "Bearer "+key)
	}
	searchCtx, cancel := searchContext(ctx)
	defer cancel()
	response, err := util.FetchPublicURL(searchCtx, endpoint.String(), &util.HTTPRequestInit{
		Header: headers,
	}, nil)
	if err != nil {
		return nil, err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_ = response.Body.Close()
		return nil, util.NewTntError(util.TntErrorReasonUnspecified, fmt.Sprintf("Web search failed: %d %s", response.StatusCode, statusText(response.StatusCode)))
	}
	body := readBodyText(response, maxSearchBodyChars)
	var parsed struct {
		Results []map[string]any `json:"results"`
	}
	if err := json.Unmarshal([]byte(body), &parsed); err != nil {
		return nil, err
	}
	results := make([]SearchResult, 0)
	for _, item := range parsed.Results {
		if len(results) >= count {
			break
		}
		title := stringValue(item["title"])
		link := stringValue(item["url"])
		snippet := stringValue(item["description"])
		if snippet == "" {
			snippet = stringValue(item["snippet"])
		}
		if link == "" {
			continue
		}
		results = append(results, SearchResult{Title: title, URL: link, Snippet: snippet})
	}
	return results, nil
}

func stringValue(value any) string {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return text
	}
	return fmt.Sprint(value)
}

func searchExa(ctx context.Context, query string, count int) ([]SearchResult, error) {
	endpoint, _ := url.Parse(exaSearchURL)
	params := endpoint.Query()
	if key := strings.TrimSpace(os.Getenv("EXA_API_KEY")); key != "" {
		params.Set("exaApiKey", key)
	}
	endpoint.RawQuery = params.Encode()
	payload, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "web_search_exa",
			"arguments": map[string]any{"query": query, "numResults": count},
		},
	})
	headers := http.Header{}
	headers.Set("Accept", "application/json, text/event-stream")
	headers.Set("Content-Type", "application/json")
	searchCtx, cancel := searchContext(ctx)
	defer cancel()
	response, err := util.FetchPublicURL(searchCtx, endpoint.String(), &util.HTTPRequestInit{
		Method:           http.MethodPost,
		Header:           headers,
		Body:             strings.NewReader(string(payload)),
		AllowedHosts:     []string{endpoint.Hostname()},
		ResolveWithProxy: true,
	}, nil)
	if err != nil {
		return nil, err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		detail := strings.TrimSpace(readBodyText(response, 500))
		message := fmt.Sprintf("Exa web search failed: %d %s", response.StatusCode, statusText(response.StatusCode))
		if detail != "" {
			message += ": " + detail
		}
		return nil, util.NewTntError(util.TntErrorReasonUnspecified, message)
	}
	body := readBodyText(response, maxSearchBodyChars)
	return ParseExaSearchText(exaTextFromResponse(body), count), nil
}

func searchPublicHTML(ctx context.Context, query string, count int) ([]SearchResult, error) {
	endpoint, _ := url.Parse(defaultSearchURL)
	headers := http.Header{}
	headers.Set("Accept", "text/html")
	headers.Set("Content-Type", "application/x-www-form-urlencoded")
	headers.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36")
	form := url.Values{}
	form.Set("q", query)
	searchCtx, cancel := searchContext(ctx)
	defer cancel()
	response, err := util.FetchPublicURL(searchCtx, endpoint.String(), &util.HTTPRequestInit{
		Method:           http.MethodPost,
		Header:           headers,
		Body:             strings.NewReader(form.Encode()),
		AllowedHosts:     []string{endpoint.Hostname()},
		ResolveWithProxy: true,
	}, nil)
	if err != nil {
		return nil, err
	}
	if response.StatusCode == 202 {
		if response.Body != nil {
			_, _ = io.Copy(io.Discard, response.Body)
			_ = response.Body.Close()
		}
		return nil, util.NewTntError(util.TntErrorReasonUnspecified,
			"DuckDuckGo web search returned a challenge page (HTTP 202). Try again later or configure TNT_WEB_SEARCH_URL.")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_ = response.Body.Close()
		return nil, util.NewTntError(util.TntErrorReasonUnspecified, fmt.Sprintf("DuckDuckGo web search failed: %d %s", response.StatusCode, statusText(response.StatusCode)))
	}
	html := readBodyText(response, maxSearchBodyChars)
	return ParseDuckDuckGoLite(html, count), nil
}

func searchBuiltInEndpoints(ctx context.Context, query string, count int) ([]SearchResult, error) {
	results, err := searchExa(ctx, query, count)
	if err == nil && len(results) > 0 {
		return results, nil
	}
	if err != nil {
		// 停止不是端点失败：此时回退会无视结束第一端点的停止信号，继续等第二端点。
		if ctx != nil && ctx.Err() != nil {
			return nil, err
		}
		util.GetLogger().Debug("WebSearch Exa failed", err)
	}
	if abortErr := ThrowIfAborted(ctx); abortErr != nil {
		return nil, abortErr
	}
	publicResults, err := searchPublicHTML(ctx, query, count)
	if err != nil {
		util.GetLogger().Debug("WebSearch DuckDuckGo failed", err)
		return nil, err
	}
	return publicResults, nil
}

// webSearchTool 是 WebSearch 工具定义。
var webSearchTool = &Tool{
	Name:        "WebSearch",
	DisplayName: "Web Search",
	Description: `Search the web and return titles, URLs and short snippets. Use it when the answer depends on something outside the workspace: current documentation, a release note, an error message from a project this repository does not contain, or a fact the model may have stale.
Exa is tried first and DuckDuckGo is the keyless fallback. Set EXA_API_KEY to raise Exa's limits. Set TNT_WEB_SEARCH_URL to a JSON endpoint that returns {"results":[{"title","url","description"}]}, and TNT_WEB_SEARCH_KEY if it needs a bearer token. Results are search snippets, not evidence: open a promising page with Fetch before relying on its content. Pass domains to keep the search to a site or two.`,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"query"},
		Properties: map[string]ParameterSchema{
			"query": {
				Type:        "string",
				Description: "The search query",
			},
			"count": {
				Type:        "number",
				Description: fmt.Sprintf("How many results to return (default %d, maximum %d)", defaultCount, maxSearchCount),
			},
			"domains": {
				Type:        "array",
				Items:       &ParameterSchemaItems{Type: "string"},
				Description: "Only return results from these domains, e.g. docs.python.org; the first three are sent as site: terms",
			},
		},
	},
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySignal,
	Preprocess: func(args map[string]any) (PreprocessToolCallResult, error) {
		query := ""
		if value, ok := args["query"]; ok && value != nil {
			query = fmt.Sprint(value)
		}
		return PreprocessToolCallResult{
			Args: args,
			Preview: []ToolCallPreview{
				{Type: "text", Content: fmt.Sprintf("Will search the web for: \"%s\"", query)},
			},
		}, nil
	},
	Run: func(args map[string]any, runContext *ToolRunContext) (ToolRunResult, error) {
		var ctx context.Context
		if runContext != nil {
			ctx = runContext.Signal
		}
		if abortErr := ThrowIfAborted(ctx); abortErr != nil {
			return nil, abortErr
		}
		query := ""
		if value, ok := args["query"].(string); ok {
			query = strings.TrimSpace(value)
		}
		if query == "" {
			return nil, util.NewTntError(util.TntErrorReasonUnspecified, "WebSearch needs a query.")
		}
		domains := make([]string, 0)
		if raw, ok := args["domains"].([]any); ok {
			for _, value := range raw {
				if domain, ok := value.(string); ok {
					if trimmed := strings.TrimSpace(domain); trimmed != "" {
						domains = append(domains, trimmed)
					}
				}
			}
		}
		count := boundedCount(args["count"])
		searchQuery := query
		if len(domains) > 0 {
			searchQuery = QueryWithDomains(query, domains)
		}
		var found []SearchResult
		var err error
		if util.HasConfiguredSearchEndpoint() {
			found, err = searchJSONEndpoint(ctx, searchQuery, count)
		} else {
			found, err = searchBuiltInEndpoints(ctx, searchQuery, count)
		}
		if err != nil {
			return nil, err
		}
		results := found
		if len(domains) > 0 {
			results = make([]SearchResult, 0, len(found))
			for _, result := range found {
				for _, domain := range domains {
					if MatchesDomain(result.URL, domain) {
						results = append(results, result)
						break
					}
				}
			}
		}
		scope := ""
		if len(domains) > 0 {
			scope = " on " + strings.Join(domains, ", ")
		}
		if len(results) == 0 {
			return fmt.Sprintf("No web results for \"%s\"%s.", query, scope), nil
		}
		lines := make([]string, len(results))
		for i, result := range results {
			line := fmt.Sprintf("%d. %s\n   %s", i+1, result.Title, result.URL)
			if result.Snippet != "" {
				line += "\n   " + result.Snippet
			}
			lines[i] = line
		}
		return fmt.Sprintf("Web results for \"%s\"%s:\n\n%s", query, scope, strings.Join(lines, "\n\n")), nil
	},
}

// WebSearchTool 导出 WebSearch 工具（对应 TS 的 webSearchTool）。
var WebSearchTool = webSearchTool
