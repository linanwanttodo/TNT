// ToolGroupDisplay 测试：状态点状态机、单次调用行与输出折叠/diff、
// 聚合行计数与思考时长、点击展开与终端安全。
// 来源：extensions/cli/src/ui/components/ToolGroupDisplay.test.tsx
package components

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func c192MockToolState(overrides func(*core.ToolCallState)) core.ToolCallState {
	state := core.ToolCallState{
		ToolCallID: "call-1",
		ToolCall: core.ToolCall{
			ID:   "call-1",
			Type: "function",
			Function: core.ToolCallFunction{
				Name:      "Bash",
				Arguments: `{"command":"echo test"}`,
			},
		},
		Status:     "done",
		ParsedArgs: map[string]any{"command": "echo test"},
		Output: []core.ContextItem{{
			Name:        "Bash Output",
			Description: "",
			Content:     "test output",
		}},
	}
	if overrides != nil {
		overrides(&state)
	}
	return state
}

func c192NamedToolState(id, name, status string, args map[string]any) core.ToolCallState {
	return c192MockToolState(func(state *core.ToolCallState) {
		state.ToolCallID = id
		state.Status = status
		state.ToolCall.ID = id
		state.ToolCall.Function.Name = name
		if args != nil {
			state.ParsedArgs = args
		}
	})
}

func c192NonEmptyLines(frame string) []string {
	lines := strings.Split(frame, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if strings.TrimSpace(line) != "" {
			out = append(out, line)
		}
	}
	return out
}

func c192Join(lines []string) string { return strings.Join(lines, "\n") }

func TestToolDotStateMachine(t *testing.T) {
	dot := c192ClaudeDot()
	cases := []struct {
		status string
		color  string
		dim    bool
	}{
		{"generated", DarkTheme.Text.Subtle, true},
		{"generating", DarkTheme.Text.Subtle, true},
		{"calling", DarkTheme.Text.Subtle, false},
		{"done", DarkTheme.Status.Success, false},
		{"errored", DarkTheme.Status.Error, false},
		{"canceled", DarkTheme.Text.Subtle, true},
	}
	for _, tc := range cases {
		style := ToolDotStyleFor(tc.status, DarkTheme)
		if style.Glyph != dot || style.Color != tc.color || style.Dim != tc.dim {
			t.Fatalf("%s style = %+v, want glyph=%q color=%q dim=%v", tc.status, style, dot, tc.color, tc.dim)
		}
	}
	if !ToolDotIsLive("calling") {
		t.Fatalf("calling should be live")
	}
	for _, status := range []string{"generated", "done", "errored", "canceled"} {
		if ToolDotIsLive(status) {
			t.Fatalf("%s should not be live", status)
		}
	}
	if BlinkIntervalMs != 600 {
		t.Fatalf("BlinkIntervalMs = %d", BlinkIntervalMs)
	}
	for _, tc := range []struct {
		at   int64
		want bool
	}{
		{0, true}, {599, true}, {600, false}, {1199, false}, {1200, true},
	} {
		if got := BlinkVisibleAt(tc.at); got != tc.want {
			t.Fatalf("BlinkVisibleAt(%d) = %v, want %v", tc.at, got, tc.want)
		}
	}
	style := ToolDotStyleFor("calling", DarkTheme)
	if ToolDotGlyph(style, true) != dot || ToolDotGlyph(style, false) != dot {
		t.Fatalf("glyph should never disappear")
	}
}

