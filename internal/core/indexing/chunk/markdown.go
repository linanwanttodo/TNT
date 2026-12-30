// Markdown 分块：按标题层级递归切分，并清理 fragment/title 元数据。
// 来源：core/indexing/chunk/markdown.ts
package chunk

import (
	"context"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
)

var (
	cleanFragmentSpecialRe = regexp.MustCompile(`[^\w\-\s]`)
	cleanHeaderSpecialRe   = regexp.MustCompile(`[^\w\-\s]`)
	whitespaceRunRe        = regexp.MustCompile(`\s+`)
)

// CleanFragment 把标题清理成 URL fragment（小写、去链接、空格转连字符）。
func CleanFragment(fragment *string) *string {
	if fragment == nil || *fragment == "" {
		return nil
	}
	value := strings.TrimSpace(*fragment)
	if parenIndex := strings.Index(value, "]("); parenIndex != -1 {
		value = value[:parenIndex]
	}
	value = cleanFragmentSpecialRe.ReplaceAllString(value, "")
	value = strings.TrimSpace(value)
	value = strings.ToLower(value)
	value = whitespaceRunRe.ReplaceAllString(value, "-")
	return &value
}

// CleanHeader 清理标题文本（去掉括号后的内容与 ¶ 符号）。
func CleanHeader(header *string) *string {
	if header == nil || *header == "" {
		return nil
	}
	value := strings.TrimSpace(*header)
	if parenIndex := strings.Index(value, "("); parenIndex != -1 {
		value = value[:parenIndex]
	}
	value = cleanHeaderSpecialRe.ReplaceAllString(value, "")
	value = strings.Replace(value, "¶", "", 1)
	value = strings.TrimSpace(value)
	return &value
}

func findHeader(lines []string) *string {
	for _, line := range lines {
		if strings.HasPrefix(line, "#") {
			parts := strings.SplitN(line, "# ", 2)
			if len(parts) == 2 {
				header := parts[1]
				return &header
			}
			return nil
		}
	}
	return nil
}

func metadataFor(header *string) map[string]any {
	meta := map[string]any{}
	if fragment := CleanFragment(header); fragment != nil {
		meta["fragment"] = *fragment
	}
	if title := CleanHeader(header); title != nil {
		meta["title"] = *title
	}
	return meta
}

type markdownSection struct {
	header    *string
	content   string
	startLine int
	endLine   int
}

func splitSections(content string, h string) []markdownSection {
	lines := strings.Split(content, "\n")
	sections := []markdownSection{}
	currentStart := 0
	current := []string{}
	flush := func() {
		if len(current) == 0 {
			return
		}
		isHeader := strings.HasPrefix(current[0], h)
		header := findHeader(current)
		if isHeader {
			first := current[0]
			header = &first
		}
		bodyStart := 0
		if isHeader {
			bodyStart = 1
		}
		sections = append(sections, markdownSection{
			header:    header,
			content:   strings.Join(current[bodyStart:], "\n"),
			startLine: currentStart,
			endLine:   currentStart + len(current),
		})
	}
	for i, line := range lines {
		if strings.HasPrefix(line, h) || i == 0 {
			flush()
			current = []string{line}
			currentStart = i
		} else {
			current = append(current, line)
		}
	}
	flush()
	return sections
}

// MarkdownChunker 按标题层级递归切分 Markdown 内容，父标题会拼进每个子分块。
func MarkdownChunker(ctx context.Context, content string, maxChunkSize int, hLevel int) ([]core.ChunkWithoutID, error) {
	if llm.CountTokens(content, "") <= maxChunkSize {
		lines := strings.Split(content, "\n")
		header := findHeader(lines)
		return []core.ChunkWithoutID{{
			Content:       content,
			StartLine:     0,
			EndLine:       len(lines),
			OtherMetadata: metadataFor(header),
		}}, nil
	}
	if hLevel > 4 {
		header := findHeader(strings.Split(content, "\n"))
		result := []core.ChunkWithoutID{}
		for chunk := range BasicChunker(content, maxChunkSize) {
			chunk.OtherMetadata = metadataFor(header)
			result = append(result, chunk)
		}
		return result, nil
	}

	h := strings.Repeat("#", hLevel+1) + " "
	sections := splitSections(content, h)

	result := []core.ChunkWithoutID{}
	for _, section := range sections {
		headerTokens := 0
		headerLine := "undefined"
		if section.header != nil {
			headerTokens = llm.CountTokens(*section.header, "")
			headerLine = *section.header
		}
		chunks, err := MarkdownChunker(ctx, section.content, maxChunkSize-headerTokens, hLevel+1)
		if err != nil {
			return nil, err
		}
		for _, chunk := range chunks {
			metadata := map[string]any{}
			fragment := CleanFragment(section.header)
			if existing, ok := chunk.OtherMetadata["fragment"]; ok {
				if existingStr, ok := existing.(string); ok && existingStr != "" {
					fragment = &existingStr
				}
			}
			title := CleanHeader(section.header)
			if existing, ok := chunk.OtherMetadata["title"]; ok {
				if existingStr, ok := existing.(string); ok && existingStr != "" {
					title = &existingStr
				}
			}
			if fragment != nil {
				metadata["fragment"] = *fragment
			}
			if title != nil {
				metadata["title"] = *title
			}
			result = append(result, core.ChunkWithoutID{
				Content:       headerLine + "\n" + chunk.Content,
				StartLine:     section.startLine + chunk.StartLine,
				EndLine:       section.startLine + chunk.EndLine,
				OtherMetadata: metadata,
			})
		}
	}
	return result, nil
}
