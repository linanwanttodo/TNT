// 命令面板测试：列表/过滤、回车执行、方向键移动、Esc 取消、空匹配提示与过滤函数。
//
// 来源：extensions/cli/src/ui/CommandPalette.test.tsx
package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func tnt250PaletteMockCommands() []PaletteCommand {
	return []PaletteCommand{
		{Name: "theme", Description: "pick the UI theme", Category: "system"},
		{Name: "model", Description: "choose the model", Category: "system"},
		{Name: "clear", Description: "clear the conversation", Category: "system"},
	}
}

func tnt250PaletteKey(key tea.KeyPressMsg) tea.KeyPressMsg { return key }

func tnt250PaletteType(m *CommandPaletteModel, text string) {
	m.Update(tea.KeyPressMsg{Text: text})
}

func TestTNT250CommandPalette(t *testing.T) {
	t.Run("lists the commands and filters them as the reader types", func(t *testing.T) {
		var runCalls, cancelCalls int
		model := NewCommandPaletteModel(CommandPaletteOptions{
			LoadCommands: tnt250PaletteMockCommands,
			OnRun:        func(string) { runCalls++ },
			OnCancel:     func() { cancelCalls++ },
		})
		frame := model.View().Content
		if !strings.Contains(frame, "theme") || !strings.Contains(frame, "model") {
			t.Fatalf("frame missing commands:\n%s", frame)
		}
		tnt250PaletteType(model, "them")
		frame = model.View().Content
		if !strings.Contains(frame, "theme") || strings.Contains(frame, "choose the model") {
			t.Fatalf("filter frame:\n%s", frame)
		}
	})

	t.Run("runs the highlighted command as if it had been typed", func(t *testing.T) {
		var ran []string
		model := NewCommandPaletteModel(CommandPaletteOptions{
			LoadCommands: tnt250PaletteMockCommands,
			OnRun:        func(command string) { ran = append(ran, command) },
			OnCancel:     func() {},
		})
		tnt250PaletteType(model, "mo")
		frame := model.View().Content
		if !strings.Contains(frame, "choose the model") || strings.Contains(frame, "pick the UI theme") {
			t.Fatalf("filter frame:\n%s", frame)
		}
		model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if len(ran) != 1 || ran[0] != "/model" {
			t.Fatalf("ran = %v, want [/model]", ran)
		}
	})

	t.Run("moves with the arrow keys and closes on escape", func(t *testing.T) {
		var ran []string
		cancelCalls := 0
		model := NewCommandPaletteModel(CommandPaletteOptions{
			LoadCommands: tnt250PaletteMockCommands,
			OnRun:        func(command string) { ran = append(ran, command) },
			OnCancel:     func() { cancelCalls++ },
		})
		before := model.View().Content
		model.Update(tea.KeyPressMsg{Code: tea.KeyDown})
		if model.View().Content == before {
			t.Fatal("frame did not change after arrow down")
		}
		model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if len(ran) != 1 || ran[0] != "/model" {
			t.Fatalf("ran = %v, want [/model]", ran)
		}
		model.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		if cancelCalls != 1 {
			t.Fatalf("cancelCalls = %d, want 1", cancelCalls)
		}
	})

	t.Run("says when nothing matches instead of showing an empty box", func(t *testing.T) {
		model := NewCommandPaletteModel(CommandPaletteOptions{
			LoadCommands: tnt250PaletteMockCommands,
			OnRun:        func(string) {},
			OnCancel:     func() {},
		})
		tnt250PaletteType(model, "zzzz")
		if !strings.Contains(model.View().Content, "No command matches") {
			t.Fatalf("frame:\n%s", model.View().Content)
		}
	})

	t.Run("palette filter matches the name or the description", func(t *testing.T) {
		commands := []PaletteCommand{
			{Name: "theme", Description: "pick the UI theme", Category: "system"},
			{Name: "model", Description: "choose the model", Category: "system"},
		}
		byName := FilterPaletteCommands(commands, "them")
		if len(byName) != 1 || byName[0].Name != "theme" {
			t.Fatalf("byName = %+v", byName)
		}
		upper := FilterPaletteCommands(commands, "MODEL")
		if len(upper) != 1 || upper[0].Name != "model" {
			t.Fatalf("upper = %+v", upper)
		}
		if got := len(FilterPaletteCommands(commands, "  ")); got != 2 {
			t.Fatalf("blank filter matches = %d, want 2", got)
		}
	})
}