func TestToolItemDisplay(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })
	dot := c192ClaudeDot()

	t.Run("renders completed call as dot, name and subject", func(t *testing.T) {
		state := c192MockToolState(func(s *core.ToolCallState) { s.Status = "done" })
		frame := c192Join(RenderToolItemDisplay(ToolItemDisplayProps{ToolState: state, IsFirst: true}))
		first := c192NonEmptyLines(frame)[0]
		if !strings.HasPrefix(first, dot+" $ echo test") {
			t.Fatalf("first line = %q", first)
		}
	})

	t.Run("renders running call with blinking dot", func(t *testing.T) {
		state := c192MockToolState(func(s *core.ToolCallState) { s.Status = "calling" })
		frame := c192Join(RenderToolItemDisplay(ToolItemDisplayProps{ToolState: state, IsFirst: true}))
		first := c192NonEmptyLines(frame)[0]
		if !strings.HasPrefix(first, dot+" $ echo test") {
			t.Fatalf("first line = %q", first)
		}
	})

	for _, status := range []string{"generated", "canceled"} {
		t.Run("renders "+status+" call with dot", func(t *testing.T) {
			state := c192MockToolState(func(s *core.ToolCallState) { s.Status = status })
			frame := c192Join(RenderToolItemDisplay(ToolItemDisplayProps{ToolState: state}))
			first := c192NonEmptyLines(frame)[0]
			if !strings.HasPrefix(first, dot+" $ echo test") {
				t.Fatalf("first line = %q", first)
			}
			if !ToolDotStyleFor(state.Status, DarkTheme).Dim {
				t.Fatalf("%s should be dim", status)
			}
		})
	}

	t.Run("renders errored call with message under gutter", func(t *testing.T) {
		state := c192MockToolState(func(s *core.ToolCallState) {
			s.Status = "errored"
			s.Output = []core.ContextItem{{Name: "Error", Content: "command not found"}}
		})
		frame := c192Join(RenderToolItemDisplay(ToolItemDisplayProps{ToolState: state, IsFirst: true}))
		first := c192NonEmptyLines(frame)[0]
		if !strings.HasPrefix(first, dot+" $ echo test") {
			t.Fatalf("first line = %q", first)
		}
		if !strings.Contains(frame, "command not found") || strings.Contains(frame, "⎿") || strings.Contains(frame, "🔻") {
			t.Fatalf("unexpected frame:\n%s", frame)
		}
	})

	t.Run("draws old per-state glyphs nowhere", func(t *testing.T) {
		for _, status := range []string{"generated", "calling", "done", "errored"} {
			frame := c192Join(RenderToolItemDisplay(ToolItemDisplayProps{
				ToolState: c192MockToolState(func(s *core.ToolCallState) { s.Status = status }),
			}))
			for _, forbidden := range []string{"✓", "⊗", "✗"} {
				if strings.Contains(frame, forbidden) {
					t.Fatalf("%s leaked glyph %q:\n%s", status, forbidden, frame)
				}
			}
		}
	})

	t.Run("indents result below call without decorative glyph", func(t *testing.T) {
		state := c192MockToolState(func(s *core.ToolCallState) {
			s.Status = "errored"
			s.Output = []core.ContextItem{{Name: "Bash", Content: "line one\nline two\nline three"}}
		})
		frame := c192Join(RenderToolItemDisplay(ToolItemDisplayProps{ToolState: state}))
		resultLines := []string{}
		for _, line := range strings.Split(frame, "\n") {
			if strings.Contains(line, "line one") || strings.Contains(line, "line two") || strings.Contains(line, "line three") {
				resultLines = append(resultLines, line)
			}
		}
		if len(resultLines) != 3 {
			t.Fatalf("result lines = %d, want 3:\n%s", len(resultLines), frame)
		}
		if !strings.HasPrefix(resultLines[0], "    line one") {
			t.Fatalf("first result line = %q", resultLines[0])
		}
		for _, line := range resultLines {
			for _, glyph := range []string{"⎿", "▾", "▸", "🔻"} {
				if strings.Contains(line, glyph) {
					t.Fatalf("decorative glyph %q in %q", glyph, line)
				}
			}
		}
	})

	t.Run("does not repeat indentation for nested result", func(t *testing.T) {
		inner := RenderToolResultBlock("inner result", true)
		frame := RenderToolResultBlock("outer result\n"+inner, false)
		for _, glyph := range []string{"⎿", "▾", "▸", "🔻"} {
			if strings.Contains(frame, glyph) {
				t.Fatalf("glyph in nested result: %q", frame)
			}
		}
		if !strings.Contains(frame, "outer result") || !strings.Contains(frame, "inner result") {
			t.Fatalf("missing result text: %q", frame)
		}
	})

	t.Run("appends how much work a finished read produced", func(t *testing.T) {
		state := c192MockToolState(func(s *core.ToolCallState) {
			s.ToolCall.Function.Name = "Read"
			s.ParsedArgs = map[string]any{"path": "src/a.ts"}
			s.Output = []core.ContextItem{{Name: "Read", Content: "line one\nline two\nline three"}}
		})
		frame := c192Join(RenderToolItemDisplay(ToolItemDisplayProps{ToolState: state}))
		for _, want := range []string{"Read", "src/a.ts", "· 3 lines"} {
			if !strings.Contains(frame, want) {
				t.Fatalf("missing %q:\n%s", want, frame)
			}
		}
	})

	longOutput := func() string {
		lines := make([]string, 0, 10)
		for i := 1; i <= 10; i++ {
			lines = append(lines, fmt.Sprintf("output-line-%d", i))
		}
		return strings.Join(lines, "\n")
	}()

	t.Run("keeps tail of output and says how many rows are folded", func(t *testing.T) {
		state := c192MockToolState(func(s *core.ToolCallState) {
			s.Output = []core.ContextItem{{Name: "Bash", Content: longOutput}}
		})
		frame := c192Join(RenderToolItemDisplay(ToolItemDisplayProps{ToolState: state}))
		if strings.Contains(frame, "output-line-10") || strings.Contains(frame, "output-line-1\n") {
			t.Fatalf("output should be folded:\n%s", frame)
		}
		if !strings.Contains(frame, "... (10 earlier lines, click to expand)") {
			t.Fatalf("missing fold hint:\n%s", frame)
		}
	})

	t.Run("expands folded output when panel is clicked", func(t *testing.T) {
		state := c192MockToolState(func(s *core.ToolCallState) {
			s.Output = []core.ContextItem{{Name: "Bash", Content: longOutput}}
		})
		item := NewToolItemDisplay(ToolItemDisplayProps{ToolState: state})
		_ = item.Render()
		item.Click()
		frame := c192Join(item.Render())
		if !strings.Contains(frame, "output-line-1") || !strings.Contains(frame, "click to collapse") {
			t.Fatalf("click should expand:\n%s", frame)
		}
	})

	t.Run("folds output again when call finishes", func(t *testing.T) {
		state := c192MockToolState(func(s *core.ToolCallState) {
			s.Status = "calling"
			s.Output = []core.ContextItem{{Name: "Bash", Content: longOutput}}
		})
		item := NewToolItemDisplay(ToolItemDisplayProps{ToolState: state})
		if frame := c192Join(item.Render()); !strings.Contains(frame, "output-line-1") {
			t.Fatalf("running call should show output:\n%s", frame)
		}
		item.Props.ToolState.Status = "done"
		frame := c192Join(item.Render())
		if strings.Contains(frame, "output-line-10") || !strings.Contains(frame, "earlier lines, click to expand") {
			t.Fatalf("finished call should fold:\n%s", frame)
		}
	})

	t.Run("folds finished diff without dropping change count", func(t *testing.T) {
		diffText := strings.Join([]string{
			"--- a/src/math.ts",
			"+++ b/src/math.ts",
			"@@ -1,4 +1,4 @@",
			" function add(a, b) {",
			"-  return a - b;",
			"+  return a + b;",
			" }",
			" ",
		}, "\n")
		state := c192MockToolState(func(s *core.ToolCallState) {
			s.Status = "calling"
			s.ToolCall.Function.Name = "Edit"
			s.ParsedArgs = map[string]any{"file_path": "src/math.ts"}
			s.Output = []core.ContextItem{{Name: "Edit", Content: diffText}}
		})
		item := NewToolItemDisplay(ToolItemDisplayProps{ToolState: state})
		if frame := c192Join(item.Render()); !strings.Contains(frame, "return a + b;") {
			t.Fatalf("running diff should show change:\n%s", frame)
		}
		item.Props.ToolState.Status = "done"
		frame := c192Join(item.Render())
		if !strings.Contains(frame, "· +1 -1") || !strings.Contains(frame, "click to expand") {
			t.Fatalf("finished diff summary missing:\n%s", frame)
		}
	})

	t.Run("uses no emoji in a finished tool panel", func(t *testing.T) {
		state := c192MockToolState(func(s *core.ToolCallState) { s.Status = "done" })
		frame := c192Join(RenderToolItemDisplay(ToolItemDisplayProps{ToolState: state}))
		cleaned := strings.ReplaceAll(frame, "⏺", "")
		for _, r := range cleaned {
			if (r >= 0x1F300 && r <= 0x1FAFF) || (r >= 0x2600 && r <= 0x27BF) || r == 0xFE0F {
				t.Fatalf("emoji %q found in frame:\n%s", string(r), frame)
			}
		}
	})
}

