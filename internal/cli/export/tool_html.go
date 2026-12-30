// 一次工具调用的卡片：调用了什么、参数是什么、返回了什么。
// 已完成的调用把输入与输出折叠，长输出按固定行数截断并说明隐藏了多少行，
// 其余内容仍可一键展开，不丢信息。
//
// 来源：extensions/cli/src/export/toolHtml.ts
package export

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

// MaxOutputLines 是输出折叠前的行数上限。
const MaxOutputLines = 120

// descriptionKeys 是最能描述调用的参数名，越具体越靠前。
var descriptionKeys = []string{
	"command",
	"file_path",
	"path",
	"pattern",
	"url",
	"query",
	"prompt",
	"text",
	"name",
}

func badge(className, label string) string {
	return `<span class="badge ` + className + `">` + EscapeHTML(label) + `</span>`
}

// badgeFor 返回状态徽标；正常完成的调用不需要徽标。
func badgeFor(status core.ToolStatus) string {
	switch status {
	case "errored":
		return badge("error", i18n.T("session.htmlToolFailed", nil))
	case "canceled":
		return badge("canceled", i18n.T("session.htmlToolCanceled", nil))
	case "calling", "generating", "generated":
		return badge("pending", i18n.T("session.htmlToolUnfinished", nil))
	default:
		return ""
	}
}

