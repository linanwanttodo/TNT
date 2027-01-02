// 模型选择器测试：无模型时提供“添加模型”、已有模型时仍可回到添加项、方向键与回车。
//
// 来源：extensions/cli/src/ui/ModelSelector.test.tsx
package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

type tnt250FakeModelProvider struct {
	models  []coreservices.ChatModelInfo
	current int
	context map[int]int
}

func (p *tnt250FakeModelProvider) GetAvailableChatModels() []coreservices.ChatModelInfo {
	return p.models
}

func (p *tnt250FakeModelProvider) GetCurrentModelIndex() int { return p.current }

func (p *tnt250FakeModelProvider) GetModelContextWindow(index int) *int {
	if p.context == nil {
		return nil
	}
	if value, ok := p.context[index]; ok {
		return &value
	}
	return nil
}

func TestTNT250ModelSelector(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })

	t.Run("offers Add model instead of an error box when no models exist", func(t *testing.T) {
		provider := &tnt250FakeModelProvider{models: []coreservices.ChatModelInfo{}, current: -1}
		added := 0
		model := NewModelSelectorModel(ModelSelectorOptions{
			Provider: provider,
			OnSelect: func(ModelOption) {},
			OnAdd:    func() { added++ },
			OnCancel: func() {},
		})
		frame := model.View().Content
		if strings.Contains(frame, "Error") {
			t.Fatalf("frame should not contain Error:\n%s", frame)
		}
		if !strings.Contains(frame, "Add a model") || !strings.Contains(frame, "> Add a model") {
			t.Fatalf("frame:\n%s", frame)
		}
		model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if added != 1 {
			t.Fatalf("onAdd calls = %d, want 1", added)
		}
	})

	t.Run("keeps Add model as the last tab when models are already configured", func(t *testing.T) {
		provider := &tnt250FakeModelProvider{
			models: []coreservices.ChatModelInfo{
				{Provider: "openai", Name: "gpt-4.1", Index: 0},
				{Provider: "anthropic", Name: "claude-sonnet-4-5", Index: 1},
			},
			current: 0,
		}
		added := 0
		model := NewModelSelectorModel(ModelSelectorOptions{
			Provider: provider,
			OnSelect: func(ModelOption) {},
			OnAdd:    func() { added++ },
			OnCancel: func() {},
		})
		frame := model.View().Content
		if !strings.Contains(frame, "+ Add model") || !strings.Contains(frame, "gpt-4.1") {
			t.Fatalf("frame:\n%s", frame)
		}
		if strings.Index(frame, "+ Add model") < strings.Index(frame, "anthropic") {
			t.Fatalf("Add model tab should be last:\n%s", frame)
		}
		if !strings.Contains(frame, "> gpt-4.1") {
			t.Fatalf("frame:\n%s", frame)
		}
		for i := 0; i < 3; i++ {
			model.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		}
		if !strings.Contains(model.View().Content, "> Add a model") {
			t.Fatalf("after tab frame:\n%s", model.View().Content)
		}
		model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if added != 1 {
			t.Fatalf("onAdd calls = %d, want 1", added)
		}
	})
}

