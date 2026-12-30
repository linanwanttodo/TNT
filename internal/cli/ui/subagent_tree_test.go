// subagentTree 的单元测试，逐条对应 TS 的 subagentTree.test.ts。
//
// 来源：extensions/cli/src/ui/subagentTree.test.ts
package ui

import (
	"math"
	"strings"
	"testing"

	core "github.com/linanwanttodo/TNT/internal/core"
)

var testSubagentLabels = SubagentRowLabels{
	ToolUses: func(count int) string {
		if count == 1 {
			return "1 tool use"
		}
		return itoa(count) + " tool uses"
	},
	Tokens: func(count int) string { return itoa(count) + " tokens" },
}

func intPtr(n int) *int       { return &n }
func int64Ptr(n int64) *int64 { return &n }

func testSubagentEntry(apply func(*SubagentTreeEntry)) SubagentTreeEntry {
	entry := SubagentTreeEntry{
		ID:        "agent-1",
		AgentType: "Explore",
		Status:    SubagentStatusRunning,
		StartedAt: 1_000,
	}
	if apply != nil {
		apply(&entry)
	}
	return entry
}

func testAssistant(usage *core.Usage, toolCalls []core.ToolCallDelta, toolCallStates []core.ToolCallState) core.ChatHistoryItem {
	return core.ChatHistoryItem{
		Message: core.ChatMessage{
			Role:      "assistant",
			Content:   nil,
			ToolCalls: toolCalls,
			Usage:     usage,
		},
		ToolCallStates: toolCallStates,
	}
}

func TestSubagentTreeGlyphs(t *testing.T) {
	if TreeRowPrefix(false) != "├─ " || TreeRowPrefix(true) != "└─ " {
		t.Fatalf("prefix = %q / %q", TreeRowPrefix(false), TreeRowPrefix(true))
	}
	if TreeContinuationPrefix(false) != "│  ⎿  " || TreeContinuationPrefix(true) != "   ⎿  " {
		t.Fatalf("continuation = %q / %q", TreeContinuationPrefix(false), TreeContinuationPrefix(true))
	}
	if !strings.HasPrefix(TreeContinuationPrefix(false), "│") || !strings.HasPrefix(TreeContinuationPrefix(true), " ") {
		t.Fatal("continuation trunk mismatch")
	}
	runeIndex := func(s, needle string) int {
		for i, r := range []rune(s) {
			if string(r) == needle {
				return i
			}
		}
		return -1
	}
	if runeIndex(TreeContinuationPrefix(false), "⎿") != 3 || runeIndex(TreeContinuationPrefix(true), "⎿") != 3 {
		t.Fatal("gutter column mismatch")
	}
}

func TestSelectSubagentTreeEntries(t *testing.T) {
	running := testSubagentEntry(func(e *SubagentTreeEntry) { e.ID = "running" })
	done := testSubagentEntry(func(e *SubagentTreeEntry) {
		e.ID = "done"
		e.Status = SubagentStatusDone
		e.FinishedAt = int64Ptr(2_000)
	})
	failed := testSubagentEntry(func(e *SubagentTreeEntry) {
		e.ID = "failed"
		e.Status = SubagentStatusFailed
		e.FinishedAt = int64Ptr(2_000)
	})

	t.Run("keeps running and background visible", func(t *testing.T) {
		background := testSubagentEntry(func(e *SubagentTreeEntry) {
			e.ID = "bg"
			e.Status = SubagentStatusBackground
		})
		view := SelectSubagentTreeEntries([]SubagentTreeEntry{running, background}, SubagentTreeOptions{
			Now:    9_000_000,
			Active: false,
		})
		if len(view.Visible) != 2 || view.Visible[0].ID != "running" || view.Visible[1].ID != "bg" {
			t.Fatalf("visible = %+v", view.Visible)
		}
		if len(view.Collapsed) != 0 {
			t.Fatalf("collapsed = %+v", view.Collapsed)
		}
	})

	t.Run("keeps recently finished while active", func(t *testing.T) {
		view := SelectSubagentTreeEntries([]SubagentTreeEntry{done, failed}, SubagentTreeOptions{
			Now:    2_000 + DefaultCollapseAfterMs - 1,
			Active: true,
		})
		if len(view.Visible) != 2 || len(view.Collapsed) != 0 {
			t.Fatalf("view = %+v", view)
		}
	})

	t.Run("folds aged agent", func(t *testing.T) {
		view := SelectSubagentTreeEntries([]SubagentTreeEntry{done}, SubagentTreeOptions{
			Now:    2_000 + DefaultCollapseAfterMs,
			Active: true,
		})
		if len(view.Visible) != 0 || len(view.Collapsed) != 1 || view.Collapsed[0].ID != "done" {
			t.Fatalf("view = %+v", view)
		}
	})

	t.Run("folds finished when turn ends", func(t *testing.T) {
		view := SelectSubagentTreeEntries([]SubagentTreeEntry{done}, SubagentTreeOptions{
			Now:    2_100,
			Active: false,
		})
		if len(view.Visible) != 0 || len(view.Collapsed) != 1 || view.Collapsed[0].ID != "done" {
			t.Fatalf("view = %+v", view)
		}
	})
}

