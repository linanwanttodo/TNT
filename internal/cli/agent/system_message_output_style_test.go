// 输出风格渲染测试：没有激活风格时返回空串；激活风格渲染为自己的段；
// 构造系统提示词时会带上插件强制的风格。
//
// 来源：extensions/cli/src/agent/systemMessage.outputStyle.test.ts
package agent_test

import (
	"strings"
	"testing"

	coreagent "github.com/linanwanttodo/TNT/internal/core/agent"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/prompt"
)

func TestBuildOutputStyleSection(t *testing.T) {
	t.Run("returns nothing when no style is active", func(t *testing.T) {
		if got := coreagent.BuildOutputStyleSection(nil); got != "" {
			t.Fatalf("expected empty, got %q", got)
		}
	})

	t.Run("renders the active style as its own section", func(t *testing.T) {
		section := coreagent.BuildOutputStyleSection(&prompt.OutputStyleText{
			Name:   "demo:terse",
			Prompt: "Answer in one line.",
		})
		for _, want := range []string{
			`<context name="outputStyle" source="demo:terse">`,
			"Answer in one line.",
			"</context>",
		} {
			if !strings.Contains(section, want) {
				t.Errorf("section missing %q:\n%s", want, section)
			}
		}
	})
}

func TestConstructSystemMessageOutputStyleWiring(t *testing.T) {
	t.Run("appends the style a plugin forces on", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		styles := []prompt.OutputStyleText{{
			Name:   "voice:terse",
			Prompt: "Answer in one line.",
		}}
		coreagent.SetSystemMessageHost(coreagent.SystemMessageHost{
			OutputStyles: func() []prompt.OutputStyleText { return styles },
			SelectForcedOutputStyle: func(candidates []prompt.OutputStyleText) *prompt.OutputStyleText {
				if len(candidates) == 0 {
					return nil
				}
				selected := candidates[0]
				return &selected
			},
		})
		t.Cleanup(func() { coreagent.SetSystemMessageHost(coreagent.SystemMessageHost{}) })

		message := coreagent.ConstructSystemMessage(permissions.PermissionModeDefault, nil, nil, false, "")
		for _, want := range []string{
			`<context name="outputStyle" source="voice:terse">`,
			"Answer in one line.",
		} {
			if !strings.Contains(message, want) {
				t.Errorf("message missing %q", want)
			}
		}
	})
}
