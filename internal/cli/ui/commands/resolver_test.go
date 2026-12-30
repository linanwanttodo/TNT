// 命令解析器测试：首个来源获胜、大小写不敏感保留首个拼写、记录全部落败者、
// 不冲突时保持加载顺序。
//
// 来源：extensions/cli/src/ui/commands/resolver.test.ts
package commands

import (
	"reflect"
	"testing"
)

func testCommand(name, category string) SlashCommand {
	return SlashCommand{Name: name, Description: name + " from " + category, Category: category}
}

func TestResolveCommandsKeepsFirstSourceAndReportsConflicts(t *testing.T) {
	sets := []LoadedCommandSet{
		{Source: CommandSourceBuiltin, Commands: []SlashCommand{testCommand("help", "system")}},
		{Source: CommandSourcePlugin, Commands: []SlashCommand{
			testCommand("help", "assistant"),
			testCommand("sample:review", "assistant"),
		}},
	}

	resolved := ResolveCommands(sets)

	names := make([]string, 0, len(resolved.Commands))
	for _, entry := range resolved.Commands {
		names = append(names, entry.Name)
	}
	if !reflect.DeepEqual(names, []string{"help", "sample:review"}) {
		t.Fatalf("unexpected command names: %v", names)
	}
	if resolved.Commands[0].Category != "system" {
		t.Fatalf("expected system category, got %q", resolved.Commands[0].Category)
	}
	if len(resolved.Conflicts) != 1 {
		t.Fatalf("expected 1 conflict, got %d", len(resolved.Conflicts))
	}
	conflict := resolved.Conflicts[0]
	if conflict.Name != "help" {
		t.Fatalf("expected conflict name help, got %q", conflict.Name)
	}
	if conflict.Winner != CommandSourceBuiltin {
		t.Fatalf("expected builtin winner, got %q", conflict.Winner)
	}
	if len(conflict.Losers) != 1 || conflict.Losers[0].Source != CommandSourcePlugin {
		t.Fatalf("unexpected losers: %+v", conflict.Losers)
	}
}

func TestResolveCommandsCaseInsensitiveKeepsFirstSpelling(t *testing.T) {
	sets := []LoadedCommandSet{
		{Source: CommandSourceBuiltin, Commands: []SlashCommand{testCommand("Review", "system")}},
		{Source: CommandSourceSkill, Commands: []SlashCommand{testCommand("review", "assistant")}},
	}

	resolved := ResolveCommands(sets)

	if len(resolved.Commands) != 1 || resolved.Commands[0].Name != "Review" {
		t.Fatalf("expected Review command, got %+v", resolved.Commands)
	}
	if len(resolved.Conflicts) != 1 {
		t.Fatalf("expected 1 conflict, got %d", len(resolved.Conflicts))
	}
}

func TestResolveCommandsReportsEveryLoser(t *testing.T) {
	sets := []LoadedCommandSet{
		{Source: CommandSourcePrompt, Commands: []SlashCommand{testCommand("shared", "assistant")}},
		{Source: CommandSourceSkill, Commands: []SlashCommand{testCommand("shared", "assistant")}},
		{Source: CommandSourcePlugin, Commands: []SlashCommand{testCommand("shared", "assistant")}},
	}

	resolved := ResolveCommands(sets)

	if len(resolved.Commands) != 1 {
		t.Fatalf("expected 1 command, got %d", len(resolved.Commands))
	}
	if resolved.Conflicts[0].Winner != CommandSourcePrompt {
		t.Fatalf("expected prompt winner, got %q", resolved.Conflicts[0].Winner)
	}
	losers := make([]CommandSource, 0, len(resolved.Conflicts[0].Losers))
	for _, loser := range resolved.Conflicts[0].Losers {
		losers = append(losers, loser.Source)
	}
	if !reflect.DeepEqual(losers, []CommandSource{CommandSourceSkill, CommandSourcePlugin}) {
		t.Fatalf("unexpected losers: %v", losers)
	}
}

func TestResolveCommandsPreservesLoaderOrder(t *testing.T) {
	sets := []LoadedCommandSet{
		{Source: CommandSourceBuiltin, Commands: []SlashCommand{
			testCommand("a", "system"),
			testCommand("b", "system"),
		}},
		{Source: CommandSourceSkill, Commands: []SlashCommand{testCommand("c", "assistant")}},
	}

	resolved := ResolveCommands(sets)

	names := make([]string, 0, len(resolved.Commands))
	for _, entry := range resolved.Commands {
		names = append(names, entry.Name)
	}
	if !reflect.DeepEqual(names, []string{"a", "b", "c"}) {
		t.Fatalf("unexpected command names: %v", names)
	}
	if len(resolved.Conflicts) != 0 {
		t.Fatalf("expected no conflicts, got %d", len(resolved.Conflicts))
	}
}
