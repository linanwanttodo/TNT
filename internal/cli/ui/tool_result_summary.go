// 工具结果的单行/多行摘要渲染：不同工具按语义生成人类可读的标签，
// 超长 Bash 输出按行预算截断，Todo 载荷展开为清单预览。
//
// 来源：extensions/cli/src/ui/ToolResultSummary.tsx
package ui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

const (
	todoDetailsPrefix = "tnt-todo:"
	maxTodoPreview    = 5
	maxBlockLines     = 40
	maxTaskOutLines   = 20
)

// tuiSymbols 对应 symbols()：按 TNT_SYMBOLS 选择 unicode/ascii/nerd 预设。
type tuiSymbolSet struct {
	selected string
	bullet   string
	ring     string
	check    string
	thinking string
}

func tuiSymbols() tuiSymbolSet {
	preset := strings.ToLower(strings.TrimSpace(os.Getenv("TNT_SYMBOLS")))
	switch preset {
	case "ascii":
		return tuiSymbolSet{selected: ">", bullet: "*", ring: "o", check: "v", thinking: "~"}
	case "nerd":
		return tuiSymbolSet{selected: "\uF054", bullet: "\uF111", ring: "\uF10C", check: "\uF00C", thinking: "\uF042"}
	default:
		return tuiSymbolSet{selected: "\u276F", bullet: "\u25CF", ring: "\u25CB", check: "\u2713", thinking: "\u25D0"}
	}
}

func blockLineBudget(rows int) int {
	half := 0
	if rows > 0 {
		half = rows / 2
	}
	if half < 1 {
		return 1
	}
	if half > maxBlockLines {
		return maxBlockLines
	}
	return half
}

func planBlock(lines []string, budget int) (shown, overflow []string) {
	if len(lines) <= budget {
		return lines, nil
	}
	return lines[:budget], lines[budget:]
}

// todoSummaryLine 展开 todo 工具结果：首行人类可读文本 + 最多五条清单预览。
func TodoSummaryLine(content string) string {
	markerIndex := strings.Index(content, todoDetailsPrefix)
	if markerIndex == -1 {
		return content
	}
	readable := strings.TrimRight(content[:markerIndex], " \t\r\n")
	payload := content[markerIndex+len(todoDetailsPrefix):]
	var details struct {
		Todos []struct {
			ID   int    `json:"id"`
			Text string `json:"text"`
			Done bool   `json:"done"`
		} `json:"todos"`
	}
	if err := json.Unmarshal([]byte(payload), &details); err != nil {
		return readable
	}
	todos := details.Todos
	if len(todos) == 0 {
		return readable
	}
	done := 0
	for _, todo := range todos {
		if todo.Done {
			done++
		}
	}
	syms := tuiSymbols()
	previewLines := make([]string, 0, maxTodoPreview)
	limit := len(todos)
	if limit > maxTodoPreview {
		limit = maxTodoPreview
	}
	for _, todo := range todos[:limit] {
		mark := syms.ring
		if todo.Done {
			mark = syms.check
		}
		previewLines = append(previewLines, fmt.Sprintf("%s #%d %s", mark, todo.ID, todo.Text))
	}
	overflow := ""
	if len(todos) > maxTodoPreview {
		overflow = fmt.Sprintf("\n… %d more", len(todos)-maxTodoPreview)
	}
	return fmt.Sprintf("%s (%d/%d)\n%s%s", readable, done, len(todos), strings.Join(previewLines, "\n"), overflow)
}

var readPathRe = regexp.MustCompile(`^(.+?):`)

// ToolResultSummaryOptions 是摘要渲染的输入。
type ToolResultSummaryOptions struct {
	ToolName string
	Content  string
	Rows     int
	Width    int
	// WorkDir 用于把绝对路径转成相对路径；空则用当前目录。
	WorkDir string
}

