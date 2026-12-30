// slashCommandParser 的单元测试，逐条对应 TS 的 slashCommandParser.test.ts。
//
// 来源：extensions/cli/src/ui/slashCommandParser.test.ts
package ui

import "testing"

var testSlashCommands = []SlashCommand{
	{Name: "help", Description: "Show help", Category: "system"},
	{Name: "model", Description: "Pick a model", Category: "system"},
	{
		Name:        "language",
		Description: "Set language",
		Category:    "system",
		Subcommands: []SlashCommand{
			{Name: "en", Description: "English"},
			{Name: "zh-CN", Description: "简体中文"},
		},
	},
	{
		Name:        "config",
		Description: "Configuration",
		Category:    "system",
		Subcommands: []SlashCommand{
			{Name: "theme", Description: "Theme"},
			{Name: "keybindings", Description: "Keys"},
		},
	},
}

func slashLevelNames(level []SlashCommand) []string {
	out := make([]string, 0, len(level))
	for _, command := range level {
		out = append(out, command.Name)
	}
	return out
}

func TestParseSlashInputRootLevel(t *testing.T) {
	bare := ParseSlashInput("/", 1, testSlashCommands)
	if !bare.Active || bare.Filter != "" || len(bare.Level) != len(testSlashCommands) {
		t.Fatalf("bare = %+v", bare)
	}
	partial := ParseSlashInput("/he", 3, testSlashCommands)
	if partial.Filter != "he" || len(partial.Level) != len(testSlashCommands) {
		t.Fatalf("partial = %+v", partial)
	}
}

func TestParseSlashInputDescendsIntoChildren(t *testing.T) {
	parsed := ParseSlashInput("/language ", 10, testSlashCommands)
	if !parsed.Active || len(parsed.Path) != 1 || parsed.Path[0] != "language" || parsed.Filter != "" {
		t.Fatalf("parsed = %+v", parsed)
	}
	names := slashLevelNames(parsed.Level)
	if len(names) != 2 || names[0] != "en" || names[1] != "zh-CN" {
		t.Fatalf("level names = %v", names)
	}
}

func TestParseSlashInputFiltersChildren(t *testing.T) {
	parsed := ParseSlashInput("/language z", 11, testSlashCommands)
	if len(parsed.Path) != 1 || parsed.Path[0] != "language" || parsed.Filter != "z" {
		t.Fatalf("parsed = %+v", parsed)
	}
	found := false
	for _, name := range slashLevelNames(parsed.Level) {
		if name == "zh-CN" {
			found = true
		}
	}
	if !found {
		t.Fatalf("zh-CN missing from %v", slashLevelNames(parsed.Level))
	}
}

func TestParseSlashInputClosesInsideLeaf(t *testing.T) {
	if ParseSlashInput("/model gpt-4", 12, testSlashCommands).Active {
		t.Fatal("args must close palette")
	}
	if ParseSlashInput("/model ", 7, testSlashCommands).Active {
		t.Fatal("trailing space after leaf must close palette")
	}
}

func TestParseSlashInputClosesAfterCompletedChild(t *testing.T) {
	if ParseSlashInput("/language zh-CN extra", 21, testSlashCommands).Active {
		t.Fatal("extra args after completed child must close palette")
	}
}

func TestParseSlashInputInactiveCases(t *testing.T) {
	if ParseSlashInput("hello", 5, testSlashCommands).Active {
		t.Fatal("ordinary text must be inactive")
	}
	if ParseSlashInput(" /help", 0, testSlashCommands).Active {
		t.Fatal("caret left of slash must be inactive")
	}
}
