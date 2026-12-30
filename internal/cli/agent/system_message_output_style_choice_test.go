// 输出风格选择测试：项目默认设置、会话选择、插件强制默认之间的优先级。
//
// 来源：extensions/cli/src/agent/systemMessage.outputStyleChoice.test.ts
package agent_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	coreagent "github.com/linanwanttodo/TNT/internal/core/agent"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/prompt"
)

type styleChoiceFixture struct {
	chosen  string
	styles  []prompt.OutputStyleText
	forced  string
	project string
}

func runStyleChoice(t *testing.T, fixture styleChoiceFixture) string {
	t.Helper()
	project := fixture.project
	if project == "" {
		project = t.TempDir()
	}
	t.Chdir(project)

	if fixture.chosen != "" {
		chosen := fixture.chosen
		coreagent.SetSystemMessageHost(coreagent.SystemMessageHost{
			SessionOutputStyle: func() string { return chosen },
		})
	}
	styles := fixture.styles
	forcedName := fixture.forced
	host := coreagent.SystemMessageHost{
		OutputStyles: func() []prompt.OutputStyleText { return styles },
		SelectForcedOutputStyle: func(candidates []prompt.OutputStyleText) *prompt.OutputStyleText {
			for i := range candidates {
				if candidates[i].Name == forcedName {
					selected := candidates[i]
					return &selected
				}
			}
			return nil
		},
	}
	if fixture.chosen != "" {
		chosen := fixture.chosen
		host.SessionOutputStyle = func() string { return chosen }
	}
	coreagent.SetSystemMessageHost(host)
	t.Cleanup(func() { coreagent.SetSystemMessageHost(coreagent.SystemMessageHost{}) })

	return coreagent.ConstructSystemMessage(permissions.PermissionModeDefault, nil, nil, false, "")
}

func writeProjectOutputStyle(t *testing.T, project, name string) {
	t.Helper()
	dir := filepath.Join(project, ".tnt")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"outputStyle":"`+name+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	// 标量读取只在项目受信任后才应用项目层。
	config.TrustProject(project)
}

func TestOutputStyleProjectDefault(t *testing.T) {
	t.Run("applies a project default when the session chose nothing", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		project := t.TempDir()
		writeProjectOutputStyle(t, project, "voice:verbose")
		message := runStyleChoice(t, styleChoiceFixture{
			project: project,
			styles: []prompt.OutputStyleText{
				{Name: "voice:terse", Prompt: "Answer in one line."},
				{Name: "voice:verbose", Prompt: "Explain every step."},
			},
		})
		if !strings.Contains(message, `source="voice:verbose"`) {
			t.Error("expected verbose style")
		}
		if strings.Contains(message, "Answer in one line.") {
			t.Error("unexpected terse style")
		}
	})

	t.Run("lets the session choice beat the project default", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		project := t.TempDir()
		writeProjectOutputStyle(t, project, "voice:verbose")
		message := runStyleChoice(t, styleChoiceFixture{
			project: project,
			chosen:  "voice:terse",
			styles: []prompt.OutputStyleText{
				{Name: "voice:terse", Prompt: "Answer in one line."},
				{Name: "voice:verbose", Prompt: "Explain every step."},
			},
		})
		if !strings.Contains(message, `source="voice:terse"`) {
			t.Error("expected terse style")
		}
		if strings.Contains(message, "Explain every step.") {
			t.Error("unexpected verbose style")
		}
	})

	t.Run("falls through to the plugin default when the setting names a missing style", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		project := t.TempDir()
		writeProjectOutputStyle(t, project, "voice:removed")
		message := runStyleChoice(t, styleChoiceFixture{
			project: project,
			forced:  "voice:terse",
			styles: []prompt.OutputStyleText{
				{Name: "voice:terse", Prompt: "Answer in one line."},
			},
		})
		if !strings.Contains(message, `source="voice:terse"`) {
			t.Error("expected forced default style")
		}
	})
}

func TestChoosingOutputStyleForTheSession(t *testing.T) {
	allStyles := []prompt.OutputStyleText{
		{Name: "voice:terse", Prompt: "Answer in one line."},
		{Name: "voice:verbose", Prompt: "Explain every step."},
	}

	t.Run("applies the chosen style even when another is merely offered", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		message := runStyleChoice(t, styleChoiceFixture{chosen: "voice:terse", styles: allStyles})
		if !strings.Contains(message, `source="voice:terse"`) || !strings.Contains(message, "Answer in one line.") {
			t.Error("expected terse style")
		}
		if strings.Contains(message, "Explain every step.") {
			t.Error("unexpected verbose style")
		}
	})

	t.Run("lets the chosen style override one a plugin forces on", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		message := runStyleChoice(t, styleChoiceFixture{chosen: "voice:verbose", forced: "voice:terse", styles: allStyles})
		if !strings.Contains(message, `source="voice:verbose"`) || !strings.Contains(message, "Explain every step.") {
			t.Error("expected verbose style")
		}
		if strings.Contains(message, "Answer in one line.") {
			t.Error("unexpected terse style")
		}
	})

	t.Run("applies the forced style when the session chose nothing", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		message := runStyleChoice(t, styleChoiceFixture{forced: "voice:terse", styles: allStyles})
		if !strings.Contains(message, `source="voice:terse"`) {
			t.Error("expected forced terse style")
		}
		if strings.Contains(message, "Explain every step.") {
			t.Error("unexpected verbose style")
		}
	})

	t.Run("falls back to the plugin default when the chosen style is gone", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		message := runStyleChoice(t, styleChoiceFixture{
			chosen: "voice:removed",
			styles: []prompt.OutputStyleText{{Name: "voice:terse", Prompt: "Answer in one line."}},
		})
		if strings.Contains(message, `source="voice:removed"`) {
			t.Error("removed style should not appear")
		}
	})
}
