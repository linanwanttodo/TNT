// 斜杠命令面板测试：五行窗口、快速输入刷新、裸斜杠不执行、前缀执行、子命令层级与 Esc 关闭。
// 来源：extensions/cli/src/ui/UserInput.slashPalette.test.tsx
package ui

import (
	"strings"
	"testing"
	"time"
)

func ui183SlashCommands() []SlashCommand {
	return []SlashCommand{
		{Name: "back", Description: "d1", Category: "system"},
		{Name: "clear", Description: "d2", Category: "system"},
		{Name: "compact", Description: "d3", Category: "system"},
		{Name: "exit", Description: "d4", Category: "system"},
		{Name: "help", Description: "d5", Category: "system"},
		{Name: "model", Description: "d6", Category: "system"},
		{Name: "plan", Description: "d7", Category: "system"},
		{Name: "plugins", Description: "d8", Category: "system", RunsDirectly: true, Subcommands: []SlashCommand{{Name: "list", Description: "List plugins"}}},
		{Name: "tools", Description: "d9", Category: "system"},
		{Name: "language", Description: "d10", Category: "system", Subcommands: []SlashCommand{{Name: "en", Description: "English"}, {Name: "zh-CN", Description: "简体中文"}}},
	}
}

func newSlashPaletteComposer(t *testing.T) *ui183Composer {
	return newUI183Composer(t, func(opts *UserInputOptions) {
		opts.Commands = ui183SlashCommands()
	})
}

func TestComposerSlashPalette(t *testing.T) {
	t.Run("shows at most five commands in a window above the composer", func(t *testing.T) {
		h := newSlashPaletteComposer(t)
		h.feed("/")
		frame := h.frame()
		if !strings.Contains(frame, "/back") {
			t.Fatalf("frame:\n%s", frame)
		}
		if strings.Contains(frame, "/tools") {
			t.Fatalf("frame:\n%s", frame)
		}
		paletteIndex := strings.Index(frame, "/back")
		composerIndex := strings.LastIndex(frame, "> /")
		if paletteIndex < 0 || composerIndex < 0 || composerIndex < paletteIndex {
			t.Fatalf("palette/composer order wrong:\n%s", frame)
		}
	})

	t.Run("updates the palette for input that arrives faster than a tick", func(t *testing.T) {
		h := newSlashPaletteComposer(t)
		h.feed("/")
		h.feed("he")
		frame := h.frame()
		if !strings.Contains(frame, "/help") || strings.Contains(frame, "/back") {
			t.Fatalf("frame:\n%s", frame)
		}
	})

	t.Run("refreshes the palette when rapid input is finalized", func(t *testing.T) {
		h := newSlashPaletteComposer(t)
		h.feed("/")
		if !strings.Contains(h.frame(), "> /") {
			t.Fatalf("frame:\n%s", h.frame())
		}
		h.feed("model " + strings.Repeat("x", 60))
		h.waitFrame(func(f string) bool { return strings.Contains(f, strings.Repeat("x", 60)) })
		if strings.Contains(h.frame(), "/back") {
			t.Fatalf("frame:\n%s", h.frame())
		}
	})

	t.Run("never executes a command from a bare slash plus Enter", func(t *testing.T) {
		h := newSlashPaletteComposer(t)
		h.feed("/")
		h.pressEnter()
		if len(h.submits) != 0 {
			t.Fatalf("submits = %v", h.submits)
		}
		if !strings.Contains(h.frame(), "> /") {
			t.Fatalf("frame:\n%s", h.frame())
		}
	})

	t.Run("inserts a typed prefix and runs on the next Enter", func(t *testing.T) {
		h := newSlashPaletteComposer(t)
		h.feed("/mo")
		h.pressEnter()
		if len(h.submits) != 0 || !strings.Contains(h.frame(), "> /model ") {
			t.Fatalf("first Enter submits=%v frame:\n%s", h.submits, h.frame())
		}
		h.pressEnter()
		if len(h.submits) != 1 || h.submits[0] != "/model" {
			t.Fatalf("submits = %v", h.submits)
		}
	})

	t.Run("runs /plugins so it can open the browser", func(t *testing.T) {
		h := newSlashPaletteComposer(t)
		h.feed("/plugins")
		h.pressEnter()
		if len(h.submits) != 0 || !strings.Contains(h.frame(), "> /plugins ") {
			t.Fatalf("first Enter submits=%v frame:\n%s", h.submits, h.frame())
		}
		h.pressEnter()
		if len(h.submits) != 1 || h.submits[0] != "/plugins" {
			t.Fatalf("submits = %v", h.submits)
		}
	})

	t.Run("opens a parent's children instead of running it", func(t *testing.T) {
		h := newSlashPaletteComposer(t)
		h.feed("/language")
		h.pressEnter()
		if len(h.submits) != 0 {
			t.Fatalf("submits = %v", h.submits)
		}
		frame := h.frame()
		for _, want := range []string{"-- /language --", "English", "简体中文"} {
			if !strings.Contains(frame, want) {
				t.Fatalf("frame missing %q:\n%s", want, frame)
			}
		}
	})

	t.Run("runs a second-level entry as /parent child", func(t *testing.T) {
		h := newSlashPaletteComposer(t)
		h.feed("/language z")
		h.waitFrame(func(f string) bool { return strings.Contains(f, "zh-CN") })
		time.Sleep(50 * time.Millisecond)
		h.pressEnter()
		if len(h.submits) != 0 || !strings.Contains(h.frame(), "> /language zh-CN ") {
			t.Fatalf("first Enter submits=%v frame:\n%s", h.submits, h.frame())
		}
		h.pressEnter()
		if len(h.submits) != 1 || h.submits[0] != "/language zh-CN" {
			t.Fatalf("submits = %v", h.submits)
		}
	})

	t.Run("escape closes the second level", func(t *testing.T) {
		h := newSlashPaletteComposer(t)
		h.feed("/language ")
		if !strings.Contains(h.frame(), "English") {
			t.Fatalf("frame:\n%s", h.frame())
		}
		h.pressEscape()
		h.waitFrame(func(f string) bool { return !strings.Contains(f, "English") })
	})
}