func TestToolGroupDisplay(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })
	dot := c192ClaudeDot()

	t.Run("renders empty when states array is empty", func(t *testing.T) {
		if frame := c192Join(RenderToolGroupDisplay(ToolGroupDisplayProps{})); frame != "" {
			t.Fatalf("got %q, want empty", frame)
		}
	})

	t.Run("folds multiple finished calls into one summary", func(t *testing.T) {
		states := []core.ToolCallState{
			c192MockToolState(func(s *core.ToolCallState) {
				s.ToolCallID = "call-1"
				s.ToolCall.ID = "call-1"
				s.ToolCall.Function.Name = "ReadFile"
				s.ToolCall.Function.Arguments = `{"path":"a.ts"}`
			}),
			c192MockToolState(func(s *core.ToolCallState) {
				s.ToolCallID = "call-2"
				s.ToolCall.ID = "call-2"
				s.ToolCall.Function.Name = "WriteFile"
				s.ToolCall.Function.Arguments = `{"path":"b.ts"}`
			}),
		}
		frame := c192Join(RenderToolGroupDisplay(ToolGroupDisplayProps{ToolStates: states}))
		if !strings.Contains(frame, "Read 1 file, edited 1 file") {
			t.Fatalf("summary missing:\n%s", frame)
		}
		if strings.Contains(frame, "ReadFile") || strings.Contains(frame, "WriteFile") {
			t.Fatalf("finished calls should fold:\n%s", frame)
		}
	})

	t.Run("folds finished calls and keeps live rows aligned", func(t *testing.T) {
		states := []core.ToolCallState{
			c192MockToolState(func(s *core.ToolCallState) {
				s.ToolCallID = "call-1"
				s.ToolCall.Function.Name = "ReadFile"
				s.ToolCall.Function.Arguments = `{"path":"a.ts"}`
				s.ParsedArgs = map[string]any{"path": "a.ts"}
			}),
			c192MockToolState(func(s *core.ToolCallState) {
				s.ToolCallID = "call-2"
				s.Status = "generated"
				s.ToolCall.Function.Name = "WriteFile"
				s.ToolCall.Function.Arguments = `{"path":"b.ts"}`
				s.ParsedArgs = map[string]any{"path": "b.ts"}
			}),
			c192MockToolState(func(s *core.ToolCallState) {
				s.ToolCallID = "call-3"
				s.Status = "calling"
				s.ToolCall.Function.Name = "SearchCode"
				s.ToolCall.Function.Arguments = `{"pattern":"x"}`
				s.ParsedArgs = map[string]any{"pattern": "x"}
			}),
		}
		frame := c192Join(RenderToolGroupDisplay(ToolGroupDisplayProps{ToolStates: states}))
		if !strings.Contains(frame, "Reading 1 file, editing 1 file, searching for 1 pattern") {
			t.Fatalf("present-tense aggregate missing:\n%s", frame)
		}
		if strings.Contains(frame, "ReadFile") {
			t.Fatalf("finished call should fold:\n%s", frame)
		}
		lines := strings.Split(frame, "\n")
		findLine := func(substr string) string {
			for _, line := range lines {
				if strings.Contains(line, substr) {
					return line
				}
			}
			return ""
		}
		first := findLine("WriteFile")
		second := findLine("SearchCode")
		if strings.Index(first, "WriteFile") <= 0 {
			t.Fatalf("first row = %q", first)
		}
		if strings.Index(second, "SearchCode") != strings.Index(first, "WriteFile") {
			t.Fatalf("rows misaligned:\n%q\n%q", first, second)
		}
	})

	t.Run("draws one dot per visible call with no blank lines", func(t *testing.T) {
		states := []core.ToolCallState{
			c192MockToolState(func(s *core.ToolCallState) { s.ToolCallID = "call-1"; s.Status = "generated" }),
			c192MockToolState(func(s *core.ToolCallState) {
				s.ToolCallID = "call-2"
				s.Status = "calling"
				s.ToolCall.Function.Name = "Read"
				s.ToolCall.Function.Arguments = `{"file_path":"a.ts"}`
			}),
			c192MockToolState(func(s *core.ToolCallState) {
				s.ToolCallID = "call-3"
				s.Status = "generated"
				s.ToolCall.Function.Name = "Write"
				s.ToolCall.Function.Arguments = `{"file_path":"b.ts"}`
			}),
		}
		lines := strings.Split(c192Join(RenderToolGroupDisplay(ToolGroupDisplayProps{ToolStates: states})), "\n")
		dots := 0
		blanks := 0
		for _, line := range lines {
			if strings.Contains(line, dot) {
				dots++
			}
			if strings.TrimSpace(line) == "" {
				blanks++
			}
		}
		if dots != 3 {
			t.Fatalf("dot lines = %d, want 3:\n%s", dots, c192Join(lines))
		}
		if blanks != 0 {
			t.Fatalf("blank lines = %d, want 0", blanks)
		}
	})

	t.Run("folds long run of identical finished calls", func(t *testing.T) {
		states := []core.ToolCallState{
			c192MockToolState(func(s *core.ToolCallState) { s.ToolCallID = "call-1" }),
			c192MockToolState(func(s *core.ToolCallState) { s.ToolCallID = "call-2" }),
			c192MockToolState(func(s *core.ToolCallState) { s.ToolCallID = "call-3" }),
		}
		frame := c192Join(RenderToolGroupDisplay(ToolGroupDisplayProps{ToolStates: states}))
		if !strings.Contains(frame, "Ran 3 shell commands") || !strings.Contains(frame, "click to expand") {
			t.Fatalf("unexpected frame:\n%s", frame)
		}
		for _, line := range strings.Split(frame, "\n") {
			if strings.Contains(line, dot) {
				t.Fatalf("folded group should not draw dots: %q", line)
			}
		}
	})

	t.Run("expands every output in folded mixed-tool group", func(t *testing.T) {
		states := []core.ToolCallState{
			c192MockToolState(func(s *core.ToolCallState) {
				s.ToolCallID = "group-read"
				s.Output = []core.ContextItem{{Name: "Read", Content: "read output"}}
			}),
			c192MockToolState(func(s *core.ToolCallState) {
				s.ToolCallID = "group-bash"
				s.Output = []core.ContextItem{{Name: "Bash", Content: "shell output"}}
			}),
		}
		group := NewToolGroupDisplay(ToolGroupDisplayProps{ToolStates: states})
		if frame := c192Join(group.Render()); !strings.Contains(frame, "Ran 2 shell commands") {
			t.Fatalf("summary missing:\n%s", frame)
		}
		group.Click()
		frame := c192Join(group.Render())
		if !strings.Contains(frame, "read output") || !strings.Contains(frame, "shell output") {
			t.Fatalf("expanded group missing outputs:\n%s", frame)
		}
	})

	t.Run("renders diff output with dedicated diff view and summary", func(t *testing.T) {
		diffText := strings.Join([]string{
			"--- a/src/math.ts",
			"+++ b/src/math.ts",
			"@@ -1,3 +1,4 @@",
			" function add(a, b) {",
			"-  return a - b;",
			"+  // correct logic",
			"+  return a + b;",
			" }",
		}, "\n")
		state := c192MockToolState(func(s *core.ToolCallState) {
			s.Status = "done"
			s.ToolCall.Function.Name = "Edit"
			s.ToolCall.Function.Arguments = `{"file_path":"src/math.ts"}`
			s.ParsedArgs = map[string]any{"file_path": "src/math.ts"}
			s.Output = []core.ContextItem{{Name: "Edit", Content: diffText}}
		})
		frame := c192Join(RenderToolItemDisplay(ToolItemDisplayProps{ToolState: state}))
		for _, want := range []string{dot, "Edit", "src/math.ts", "· +2 -1", "return a + b;"} {
			if !strings.Contains(frame, want) {
				t.Fatalf("missing %q:\n%s", want, frame)
			}
		}
	})

	t.Run("shows every line of short output once expanded", func(t *testing.T) {
		lines := make([]string, 0, 10)
		for i := 1; i <= 10; i++ {
			lines = append(lines, fmt.Sprintf("short-row-%d", i))
		}
		state := c192MockToolState(func(s *core.ToolCallState) {
			s.Output = []core.ContextItem{{Name: "Bash", Content: strings.Join(lines, "\n")}}
		})
		frame := c192Join(RenderToolItemDisplay(ToolItemDisplayProps{ToolState: state, DefaultExpanded: true}))
		if !strings.Contains(frame, "short-row-1") || !strings.Contains(frame, "short-row-10") || strings.Contains(frame, "omitted") {
			t.Fatalf("unexpected frame:\n%s", frame)
		}
	})

	t.Run("caps expanded output and points at saved full text", func(t *testing.T) {
		globalDir := t.TempDir()
		t.Setenv("TNT_GLOBAL_DIR", globalDir)
		command := "echo " + strings.Repeat("x", 120) + "\necho tail"
		outputLines := make([]string, 0, 80)
		for i := 1; i <= 80; i++ {
			outputLines = append(outputLines, fmt.Sprintf("expanded-row-%d", i))
		}
		state := c192MockToolState(func(s *core.ToolCallState) {
			s.ParsedArgs = map[string]any{"command": command}
			s.Output = []core.ContextItem{{Name: "Bash", Content: strings.Join(outputLines, "\n")}}
		})
		frame := c192Join(RenderToolItemDisplay(ToolItemDisplayProps{ToolState: state, DefaultExpanded: true}))
		for _, want := range []string{"echo tail", "expanded-row-1", "expanded-row-30", "50 more lines omitted"} {
			if !strings.Contains(frame, want) {
				t.Fatalf("missing %q:\n%s", want, frame)
			}
		}
		if strings.Contains(frame, "expanded-row-31") || strings.Contains(frame, "expanded-row-80") {
			t.Fatalf("output should be capped:\n%s", frame)
		}
		normalized := strings.Join(strings.Fields(frame), " ")
		if !strings.Contains(normalized, "open it with Read") {
			t.Fatalf("missing saved hint:\n%s", frame)
		}
		dir := filepath.Join(globalDir, "cache", "tool-output")
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read spill dir: %v", err)
		}
		found := false
		for _, entry := range entries {
			data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
			if err == nil && strings.Contains(string(data), "expanded-row-80") {
				found = true
			}
		}
		if !found {
			t.Fatalf("spilled output missing from %s", dir)
		}
	})

	t.Run("bounds streaming output without dumping every row", func(t *testing.T) {
		outputLines := make([]string, 0, 500)
		for i := 1; i <= 500; i++ {
			outputLines = append(outputLines, fmt.Sprintf("stream-row-%d", i))
		}
		state := c192MockToolState(func(s *core.ToolCallState) {
			s.Status = "calling"
			s.Output = []core.ContextItem{{Name: "Bash", Content: strings.Join(outputLines, "\n")}}
		})
		frame := c192Join(RenderToolItemDisplay(ToolItemDisplayProps{ToolState: state}))
		for _, want := range []string{"stream-row-1", "stream-row-30", "470 more lines omitted while the call runs"} {
			if !strings.Contains(frame, want) {
				t.Fatalf("missing %q:\n%s", want, frame)
			}
		}
		if strings.Contains(frame, "stream-row-31") || strings.Contains(frame, "full output saved to") {
			t.Fatalf("unexpected frame:\n%s", frame)
		}
	})

	t.Run("shows full arguments when call carries more than subject", func(t *testing.T) {
		state := c192MockToolState(func(s *core.ToolCallState) {
			s.ToolCall.Function.Name = "Read"
			s.ToolCall.Function.Arguments = `{"file_path":"src/a.ts","limit":5}`
			s.ParsedArgs = map[string]any{"file_path": "src/a.ts", "limit": 5}
		})
		frame := c192Join(RenderToolItemDisplay(ToolItemDisplayProps{ToolState: state, DefaultExpanded: true}))
		if !strings.Contains(frame, `{"file_path":"src/a.ts","limit":5}`) {
			t.Fatalf("full args missing:\n%s", frame)
		}
	})

	t.Run("renders diff content with tencent themes", func(t *testing.T) {
		diffText := "@@ -1,2 +1,2 @@\n-hello\n+hello world"
		state := c192MockToolState(func(s *core.ToolCallState) {
			s.ToolCall.Function.Name = "Write"
			s.ToolCall.Function.Arguments = `{"filepath":"src/index.ts"}`
			s.ParsedArgs = map[string]any{"filepath": "src/index.ts"}
			s.Output = []core.ContextItem{{Name: "Write", Content: diffText}}
		})
		frame := c192Join(RenderToolItemDisplay(ToolItemDisplayProps{ToolState: state}))
		if !strings.Contains(frame, "hello world") {
			t.Fatalf("diff content missing:\n%s", frame)
		}
	})
}

