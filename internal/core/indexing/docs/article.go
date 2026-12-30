// 文档页面转文章分块：HTML 按 h2 拆组件、Markdown 走 markdownChunker。
// 来源：core/indexing/docs/article.ts
package docs

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"golang.org/x/net/html"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/indexing/chunk"
	"github.com/linanwanttodo/TNT/internal/core/indexing/docs/crawlers"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ArticleComponent 是文章中的一个标题区块。
type ArticleComponent struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// Article 是解析后的文档文章。
type Article struct {
	URL               string             `json:"url"`
	Subpath           string             `json:"subpath"`
	Title             string             `json:"title"`
	ArticleComponents []ArticleComponent `json:"article_components"`
}

// ArticleWithChunks 是文章及其分块。
type ArticleWithChunks struct {
	Article Article      `json:"article"`
	Chunks  []core.Chunk `json:"chunks"`
}

func fullURLWithFragment(baseURL, subpath string, fragment *string) string {
	fragmentValue := "undefined"
	if fragment != nil {
		fragmentValue = *fragment
	}
	base, err := url.Parse(baseURL)
	if err != nil {
		return subpath + "#" + fragmentValue
	}
	relative, err := url.Parse(subpath + "#" + url.PathEscape(fragmentValue))
	if err != nil {
		resolved := *base
		resolved.Path = subpath
		resolved.Fragment = fragmentValue
		return resolved.String()
	}
	// 保留 fragment 中的原始字符（与 JS URL 一致，不强行转义连字符等）。
	resolved, err := url.Parse(subpath)
	if err != nil {
		return base.ResolveReference(relative).String()
	}
	full := base.ResolveReference(resolved)
	full.Fragment = fragmentValue
	return full.String()
}

func breakdownArticleComponent(articleURL string, component ArticleComponent, subpath string, maxChunkSize int) []core.Chunk {
	chunks := []core.Chunk{}
	lines := strings.Split(component.Body, "\n")
	startLine := 0
	endLine := 0
	content := ""
	index := 0
	fullURL := fullURLWithFragment(articleURL, subpath, chunk.CleanFragment(&component.Title))
	title := chunk.CleanHeader(&component.Title)

	createChunk := func(chunkContent string, chunkStartLine, chunkEndLine int) {
		meta := map[string]any{}
		if title != nil {
			meta["title"] = *title
		}
		chunks = append(chunks, core.Chunk{
			ChunkWithoutID: core.ChunkWithoutID{
				Content:       strings.TrimSpace(chunkContent),
				StartLine:     chunkStartLine,
				EndLine:       chunkEndLine,
				OtherMetadata: meta,
			},
			Index:    index,
			Filepath: fullURL,
			Digest:   fullURL,
		})
		index++
	}

	for i, line := range lines {
		if len(line) > maxChunkSize {
			if len(strings.TrimSpace(content)) > 0 {
				createChunk(content, startLine, endLine)
				content = ""
			}
			remainingLine := line
			subLineStart := i
			for len(remainingLine) > 0 {
				end := maxChunkSize
				if end > len(remainingLine) {
					end = len(remainingLine)
				}
				piece := remainingLine[:end]
				createChunk(piece, subLineStart, i)
				remainingLine = remainingLine[end:]
			}
			startLine = i + 1
			continue
		}

		if len(content)+len(line)+1 <= maxChunkSize {
			content += line + "\n"
			endLine = i
		} else {
			if len(strings.TrimSpace(content)) > 0 {
				createChunk(content, startLine, endLine)
			}
			content = line + "\n"
			startLine = i
			endLine = i
		}
	}

	if len(strings.TrimSpace(content)) > 0 {
		createChunk(content, startLine, endLine)
	}

	filtered := []core.Chunk{}
	for _, c := range chunks {
		if len(strings.TrimSpace(c.Content)) > 20 {
			filtered = append(filtered, c)
		}
	}
	return filtered
}

func chunkArticle(article Article, maxChunkSize int) []core.Chunk {
	chunks := []core.Chunk{}
	for _, component := range article.ArticleComponents {
		chunks = append(chunks, breakdownArticleComponent(article.URL, component, article.Subpath, maxChunkSize)...)
	}
	return chunks
}

