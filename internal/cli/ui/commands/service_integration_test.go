// 斜杠命令集成测试：系统命令注册、助手 prompt 命令、分类正确性与远程模式。
//
// 来源：extensions/cli/src/ui/commands/service.integration.test.ts
package commands

import (
	"testing"

	sdk "github.com/linanwanttodo/TNT/internal/packages/sdk"
)

func integrationAssistant() sdk.AssistantConfig {
	return sdk.AssistantConfig{
		"name":    "test-assistant",
		"version": "1.0.0",
		"prompts": []any{
			map[string]any{
				"name":        "test-prompt",
				"prompt":      "Test prompt",
				"description": "Test prompt description",
			},
		},
	}
}

func commandNamesOf(commands []SlashCommand) map[string]bool {
	names := make(map[string]bool, len(commands))
	for _, command := range commands {
		names[command.Name] = true
	}
	return names
}

func TestIntegrationSystemCommandsRegistered(t *testing.T) {
	commands := GetAllSlashCommands(integrationAssistant())
	names := commandNamesOf(commands)

	for _, name := range []string{
		"help", "clear", "exit", "model", "config",
		"context", "permissions", "memory", "hooks", "skills", "agents",
	} {
		if !names[name] {
			t.Fatalf("expected command %q to be registered", name)
		}
	}
}

func TestIntegrationAssistantPromptCommandsIncluded(t *testing.T) {
	names := commandNamesOf(GetAllSlashCommands(integrationAssistant()))
	if !names["test-prompt"] {
		t.Fatalf("expected test-prompt command")
	}
}

func TestIntegrationSystemCommandsCategorizedAsSystem(t *testing.T) {
	commands := GetAllSlashCommands(integrationAssistant())
	for _, command := range commands {
		switch command.Name {
		case "help", "clear", "exit", "model":
			if command.Category != "system" {
				t.Fatalf("expected %q to be system, got %q", command.Name, command.Category)
			}
		}
	}
}

func TestIntegrationAssistantCommandsCategorizedAsAssistant(t *testing.T) {
	commands := GetAllSlashCommands(integrationAssistant())
	for _, command := range commands {
		if command.Name == "test-prompt" && command.Category != "assistant" {
			t.Fatalf("expected test-prompt assistant, got %q", command.Category)
		}
	}
}

func TestIntegrationOnlyRemoteCommandsInRemoteMode(t *testing.T) {
	commands := GetAllSlashCommands(integrationAssistant(), CommandServiceOptions{IsRemoteMode: true})
	names := commandNamesOf(commands)
	for _, name := range []string{"exit", "diff", "apply"} {
		if !names[name] {
			t.Fatalf("expected remote command %q", name)
		}
	}
	if len(commands) != 3 {
		t.Fatalf("expected exactly 3 remote commands, got %d", len(commands))
	}
}