// RenderToolResultSummary 返回逐行渲染结果，等价于 TS 组件输出的文本。
func RenderToolResultSummary(opts ToolResultSummaryOptions) []string {
	budget := blockLineBudget(opts.Rows)
	content := opts.Content
	if content == "" {
		return []string{i18n.T("tool.noOutput", nil)}
	}
	lineCount := len(strings.Split(content, "\n"))
	charCount := len([]rune(content))
	displayName := i18n.T("tool.defaultName", nil)
	if opts.ToolName != "" {
		displayName = tools.GetToolDisplayName(opts.ToolName)
	}

	if opts.ToolName == "Checklist" {
		return []string{
			i18n.T("tool.taskListUpdated", nil),
			i18n.T("tool.taskListStatus", map[string]any{"content": content}),
		}
	}
	if opts.ToolName == "Todo" {
		return []string{TodoSummaryLine(content)}
	}

	if (opts.ToolName == "Write" || opts.ToolName == "Edit" || opts.ToolName == "MultiEdit") &&
		strings.Contains(content, "Diff:\n") {
		parts := strings.SplitN(content, "Diff:\n", 2)
		if len(parts) > 1 && parts[1] != "" {
			header := i18n.T("tool.fileEdited", nil)
			if opts.ToolName == "Write" {
				header = i18n.T("tool.fileWritten", nil)
			}
			out := []string{header}
			out = append(out, strings.Split(parts[1], "\n")...)
			return out
		}
	}

	if opts.ToolName == "Bash" {
		isStderr := strings.HasPrefix(content, "Stderr:")
		actual := content
		if isStderr {
			actual = strings.TrimSpace(content[len("Stderr:"):])
		}
		shown, overflow := planBlock(strings.Split(actual, "\n"), budget)
		out := []string{i18n.T("tool.terminalOutput", nil), strings.TrimRight(strings.Join(shown, "\n"), " \t\r\n")}
		if len(overflow) > 0 {
			out = append(out, fmt.Sprintf("... +%d lines", len(overflow)))
		}
		return out
	}

	if opts.ToolName == "Subagent" {
		actual := content
		if idx := strings.Index(content, "<task_metadata>"); idx >= 0 {
			actual = strings.TrimSpace(content[:idx])
		}
		if actual == "" {
			return []string{i18n.T("tool.subagentExecuting", nil)}
		}
		outputLines := strings.Split(actual, "\n")
		if len(outputLines) <= maxTaskOutLines {
			return []string{i18n.T("tool.subagentOutput", nil), strings.TrimRight(actual, " \t\r\n")}
		}
		lastLines := strings.Join(outputLines[len(outputLines)-maxTaskOutLines:], "\n")
		return []string{
			i18n.T("tool.subagentOutput", nil),
			i18n.T("tool.linesOverflow", map[string]any{"count": len(outputLines) - maxTaskOutLines}),
			strings.TrimRight(lastLines, " \t\r\n"),
		}
	}

	return []string{toolResultSummaryText(opts, content, displayName, lineCount, charCount)}
}

func toolResultSummaryText(opts ToolResultSummaryOptions, content, displayName string, lineCount, charCount int) string {
	if content == tools.MARKER_PERMISSION_DENIED {
		return i18n.T("tool.cancelled", nil)
	}
	if strings.HasPrefix(content, "Error") {
		lines := strings.Split(content, "\n")
		suffix := ""
		if len(lines) > 1 {
			suffix = "..."
		}
		return i18n.T("tool.errorSummary", map[string]any{"message": lines[0] + suffix})
	}

	formatPath := func(filePath string) string {
		if filepath.IsAbs(filePath) {
			root := opts.WorkDir
			if root == "" {
				if wd, err := os.Getwd(); err == nil {
					root = wd
				}
			}
			if rel, err := filepath.Rel(root, filePath); err == nil && rel != "" {
				return rel
			}
		}
		return filePath
	}

	switch opts.ToolName {
	case "Read":
		if strings.Contains(content, "→") {
			filePath := "file"
			if m := readPathRe.FindStringSubmatch(content); m != nil {
				filePath = m[1]
			}
			return i18n.T("tool.pathSummary", map[string]any{
				"name":  displayName,
				"path":  formatPath(filePath),
				"count": lineCount,
			})
		}
		return i18n.T("tool.outputSummary", map[string]any{"name": displayName, "count": lineCount})
	case "Write":
		if strings.Contains(content, tools.MARKER_FILE_CREATED) {
			return i18n.T("tool.fileCreated", nil)
		}
		return i18n.T("tool.fileUpdated", nil)
	case "Edit", "MultiEdit":
		return i18n.T("tool.fileEdited", nil)
	case "List":
		if lineCount == 1 {
			return i18n.T("tool.listedItem", map[string]any{"count": lineCount})
		}
		return i18n.T("tool.listedItems", map[string]any{"count": lineCount})
	case "Search":
		if lineCount == 1 {
			return i18n.T("tool.foundMatch", map[string]any{"count": lineCount})
		}
		return i18n.T("tool.foundMatches", map[string]any{"count": lineCount})
	case "Diff":
		return i18n.T("tool.diffOutput", map[string]any{"lines": lineCount})
	default:
		if charCount > 1000 {
			return fmt.Sprintf("%s output: %d lines, %d characters", displayName, lineCount, charCount)
		}
		if lineCount > 10 {
			return fmt.Sprintf("%s output: %d lines", displayName, lineCount)
		}
		runes := []rune(content)
		if len(runes) > 100 {
			return string(runes[:100]) + "..."
		}
		return content
	}
}