// workspaceRelative 去掉会话工作目录前缀，让行里只显示目录内的路径。
func workspaceRelative(value, workspaceRoot string) string {
	if workspaceRoot == "" {
		return value
	}
	root := strings.TrimRight(workspaceRoot, `\/`)
	if root == "" {
		return value
	}
	if value == root {
		return "."
	}
	if strings.HasPrefix(value, root+"/") || strings.HasPrefix(value, root+`\`) {
		return value[len(root)+1:]
	}
	return value
}

// DescribeToolCall 返回调用作用对象的一行简短描述。
func DescribeToolCall(args any, workspaceRoot string) string {
	record := toRecord(args)
	if record == nil {
		return ""
	}
	var value any
	found := false
	for _, key := range descriptionKeys {
		if v, ok := record[key]; ok {
			value = v
			found = true
			break
		}
	}
	if !found {
		for _, v := range record {
			value = v
			found = true
			break
		}
	}
	if !found || value == nil {
		return ""
	}
	text := ""
	if s, ok := value.(string); ok {
		text = s
	} else {
		encoded, err := json.Marshal(value)
		if err != nil {
			text = fmt.Sprint(value)
		} else {
			text = string(encoded)
		}
	}
	line := SingleLine(text)
	return TruncateToWidth(workspaceRelative(line, workspaceRoot), 90)
}

// toRecord 把 JSON 风格的对象转成 map；非对象或 nil 返回 nil。
func toRecord(args any) map[string]any {
	switch typed := args.(type) {
	case map[string]any:
		return typed
	case map[string]string:
		out := make(map[string]any, len(typed))
		for k, v := range typed {
			out[k] = v
		}
		return out
	default:
		return nil
	}
}

func prettyJSON(value any) (string, bool) {
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return "", false
	}
	return string(encoded), true
}

// inputText 返回格式化后的参数；没有解析结果时回退到流式 JSON。
func inputText(state core.ToolCallState) string {
	parsed := state.ParsedArgs
	if parsed == nil {
		parsed = state.ProcessedArgs
	}
	if record := toRecord(parsed); record != nil && len(record) > 0 {
		if encoded, ok := prettyJSON(record); ok {
			return encoded
		}
		return fmt.Sprint(parsed)
	}
	raw := state.ToolCall.Function.Arguments
	if raw == "" {
		return ""
	}
	var decoded any
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return raw
	}
	if encoded, ok := prettyJSON(decoded); ok {
		return encoded
	}
	return raw
}

// RenderToolOutput 渲染工具输出，保留终端颜色或 diff 形状。
func RenderToolOutput(text string) string {
	if LooksLikeDiff(text) {
		lines := strings.Split(text, "\n")
		out := make([]string, len(lines))
		for i, line := range lines {
			lineClass := DiffLineClass(line)
			html := AnsiToHTML(line)
			if lineClass != "" {
				out[i] = `<span class="` + lineClass + `">` + html + `</span>`
			} else {
				out[i] = html
			}
		}
		return strings.Join(out, "\n")
	}
	return AnsiToHTML(text)
}

func renderOutputBody(text string, maxLines int) string {
	lines := SplitLines(text)
	if len(lines) <= maxLines {
		return `<pre class="ansi">` + RenderToolOutput(text) + `</pre>`
	}
	hidden := len(lines) - maxLines
	head := RenderToolOutput(strings.Join(lines[:maxLines], "\n"))
	rest := RenderToolOutput(strings.Join(lines[maxLines:], "\n"))
	return `<pre class="ansi">` + head + `</pre>` +
		"<details>" +
		`<summary>` + EscapeHTML(i18n.T("session.htmlShowRest", map[string]any{"lines": itoa(hidden)})) + `</summary>` +
		`<pre class="ansi">` + rest + `</pre>` +
		"</details>"
}

func outputText(state core.ToolCallState) string {
	parts := make([]string, 0, len(state.Output))
	for _, item := range state.Output {
		if strings.TrimSpace(item.Content) != "" {
			parts = append(parts, item.Content)
		}
	}
	return strings.Join(parts, "\n")
}

// ToolCardOptions 是工具卡片的渲染选项。
type ToolCardOptions struct {
	MaxOutputLines *int
	// WorkspaceRoot 内的路径按相对它显示。
	WorkspaceRoot string
	// Depth 是嵌套复合调用的层级，超过上限后不再展开。
	Depth int
}

// RenderToolCard 渲染一次调用及其输入、输出和它自己发起的子调用。
func RenderToolCard(state core.ToolCallState, options *ToolCardOptions) string {
	if options == nil {
		options = &ToolCardOptions{}
	}
	maxLines := MaxOutputLines
	if options.MaxOutputLines != nil {
		maxLines = *options.MaxOutputLines
	}
	depth := options.Depth
	name := tools.GetToolDisplayName(state.ToolCall.Function.Name)
	arg := DescribeToolCall(state.ParsedArgs, options.WorkspaceRoot)
	output := outputText(state)
	lines := SplitLines(output)
	truncated := len(lines) > maxLines
	input := inputText(state)
	classes := "tool"
	if state.Status == "errored" {
		classes += " errored"
	}

	parts := []string{
		`<section class="` + classes + `">`,
		`<div class="tool-head">`,
		`<span class="tool-name">` + EscapeHTML(name) + `</span>`,
	}
	if arg != "" {
		parts = append(parts, `<span class="tool-arg">`+EscapeHTML(arg)+`</span>`)
	}
	parts = append(parts, badgeFor(state.Status))
	if truncated {
		parts = append(parts, `<span class="badge">`+EscapeHTML(i18n.T("session.htmlTruncated", map[string]any{"lines": itoa(len(lines) - maxLines)}))+`</span>`)
	}
	parts = append(parts, `</div>`)

	if input != "" {
		parts = append(parts,
			`<div class="tool-body"><details>`,
			`<summary>`+EscapeHTML(i18n.T("session.htmlInput", nil))+`</summary>`,
			`<pre class="ansi">`+AnsiToHTML(input)+`</pre>`,
			`</details></div>`,
		)
	}

	if output != "" {
		parts = append(parts,
			`<div class="tool-body"><details>`,
			`<summary>`+EscapeHTML(i18n.T("session.htmlOutput", nil))+`</summary>`,
			renderOutputBody(output, maxLines),
			`</details></div>`,
		)
	}

	if depth < 2 && len(state.ChildToolCallStates) > 0 {
		nestedParts := make([]string, 0, len(state.ChildToolCallStates))
		for _, child := range state.ChildToolCallStates {
			limit := maxLines
			nestedParts = append(nestedParts, RenderToolCard(child, &ToolCardOptions{
				MaxOutputLines: &limit,
				WorkspaceRoot:  options.WorkspaceRoot,
				Depth:          depth + 1,
			}))
		}
		parts = append(parts,
			`<div class="tool-body"><details>`,
			`<summary>`+EscapeHTML(i18n.T("session.htmlNestedCalls", map[string]any{"count": itoa(len(state.ChildToolCallStates))}))+`</summary>`,
			strings.Join(nestedParts, ""),
			`</details></div>`,
		)
	}

	parts = append(parts, `</section>`)
	return strings.Join(parts, "")
}
