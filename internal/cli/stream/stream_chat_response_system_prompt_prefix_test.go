// 系统提示词前缀测试：变更作为历史内更新重述而不是重写 system 字段。
//
// 来源：extensions/cli/src/stream/streamChatResponse.systemPromptPrefix.test.ts
package stream_test

import (
	"strings"
	"testing"

	stream "github.com/linanwanttodo/TNT/internal/core/stream"
)

func TestSystemPromptPrefixKeepsOriginalAndRestatesChange(t *testing.T) {
	state := stream.SystemPromptSeriesState("prefix-test", "")
	supports := true
	first := stream.AdvanceSystemPrompt(stream.AdvanceSystemPromptInput{
		State:                   state,
		Next:                    "prompt v1",
		ModelName:               "test-model",
		SupportsInHistoryUpdate: &supports,
	})
	if first.SystemMessage != "prompt v1" {
		t.Fatalf("first system = %q", first.SystemMessage)
	}
	historyLength := 1
	second := stream.AdvanceSystemPrompt(stream.AdvanceSystemPromptInput{
		State:                   state,
		Next:                    "prompt v2",
		ModelName:               "test-model",
		SupportsInHistoryUpdate: &supports,
		HistoryLength:           &historyLength,
	})
	if second.SystemMessage != "prompt v1" {
		t.Fatalf("second system = %q, want original prefix", second.SystemMessage)
	}
	if len(state.Updates) != 1 || state.Updates[0] != "prompt v2" {
		t.Fatalf("updates = %#v", state.Updates)
	}
	third := stream.AdvanceSystemPrompt(stream.AdvanceSystemPromptInput{
		State:                   state,
		Next:                    "prompt v2",
		ModelName:               "test-model",
		SupportsInHistoryUpdate: &supports,
		HistoryLength:           &historyLength,
	})
	if third.SystemMessage != "prompt v1" || len(state.Updates) != 1 {
		t.Fatalf("third = %#v updates = %#v", third, state.Updates)
	}
}

func TestSystemPromptPrefixReportsForcedUnsupportedDialect(t *testing.T) {
	state := stream.SystemPromptSeriesState("dialect-test", "")
	supports := true
	stream.AdvanceSystemPrompt(stream.AdvanceSystemPromptInput{
		State:                   state,
		Next:                    "prompt v1",
		ModelName:               "test-model",
		SupportsInHistoryUpdate: &supports,
	})
	historyLength := 1
	advanced := stream.AdvanceSystemPrompt(stream.AdvanceSystemPromptInput{
		State:                   state,
		Next:                    "prompt v2",
		ModelName:               "test-model",
		SupportsInHistoryUpdate: &supports,
		CarriesInHistory:        false,
		HistoryLength:           &historyLength,
	})
	found := false
	for _, warning := range advanced.Warnings {
		if strings.Contains(warning, "may be dropped by the provider") {
			found = true
		}
	}
	if !found {
		t.Fatalf("warnings = %#v", advanced.Warnings)
	}
}