func TestComposeSubagentRowTextAndCounts(t *testing.T) {
	text := ComposeSubagentRowText(testSubagentEntry(func(e *SubagentTreeEntry) {
		e.ToolUses = intPtr(3)
		e.Tokens = intPtr(1200)
		e.Description = "map auth"
	}), testSubagentLabels)
	if text != "Explore (map auth) · 3 tool uses · 1200 tokens" {
		t.Fatalf("text = %q", text)
	}

	zero := ComposeSubagentRowText(testSubagentEntry(func(e *SubagentTreeEntry) {
		e.ToolUses = intPtr(0)
		e.Tokens = intPtr(0)
	}), testSubagentLabels)
	if !strings.Contains(zero, "0 tool uses") || !strings.Contains(zero, "0 tokens") {
		t.Fatalf("zero counts hidden: %q", zero)
	}

	if got := ComposeSubagentCounts(testSubagentEntry(func(e *SubagentTreeEntry) { e.Tokens = intPtr(42) }), testSubagentLabels); got != " · 42 tokens" {
		t.Fatalf("tokens only = %q", got)
	}
	if got := ComposeSubagentCounts(testSubagentEntry(func(e *SubagentTreeEntry) { e.ToolUses = intPtr(2) }), testSubagentLabels); got != " · 2 tool uses" {
		t.Fatalf("tools only = %q", got)
	}
	if got := ComposeSubagentCounts(testSubagentEntry(nil), testSubagentLabels); got != "" {
		t.Fatalf("unknown = %q", got)
	}

	background := ComposeSubagentCounts(testSubagentEntry(func(e *SubagentTreeEntry) {
		e.Status = SubagentStatusBackground
		e.ToolUses = intPtr(9)
		e.Tokens = intPtr(9000)
	}), testSubagentLabels)
	if background != "" {
		t.Fatalf("background counts = %q", background)
	}
}

func TestFormatTokenCount(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{0, "0"},
		{999, "999"},
		{1000, "1k"},
		{1321, "1.3k"},
		{15000, "15k"},
		{2_500_000, "2.5m"},
		{math.NaN(), "0"},
	}
	for _, tc := range cases {
		if got := FormatTokenCount(tc.in); got != tc.want {
			t.Fatalf("FormatTokenCount(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestDeriveSubagentUsage(t *testing.T) {
	t.Run("counts tool calls and latest input plus cumulative output", func(t *testing.T) {
		history := []core.ChatHistoryItem{
			{Message: core.ChatMessage{Role: "user", Content: nil}},
			testAssistant(&core.Usage{PromptTokens: 100, CompletionTokens: 20}, []core.ToolCallDelta{{}, {}}, nil),
			testAssistant(&core.Usage{PromptTokens: 150, CompletionTokens: 30}, []core.ToolCallDelta{{}}, nil),
		}
		usage := DeriveSubagentUsage(history)
		if usage.ToolUses != 3 || usage.Tokens == nil || *usage.Tokens != 200 {
			t.Fatalf("usage = %+v", usage)
		}
	})

	t.Run("falls back to toolCallStates when toolCalls absent", func(t *testing.T) {
		history := []core.ChatHistoryItem{
			testAssistant(&core.Usage{PromptTokens: 10, CompletionTokens: 5}, nil, []core.ToolCallState{{}, {}, {}}),
		}
		usage := DeriveSubagentUsage(history)
		if usage.ToolUses != 3 || usage.Tokens == nil || *usage.Tokens != 15 {
			t.Fatalf("usage = %+v", usage)
		}
	})

	t.Run("unknown tokens without usage", func(t *testing.T) {
		history := []core.ChatHistoryItem{
			testAssistant(nil, []core.ToolCallDelta{{}}, nil),
		}
		usage := DeriveSubagentUsage(history)
		if usage.ToolUses != 1 || usage.Tokens != nil {
			t.Fatalf("usage = %+v", usage)
		}
	})

	t.Run("explicit zero usage stays zero", func(t *testing.T) {
		history := []core.ChatHistoryItem{
			testAssistant(&core.Usage{PromptTokens: 0, CompletionTokens: 0}, nil, nil),
		}
		usage := DeriveSubagentUsage(history)
		if usage.ToolUses != 0 || usage.Tokens == nil || *usage.Tokens != 0 {
			t.Fatalf("usage = %+v", usage)
		}
	})
}

func TestSubagentTreeWidthHelpers(t *testing.T) {
	if DisplayWidth("agent") != 5 || DisplayWidth("子代理") != 6 {
		t.Fatalf("displayWidth = %d / %d", DisplayWidth("agent"), DisplayWidth("子代理"))
	}
	cases := []struct {
		text string
		max  int
		want string
	}{
		{"abcdef", 4, "abcd"},
		{"子代理", 5, "子代"},
		{"short", 10, "short"},
		{"anything", 0, ""},
	}
	for _, tc := range cases {
		if got := TruncateToWidth(tc.text, tc.max); got != tc.want {
			t.Fatalf("TruncateToWidth(%q,%d) = %q, want %q", tc.text, tc.max, got, tc.want)
		}
	}
}