func TestModelSelectorKimiLayoutAndActions(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })

	provider := &tnt250FakeModelProvider{
		models: []coreservices.ChatModelInfo{
			{Provider: "openai", Name: "gpt-4.1", Index: 0},
			{Provider: "anthropic", Name: "claude-sonnet-4-5", Index: 1},
		},
		current: 0,
	}
	var picked []ModelOption
	var sessionPicked []ModelOption
	model := NewModelSelectorModel(ModelSelectorOptions{
		Provider: provider,
		Columns:  90,
		OnSelect: func(option ModelOption) { picked = append(picked, option) },
		OnSelectSession: func(option ModelOption) {
			sessionPicked = append(sessionPicked, option)
		},
		OnAdd:    func() {},
		OnCancel: func() {},
	})
	frame := model.View().Content
	for _, want := range []string{"Select a model", "(type to search)", "Tab toggle provider", "All", "openai", "anthropic", "+ Add model", "←current"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("model frame missing %q:\n%s", want, frame)
		}
	}
	if strings.Contains(frame, "Thinking") {
		t.Fatalf("model frame should not contain thinking row:\n%s", frame)
	}
	// Tab switches to provider filters.
	model.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if model.activeTab != 1 {
		t.Fatalf("active tab = %d, want 1", model.activeTab)
	}
	model.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if model.activeTab != 2 {
		t.Fatalf("active tab = %d, want 2", model.activeTab)
	}
	if strings.Contains(model.View().Content, "> gpt-4.1") || !strings.Contains(model.View().Content, "claude-sonnet-4-5") {
		t.Fatalf("provider tab should hide other providers:\n%s", model.View().Content)
	}
	model.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if model.activeTab != 3 || !strings.Contains(model.View().Content, "+ Add model") {
		t.Fatalf("active tab = %d, want add tab (3):\n%s", model.activeTab, model.View().Content)
	}
	model.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if model.activeTab != 0 {
		t.Fatalf("active tab = %d, want 0", model.activeTab)
	}
	// Typing filters the list.
	model.Update(tea.KeyPressMsg{Code: 'c', Text: "c"})
	if !strings.Contains(model.View().Content, "claude-sonnet-4-5") || strings.Contains(model.View().Content, "> gpt-4.1") {
		t.Fatalf("search filter did not apply:\n%s", model.View().Content)
	}
	// Alt+S commits session-only without touching persistent selection.
	model.Update(tea.KeyPressMsg{Code: 's', Text: "s", Mod: tea.ModAlt})
	if len(sessionPicked) != 1 || sessionPicked[0].Index != 1 || len(picked) != 0 {
		t.Fatalf("session-only select got session=%v persistent=%v", sessionPicked, picked)
	}
}

func TestModelSelectorFixedSearchBoxWidth(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })

	model := NewModelSelectorModel(ModelSelectorOptions{
		Provider: &tnt250FakeModelProvider{
			models: []coreservices.ChatModelInfo{
				{Provider: "openai", Name: "gpt-4.1", Index: 0},
				{Provider: "openai", Name: "a-very-long-model-name-that-should-not-grow-the-input-box", Index: 1},
			},
			current: 0,
		},
		Columns:  90,
		OnSelect: func(ModelOption) {},
		OnAdd:    func() {},
		OnCancel: func() {},
	})
	emptyWidth := inputLineWidth(model.View().Content, "(type to search)")
	if emptyWidth == 0 {
		t.Fatalf("search box not rendered:\n%s", model.View().Content)
	}
	model.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	filledWidth := inputLineWidth(model.View().Content, "x▋")
	if filledWidth != emptyWidth {
		t.Fatalf("search box width changed after typing: %d vs %d", emptyWidth, filledWidth)
	}
}

func inputLineWidth(frame, marker string) int {
	for _, line := range strings.Split(frame, "\n") {
		if strings.Contains(ansi.Strip(line), marker) {
			return ansi.StringWidth(line)
		}
	}
	return 0
}

func TestModelSelectorInitialSelection(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })

	model := NewModelSelectorModel(ModelSelectorOptions{
		Provider: &tnt250FakeModelProvider{
			models: []coreservices.ChatModelInfo{
				{Provider: "openai", Name: "gpt-4.1", Index: 0},
				{Provider: "anthropic", Name: "claude-sonnet-4-5", Index: 1},
			},
			current: 0,
		},
		InitialSelection: "claude-sonnet-4-5",
		OnSelect:         func(ModelOption) {},
		OnAdd:            func() {},
		OnCancel:         func() {},
	})
	if !strings.Contains(model.View().Content, "> claude-sonnet-4-5") {
		t.Fatalf("new model should be highlighted:\n%s", model.View().Content)
	}
}

func TestModelSelectorSearchLineHasNoBox(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })

	model := NewModelSelectorModel(ModelSelectorOptions{
		Provider: &tnt250FakeModelProvider{
			models:  []coreservices.ChatModelInfo{{Provider: "openai", Name: "gpt-4.1", Index: 0}},
			current: 0,
		},
		Columns:  90,
		OnSelect: func(ModelOption) {},
		OnAdd:    func() {},
		OnCancel: func() {},
	})
	frame := model.View().Content
	if strings.Count(frame, "╭") != 1 || strings.Count(frame, "╰") != 1 {
		t.Fatalf("search line should not draw its own box:\n%s", frame)
	}
	for _, line := range strings.Split(frame, "\n") {
		plain := ansi.Strip(line)
		if strings.Contains(plain, "(type to search)") && strings.Contains(plain, "╭") {
			t.Fatalf("search line still boxed: %s", plain)
		}
	}
}
