// 规则块转斜杠命令测试（对应 core/commands/slash/ruleBlockSlashCommand.vitest.ts）。
//
// 来源：core/commands/slash/ruleBlockSlashCommand.vitest.ts
package slash

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func ruleWith(meta core.RuleMetadata, rule string) core.RuleWithSource {
	meta.Source = "rules-block"
	return core.RuleWithSource{RuleMetadata: meta, Rule: rule}
}

func TestConvertRuleBlockWithAllProperties(t *testing.T) {
	rule := ruleWith(core.RuleMetadata{
		Name:        "Code Review",
		Description: "Performs a code review",
		Source:      "rules-block",
		SourceFile:  "file:///path/to/rules.yaml",
	}, "Review this code for best practices")
	result := ConvertRuleBlockToSlashCommand(rule)
	want := core.SlashCommandWithSource{
		SlashCommandDescription: core.SlashCommandDescription{
			Name:        "Code Review",
			Description: "Performs a code review",
			Prompt:      "Review this code for best practices",
		},
		Source:     "invokable-rule",
		SourceFile: "file:///path/to/rules.yaml",
	}
	if !reflect.DeepEqual(result, want) {
		t.Fatalf("result = %+v, want %+v", result, want)
	}
}

func TestConvertRuleBlockWithoutName(t *testing.T) {
	rule := ruleWith(core.RuleMetadata{}, "Review this code")
	result := ConvertRuleBlockToSlashCommand(rule)
	if result.Name != "Review this code" {
		t.Fatalf("name = %q", result.Name)
	}
	if result.Prompt != "Review this code" {
		t.Fatalf("prompt = %q", result.Prompt)
	}
}

func TestConvertRuleBlockTruncatesLongRuleName(t *testing.T) {
	ruleText := "This is a very long rule text that should be truncated"
	rule := ruleWith(core.RuleMetadata{}, ruleText)
	result := ConvertRuleBlockToSlashCommand(rule)
	if result.Name != "This is a very long ..." {
		t.Fatalf("name = %q", result.Name)
	}
	if result.Prompt != ruleText {
		t.Fatalf("prompt = %q", result.Prompt)
	}
}

func TestConvertRuleBlockWithoutDescription(t *testing.T) {
	rule := ruleWith(core.RuleMetadata{Name: "Test Rule"}, "Test rule content")
	result := ConvertRuleBlockToSlashCommand(rule)
	if result.Description != "" {
		t.Fatalf("description = %q, want empty", result.Description)
	}
}

func TestConvertRuleBlockUsesRuleTextAsPrompt(t *testing.T) {
	rule := ruleWith(core.RuleMetadata{Name: "Explain Code"}, "Explain what this code does in simple terms")
	result := ConvertRuleBlockToSlashCommand(rule)
	if result.Prompt != "Explain what this code does in simple terms" {
		t.Fatalf("prompt = %q", result.Prompt)
	}
}

func TestConvertRuleBlockAlwaysSetsSource(t *testing.T) {
	rule := ruleWith(core.RuleMetadata{Name: "Test", Source: "default-chat"}, "Test")
	result := ConvertRuleBlockToSlashCommand(rule)
	if result.Source != "invokable-rule" {
		t.Fatalf("source = %q", result.Source)
	}
}
