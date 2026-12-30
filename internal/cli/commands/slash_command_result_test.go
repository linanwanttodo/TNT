// 斜杠命令结果分类测试。
//
// 来源：extensions/cli/src/commands/slashCommandResult.test.ts
package commands

import (
	"reflect"
	"testing"
)

func stringPointer(value string) *string { return &value }

func TestClassifySlashResultSendsPromptText(t *testing.T) {
	got := ClassifySlashResult(SlashCommandResult{NewInput: stringPointer("Load the skill named review")})
	want := SlashOutcome{Kind: "prompt", Prompt: "Load the skill named review"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestClassifySlashResultPrintsListingOutput(t *testing.T) {
	got := ClassifySlashResult(SlashCommandResult{Output: stringPointer("Available subagents:\n- dev")})
	want := SlashOutcome{Kind: "print", Output: "Available subagents:\n- dev"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestClassifySlashResultTreatsDiffContentAsPrintedOutput(t *testing.T) {
	got := ClassifySlashResult(SlashCommandResult{DiffContent: stringPointer("diff --git a b")})
	want := SlashOutcome{Kind: "print", Output: "diff --git a b"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestClassifySlashResultLifecycleOutranksTextResults(t *testing.T) {
	out := stringPointer("bye")
	cases := []struct {
		name   string
		result SlashCommandResult
		want   SlashOutcome
	}{
		{name: "exit", result: SlashCommandResult{Exit: true, Output: out}, want: SlashOutcome{Kind: "exit"}},
		{name: "clear", result: SlashCommandResult{Clear: true, Output: stringPointer("cleared")}, want: SlashOutcome{Kind: "clear"}},
		{name: "compact", result: SlashCommandResult{Compact: true, Output: stringPointer("compacting")}, want: SlashOutcome{Kind: "compact"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ClassifySlashResult(tc.result); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestClassifySlashResultPrefersPromptOverPrintedOutput(t *testing.T) {
	got := ClassifySlashResult(SlashCommandResult{
		NewInput: stringPointer("forwarded text"),
		Output:   stringPointer("shown text"),
	})
	want := SlashOutcome{Kind: "prompt", Prompt: "forwarded text"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestClassifySlashResultReportsPickerCommandAsUnsupported(t *testing.T) {
	// /model、/sessions、/mcp 只带选择器标志、不带文本；空 output 也不打印。
	cases := []SlashCommandResult{
		{},
		{Output: stringPointer("")},
	}
	for _, result := range cases {
		if got := ClassifySlashResult(result); got.Kind != "unsupported" {
			t.Fatalf("got %#v, want unsupported", got)
		}
	}
}