func TestComposerSlashPaletteTabCompletion(t *testing.T) {
	t.Run("completes the highlighted command on Tab", func(t *testing.T) {
		h := newSlashPaletteComposer(t)
		h.feed("/")
		h.feed("he")
		if !strings.Contains(h.frame(), "/help") {
			t.Fatalf("frame:\n%s", h.frame())
		}
		h.feed("\t")
		if !strings.Contains(h.frame(), "> /help") {
			t.Fatalf("frame:\n%s", h.frame())
		}
		if len(h.submits) != 0 {
			t.Fatalf("submits = %v", h.submits)
		}
	})
}

func TestComposerSlashPaletteMidTurn(t *testing.T) {
	t.Run("completes the highlighted command on Tab mid-turn", func(t *testing.T) {
		h := newSlashPaletteComposer(t)
		h.input.opts.IsWaitingForResponse = true
		h.feed("/")
		h.feed("he")
		if !strings.Contains(h.frame(), "/help") {
			t.Fatalf("frame:\n%s", h.frame())
		}
		h.feed("\t")
		if !strings.Contains(h.frame(), "> /help") {
			t.Fatalf("frame:\n%s", h.frame())
		}
		if len(h.submits) != 0 {
			t.Fatalf("submits = %v", h.submits)
		}
	})

	t.Run("opens while a turn runs with the composer out of input mode", func(t *testing.T) {
		h := newUI183Composer(t, func(opts *UserInputOptions) {
			opts.Commands = ui183SlashCommands()
			opts.InputMode = false
			opts.IsWaitingForResponse = true
		})
		h.feed("/")
		h.feed("he")
		if !strings.Contains(h.frame(), "/help") {
			t.Fatalf("frame:\n%s", h.frame())
		}
	})

	t.Run("opens while compaction is running", func(t *testing.T) {
		h := newUI183Composer(t, func(opts *UserInputOptions) {
			opts.Commands = ui183SlashCommands()
			opts.InputMode = false
			opts.IsCompacting = true
		})
		h.feed("/")
		h.feed("he")
		if !strings.Contains(h.frame(), "/help") {
			t.Fatalf("frame:\n%s", h.frame())
		}
	})
}
