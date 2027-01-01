// 模型选择器测试：无模型时提供“添加模型”、已有模型时仍可回到添加项、方向键与回车。
//
// 来源：extensions/cli/src/ui/ModelSelector.test.tsx
package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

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

	t.Run("keeps Add model reachable when models are already configured", func(t *testing.T) {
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
		if !strings.Contains(frame, "Add a model") || !strings.Contains(frame, "gpt-4.1") {
			t.Fatalf("frame:\n%s", frame)
		}
		if strings.Index(frame, "Add a model") >= strings.Index(frame, "gpt-4.1") {
			t.Fatalf("Add a model should be above gpt-4.1:\n%s", frame)
		}
		if !strings.Contains(frame, "> gpt-4.1") {
			t.Fatalf("frame:\n%s", frame)
		}
		model.Update(tea.KeyPressMsg{Code: tea.KeyUp})
		if !strings.Contains(model.View().Content, "> Add a model") {
			t.Fatalf("after up frame:\n%s", model.View().Content)
		}
		model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if added != 1 {
			t.Fatalf("onAdd calls = %d, want 1", added)
		}
	})
}
