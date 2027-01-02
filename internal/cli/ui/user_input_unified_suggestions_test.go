// 统一补全列表测试：/ 命令与 @ 文件/智能体/MCP 合一，Enter/Tab 接受，Esc 关闭。
// 来源：extensions/cli/src/ui/UserInput.unifiedSuggestions.test.tsx
package ui

import (
	"regexp"
	"strings"
	"testing"
)

func ui183UnifiedOptions(opts *UserInputOptions) {
	opts.Commands = []SlashCommand{
		{Name: "help", Description: "Show help", Category: "system"},
		{Name: "model", Description: "Switch the chat model", Category: "system"},
	}
	opts.Files = []SuggestionSource{
		{Path: "README.md", DisplayName: "README.md"},
		{Path: "package.json", DisplayName: "package.json"},
		{Path: "docs/tui.md", DisplayName: "docs/tui.md"},
		{Path: "src/ui/UserInput.tsx", DisplayName: "src/ui/UserInput.tsx"},
	}
}

func TestComposerUnifiedSuggestions(t *testing.T) {
	t.Run("shows one command list for a slash token and accepts with Enter", func(t *testing.T) {
		h := newUI183Composer(t, ui183UnifiedOptions)
		h.feed("/mo")
		frame := h.frame()
		if !strings.Contains(frame, "/model") || strings.Contains(frame, "-- /") {
			t.Fatalf("frame:\n%s", frame)
		}
		if !regexp.MustCompile(`\(\d+/\d+\)`).MatchString(frame) {
			t.Fatalf("missing counter:\n%s", frame)
		}
		if strings.Contains(frame, "↑/↓ to navigate") {
			t.Fatalf("unexpected legend:\n%s", frame)
		}
		h.pressEnter()
		if len(h.submits) != 0 {
			t.Fatalf("first Enter should only insert: %v", h.submits)
		}
		h.pressEnter()
		if len(h.submits) != 1 || h.submits[0] != "/model" {
			t.Fatalf("submits = %v", h.submits)
		}
	})

	t.Run("filters commands over their description too", func(t *testing.T) {
		h := newUI183Composer(t, ui183UnifiedOptions)
		h.feed("/switch")
		if !strings.Contains(h.frame(), "/model") {
			t.Fatalf("frame:\n%s", h.frame())
		}
	})

	t.Run("inserts an accepted file after @ with one separating space", func(t *testing.T) {
		h := newUI183Composer(t, ui183UnifiedOptions)
		h.feed("@README")
		if !strings.Contains(h.frame(), "+ README.md") {
			t.Fatalf("frame:\n%s", h.frame())
		}
		h.pressEnter()
		frame := h.frame()
		if !strings.Contains(frame, "@README.md") || strings.Contains(frame, "+ README.md") {
			t.Fatalf("frame:\n%s", frame)
		}
		h.feed("next")
		if !strings.Contains(h.frame(), "@README.md next") {
			t.Fatalf("frame:\n%s", h.frame())
		}
	})

	t.Run("accepts an @ row with Tab as well", func(t *testing.T) {
		h := newUI183Composer(t, ui183UnifiedOptions)
		h.feed("@pack")
		if !strings.Contains(h.frame(), "+ package.json") {
			t.Fatalf("frame:\n%s", h.frame())
		}
		h.feed("\t")
		if !strings.Contains(h.frame(), "@package.json") {
			t.Fatalf("frame:\n%s", h.frame())
		}
	})

	t.Run("shows top-level paths when nothing follows @", func(t *testing.T) {
		h := newUI183Composer(t, ui183UnifiedOptions)
		h.feed("@")
		frame := h.frame()
		if !strings.Contains(frame, "+ src/") || !strings.Contains(frame, "+ package.json") {
			t.Fatalf("frame:\n%s", frame)
		}
		if strings.Contains(frame, "+ src/ui/UserInput.tsx") {
			t.Fatalf("frame:\n%s", frame)
		}
	})

	t.Run("shows an agent row with the agent mark", func(t *testing.T) {
		h := newUI183Composer(t, func(opts *UserInputOptions) {
			ui183UnifiedOptions(opts)
			opts.Agents = []SuggestionSource{{Name: "reviewer", Description: "Reviews changes"}}
		})
		h.feed("@rev")
		if !strings.Contains(h.frame(), "* reviewer") {
			t.Fatalf("frame:\n%s", h.frame())
		}
	})

	t.Run("shows an MCP resource row with the diamond", func(t *testing.T) {
		h := newUI183Composer(t, func(opts *UserInputOptions) {
			ui183UnifiedOptions(opts)
			opts.MCPResources = []SuggestionSource{{URI: "docs://readme", Name: "Project docs", Description: "Published documentation"}}
		})
		h.feed("@proj")
		if !strings.Contains(h.frame(), "◇ Project docs") {
			t.Fatalf("frame:\n%s", h.frame())
		}
	})

	t.Run("orders a file row before an agent row", func(t *testing.T) {
		h := newUI183Composer(t, func(opts *UserInputOptions) {
			ui183UnifiedOptions(opts)
			opts.Agents = []SuggestionSource{{Name: "reviewer", Description: "Reviews changes"}}
		})
		h.feed("@re")
		frame := h.frame()
		fileIndex := strings.Index(frame, "+ README.md")
		agentIndex := strings.Index(frame, "* reviewer")
		if fileIndex < 0 || agentIndex < 0 || agentIndex < fileIndex {
			t.Fatalf("order wrong:\n%s", frame)
		}
	})

	t.Run("closes the @ list with Esc and keeps the typed token", func(t *testing.T) {
		h := newUI183Composer(t, ui183UnifiedOptions)
		h.feed("@READ")
		if !strings.Contains(h.frame(), "+ README.md") {
			t.Fatalf("frame:\n%s", h.frame())
		}
		h.pressEscape()
		frame := h.frame()
		if strings.Contains(frame, "+ README.md") || !strings.Contains(frame, "@READ") {
			t.Fatalf("frame:\n%s", frame)
		}
	})

	t.Run("closes the slash list with Esc", func(t *testing.T) {
		h := newUI183Composer(t, ui183UnifiedOptions)
		h.feed("/")
		if !strings.Contains(h.frame(), "/help") {
			t.Fatalf("frame:\n%s", h.frame())
		}
		h.pressEscape()
		if strings.Contains(h.frame(), "/help") {
			t.Fatalf("frame:\n%s", h.frame())
		}
	})

	t.Run("leaves plain typing unchanged", func(t *testing.T) {
		h := newUI183Composer(t, ui183UnifiedOptions)
		h.feed("hello world")
		frame := h.frame()
		if !strings.Contains(frame, "hello world") || strings.Contains(frame, "↑/↓ to navigate") {
			t.Fatalf("frame:\n%s", frame)
		}
		h.pressEnter()
		if len(h.submits) != 1 || h.submits[0] != "hello world" {
			t.Fatalf("submits = %v", h.submits)
		}
	})
}
