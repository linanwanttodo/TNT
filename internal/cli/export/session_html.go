// 把一个会话渲染成单个静态 HTML 页面：按顺序列出各轮对话、工具调用与输出，
// 并把不是普通轮次的条目（压缩摘要、分支摘要）标成它们本来的样子。
// RenderSessionBody 产出页面内容，RenderSessionHtml 给它套上文档外壳。
//
// 来源：extensions/cli/src/export/sessionHtml.ts
package export

import (
	"fmt"
	"strings"
	"time"

	cliCompaction "github.com/linanwanttodo/TNT/internal/cli/compaction"
	cliutils "github.com/linanwanttodo/TNT/internal/cli/utils"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// SessionHtmlOptions 是会话 HTML 导出的选项。
type SessionHtmlOptions struct {
	// ExportedAt 是记录在页头的导出时间；nil 时取当前时间。
	ExportedAt *time.Time
	// BranchSummaryIDs 是会话树标记为分支摘要的条目 id。
	BranchSummaryIDs map[string]bool
	MaxOutputLines   *int
}

type renderContext struct {
	branchSummaryIds map[string]bool
	maxOutputLines   *int
	workspaceRoot    string
}

// TextOfContent 返回消息内容里的文字，附件用占位符表示。
func TextOfContent(content core.MessageContent) string {
	switch typed := content.(type) {
	case string:
		return typed
	case []any:
		images := 0
		var b strings.Builder
		for _, raw := range typed {
			switch part := raw.(type) {
			case string:
				b.WriteString(part)
			case map[string]any:
				b.WriteString(textOfMapPart(part, &images))
			case core.MessagePart:
				b.WriteString(textOfPart(part, &images))
			}
		}
		return b.String()
	case []core.MessagePart:
		images := 0
		var b strings.Builder
		for _, part := range typed {
			b.WriteString(textOfPart(part, &images))
		}
		return b.String()
	default:
		return ""
	}
}

func textOfMapPart(part map[string]any, images *int) string {
	partType, _ := part["type"].(string)
	switch partType {
	case "text":
		text, _ := part["text"].(string)
		return text
	case "imageUrl":
		*images++
		return fmt.Sprintf("[Image #%d]", *images)
	case "audio":
		return "[Audio]"
	case "attachment":
		attachment, _ := part["attachment"].(map[string]any)
		kind, _ := attachment["kind"].(string)
		name, _ := attachment["name"].(string)
		if kind == "image" {
			*images++
			if name != "" {
				return fmt.Sprintf("[Image: %s]", name)
			}
			return fmt.Sprintf("[Image #%d]", *images)
		}
		if name != "" {
			return fmt.Sprintf("[File: %s]", name)
		}
		return "[File]"
	}
	return ""
}

func textOfPart(part core.MessagePart, images *int) string {
	switch part.Type {
	case "text":
		return part.Text
	case "imageUrl":
		*images++
		return fmt.Sprintf("[Image #%d]", *images)
	case "audio":
		return "[Audio]"
	case "attachment":
		if part.Attachment == nil {
			return ""
		}
		if part.Attachment.Kind == "image" {
			*images++
			if part.Attachment.Name != "" {
				return fmt.Sprintf("[Image: %s]", part.Attachment.Name)
			}
			return fmt.Sprintf("[Image #%d]", *images)
		}
		if part.Attachment.Name != "" {
			return fmt.Sprintf("[File: %s]", part.Attachment.Name)
		}
		return "[File]"
	}
	return ""
}

// messageIDOf 对应 core/session/tree.ts 的 messageIdOf。
// shortcut: Go 的 ChatHistoryItem 没有 messageId 字段（core/session/tree.go 同样如此），
// 暂无法按 id 命中分支摘要，仍可由存储的 preamble 识别。
func messageIDOf(item core.ChatHistoryItem) string {
	return ""
}

// userTurnText 返回用户输入的文字，没有记录时从内容里剥掉 harness 提示。
func userTurnText(item core.ChatHistoryItem) string {
	if item.UserText != "" {
		return item.UserText
	}
	userText, _ := utils.SplitServedPrompt(TextOfContent(item.Message.Content))
	return userText
}

func isBranchSummary(item core.ChatHistoryItem, context renderContext) bool {
	if id := messageIDOf(item); id != "" && context.branchSummaryIds[id] {
		return true
	}
	if item.Message.Role != "assistant" {
		return false
	}
	return strings.HasPrefix(TextOfContent(item.Message.Content), cliCompaction.BRANCH_SUMMARY_PREAMBLE)
}

func branchSummaryBody(item core.ChatHistoryItem) string {
	text := TextOfContent(item.Message.Content)
	body := text
	if strings.HasPrefix(text, cliCompaction.BRANCH_SUMMARY_PREAMBLE) {
		body = text[len(cliCompaction.BRANCH_SUMMARY_PREAMBLE):]
	}
	return strings.TrimSpace(body)
}

func chipList(item core.ChatHistoryItem) string {
	var names []string
	for _, contextItem := range item.ContextItems {
		if contextItem.Hidden {
			continue
		}
		name := contextItem.Name
		if strings.TrimSpace(name) != "" {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return ""
	}
	var chips strings.Builder
	for _, name := range names {
		chips.WriteString(`<span class="chip">` + EscapeHTML(name) + `</span>`)
	}
	return `<div class="chips">` + chips.String() + `</div>`
}

func reasoningText(item core.ChatHistoryItem) string {
	stored := ""
	if item.Reasoning != nil {
		stored = item.Reasoning.Text
	}
	if strings.TrimSpace(stored) != "" {
		return stored
	}
	content := TextOfContent(item.Message.Content)
	if item.Message.Role == "assistant" {
		return cliutils.ExtractThinkingContent(content).Thinking
	}
	return ""
}

func thinkingBlock(text string) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
	return `<details class="thinking">` +
		`<summary>` + EscapeHTML(i18n.T("session.htmlThinking", nil)) + `</summary>` +
		`<pre class="ansi">` + EscapeHTML(StripAnsi(text)) + `</pre>` +
		`</details>`
}

func compactionCard(item core.ChatHistoryItem, index int) string {
	summary := strings.TrimSpace(item.ConversationSummary)
	body := ""
	if summary != "" {
		body = `<details>` +
			`<summary>` + EscapeHTML(i18n.T("session.htmlCompactionSummary", nil)) + `</summary>` +
			`<div class="prose">` + RenderMarkdown(summary) + `</div>` +
			`</details>`
	}
	return fmt.Sprintf(`<section class="turn compaction" id="m-%d">`, index) +
		`<div class="boundary">` + EscapeHTML(i18n.T("session.htmlCompaction", nil)) + `</div>` +
		body +
		`</section>`
}

func branchSummaryCard(item core.ChatHistoryItem, index int) string {
	body := branchSummaryBody(item)
	return fmt.Sprintf(`<section class="branch-summary" id="m-%d">`, index) +
		`<div class="who">` + EscapeHTML(i18n.T("session.htmlBranchSummary", nil)) + `</div>` +
		`<details><summary>` + EscapeHTML(i18n.T("session.htmlBranchSummaryHint", nil)) + `</summary>` +
		`<div class="prose">` + RenderMarkdown(body) + `</div>` +
		`</details>` +
		`</section>`
}

func userCard(item core.ChatHistoryItem, index int) string {
	text := userTurnText(item)
	return fmt.Sprintf(`<section class="turn user" id="m-%d">`, index) +
		`<div class="who">` + EscapeHTML(i18n.T("session.htmlYou", nil)) + `</div>` +
		`<div class="plain">` + EscapeHTML(text) + `</div>` +
		chipList(item) +
		`</section>`
}

func assistantCard(item core.ChatHistoryItem, context renderContext) string {
	content := TextOfContent(item.Message.Content)
	cleaned := strings.TrimSpace(cliutils.ExtractThinkingContent(content).CleanedText)
	thought := reasoningText(item)
	var tools strings.Builder
	for _, state := range item.ToolCallStates {
		tools.WriteString(RenderToolCard(state, &ToolCardOptions{
			MaxOutputLines: context.maxOutputLines,
			WorkspaceRoot:  context.workspaceRoot,
		}))
	}
	prose := ""
	if cleaned != "" {
		prose = `<div class="prose">` + RenderMarkdown(cleaned) + `</div>`
	}
	return `<div class="turn assistant">` +
		`<div class="who">` + EscapeHTML(i18n.T("session.htmlAssistant", nil)) + `</div>` +
		thinkingBlock(thought) +
		prose +
		tools.String() +
		`</div>`
}

func toolMessageCard(item core.ChatHistoryItem, index int) string {
	content := TextOfContent(item.Message.Content)
	label := i18n.T("session.htmlToolResult", nil)
	body := ""
	if strings.TrimSpace(content) != "" {
		body = `<pre class="ansi">` + AnsiToHTML(content) + `</pre>`
	}
	return fmt.Sprintf(`<section class="turn" id="m-%d">`, index) +
		`<div class="who">` + EscapeHTML(label) + `</div>` +
		body +
		`</section>`
}

func systemCard(item core.ChatHistoryItem, index int) string {
	return fmt.Sprintf(`<section class="turn system" id="m-%d">`, index) +
		`<div class="plain">` + EscapeHTML(TextOfContent(item.Message.Content)) + `</div>` +
		`</section>`
}

func renderItem(item core.ChatHistoryItem, index int, context renderContext) string {
	if item.Hidden {
		return ""
	}
	if item.ConversationSummary != "" || item.CompactionCheckpoint != nil {
		return compactionCard(item, index)
	}
	if isBranchSummary(item, context) {
		return branchSummaryCard(item, index)
	}
	switch item.Message.Role {
	case "user":
		return userCard(item, index)
	case "assistant":
		return assistantCard(item, context)
	case "tool":
		return toolMessageCard(item, index)
	default:
		return systemCard(item, index)
	}
}

func metaRow(label, value string) string {
	return `<span><b>` + EscapeHTML(label) + `</b> ` + EscapeHTML(value) + `</span>`
}

func renderHeader(session core.Session, options *SessionHtmlOptions, exportedAt time.Time) string {
	visible := 0
	for _, item := range session.History {
		if !item.Hidden {
			visible++
		}
	}
	modelRow := ""
	if session.ChatModelTitle != nil && *session.ChatModelTitle != "" {
		modelRow = metaRow(i18n.T("session.htmlModel", nil), *session.ChatModelTitle)
	}
	costRow := ""
	if session.Usage != nil && session.Usage.TotalCost != 0 {
		costRow = metaRow(i18n.T("session.htmlCost", nil), fmt.Sprintf("$%.4f", session.Usage.TotalCost))
	}
	meta := metaRow(i18n.T("session.htmlWorkspace", nil), session.WorkspaceDirectory) +
		modelRow +
		metaRow(i18n.T("session.htmlMessages", nil), itoa(visible)) +
		metaRow(i18n.T("session.htmlExported", nil), formatISO(exportedAt)) +
		costRow +
		metaRow(i18n.T("session.htmlSessionId", nil), session.SessionID)
	title := session.Title
	if title == "" {
		title = i18n.T("session.htmlUntitled", nil)
	}
	return `<header class="hero">` +
		`<h1>` + EscapeHTML(title) + `</h1>` +
		`<div class="meta">` + meta + `</div>` +
		`<div class="controls">` +
		`<button type="button" id="expand-all">` + EscapeHTML(i18n.T("session.htmlExpandAll", nil)) + `</button>` +
		`<button type="button" id="collapse-all">` + EscapeHTML(i18n.T("session.htmlCollapseAll", nil)) + `</button>` +
		`</div>` +
		`</header>`
}

func tableOfContents(session core.Session, context renderContext) string {
	var entries []string
	for index, item := range session.History {
		if item.Hidden {
			continue
		}
		if item.ConversationSummary != "" || item.CompactionCheckpoint != nil {
			entries = append(entries, fmt.Sprintf(`<li><a href="#m-%d">%s</a></li>`, index, EscapeHTML(i18n.T("session.htmlCompaction", nil))))
			continue
		}
		if isBranchSummary(item, context) {
			entries = append(entries, fmt.Sprintf(`<li><a href="#m-%d">%s</a></li>`, index, EscapeHTML(i18n.T("session.htmlBranchSummary", nil))))
			continue
		}
		if item.Message.Role == "user" {
			preview := TruncateToWidth(SingleLine(userTurnText(item)), 48)
			if preview == "" {
				preview = i18n.T("session.htmlEmptyTurn", nil)
			}
			entries = append(entries, fmt.Sprintf(`<li><a href="#m-%d">%s</a></li>`, index, EscapeHTML(preview)))
		}
	}
	if len(entries) == 0 {
		return ""
	}
	return `<nav class="toc">` +
		`<h2>` + EscapeHTML(i18n.T("session.htmlContents", nil)) + `</h2>` +
		`<ol>` + strings.Join(entries, "") + `</ol>` +
		`</nav>`
}

// RenderSessionBody 返回页面内容：页头、目录、各轮与页脚。
func RenderSessionBody(session core.Session, options *SessionHtmlOptions) string {
	if options == nil {
		options = &SessionHtmlOptions{}
	}
	context := renderContext{
		branchSummaryIds: options.BranchSummaryIDs,
		maxOutputLines:   options.MaxOutputLines,
		workspaceRoot:    session.WorkspaceDirectory,
	}
	exportedAt := time.Now()
	if options.ExportedAt != nil {
		exportedAt = *options.ExportedAt
	}
	var turns strings.Builder
	for index, item := range session.History {
		turns.WriteString(renderItem(item, index, context))
	}
	footer := EscapeHTML(i18n.T("session.htmlFooter", map[string]any{"when": exportedAt.UTC().Format("2006-01-02")}))
	return `<div class="shell">` + "\n" +
		renderHeader(session, options, exportedAt) + "\n" +
		tableOfContents(session, context) + "\n" +
		`<main>` + turns.String() + `</main>` + "\n" +
		`<footer>` + footer + `</footer>` + "\n" +
		`</div>`
}

// RenderSessionHtml 返回可直接写盘的完整文档。
func RenderSessionHtml(session core.Session, options *SessionHtmlOptions) string {
	title := session.Title
	if title == "" {
		title = i18n.T("session.htmlUntitled", nil)
	}
	return RenderDocument(DocumentParts{
		Lang:  string(i18n.GetLocale()),
		Title: title,
		Body:  RenderSessionBody(session, options),
	})
}

func formatISO(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}
