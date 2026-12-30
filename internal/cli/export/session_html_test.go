// 会话 HTML 导出测试：页头、结构快照、转义、分支摘要/压缩卡片、目录、附件与网络安全。
// 来源：extensions/cli/src/export/sessionHtml.test.ts
package export

import (
	"regexp"
	"strings"
	"testing"
	"time"

	cliCompaction "github.com/linanwanttodo/TNT/internal/cli/compaction"
	"github.com/linanwanttodo/TNT/internal/core"
	"golang.org/x/net/html"
)

var exportedAtTime = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func sessionFixture(history []core.ChatHistoryItem) core.Session {
	model := "model-x"
	return core.Session{
		SessionID:          "11111111-2222-3333-4444-555555555555",
		Title:              "Demo session",
		WorkspaceDirectory: "/work/tnt",
		ChatModelTitle:     &model,
		History:            history,
		Usage:              &core.SessionUsage{TotalCost: 0.0123},
	}
}

func userItem(text string) core.ChatHistoryItem {
	return core.ChatHistoryItem{
		Message:      core.ChatMessage{Role: "user", Content: text},
		ContextItems: []core.ContextItemWithID{},
	}
}

func assistantItem(content string, toolCallStates []core.ToolCallState, reasoning string) core.ChatHistoryItem {
	item := core.ChatHistoryItem{
		Message:        core.ChatMessage{Role: "assistant", Content: content},
		ContextItems:   []core.ContextItemWithID{},
		ToolCallStates: toolCallStates,
	}
	if reasoning != "" {
		item.Reasoning = &core.Reasoning{Active: false, Text: reasoning, StartAt: 0, EndAt: int64Ptr(1)}
	}
	return item
}

func int64Ptr(value int64) *int64 { return &value }

func sessionToolState(overrides func(*core.ToolCallState)) core.ToolCallState {
	state := core.ToolCallState{
		ToolCallID: "call-1",
		ToolCall: core.ToolCall{
			ID:   "call-1",
			Type: "function",
			Function: core.ToolCallFunction{
				Name:      "Read",
				Arguments: "{}",
			},
		},
		Status:     "done",
		ParsedArgs: map[string]any{"path": "/work/tnt/src/index.ts"},
		Output: []core.ContextItem{
			{Content: "line one\nline two", Name: "output", Description: ""},
		},
	}
	if overrides != nil {
		overrides(&state)
	}
	return state
}

func withExportedAt(t *testing.T) *SessionHtmlOptions {
	t.Helper()
	withLocaleEn(t)
	at := exportedAtTime
	return &SessionHtmlOptions{ExportedAt: &at}
}

const sessionBodySnapshot = `<div class="shell">
<header class="hero"><h1>Demo session</h1><div class="meta"><span><b>Workspace</b> /work/tnt</span><span><b>Model</b> model-x</span><span><b>Entries</b> 2</span><span><b>Exported</b> 2026-01-02T03:04:05.000Z</span><span><b>Cost</b> $0.0123</span><span><b>Session</b> 11111111-2222-3333-4444-555555555555</span></div><div class="controls"><button type="button" id="expand-all">Expand all</button><button type="button" id="collapse-all">Collapse all</button></div></header>
<nav class="toc"><h2>Contents</h2><ol><li><a href="#m-0">Rename the parser</a></li></ol></nav>
<main><section class="turn user" id="m-0"><div class="who">You</div><div class="plain">Rename the parser</div></section><div class="turn assistant"><div class="who">Assistant</div><details class="thinking"><summary>Thinking</summary><pre class="ansi">Reading the module first.</pre></details><div class="prose"><p>Done. The parser is renamed.</p></div><section class="tool"><div class="tool-head"><span class="tool-name">Read</span><span class="tool-arg">src/index.ts</span></div><div class="tool-body"><details><summary>Input</summary><pre class="ansi">{
  &quot;path&quot;: &quot;/work/tnt/src/index.ts&quot;
}</pre></details></div><div class="tool-body"><details><summary>Output</summary><pre class="ansi">line one
line two</pre></details></div></section></div></main>
<footer>Exported by TNT on 2026-01-02</footer>
</div>`

