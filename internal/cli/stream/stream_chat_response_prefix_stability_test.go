// 前缀稳定性测试：无用户动作时系统字段与工具哈希保持稳定，历史内更新不移动位置。
//
// 来源：extensions/cli/src/stream/streamChatResponse.prefixStability.test.ts
package stream_test

import (
	"testing"

	stream "github.com/linanwanttodo/TNT/internal/core/stream"
)

func TestPrefixStabilityKeepsSerializedSystemHash(t *testing.T) {
	state := stream.SystemPromptSeriesState("stability-test", "")
	supports := true
	first := stream.AdvanceSystemPrompt(stream.AdvanceSystemPromptInput{
		State:                   state,
		Next:                    "BASE",
		ModelName:               "test-model",
		SupportsInHistoryUpdate: &supports,
	})
	historyLength := 1
	second := stream.AdvanceSystemPrompt(stream.AdvanceSystemPromptInput{
		State:                   state,
		Next:                    "BASE",
		ModelName:               "test-model",
		SupportsInHistoryUpdate: &supports,
		HistoryLength:           &historyLength,
	})
	if first.SystemMessage != second.SystemMessage {
		t.Fatalf("system changed: %q vs %q", first.SystemMessage, second.SystemMessage)
	}
	if len(state.Updates) != 0 {
		t.Fatalf("unexpected updates: %#v", state.Updates)
	}
}

func TestPrefixStabilityKeepsInHistoryDeltaAtProducedPosition(t *testing.T) {
	state := stream.SystemPromptSeriesState("stability-update-test", "")
	supports := true
	stream.AdvanceSystemPrompt(stream.AdvanceSystemPromptInput{
		State:                   state,
		Next:                    "BASE\nRULE v1",
		ModelName:               "test-model",
		SupportsInHistoryUpdate: &supports,
	})
	anchor := 1
	stream.AdvanceSystemPrompt(stream.AdvanceSystemPromptInput{
		State:                   state,
		Next:                    "BASE\nRULE v2",
		ModelName:               "test-model",
		SupportsInHistoryUpdate: &supports,
		HistoryLength:           &anchor,
	})
	if len(state.Updates) != 1 || state.UpdateAnchors[0] != 1 {
		t.Fatalf("updates = %#v anchors = %#v", state.Updates, state.UpdateAnchors)
	}
	later := 3
	stream.AdvanceSystemPrompt(stream.AdvanceSystemPromptInput{
		State:                   state,
		Next:                    "BASE\nRULE v2",
		ModelName:               "test-model",
		SupportsInHistoryUpdate: &supports,
		HistoryLength:           &later,
	})
	if len(state.Updates) != 1 || state.UpdateAnchors[0] != 1 {
		t.Fatalf("update moved: anchors = %#v", state.UpdateAnchors)
	}
}