func TestToolGroupDisplayAggregateLine(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })

	t.Run("merges thinking, categories and failure count into one line", func(t *testing.T) {
		states := []core.ToolCallState{
			c192NamedToolState("c1", "Read", "done", map[string]any{"file_path": "a.ts"}),
			c192NamedToolState("c2", "List", "done", map[string]any{"path": "src"}),
			c192NamedToolState("c3", "Bash", "done", map[string]any{"command": "git branch"}),
			c192NamedToolState("c4", "Bash", "errored", map[string]any{"command": "git nope"}),
		}
		frame := c192Join(RenderToolGroupDisplay(ToolGroupDisplayProps{
			ToolStates: states,
			Thinking: &ToolGroupThinking{
				Text:        "Check the branches first.",
				HasThinking: true,
				ThinkingMs:  c192Int64Ptr(216_000),
			},
		}))
		if !strings.Contains(frame, "Thought for 3m 36s, read 1 file, listed 1 directory, ran 2 shell commands") {
			t.Fatalf("aggregate line missing:\n%s", frame)
		}
		if !strings.Contains(frame, "1 failed") {
			t.Fatalf("failure count missing:\n%s", frame)
		}
		if !strings.Contains(frame, "git nope") || strings.Contains(frame, "git branch") || strings.Contains(frame, "Check the branches first.") {
			t.Fatalf("unexpected expanded content:\n%s", frame)
		}
	})

	t.Run("counts live calls in present tense while they run", func(t *testing.T) {
		states := []core.ToolCallState{
			c192NamedToolState("c1", "Search", "done", map[string]any{"pattern": "x"}),
			c192NamedToolState("c2", "Bash", "calling", map[string]any{"command": "sleep 1"}),
			c192NamedToolState("c3", "Bash", "generated", map[string]any{"command": "echo hi"}),
		}
		frame := c192Join(RenderToolGroupDisplay(ToolGroupDisplayProps{ToolStates: states}))
		if !strings.Contains(frame, "Searching for 1 pattern, running 2 shell commands") {
			t.Fatalf("present-tense line missing:\n%s", frame)
		}
		if !strings.Contains(frame, "sleep 1") || !strings.Contains(frame, "echo hi") {
			t.Fatalf("live rows missing:\n%s", frame)
		}
	})

	t.Run("keeps a single call as its plain row", func(t *testing.T) {
		frame := c192Join(RenderToolGroupDisplay(ToolGroupDisplayProps{
			ToolStates: []core.ToolCallState{c192NamedToolState("c1", "Bash", "done", map[string]any{"command": "echo one"})},
		}))
		if !strings.Contains(frame, "echo one") || strings.Contains(frame, "Ran 1 shell command") {
			t.Fatalf("unexpected frame:\n%s", frame)
		}
	})

	t.Run("expands to thinking text and every call row on click", func(t *testing.T) {
		group := NewToolGroupDisplay(ToolGroupDisplayProps{
			ToolStates: []core.ToolCallState{
				c192NamedToolState("c1", "Read", "done", map[string]any{"file_path": "a.ts"}),
				c192NamedToolState("c2", "Bash", "done", map[string]any{"command": "git branch"}),
			},
			Thinking: &ToolGroupThinking{
				Text:        "Check the branches first.",
				HasThinking: true,
				ThinkingMs:  c192Int64Ptr(65_000),
			},
		})
		if frame := c192Join(group.Render()); !strings.Contains(frame, "Thought for 1m 5s") {
			t.Fatalf("thinking duration missing:\n%s", frame)
		}
		group.Click()
		frame := c192Join(group.Render())
		for _, want := range []string{"Check the branches first.", "git branch", "a.ts"} {
			if !strings.Contains(frame, want) {
				t.Fatalf("expanded frame missing %q:\n%s", want, frame)
			}
		}
	})

	t.Run("counts interrupted and denied calls apart from failures", func(t *testing.T) {
		frame := c192Join(RenderToolGroupDisplay(ToolGroupDisplayProps{
			ToolStates: []core.ToolCallState{
				c192NamedToolState("c1", "Read", "done", map[string]any{"file_path": "a.ts"}),
				c192NamedToolState("c2", "Bash", "errored", map[string]any{"command": "false"}),
				c192NamedToolState("c3", "Bash", "canceled", map[string]any{"command": "sleep 10"}),
			},
		}))
		if !strings.Contains(frame, "1 failed") || !strings.Contains(frame, "1 canceled") {
			t.Fatalf("unexpected frame:\n%s", frame)
		}
	})
}

