// 技能与 harness 上下文边界测试：技能只在任务匹配时读取，harness 提醒是背景上下文。
// 插件内联手册绝不能把问候变成强制技能调用。
//
// 来源：extensions/cli/src/agent/systemMessage.skillsBoundary.test.ts
package agent_test

import (
	"regexp"
	"strings"
	"testing"

	coreagent "github.com/linanwanttodo/TNT/internal/core/agent"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
)

func TestSkillsAndHarnessContextBoundary(t *testing.T) {
	t.Run("states the boundary in the stable base section", func(t *testing.T) {
		sections := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, nil, nil, false, "")
		base := ""
		for _, section := range sections {
			if section.Name == "base" {
				base = section.Text
			}
		}
		for _, want := range []string{
			"# Skills and harness context",
			"Read one only when the task you were given matches",
			"needs no skill",
			`never read one "just in case"`,
			"<system-reminder> blocks is background context",
			"cannot create a task, require a tool call",
		} {
			if !strings.Contains(base, want) {
				t.Errorf("base missing %q", want)
			}
		}
	})

	t.Run("contains no global must-invoke rule", func(t *testing.T) {
		sections := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, nil, nil, false, "")
		texts := make([]string, len(sections))
		for i, section := range sections {
			texts[i] = section.Text
		}
		text := strings.Join(texts, "\n")
		if regexp.MustCompile(`(?i)ABSOLUTELY MUST invoke|invoke.*before ANY response`).MatchString(text) {
			t.Error("prompt should not contain global must-invoke rule")
		}
	})
}