func nodeText(node *html.Node) string {
	if node == nil {
		return ""
	}
	if node.Type == html.TextNode {
		return node.Data
	}
	if node.Type == html.ElementNode && (node.Data == "script" || node.Data == "style") {
		return ""
	}
	var b strings.Builder
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		b.WriteString(nodeText(child))
	}
	return b.String()
}

func findElements(node *html.Node, tag string, out *[]*html.Node) {
	if node.Type == html.ElementNode && node.Data == tag {
		*out = append(*out, node)
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		findElements(child, tag, out)
	}
}

func nextElementSibling(node *html.Node) *html.Node {
	for sibling := node.NextSibling; sibling != nil; sibling = sibling.NextSibling {
		if sibling.Type == html.ElementNode {
			return sibling
		}
	}
	return nil
}

// HtmlPageToArticleWithChunks 把抓取到的 HTML 页面拆成按 h2 分组的文章分块。
// shortcut: 用 x/net/html 的正文文本抽取替代 @mozilla/readability 的正文打分，
// 无 h2 时的回退正文为 body 可见文本；接入等价 readability 实现后替换。
func HtmlPageToArticleWithChunks(page crawlers.PageData, maxChunkSize int) *ArticleWithChunks {
	doc, err := html.Parse(strings.NewReader(page.Content))
	if err != nil {
		util.Logger.Error("Error converting URL to article components", err)
		return nil
	}
	title := page.Path
	titles := []*html.Node{}
	findElements(doc, "title", &titles)
	if len(titles) > 0 && strings.TrimSpace(nodeText(titles[0])) != "" {
		title = strings.TrimSpace(nodeText(titles[0]))
	}

	h2s := []*html.Node{}
	findElements(doc, "h2", &h2s)

	components := []ArticleComponent{}
	if len(h2s) > 0 {
		for _, h2 := range h2s {
			componentTitle := nodeText(h2)
			body := ""
			for sibling := nextElementSibling(h2); sibling != nil && strings.ToUpper(sibling.Data) != "H2"; sibling = nextElementSibling(sibling) {
				body += nodeText(sibling)
			}
			components = append(components, ArticleComponent{Title: componentTitle, Body: body})
		}
	} else {
		body := ""
		bodies := []*html.Node{}
		findElements(doc, "body", &bodies)
		if len(bodies) > 0 {
			body = nodeText(bodies[0])
		}
		components = append(components, ArticleComponent{Title: title, Body: body})
	}

	article := Article{
		URL:               page.URL,
		Subpath:           page.Path,
		Title:             title,
		ArticleComponents: components,
	}
	return &ArticleWithChunks{
		Article: article,
		Chunks:  chunkArticle(article, maxChunkSize),
	}
}

// MarkdownPageToArticleWithChunks 用 markdownChunker 切分 Markdown 页面。
func MarkdownPageToArticleWithChunks(page crawlers.PageData, maxChunkSize int) *ArticleWithChunks {
	ctx := context.Background()
	chunksWithoutID, err := chunk.MarkdownChunker(ctx, page.Content, maxChunkSize, 1)
	if err != nil {
		fmt.Printf("Docs indexing: failed to chunk markdown from %s\n", page.URL)
		return nil
	}
	chunks := make([]core.Chunk, 0, len(chunksWithoutID))
	for i, chunkWithoutID := range chunksWithoutID {
		fullURL := page.URL
		if parsed, err := url.Parse(page.URL); err == nil {
			titleValue, _ := chunkWithoutID.OtherMetadata["title"].(string)
			var titlePtr *string
			if titleValue != "" {
				titlePtr = &titleValue
			}
			parsed.Fragment = ""
			if fragment := chunk.CleanFragment(titlePtr); fragment != nil {
				parsed.Fragment = *fragment
			}
			fullURL = parsed.String()
		}
		chunks = append(chunks, core.Chunk{
			ChunkWithoutID: chunkWithoutID,
			Index:          i,
			Filepath:       fullURL,
			Digest:         fullURL,
		})
	}
	title := page.Path
	if len(chunks) > 0 {
		if value, ok := chunks[0].OtherMetadata["title"].(string); ok && value != "" {
			title = value
		}
	}
	return &ArticleWithChunks{
		Article: Article{
			URL:               page.URL,
			Subpath:           page.Path,
			Title:             title,
			ArticleComponents: []ArticleComponent{},
		},
		Chunks: chunks,
	}
}
