// URL 上下文提供者：抓取公网网页（逐跳守卫），把正文转成 markdown 并附标题与 favicon。
//
// 来源：core/context/providers/URLContextProvider.ts
package providers

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/net/html"

	"github.com/linanwanttodo/TNT/internal/core"
	ctxpkg "github.com/linanwanttodo/TNT/internal/core/context"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// URLContextProvider 提供网页正文。
type URLContextProvider struct {
	*ctxpkg.BaseContextProvider
}

var urlDescription = core.ContextProviderDescription{
	Title:        "url",
	DisplayTitle: "URL",
	Description:  "Reference a webpage at a given URL",
	Type:         core.ContextProviderTypeQuery,
}

// NewURLContextProvider 创建 url 提供者。
func NewURLContextProvider(options map[string]any) *URLContextProvider {
	return &URLContextProvider{
		BaseContextProvider: ctxpkg.NewBaseContextProvider(options, urlDescription),
	}
}

// GetContextItems 抓取并解析 query 指向的网页。
func (p *URLContextProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	return GetURLContextItems(ctx, query, extras.Fetch)
}

// guardedFetchFromFetchFunction 把注入的 FetchFunction 包成守卫可用的 *http.Response 形态；
// 未注入时返回 nil（util.FetchPublicURL 会使用标准库客户端）。
func guardedFetchFromFetchFunction(fetch core.FetchFunction) util.GuardedFetch {
	if fetch == nil {
		return nil
	}
	return func(ctx context.Context, target *url.URL, init *util.HTTPRequestInit) (*http.Response, error) {
		method := http.MethodGet
		headers := map[string]string{}
		var body []byte
		if init != nil {
			if init.Method != "" {
				method = init.Method
			}
			for key, values := range init.Header {
				headers[key] = strings.Join(values, ", ")
			}
			if init.Body != nil {
				body, _ = io.ReadAll(init.Body)
			}
		}
		result, err := doFetch(ctx, fetch, target.String(), method, headers, body)
		if err != nil {
			return nil, err
		}
		status := result.Status
		if status == 0 {
			status = http.StatusOK
		}
		statusText := result.StatusText
		if statusText == "" {
			statusText = http.StatusText(status)
		}
		return &http.Response{
			StatusCode: status,
			Status:     fmt.Sprintf("%d %s", status, statusText),
			Header:     http.Header{},
			Body:       io.NopCloser(strings.NewReader(result.Text)),
			Request:    &http.Request{URL: target},
		}, nil
	}
}

// GetURLContextItems 是 TS 导出的同名函数：校验公网 URL、抓取、解析正文并返回上下文条目。
func GetURLContextItems(ctx context.Context, query string, fetchFn core.FetchFunction) ([]core.ContextItem, error) {
	parsedURL, err := util.AssertPublicHTTPURL(query, util.PublicURLOptions{})
	if err != nil {
		return nil, err
	}
	// favicon 发现、图标下载与正文抓取都走同一个公网 URL 守卫（含重定向逐跳）。
	guardedFetch := guardedFetchFromFetchFunction(fetchFn)
	iconFetch := func(ctx context.Context, rawURL string) (*http.Response, error) {
		return util.FetchPublicURL(ctx, rawURL, nil, guardedFetch)
	}
	icon := util.FetchFavicon(ctx, parsedURL, iconFetch)
	resp, err := util.FetchPublicURL(ctx, parsedURL.String(), nil, guardedFetch)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	markdown, title := htmlToMarkdown(string(payload))
	if title == "" {
		title = parsedURL.Path
	}
	iconValue := ""
	if icon != nil {
		iconValue = *icon
	}
	return []core.ContextItem{{
		Icon:        iconValue,
		Description: parsedURL.String(),
		Content:     markdown,
		Name:        title,
		URI:         &core.ContextItemUri{Type: "url", Value: parsedURL.String()},
	}}, nil
}

var htmlSkippedTags = map[string]struct{}{
	"script": {}, "style": {}, "noscript": {}, "nav": {}, "footer": {}, "header": {},
	"aside": {}, "svg": {}, "form": {}, "iframe": {}, "template": {},
}

