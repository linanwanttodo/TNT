// 环境上下文测试：环境块里写出活动模型与 provider；无模型服务时不写 Model 行；
// 机器事实只出现在易变段。
//
// 来源：extensions/cli/src/agent/systemMessage.environment.test.ts
package agent_test

import (
	"regexp"
	"strings"
	"testing"

	coreagent "github.com/linanwanttodo/TNT/internal/core/agent"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
)

func TestEnvironmentContextForModelAndMachineQuestions(t *testing.T) {
	t.Run("names the active model and provider in the environment block", func(t *testing.T) {
		coreagent.SetSystemMessageHost(coreagent.SystemMessageHost{
			ActiveModelIdentity: func() (string, string, bool) {
				return "deepseek-chat", "openai", true
			},
		})
		t.Cleanup(func() { coreagent.SetSystemMessageHost(coreagent.SystemMessageHost{}) })

		message := coreagent.ConstructSystemMessage(permissions.PermissionModeDefault, nil, nil, false, "")
		start := strings.Index(message, "<env>")
		end := strings.Index(message, "</env>")
		if start < 0 || end < start {
			t.Fatal("message missing environment block")
		}
		envBlock := message[start:end]
		if !strings.Contains(envBlock, "Model: deepseek-chat (provider: openai)") {
			t.Errorf("env block missing model line:\n%s", envBlock)
		}
		if !regexp.MustCompile(`(?m)^Model: deepseek-chat\b`).MatchString(envBlock) {
			t.Errorf("model line should be plain Model: <id>:\n%s", envBlock)
		}
		for _, want := range []string{"Hostname:", "OS:"} {
			if !strings.Contains(envBlock, want) {
				t.Errorf("env block missing %q", want)
			}
		}
	})

	t.Run("omits the model line when no model service is ready", func(t *testing.T) {
		coreagent.SetSystemMessageHost(coreagent.SystemMessageHost{})
		message := coreagent.ConstructSystemMessage(permissions.PermissionModeDefault, nil, nil, false, "")
		if strings.Contains(message, "Model:") {
			t.Error("message should not contain model line")
		}
	})

	t.Run("keeps machine facts out of the static spine", func(t *testing.T) {
		sections := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, nil, nil, false, "")
		statics := []string{}
		environmentVolatile := false
		for _, section := range sections {
			if !section.Volatile {
				statics = append(statics, section.Text)
			}
			if section.Name == "environment" {
				environmentVolatile = section.Volatile
			}
		}
		joined := strings.Join(statics, "")
		for _, unwanted := range []string{"Model:", "Battery:", "Hostname:", "Local time:"} {
			if strings.Contains(joined, unwanted) {
				t.Errorf("static spine should not contain %q", unwanted)
			}
		}
		if !environmentVolatile {
			t.Error("environment section should be volatile")
		}
	})

}
