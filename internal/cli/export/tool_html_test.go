// 工具卡片测试：参数描述、输入/输出折叠、状态徽标、diff 与颜色、子调用。
// 来源：extensions/cli/src/export/toolHtml.test.ts
package export

import (
	"fmt"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func withLocaleEn(t *testing.T) {
	t.Helper()
	original := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(original) })
}

func makeToolState(overrides func(*core.ToolCallState)) core.ToolCallState {
	state := core.ToolCallState{
		ToolCallID: "call-1",
		ToolCall: core.ToolCall{
			ID:   "call-1",
			Type: "function",
			Function: core.ToolCallFunction{
				Name:      "Bash",
				Arguments: `{"command":"ls"}`,
			},
		},
		Status:     "done",
		ParsedArgs: map[string]any{"command": "ls -la"},
		Output: []core.ContextItem{
			{Content: "a\nb", Name: "output", Description: ""},
		},
	}
	if overrides != nil {
		overrides(&state)
	}
	return state
}

func numberedLines(count int) string {
	lines := make([]string, count)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %d", i+1)
	}
	return strings.Join(lines, "\n")
}

func TestToolCards(t *testing.T) {
	withLocaleEn(t)

	cases := []struct {
		name string
		run  func(t *testing.T)
	}{
		{"describes a call by its most specific argument", func(t *testing.T) {
			if got := DescribeToolCall(map[string]any{"command": "ls -la", "path": "/x/y"}, ""); got != "ls -la" {
				t.Errorf("command = %q", got)
			}
			if got := DescribeToolCall(map[string]any{"path": "/work/tnt/a.ts"}, "/work/tnt"); got != "a.ts" {
				t.Errorf("relative = %q", got)
			}
			if got := DescribeToolCall(map[string]any{}, ""); got != "" {
				t.Errorf("empty = %q", got)
			}
			if got := DescribeToolCall(nil, ""); got != "" {
				t.Errorf("null = %q", got)
			}
		}},
		{"puts input and output behind their own disclosures", func(t *testing.T) {
			html := RenderToolCard(makeToolState(nil), nil)
			for _, want := range []string{
				"<details><summary>Input</summary>",
				"<details><summary>Output</summary>",
				`<span class="tool-name">Bash</span>`,
				`<span class="tool-arg">ls -la</span>`,
			} {
				if !strings.Contains(html, want) {
					t.Errorf("missing %q in %s", want, html)
				}
			}
		}},
		{"marks a failed call and keeps its border", func(t *testing.T) {
			html := RenderToolCard(makeToolState(func(s *core.ToolCallState) {
				s.Status = "errored"
				s.Output = []core.ContextItem{{Content: "exit 1: not found", Name: "output"}}
			}), nil)
			for _, want := range []string{
				`class="tool errored"`,
				`<span class="badge error">failed</span>`,
				"exit 1: not found",
			} {
				if !strings.Contains(html, want) {
					t.Errorf("missing %q in %s", want, html)
				}
			}
		}},
		{"marks a canceled and an unfinished call", func(t *testing.T) {
			if html := RenderToolCard(makeToolState(func(s *core.ToolCallState) { s.Status = "canceled" }), nil); !strings.Contains(html, "canceled") {
				t.Errorf("canceled = %s", html)
			}
			if html := RenderToolCard(makeToolState(func(s *core.ToolCallState) { s.Status = "calling" }), nil); !strings.Contains(html, "unfinished") {
				t.Errorf("calling = %s", html)
			}
		}},
		{"folds output past the limit and counts the hidden lines", func(t *testing.T) {
			total := MaxOutputLines + 30
			html := RenderToolCard(makeToolState(func(s *core.ToolCallState) {
				s.Output = []core.ContextItem{{Content: numberedLines(total), Name: "output"}}
			}), nil)
			for _, want := range []string{
				"truncated 30 lines",
				"Show the remaining 30 lines",
				"line 1\n",
				"line 121",
				fmt.Sprintf("line %d", total),
			} {
				if !strings.Contains(html, want) {
					t.Errorf("missing %q", want)
				}
			}
		}},
		{"keeps a short output unfolded", func(t *testing.T) {
			html := RenderToolCard(makeToolState(func(s *core.ToolCallState) {
				s.Output = []core.ContextItem{{Content: numberedLines(5), Name: "output"}}
			}), nil)
			if strings.Contains(html, "truncated") || !strings.Contains(html, "line 5") {
				t.Errorf("short output = %s", html)
			}
		}},
		{"colours a diff output instead of painting it as plain text", func(t *testing.T) {
			diff := "@@ -1,1 +1,1 @@\n-old\n+new"
			html := RenderToolCard(makeToolState(func(s *core.ToolCallState) {
				s.Output = []core.ContextItem{{Content: diff, Name: "output"}}
			}), nil)
			if !LooksLikeDiff(diff) {
				t.Error("diff not detected")
			}
			for _, want := range []string{
				`<span class="diff-del">-old</span>`,
				`<span class="diff-add">+new</span>`,
			} {
				if !strings.Contains(html, want) {
					t.Errorf("missing %q in %s", want, html)
				}
			}
		}},
		{"renders terminal colour and escapes output markup", func(t *testing.T) {
			html := RenderToolCard(makeToolState(func(s *core.ToolCallState) {
				s.Output = []core.ContextItem{{Content: "\x1b[31mred\x1b[0m <b>x</b>", Name: "output"}}
			}), nil)
			if !strings.Contains(html, `<span style="color:#cd3131">red</span>`) || !strings.Contains(html, "&lt;b&gt;x&lt;/b&gt;") {
				t.Errorf("ansi html = %s", html)
			}
		}},
		{"folds the calls a composite tool made on its own behalf", func(t *testing.T) {
			childOne := makeToolState(func(s *core.ToolCallState) {
				s.ToolCallID = "child-1"
				s.ParsedArgs = map[string]any{"command": "one"}
			})
			childTwo := makeToolState(func(s *core.ToolCallState) {
				s.ToolCallID = "child-2"
				s.ParsedArgs = map[string]any{"command": "two"}
			})
			html := RenderToolCard(makeToolState(func(s *core.ToolCallState) {
				s.ChildToolCallStates = []core.ToolCallState{childOne, childTwo}
			}), nil)
			for _, want := range []string{
				"Nested calls (2)",
				`<span class="tool-arg">one</span>`,
				`<span class="tool-arg">two</span>`,
			} {
				if !strings.Contains(html, want) {
					t.Errorf("missing %q in %s", want, html)
				}
			}
		}},
		{"shows the arguments of a call that never ran, and no output", func(t *testing.T) {
			html := RenderToolCard(makeToolState(func(s *core.ToolCallState) {
				s.Status = "generated"
				s.ParsedArgs = map[string]any{}
				s.Output = []core.ContextItem{}
			}), nil)
			for _, want := range []string{
				"<details><summary>Input</summary>",
				"&quot;ls&quot;",
				"unfinished",
			} {
				if !strings.Contains(html, want) {
					t.Errorf("missing %q in %s", want, html)
				}
			}
			if strings.Contains(html, "Output") {
				t.Errorf("should not render Output: %s", html)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, c.run)
	}
}
