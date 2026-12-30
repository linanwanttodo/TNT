// SuggestionOverlay 测试：五行窗口滑动、类型图标、空态与父命令层级标签。
// 来源：extensions/cli/src/ui/components/SuggestionOverlay.test.tsx
package components

import (
	"regexp"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/ui"
)

func c192CommandSuggestions() []ui.SuggestionItem {
	items := make([]ui.SuggestionItem, 0, 8)
	for i := 0; i < 8; i++ {
		name := "command-" + string(rune('0'+i))
		items = append(items, ui.SuggestionItem{
			Kind:        "command",
			Key:         "command:" + name,
			Label:       "/" + name,
			Description: "description " + string(rune('0'+i)),
			InsertText:  "/" + name,
		})
	}
	return items
}

func c192RenderOverlay(items []ui.SuggestionItem, selectedIndex int) string {
	return strings.Join(RenderSuggestionOverlay(SuggestionOverlayProps{
		Show:          true,
		Items:         items,
		SelectedIndex: selectedIndex,
		EmptyText:     "No matches",
		Columns:       80,
	}), "\n")
}

func TestSuggestionOverlay(t *testing.T) {
	commands := c192CommandSuggestions()

	t.Run("draws five rows and slides window with selection", func(t *testing.T) {
		first := c192RenderOverlay(commands, 0)
		for _, want := range []string{"/command-0", "/command-4"} {
			if !strings.Contains(first, want) {
				t.Fatalf("missing %q:\n%s", want, first)
			}
		}
		if strings.Contains(first, "/command-5") {
			t.Fatalf("window should stop at five rows:\n%s", first)
		}
		last := c192RenderOverlay(commands, 7)
		if strings.Contains(last, "/command-2") {
			t.Fatalf("window should slide past command-2:\n%s", last)
		}
		for _, want := range []string{"/command-3", "/command-7", "(8/8)"} {
			if !strings.Contains(last, want) {
				t.Fatalf("missing %q:\n%s", want, last)
			}
		}
	})

	t.Run("draws type icons and leaves commands bare", func(t *testing.T) {
		items := []ui.SuggestionItem{
			{Kind: "file", Key: "file:src/a.ts", Label: "src/a.ts", Description: "src", InsertText: "src/a.ts"},
			{Kind: "agent", Key: "agent:explore", Label: "explore", Description: "Maps the codebase", InsertText: "explore"},
			{Kind: "mcp", Key: "mcp:docs://readme", Label: "Project docs", Description: "docs://readme", InsertText: "docs://readme"},
			{Kind: "command", Key: "command:help", Label: "/help", Description: "Show help", InsertText: "/help"},
		}
		frame := c192RenderOverlay(items, 0)
		for _, want := range []string{"+ src/a.ts", "* explore", "◇ Project docs", "/help"} {
			if !strings.Contains(frame, want) {
				t.Fatalf("missing %q:\n%s", want, frame)
			}
		}
	})

	t.Run("shows empty text and position counter", func(t *testing.T) {
		frame := c192RenderOverlay(nil, 0)
		if !strings.Contains(frame, "No matches") {
			t.Fatalf("missing empty text:\n%s", frame)
		}
		if !regexp.MustCompile(`\(\d+/\d+\)`).MatchString(frame) {
			t.Fatalf("missing counter:\n%s", frame)
		}
	})

	t.Run("draws level label", func(t *testing.T) {
		frame := strings.Join(RenderSuggestionOverlay(SuggestionOverlayProps{
			Show:          true,
			Items:         commands[:2],
			SelectedIndex: 0,
			EmptyText:     "No matches",
			LevelLabel:    "/language",
			Columns:       80,
		}), "\n")
		if !strings.Contains(frame, "-- /language --") {
			t.Fatalf("missing level label:\n%s", frame)
		}
	})
}
