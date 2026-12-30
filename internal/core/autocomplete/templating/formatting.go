// 把代码/剪贴板等片段格式化为带路径前缀与注释标记的上下文文本。
// 来源：core/autocomplete/templating/formatting.ts
package templating

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/autocomplete/snippets"
	autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

func getCommentMark(helper *autocompleteutil.HelperVars) string {
	return helper.Lang.SingleLineComment
}

func addCommentMarks(text string, helper *autocompleteutil.HelperVars) string {
	commentMark := getCommentMark(helper)
	lines := strings.Split(strings.TrimSpace(text), "\n")
	for i, line := range lines {
		lines[i] = commentMark + " " + line
	}
	return strings.Join(lines, "\n")
}

func formatClipboardSnippet(snippet snippets.AutocompleteSnippet, workspaceDirs []string) snippets.AutocompleteSnippet {
	return formatCodeSnippet(snippets.AutocompleteSnippet{
		Filepath: "file:///Untitled.txt",
		Content:  snippet.Content,
		Type:     snippets.AutocompleteSnippetTypeCode,
	}, workspaceDirs)
}

func formatCodeSnippet(snippet snippets.AutocompleteSnippet, workspaceDirs []string) snippets.AutocompleteSnippet {
	relativePath := coreutil.GetLastNURIRelativePathParts(workspaceDirs, snippet.Filepath, 2)
	snippet.Content = "Path: " + relativePath + "\n" + snippet.Content
	return snippet
}

func formatDiffSnippet(snippet snippets.AutocompleteSnippet) snippets.AutocompleteSnippet {
	return snippet
}

func formatStaticSnippet(snippet snippets.AutocompleteSnippet) snippets.AutocompleteSnippet {
	return snippet
}

func commentifySnippet(helper *autocompleteutil.HelperVars, snippet snippets.AutocompleteSnippet) snippets.AutocompleteSnippet {
	snippet.Content = addCommentMarks(snippet.Content, helper)
	return snippet
}

// FormatSnippets 按片段类型格式化并合并，末尾附上当前文件路径注释。
func FormatSnippets(helper *autocompleteutil.HelperVars, snippetsList []snippets.AutocompleteSnippet, workspaceDirs []string) string {
	currentFilepathComment := addCommentMarks(
		coreutil.GetLastNURIRelativePathParts(workspaceDirs, helper.Filepath, 2),
		helper,
	)

	formatted := make([]string, 0, len(snippetsList))
	for _, snippet := range snippetsList {
		var item snippets.AutocompleteSnippet
		switch snippet.Type {
		case snippets.AutocompleteSnippetTypeCode:
			item = formatCodeSnippet(snippet, workspaceDirs)
		case snippets.AutocompleteSnippetTypeDiff:
			item = formatDiffSnippet(snippet)
		case snippets.AutocompleteSnippetTypeClipboard:
			item = formatClipboardSnippet(snippet, workspaceDirs)
		case snippets.AutocompleteSnippetTypeStatic:
			item = formatStaticSnippet(snippet)
		default:
			continue
		}
		formatted = append(formatted, commentifySnippet(helper, item).Content)
	}
	return strings.Join(formatted, "\n") + "\n" + currentFilepathComment
}
