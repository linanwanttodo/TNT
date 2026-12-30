// 模型列表与模型切换的行为测试（对应 /model 命令使用的两个操作）。
// 来源：extensions/cli/src/services/modelCatalog.test.ts
package services

import (
	"errors"
	"strings"
	"testing"

	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

type modelCatalogMocks struct {
	available   []coreservices.ChatModelInfo
	current     int
	switchErr   error
	info        *struct{ Provider, Name string }
	container   []string
	writtenName string
	writtenPath string
	writeErr    error
	configPath  string
}

func setupModelCatalogMocks(t *testing.T) *modelCatalogMocks {
	t.Helper()
	m := &modelCatalogMocks{
		available: []coreservices.ChatModelInfo{
			{Provider: "deepseek", Name: "Deepseek-V4.1-Flash", Index: 0},
			{Provider: "openai", Name: "gpt-5.2", Index: 1},
		},
		current:    1,
		info:       &struct{ Provider, Name string }{Provider: "openai", Name: "gpt-5.2"},
		configPath: "/tmp/config.yaml",
	}

	origList := modelCatalogListFn
	origCurrent := modelCatalogCurrentIndexFn
	origSwitch := modelCatalogSwitchFn
	origInfo := modelCatalogModelInfoFn
	origConfig := modelCatalogConfigStateFn
	origSet := modelCatalogContainerSetFn
	origWrite := modelCatalogWriteSelectedFn
	origDefault := modelCatalogDefaultPathFn
	t.Cleanup(func() {
		modelCatalogListFn = origList
		modelCatalogCurrentIndexFn = origCurrent
		modelCatalogSwitchFn = origSwitch
		modelCatalogModelInfoFn = origInfo
		modelCatalogConfigStateFn = origConfig
		modelCatalogContainerSetFn = origSet
		modelCatalogWriteSelectedFn = origWrite
		modelCatalogDefaultPathFn = origDefault
	})

	modelCatalogListFn = func() []coreservices.ChatModelInfo { return m.available }
	modelCatalogCurrentIndexFn = func() int { return m.current }
	modelCatalogSwitchFn = func(index int) (coreservices.ModelServiceState, error) {
		if m.switchErr != nil {
			return coreservices.ModelServiceState{}, m.switchErr
		}
		return coreservices.ModelServiceState{}, nil
	}
	modelCatalogModelInfoFn = func() *struct{ Provider, Name string } { return m.info }
	path := m.configPath
	modelCatalogConfigStateFn = func() coreservices.ConfigServiceState {
		return coreservices.ConfigServiceState{ConfigPath: &path}
	}
	modelCatalogContainerSetFn = func(name string, _ any) {
		m.container = append(m.container, name)
	}
	modelCatalogWriteSelectedFn = func(name string, fileArg ...string) error {
		m.writtenName = name
		if len(fileArg) > 0 {
			m.writtenPath = fileArg[0]
		}
		return m.writeErr
	}
	modelCatalogDefaultPathFn = func() string { return "/tmp/config.yaml" }
	return m
}

func TestListChatModels(t *testing.T) {
	t.Run("marks the model the process is on", func(t *testing.T) {
		setupModelCatalogMocks(t)
		got := ListChatModels()
		if len(got) != 2 {
			t.Fatalf("expected 2 options, got %d", len(got))
		}
		if got[0] != (ChatModelOption{Index: 0, Name: "Deepseek-V4.1-Flash", Provider: "deepseek", Current: false}) {
			t.Fatalf("unexpected first option: %+v", got[0])
		}
		if got[1] != (ChatModelOption{Index: 1, Name: "gpt-5.2", Provider: "openai", Current: true}) {
			t.Fatalf("unexpected second option: %+v", got[1])
		}
	})

	t.Run("answers with nothing when no models are configured", func(t *testing.T) {
		m := setupModelCatalogMocks(t)
		m.available = []coreservices.ChatModelInfo{}
		m.current = -1
		if got := ListChatModels(); len(got) != 0 {
			t.Fatalf("expected empty list, got %+v", got)
		}
	})
}

func TestSwitchChatModel(t *testing.T) {
	t.Run("applies the switch the way the /model screen does", func(t *testing.T) {
		m := setupModelCatalogMocks(t)
		m.current = 0
		chosen, err := SwitchChatModel(1)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := ChatModelOption{Index: 1, Name: "gpt-5.2", Provider: "openai", Current: true}
		if chosen != want {
			t.Fatalf("expected %+v, got %+v", want, chosen)
		}
		if len(m.container) == 0 {
			t.Fatalf("expected container set to be called")
		}
		if m.writtenName != "gpt-5.2" || m.writtenPath != "/tmp/config.yaml" {
			t.Fatalf("unexpected write: %q %q", m.writtenName, m.writtenPath)
		}
	})

	t.Run("refuses an index outside the list before touching the model", func(t *testing.T) {
		m := setupModelCatalogMocks(t)
		_, err := SwitchChatModel(7)
		if err == nil || !strings.Contains(err.Error(), "7") {
			t.Fatalf("expected error mentioning 7, got %v", err)
		}
		if len(m.container) != 0 {
			t.Fatalf("container should not be touched")
		}
	})

	t.Run("still switches when the selection cannot be written down", func(t *testing.T) {
		m := setupModelCatalogMocks(t)
		m.writeErr = errors.New("read-only config")
		chosen, err := SwitchChatModel(1)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if chosen.Name != "gpt-5.2" {
			t.Fatalf("expected gpt-5.2, got %q", chosen.Name)
		}
	})
}
