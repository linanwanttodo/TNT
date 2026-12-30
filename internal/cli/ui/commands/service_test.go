// 命令服务测试：本地化描述、prompt 描述不被改写、技能挂在 /skills 下、
// 远程模式只暴露远程命令、大小写不敏感查询。
//
// 来源：extensions/cli/src/ui/commands/service.test.ts
package commands

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	sdk "github.com/linanwanttodo/TNT/internal/packages/sdk"
)

func findCommand(commands []SlashCommand, name string) *SlashCommand {
	for index := range commands {
		if commands[index].Name == name {
			return &commands[index]
		}
	}
	return nil
}

// fakeLoader 用于替代依赖文件系统的加载器（对应 TS 测试里的 vi.mock）。
type fakeLoader struct {
	source   CommandSource
	commands []SlashCommand
	err      error
}

func (l *fakeLoader) Source() CommandSource { return l.source }
func (l *fakeLoader) LoadCommands(_ CommandLoadContext) ([]SlashCommand, error) {
	return l.commands, l.err
}

// builtinLikeLoader 模拟内置加载器：描述经 i18n 翻译，/skills 带管理动词
// 与规范化后的已安装技能名（skill-help）。
func builtinLikeLoader() *fakeLoader {
	return &fakeLoader{
		source: CommandSourceBuiltin,
		commands: []SlashCommand{
			{Name: "help", Description: i18n.T("cmd.help", nil), Category: "system"},
			{Name: "language", Description: i18n.T("language.title", nil), Category: "system", Subcommands: []SlashSubcommand{
				{Name: "en", Description: i18n.LocaleLabels[i18n.LocaleEn]},
				{Name: "zh-CN", Description: i18n.LocaleLabels[i18n.LocaleZhCN]},
			}},
			{Name: "skills", Description: i18n.T("cmd.skills", nil), Category: "system", Subcommands: []SlashSubcommand{
				{Name: "list", Description: i18n.T("skills.sub.list", nil)},
				{Name: "enable", Description: i18n.T("skills.sub.enable", nil)},
				{Name: "disable", Description: i18n.T("skills.sub.disable", nil)},
				{Name: "skill-help", Description: "Skill help"},
			}},
		},
	}
}

func TestServiceLocalizedSystemCommands(t *testing.T) {
	i18n.SetLocale(i18n.LocaleEn)
	assistant := sdk.AssistantConfig{"name": "test"}

	english := CreateCommandService(assistant)
	englishLanguage := findCommand(english.GetCommands(), "language")
	if englishLanguage == nil || englishLanguage.Description != i18n.T("language.title", nil) {
		t.Fatalf("unexpected english language command: %+v", englishLanguage)
	}
	englishHelp := findCommand(english.GetCommands(), "help")
	if englishHelp == nil || englishHelp.Description != i18n.T("cmd.help", nil) {
		t.Fatalf("unexpected english help command: %+v", englishHelp)
	}

	i18n.SetLocale(i18n.LocaleZhCN)
	localized := CreateCommandService(assistant)
	localizedLanguage := findCommand(localized.GetCommands(), "language")
	if localizedLanguage == nil || localizedLanguage.Description != i18n.T("language.title", nil) {
		t.Fatalf("unexpected localized language command: %+v", localizedLanguage)
	}
	if localizedLanguage.Description == englishLanguage.Description {
		t.Fatalf("expected localized description to differ across locales")
	}
	localizedHelp := findCommand(localized.GetCommands(), "help")
	if localizedHelp == nil || localizedHelp.Description != i18n.T("cmd.help", nil) {
		t.Fatalf("help descriptions not translated: %+v", localizedHelp)
	}
	if localizedHelp.Name != "help" {
		t.Fatalf("expected help name preserved, got %q", localizedHelp.Name)
	}
	if localizedHelp.Description == englishHelp.Description {
		t.Fatalf("expected help description to differ across locales")
	}
	i18n.SetLocale(i18n.LocaleEn)
}

func TestServiceKeepsPluginAndPromptDescriptionsUntouched(t *testing.T) {
	assistant := sdk.AssistantConfig{
		"name": "test",
		"prompts": []any{
			map[string]any{
				"name":        "test-prompt",
				"prompt":      "Test prompt",
				"description": "Test prompt description",
			},
		},
	}

	i18n.SetLocale(i18n.LocaleZhCN)
	defer i18n.SetLocale(i18n.LocaleEn)
	service := CreateCommandService(assistant)
	command := findCommand(service.GetCommands(), "test-prompt")
	if command == nil || command.Description != "Test prompt description" {
		t.Fatalf("expected prompt description untouched, got %+v", command)
	}
}

func TestServiceListsSkillsUnderSkillsInsteadOfColliding(t *testing.T) {
	service := createCommandService([]CommandLoader{builtinLikeLoader()}, CommandLoadContext{Assistant: sdk.AssistantConfig{"name": "test"}})

	helpCommands := []SlashCommand{}
	for _, command := range service.GetCommands() {
		if command.Name == "help" {
			helpCommands = append(helpCommands, command)
		}
	}
	if len(helpCommands) != 1 || helpCommands[0].Category != "system" {
		t.Fatalf("expected single system help, got %+v", helpCommands)
	}

	skills := findCommand(service.GetCommands(), "skills")
	if skills == nil {
		t.Fatalf("missing skills command")
	}
	subNames := make([]string, 0, len(skills.Subcommands))
	for _, child := range skills.Subcommands {
		subNames = append(subNames, child.Name)
	}
	expected := []string{"list", "enable", "disable", "skill-help"}
	if !reflect.DeepEqual(subNames, expected) {
		t.Fatalf("unexpected skill subcommands: %v", subNames)
	}
	if len(service.GetConflicts()) != 0 {
		t.Fatalf("expected no conflicts, got %+v", service.GetConflicts())
	}
}

func TestServiceExposesOnlyRemoteCommandsInRemoteMode(t *testing.T) {
	service := CreateCommandService(sdk.AssistantConfig{"name": "test"}, CommandServiceOptions{IsRemoteMode: true})

	names := make([]string, 0, len(service.GetCommands()))
	for _, command := range service.GetCommands() {
		names = append(names, command.Name)
	}
	if !reflect.DeepEqual(names, []string{"exit", "diff", "apply"}) {
		t.Fatalf("unexpected remote commands: %v", names)
	}
	if len(service.GetConflicts()) != 0 {
		t.Fatalf("expected no conflicts, got %+v", service.GetConflicts())
	}
}

func TestServiceLookupsAreCaseInsensitive(t *testing.T) {
	service := createCommandService([]CommandLoader{
		&fakeLoader{source: CommandSourceBuiltin, commands: []SlashCommand{
			{Name: "help", Description: i18n.T("cmd.help", nil), Category: "system"},
			{Name: "language", Description: i18n.T("language.title", nil), Category: "system"},
		}},
	}, CommandLoadContext{Assistant: sdk.AssistantConfig{"name": "test"}})

	if found := service.Find("HELP"); found == nil || found.Name != "help" {
		t.Fatalf("expected case-insensitive find, got %+v", found)
	}
	matches := service.Matches("lang")
	foundLanguage := false
	for _, command := range matches {
		if command.Name == "language" {
			foundLanguage = true
		}
	}
	if !foundLanguage {
		t.Fatalf("expected language in matches, got %+v", matches)
	}
}