func TestSessionHTMLExport(t *testing.T) {
	cases := []struct {
		name string
		run  func(t *testing.T)
	}{
		{"renders the header with the session facts", func(t *testing.T) {
			body := RenderSessionBody(sessionFixture([]core.ChatHistoryItem{userItem("hello")}), withExportedAt(t))
			for _, want := range []string{
				"<h1>Demo session</h1>",
				"/work/tnt",
				"model-x",
				"2026-01-02T03:04:05.000Z",
				"$0.0123",
			} {
				if !strings.Contains(body, want) {
					t.Errorf("missing %q", want)
				}
			}
		}},
		{"keeps a snapshot of the page structure", func(t *testing.T) {
			body := RenderSessionBody(
				sessionFixture([]core.ChatHistoryItem{
					userItem("Rename the parser"),
					assistantItem("Done. The parser is renamed.", []core.ToolCallState{sessionToolState(nil)}, "Reading the module first."),
				}),
				withExportedAt(t),
			)
			if body != sessionBodySnapshot {
				t.Errorf("snapshot mismatch:\n got: %q\nwant: %q", body, sessionBodySnapshot)
			}
		}},
		{"escapes markup coming from the transcript", func(t *testing.T) {
			hostile := `<script>alert("x")</script>`
			session := sessionFixture([]core.ChatHistoryItem{
				userItem(hostile),
				assistantItem("answer "+hostile, nil, ""),
				assistantItem("done", []core.ToolCallState{sessionToolState(func(s *core.ToolCallState) {
					s.Output = []core.ContextItem{{Content: hostile, Name: "output"}}
				})}, ""),
			})
			htmlText := RenderSessionHtml(session, withExportedAt(t))
			if got := strings.Count(htmlText, "<script"); got != 1 {
				t.Errorf("script tags = %d, want 1", got)
			}
			if strings.Contains(htmlText, "<script>alert") || !strings.Contains(htmlText, "&lt;script&gt;alert") {
				t.Error("hostile script not escaped")
			}
		}},
		{"marks a branch summary from the tree and hides its preamble", func(t *testing.T) {
			summary := assistantItem(cliCompaction.BRANCH_SUMMARY_PREAMBLE+"We tried a second parser.", nil, "")
			options := withExportedAt(t)
			options.BranchSummaryIDs = map[string]bool{"msg-9": true}
			body := RenderSessionBody(sessionFixture([]core.ChatHistoryItem{summary}), options)
			for _, want := range []string{`class="branch-summary"`, "Branch summary", "We tried a second parser."} {
				if !strings.Contains(body, want) {
					t.Errorf("missing %q", want)
				}
			}
			if strings.Contains(body, strings.TrimSpace(cliCompaction.BRANCH_SUMMARY_PREAMBLE)) {
				t.Error("preamble should be hidden")
			}
		}},
		{"still recognises a branch summary without the tree", func(t *testing.T) {
			body := RenderSessionBody(
				sessionFixture([]core.ChatHistoryItem{assistantItem(cliCompaction.BRANCH_SUMMARY_PREAMBLE+"Left behind.", nil, "")}),
				withExportedAt(t),
			)
			if !strings.Contains(body, `class="branch-summary"`) || !strings.Contains(body, "Left behind.") {
				t.Errorf("branch summary = %s", body)
			}
		}},
		{"draws a compaction as a boundary rather than as assistant speech", func(t *testing.T) {
			item := assistantItem("summary of the earlier turns", nil, "")
			item.ConversationSummary = "summary of the earlier turns"
			body := RenderSessionBody(sessionFixture([]core.ChatHistoryItem{item}), withExportedAt(t))
			if !strings.Contains(body, `class="boundary"`) || !strings.Contains(body, "Compaction") {
				t.Errorf("compaction = %s", body)
			}
		}},
		{"drops entries the surfaces never render", func(t *testing.T) {
			hidden := userItem("harness note")
			hidden.Hidden = true
			body := RenderSessionBody(sessionFixture([]core.ChatHistoryItem{userItem("visible"), hidden}), withExportedAt(t))
			if !strings.Contains(body, "visible") || strings.Contains(body, "harness note") {
				t.Errorf("hidden entry = %s", body)
			}
		}},
		{"fills the contents list with the user turns only", func(t *testing.T) {
			body := RenderSessionBody(sessionFixture([]core.ChatHistoryItem{
				userItem("first question"),
				assistantItem("answer", nil, ""),
				userItem("second question"),
			}), withExportedAt(t))
			entries := regexp.MustCompile(`<li><a href="#m-\d+">[^<]*</a></li>`).FindAllString(body, -1)
			if len(entries) != 2 {
				t.Fatalf("entries = %v", entries)
			}
			if !strings.Contains(entries[0], "first question") {
				t.Errorf("first entry = %q", entries[0])
			}
		}},
		{"cuts a CJK contents entry on cells, not code points", func(t *testing.T) {
			long := strings.Repeat("这是一段很长的中文提问", 6)
			body := RenderSessionBody(sessionFixture([]core.ChatHistoryItem{userItem(long)}), withExportedAt(t))
			match := regexp.MustCompile(`<li><a href="#m-0">([^<]*)</a></li>`).FindStringSubmatch(body)
			if match == nil {
				t.Fatalf("no toc entry in %s", body)
			}
			label := match[1]
			if !strings.HasSuffix(label, "...") || DisplayWidth(label) > 48 {
				t.Errorf("label = %q width=%d", label, DisplayWidth(label))
			}
		}},
		{"shows attachment parts as placeholders", func(t *testing.T) {
			item := userItem("")
			item.Message.Content = []any{
				map[string]any{"type": "text", "text": "look at this "},
				map[string]any{"type": "imageUrl", "imageUrl": map[string]any{"url": "data:image/png;base64,x"}},
			}
			if got := TextOfContent(item.Message.Content); got != "look at this [Image #1]" {
				t.Fatalf("textOfContent = %q", got)
			}
			body := RenderSessionBody(sessionFixture([]core.ChatHistoryItem{item}), withExportedAt(t))
			if !strings.Contains(body, "[Image #1]") {
				t.Errorf("body missing placeholder: %s", body)
			}
		}},
		{"parses back to the elements the renderer emits, and nothing else", func(t *testing.T) {
			hostile := `<img src=x onerror="alert(1)"><iframe src="https://evil.test"></iframe>`
			item := assistantItem("a "+hostile+" b", []core.ToolCallState{sessionToolState(func(s *core.ToolCallState) {
				s.Output = []core.ContextItem{{Content: hostile, Name: "output"}}
			})}, "")
			htmlText := RenderSessionHtml(sessionFixture([]core.ChatHistoryItem{userItem(hostile), item}), withExportedAt(t))
			doc, err := html.Parse(strings.NewReader(htmlText))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			imgs, iframes, scripts, eventAttrs := 0, 0, 0, 0
			var bodyText strings.Builder
			var walk func(*html.Node)
			walk = func(n *html.Node) {
				if n.Type == html.ElementNode {
					switch n.Data {
					case "img":
						imgs++
					case "iframe":
						iframes++
					case "script":
						scripts++
						for _, attr := range n.Attr {
							if strings.EqualFold(attr.Key, "src") {
								t.Errorf("script has src %q", attr.Val)
							}
						}
					case "body":
						// 正文文本在下面收集。
					}
					for _, attr := range n.Attr {
						if strings.HasPrefix(strings.ToLower(attr.Key), "on") {
							eventAttrs++
						}
					}
				}
				if n.Type == html.TextNode {
					bodyText.WriteString(n.Data)
				}
				for child := n.FirstChild; child != nil; child = child.NextSibling {
					walk(child)
				}
			}
			walk(doc)
			if imgs != 0 || iframes != 0 {
				t.Errorf("img=%d iframe=%d", imgs, iframes)
			}
			if scripts != 1 {
				t.Errorf("script=%d", scripts)
			}
			if eventAttrs != 0 {
				t.Errorf("event attributes=%d", eventAttrs)
			}
			if !strings.Contains(bodyText.String(), "<iframe") {
				t.Error("hostile text should remain readable")
			}
		}},
		{"renders a stored tool message as its own result row", func(t *testing.T) {
			item := core.ChatHistoryItem{
				Message:      core.ChatMessage{Role: "tool", Content: "raw \x1b[31mout\x1b[0m", ToolCallID: "call-1"},
				ContextItems: []core.ContextItemWithID{},
			}
			body := RenderSessionBody(sessionFixture([]core.ChatHistoryItem{item}), withExportedAt(t))
			if !strings.Contains(body, "Tool result") || !strings.Contains(body, `<span style="color:#cd3131">out</span>`) {
				t.Errorf("tool message = %s", body)
			}
		}},
		{"renders a system entry as a notice", func(t *testing.T) {
			item := core.ChatHistoryItem{
				Message:      core.ChatMessage{Role: "system", Content: "session started"},
				ContextItems: []core.ContextItemWithID{},
			}
			body := RenderSessionBody(sessionFixture([]core.ChatHistoryItem{item}), withExportedAt(t))
			if !strings.Contains(body, `class="turn system"`) || !strings.Contains(body, "session started") {
				t.Errorf("system = %s", body)
			}
		}},
		{"loads nothing from the network", func(t *testing.T) {
			htmlText := RenderSessionHtml(sessionFixture([]core.ChatHistoryItem{userItem("hello"), assistantItem("hi", nil, "")}), withExportedAt(t))
			for _, pattern := range []string{`(?i)<script[^>]+src=`, `(?i)<link\b`, `(?i)@import`, `(?i)<img[^>]+src="https?:`} {
				if regexp.MustCompile(pattern).MatchString(htmlText) {
					t.Errorf("network reference matched %s", pattern)
				}
			}
			if !strings.Contains(htmlText, "<!DOCTYPE html>") || !strings.Contains(htmlText, `<meta name="referrer" content="no-referrer">`) {
				t.Error("document shell missing")
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, c.run)
	}
}
