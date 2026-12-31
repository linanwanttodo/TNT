// SubagentTree 测试：运行/完成/失败行、树枝对齐、计数与折叠汇总、locale。
// 来源：extensions/cli/src/ui/components/SubagentTree.test.tsx
package components

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/ui"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

const c192SubTreeNow = int64(1_000_000)

func c192IntPtr(v int) *int       { return &v }
func c192Int64Ptr(v int64) *int64 { return &v }
func c192BoolPtr(v bool) *bool    { return &v }

func c192SubEntry(overrides func(*SubagentTreeEntry)) SubagentTreeEntry {
	entry := SubagentTreeEntry{
		ID:        "agent-1",
		AgentType: "Explore",
		Status:    "running",
		StartedAt: c192SubTreeNow,
	}
	if overrides != nil {
		overrides(&entry)
	}
	return entry
}

func c192RenderTree(t *testing.T, props SubagentTreeProps) string {
	t.Helper()
	return strings.Join(RenderSubagentTree(props), "\n")
}

func TestSubagentTree(t *testing.T) {
	original := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(original) })

	t.Run("renders running agent with tool and token counts", func(t *testing.T) {
		frame := c192RenderTree(t, SubagentTreeProps{
			Entries: []SubagentTreeEntry{c192SubEntry(func(e *SubagentTreeEntry) {
				e.LastToolInfo = "Read"
				e.ToolUses = c192IntPtr(3)
				e.Tokens = c192IntPtr(1200)
			})},
			Now:     func() int64 { return c192SubTreeNow + 1000 },
			Columns: 100,
		})
		for _, want := range []string{"└─ Explore", "3 tool uses", "1.2k tokens", "⎿", "Read"} {
			if !strings.Contains(frame, want) {
				t.Fatalf("frame missing %q:\n%s", want, frame)
			}
		}
	})

	t.Run("reports a finished agent as Done", func(t *testing.T) {
		frame := c192RenderTree(t, SubagentTreeProps{
			Entries: []SubagentTreeEntry{c192SubEntry(func(e *SubagentTreeEntry) {
				e.Status = "done"
				e.FinishedAt = c192Int64Ptr(c192SubTreeNow + 500)
			})},
			Now:     func() int64 { return c192SubTreeNow + 1000 },
			Columns: 100,
		})
		if !strings.Contains(frame, "Done") || strings.Contains(frame, "Initializing") {
			t.Fatalf("unexpected frame:\n%s", frame)
		}
	})

	t.Run("reports a failed agent with its error", func(t *testing.T) {
		frame := c192RenderTree(t, SubagentTreeProps{
			Entries: []SubagentTreeEntry{c192SubEntry(func(e *SubagentTreeEntry) {
				e.Status = "failed"
				e.FinishedAt = c192Int64Ptr(c192SubTreeNow + 500)
				e.Error = "model unavailable"
			})},
			Now:     func() int64 { return c192SubTreeNow + 1000 },
			Columns: 100,
		})
		if !strings.Contains(frame, "Failed: model unavailable") {
			t.Fatalf("unexpected frame:\n%s", frame)
		}
	})

	t.Run("draws multiple siblings as a tree with a closing last branch", func(t *testing.T) {
		frame := c192RenderTree(t, SubagentTreeProps{
			Entries: []SubagentTreeEntry{
				c192SubEntry(func(e *SubagentTreeEntry) { e.ID = "a"; e.LastToolInfo = "Read" }),
				c192SubEntry(func(e *SubagentTreeEntry) {
					e.ID = "b"
					e.AgentType = "Plan"
					e.Status = "done"
					e.FinishedAt = c192Int64Ptr(c192SubTreeNow + 100)
					e.ToolUses = c192IntPtr(1)
					e.Tokens = c192IntPtr(20)
				}),
				c192SubEntry(func(e *SubagentTreeEntry) {
					e.ID = "c"
					e.AgentType = "Review"
					e.Status = "failed"
					e.FinishedAt = c192Int64Ptr(c192SubTreeNow + 200)
					e.Error = "boom"
				}),
			},
			Now:     func() int64 { return c192SubTreeNow + 1000 },
			Columns: 120,
		})
		lines := strings.Split(frame, "\n")
		treeLines := []string{}
		for _, line := range lines {
			if strings.Contains(line, "├─") || strings.Contains(line, "└─") {
				treeLines = append(treeLines, line)
			}
		}
		if len(treeLines) != 3 {
			t.Fatalf("tree lines = %d, want 3:\n%s", len(treeLines), frame)
		}
		if !strings.Contains(treeLines[0], "├─ Explore") ||
			!strings.Contains(treeLines[1], "├─ Plan") ||
			!strings.Contains(treeLines[2], "└─ Review") {
			t.Fatalf("unexpected tree lines: %v", treeLines)
		}
		if !strings.Contains(frame, "│  ⎿") || !strings.Contains(frame, "   ⎿") {
			t.Fatalf("missing continuation gutters:\n%s", frame)
		}
	})

	t.Run("aligns the continuation gutter under the tree trunk", func(t *testing.T) {
		frame := c192RenderTree(t, SubagentTreeProps{
			Entries: []SubagentTreeEntry{
				c192SubEntry(func(e *SubagentTreeEntry) { e.ID = "a"; e.LastToolInfo = "Read" }),
				c192SubEntry(func(e *SubagentTreeEntry) {
					e.ID = "b"
					e.Status = "done"
					e.FinishedAt = c192Int64Ptr(c192SubTreeNow + 100)
				}),
			},
			Now:     func() int64 { return c192SubTreeNow + 1000 },
			Columns: 100,
		})
		lines := strings.Split(frame, "\n")
		find := func(pred func(string) bool) string {
			for _, line := range lines {
				if pred(line) {
					return line
				}
			}
			return ""
		}
		nonLastTree := find(func(l string) bool { return strings.Contains(l, "├─") })
		nonLastContinuation := find(func(l string) bool { return strings.Contains(l, "│  ⎿") })
		lastTree := find(func(l string) bool { return strings.Contains(l, "└─") })
		lastContinuation := find(func(l string) bool {
			return strings.Contains(l, "   ⎿") && !strings.Contains(l, "│")
		})
		if strings.Index(nonLastContinuation, "│") != strings.Index(nonLastTree, "├") {
			t.Fatalf("non-last gutter misaligned:\n%s\n%s", nonLastTree, nonLastContinuation)
		}
		if strings.Index(lastContinuation, "⎿") != strings.Index(lastTree, "└")+3 {
			t.Fatalf("last gutter misaligned:\n%s\n%s", lastTree, lastContinuation)
		}
	})

	t.Run("keeps a zero token count on the row", func(t *testing.T) {
		frame := c192RenderTree(t, SubagentTreeProps{
			Entries: []SubagentTreeEntry{c192SubEntry(func(e *SubagentTreeEntry) {
				e.Status = "done"
				e.FinishedAt = c192Int64Ptr(c192SubTreeNow + 100)
				e.ToolUses = c192IntPtr(0)
				e.Tokens = c192IntPtr(0)
			})},
			Now:     func() int64 { return c192SubTreeNow + 1000 },
			Columns: 100,
		})
		if !strings.Contains(frame, "0 tool uses") || !strings.Contains(frame, "0 tokens") {
			t.Fatalf("unexpected frame:\n%s", frame)
		}
	})

	t.Run("shows a line without counts when neither is available", func(t *testing.T) {
		frame := c192RenderTree(t, SubagentTreeProps{
			Entries: []SubagentTreeEntry{c192SubEntry(func(e *SubagentTreeEntry) {
				e.Status = "done"
				e.FinishedAt = c192Int64Ptr(c192SubTreeNow + 100)
			})},
			Now:     func() int64 { return c192SubTreeNow + 1000 },
			Columns: 100,
		})
		if !strings.Contains(frame, "Explore") || !strings.Contains(frame, "Done") {
			t.Fatalf("unexpected frame:\n%s", frame)
		}
		if strings.Contains(frame, "tool use") || strings.Contains(frame, "tokens") {
			t.Fatalf("unexpected counts:\n%s", frame)
		}
	})

	t.Run("truncates a long name to the available width", func(t *testing.T) {
		longName := strings.Repeat("very-long-delegated-agent-name-", 4)
		frame := c192RenderTree(t, SubagentTreeProps{
			Entries: []SubagentTreeEntry{c192SubEntry(func(e *SubagentTreeEntry) {
				e.AgentType = longName
				e.Description = "a task description that also runs long"
				e.LastToolInfo = "Reading a very long file path that cannot fit on one line"
				e.ToolUses = c192IntPtr(12)
				e.Tokens = c192IntPtr(34_000)
			})},
			Now:     func() int64 { return c192SubTreeNow + 1000 },
			Columns: 40,
		})
		if strings.Contains(frame, longName) {
			t.Fatalf("long name should be truncated:\n%s", frame)
		}
		for _, line := range strings.Split(frame, "\n") {
			if ui.DisplayWidth(line) > 40 {
				t.Fatalf("line wider than 40: %q", line)
			}
		}
	})

	t.Run("folds finished agent into summary after window", func(t *testing.T) {
		frame := c192RenderTree(t, SubagentTreeProps{
			Entries: []SubagentTreeEntry{c192SubEntry(func(e *SubagentTreeEntry) {
				e.Status = "done"
				e.FinishedAt = c192Int64Ptr(c192SubTreeNow)
				e.ToolUses = c192IntPtr(4)
				e.Tokens = c192IntPtr(200)
			})},
			Now:     func() int64 { return c192SubTreeNow + 30_000 },
			Columns: 100,
		})
		if !strings.Contains(frame, "1 subagent finished") {
			t.Fatalf("missing summary:\n%s", frame)
		}
		if strings.Contains(frame, "└─") || strings.Contains(frame, "4 tool uses") {
			t.Fatalf("finished agent should fold:\n%s", frame)
		}
	})

	t.Run("counts a failed agent in folded summary", func(t *testing.T) {
		frame := c192RenderTree(t, SubagentTreeProps{
			Entries: []SubagentTreeEntry{
				c192SubEntry(func(e *SubagentTreeEntry) {
					e.ID = "a"
					e.Status = "done"
					e.FinishedAt = c192Int64Ptr(c192SubTreeNow)
				}),
				c192SubEntry(func(e *SubagentTreeEntry) {
					e.ID = "b"
					e.Status = "failed"
					e.FinishedAt = c192Int64Ptr(c192SubTreeNow)
				}),
			},
			Now:     func() int64 { return c192SubTreeNow + 30_000 },
			Columns: 100,
		})
		if !strings.Contains(frame, "2 subagents finished") || !strings.Contains(frame, "1 failed") {
			t.Fatalf("unexpected frame:\n%s", frame)
		}
	})

	t.Run("folds recently finished agents when turn is over", func(t *testing.T) {
		frame := c192RenderTree(t, SubagentTreeProps{
			Entries: []SubagentTreeEntry{c192SubEntry(func(e *SubagentTreeEntry) {
				e.Status = "done"
				e.FinishedAt = c192Int64Ptr(c192SubTreeNow + 100)
			})},
			Active:  c192BoolPtr(false),
			Now:     func() int64 { return c192SubTreeNow + 1000 },
			Columns: 100,
		})
		if !strings.Contains(frame, "1 subagent finished") || strings.Contains(frame, "Done") {
			t.Fatalf("unexpected frame:\n%s", frame)
		}
	})

	t.Run("keeps running agent while parent turn is over", func(t *testing.T) {
		frame := c192RenderTree(t, SubagentTreeProps{
			Entries: []SubagentTreeEntry{c192SubEntry(func(e *SubagentTreeEntry) {
				e.LastToolInfo = "Grep"
			})},
			Active:  c192BoolPtr(false),
			Now:     func() int64 { return c192SubTreeNow + 5000 },
			Columns: 100,
		})
		if !strings.Contains(frame, "└─ Explore") || !strings.Contains(frame, "Grep") {
			t.Fatalf("unexpected frame:\n%s", frame)
		}
	})

	t.Run("follows the active locale", func(t *testing.T) {
		i18n.SetLocale(i18n.LocaleZhCN)
		defer i18n.SetLocale(i18n.LocaleEn)
		frame := c192RenderTree(t, SubagentTreeProps{
			Entries: []SubagentTreeEntry{c192SubEntry(func(e *SubagentTreeEntry) {
				e.Status = "done"
				e.FinishedAt = c192Int64Ptr(c192SubTreeNow + 100)
			})},
			Now:     func() int64 { return c192SubTreeNow + 1000 },
			Columns: 100,
		})
		if !strings.Contains(frame, "已完成") {
			t.Fatalf("unexpected frame:\n%s", frame)
		}
	})
}