// htmlToMarkdown 抽取网页正文并转成语义化 markdown；返回 markdown 与标题。
// shortcut: 第三方 jsdom/@mozilla/readability/node-html-markdown 无 Go 等价依赖，
// 这里用 x/net/html 做简化正文抽取与标签转换（跳过脚本/样式/导航/页脚）；
// 复杂页面（如 SPA、表格）可能不如 readability 完整，需要时升级正文抽取算法。
func htmlToMarkdown(source string) (string, string) {
	document, err := html.Parse(strings.NewReader(source))
	if err != nil {
		return "", ""
	}
	title := ""
	var root *html.Node
	var findContent func(*html.Node)
	findContent = func(node *html.Node) {
		if node.Type == html.ElementNode {
			switch node.Data {
			case "title":
				if title == "" && node.FirstChild != nil {
					title = strings.TrimSpace(node.FirstChild.Data)
				}
			case "article", "main":
				if root == nil {
					root = node
					return
				}
			case "body":
				if root == nil {
					root = node
				}
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			findContent(child)
		}
	}
	findContent(document)
	if root == nil {
		root = document
	}
	var builder strings.Builder
	renderHTMLNode(&builder, root, false)
	markdown := normalizeMarkdown(builder.String())
	return markdown, title
}

func attrValue(node *html.Node, key string) string {
	for _, attr := range node.Attr {
		if attr.Key == key {
			return attr.Val
		}
	}
	return ""
}

func renderHTMLNode(builder *strings.Builder, node *html.Node, inPre bool) {
	switch node.Type {
	case html.TextNode:
		text := node.Data
		if inPre {
			builder.WriteString(text)
		} else {
			builder.WriteString(collapseWhitespace(text))
		}
		return
	case html.ElementNode:
		tag := node.Data
		if _, skip := htmlSkippedTags[tag]; skip {
			return
		}
		switch tag {
		case "br":
			builder.WriteString("\n")
			return
		case "h1", "h2", "h3", "h4", "h5", "h6":
			level := int(tag[1] - '0')
			builder.WriteString("\n\n" + strings.Repeat("#", level) + " ")
			renderChildren(builder, node, inPre)
			builder.WriteString("\n\n")
			return
		case "p":
			builder.WriteString("\n\n")
			renderChildren(builder, node, inPre)
			builder.WriteString("\n\n")
			return
		case "li":
			builder.WriteString("\n- ")
			renderChildren(builder, node, inPre)
			builder.WriteString("\n")
			return
		case "a":
			text := renderToString(node, inPre)
			href := attrValue(node, "href")
			if href != "" && strings.TrimSpace(text) != "" {
				builder.WriteString("[" + strings.TrimSpace(text) + "](" + href + ")")
			} else {
				builder.WriteString(text)
			}
			return
		case "code":
			if inPre {
				renderChildren(builder, node, true)
				return
			}
			builder.WriteString("`" + strings.TrimSpace(renderToString(node, true)) + "`")
			return
		case "pre":
			builder.WriteString("\n\n```\n")
			renderChildren(builder, node, true)
			builder.WriteString("\n```\n\n")
			return
		case "strong", "b":
			builder.WriteString("**")
			renderChildren(builder, node, inPre)
			builder.WriteString("**")
			return
		case "em", "i":
			builder.WriteString("*")
			renderChildren(builder, node, inPre)
			builder.WriteString("*")
			return
		case "blockquote":
			text := strings.TrimSpace(renderToString(node, inPre))
			for _, line := range strings.Split(text, "\n") {
				builder.WriteString("\n> " + line)
			}
			builder.WriteString("\n")
			return
		case "hr":
			builder.WriteString("\n\n---\n\n")
			return
		case "img":
			alt := attrValue(node, "alt")
			src := attrValue(node, "src")
			if src != "" {
				builder.WriteString("![" + alt + "](" + src + ")")
			}
			return
		}
		renderChildren(builder, node, inPre)
		return
	}
	renderChildren(builder, node, inPre)
}

func renderChildren(builder *strings.Builder, node *html.Node, inPre bool) {
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		renderHTMLNode(builder, child, inPre)
	}
}

func renderToString(node *html.Node, inPre bool) string {
	var builder strings.Builder
	renderChildren(&builder, node, inPre)
	return builder.String()
}

var whitespacePattern = strings.NewReplacer("\t", " ", "\r", " ", "\n", " ")

func collapseWhitespace(text string) string {
	collapsed := whitespacePattern.Replace(text)
	for strings.Contains(collapsed, "  ") {
		collapsed = strings.ReplaceAll(collapsed, "  ", " ")
	}
	return collapsed
}

func normalizeMarkdown(markdown string) string {
	lines := strings.Split(markdown, "\n")
	cleaned := make([]string, 0, len(lines))
	blankRun := 0
	for _, line := range lines {
		trimmed := strings.TrimRight(line, " \t")
		if strings.TrimSpace(trimmed) == "" {
			blankRun++
			if blankRun > 1 {
				continue
			}
			cleaned = append(cleaned, "")
			continue
		}
		blankRun = 0
		cleaned = append(cleaned, trimmed)
	}
	return strings.TrimSpace(strings.Join(cleaned, "\n")) + "\n"
}