func TestToolGroupDisplayTerminalSafety(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })

	esc := string(rune(0x1b))
	bel := string(rune(0x07))

	t.Run("does not pass control sequence from tool output through", func(t *testing.T) {
		state := c192MockToolState(func(s *core.ToolCallState) {
			s.Status = "errored"
			s.Output = []core.ContextItem{{Name: "Bash Output", Content: "ran ok" + esc + "]0;pwned" + bel + " tail"}}
		})
		frame := c192Join(RenderToolGroupDisplay(ToolGroupDisplayProps{ToolStates: []core.ToolCallState{state}}))
		if strings.Contains(frame, esc+"]0;") {
			t.Fatalf("control sequence leaked:\n%s", frame)
		}
		if !strings.Contains(frame, "ran ok") || !strings.Contains(frame, "tail") {
			t.Fatalf("sanitized text missing:\n%s", frame)
		}
	})

	t.Run("does not pass control sequence from call arguments through", func(t *testing.T) {
		state := c192MockToolState(func(s *core.ToolCallState) {
			s.ParsedArgs = map[string]any{"command": "echo " + esc + "[?1049h done"}
		})
		frame := c192Join(RenderToolGroupDisplay(ToolGroupDisplayProps{ToolStates: []core.ToolCallState{state}}))
		if strings.Contains(frame, esc+"[?1049") {
			t.Fatalf("control sequence leaked:\n%s", frame)
		}
		if !strings.Contains(frame, "done") {
			t.Fatalf("sanitized text missing:\n%s", frame)
		}
	})
}

var _ = utf8.RuneLen
