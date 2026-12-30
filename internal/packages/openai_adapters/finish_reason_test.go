// 本文件：停止原因映射与流式块构造测试（length 截断不能被改写成 stop）。
// 来源：packages/openai-adapters/src/finishReason.test.ts
package openai_adapters

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func TestFinishReasonFromProviderMapsTruncationToLength(t *testing.T) {
	for _, raw := range []string{"length", "max_tokens", "MAX_TOKENS"} {
		got := FinishReasonFromProvider(raw)
		if got == nil || *got != "length" {
			t.Fatalf("FinishReasonFromProvider(%q) = %v，期望 length", raw, got)
		}
	}
}

func TestFinishReasonFromProviderMapsToolsFiltersAndRefusesUnknown(t *testing.T) {
	cases := []struct {
		raw          string
		hasToolCalls bool
		want         string
	}{
		{"tool_use", false, "tool_calls"},
		{"tool-calls", false, "tool_calls"},
		{"content-filter", false, "content_filter"},
		{"SAFETY", false, "content_filter"},
		{"end_turn", false, "stop"},
		{"end_turn", true, "tool_calls"},
	}
	for _, tc := range cases {
		got := FinishReasonFromProvider(tc.raw, tc.hasToolCalls)
		if got == nil || *got != tc.want {
			t.Fatalf("FinishReasonFromProvider(%q, %v) = %v，期望 %s", tc.raw, tc.hasToolCalls, got, tc.want)
		}
	}
	if got := FinishReasonFromProvider(nil); got != nil {
		t.Fatalf("nil 输入应返回 nil，得到 %v", *got)
	}
	if got := FinishReasonFromProvider("something_new"); got != nil {
		t.Fatalf("未知原因应返回 nil，得到 %v", *got)
	}
}

func TestStreamingChunkBuildersLeaveFinishReasonNull(t *testing.T) {
	hi := "hi"
	chunk := ChatChunk(ChatChunkOptions{Content: &hi, Model: "m"})
	if chunk.Choices[0].FinishReason != nil {
		t.Fatalf("增量块的 finish_reason 应为 nil")
	}
	fromDelta := ChatChunkFromDelta(ChatChunkFromDeltaOptions{
		Delta: apis.ChatCompletionDelta{Role: "assistant", Content: &hi}, Model: "m",
	})
	if fromDelta.Choices[0].FinishReason != nil {
		t.Fatalf("delta 构造的完成原因应为 nil")
	}
	length := "length"
	withFinish := ChatChunk(ChatChunkOptions{Content: nil, Model: "m", FinishReason: &length})
	if withFinish.Choices[0].FinishReason == nil || *withFinish.Choices[0].FinishReason != "length" {
		t.Fatalf("显式 finish_reason 应保留 length")
	}
}

func TestConvertVercelStreamPartFinish(t *testing.T) {
	converted, err := ConvertVercelStreamPart(VercelStreamPart{
		Type:         "finish",
		FinishReason: "length",
		TotalUsage:   &VercelUsage{InputTokens: 10, OutputTokens: 5},
	}, VercelStreamConverterOptions{Model: "m"})
	if err != nil {
		t.Fatalf("转换失败：%v", err)
	}
	if converted == nil {
		t.Fatalf("finish 事件不应返回 nil")
	}
	if converted.Choices[0].FinishReason == nil || *converted.Choices[0].FinishReason != "length" {
		t.Fatalf("finish_reason = %v，期望 length", converted.Choices[0].FinishReason)
	}
	if converted.Usage == nil || converted.Usage.TotalTokens != 15 {
		t.Fatalf("usage.total_tokens = %v，期望 15", converted.Usage)
	}
}
