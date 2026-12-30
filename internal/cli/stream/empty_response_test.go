// 空回复分类与提示文案测试。
//
// 来源：extensions/cli/src/stream/emptyResponse.test.ts
package stream

import (
	"strings"
	"testing"

	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
)

func strPtr(value string) *string { return &value }

func TestClassifyEmptyResponse(t *testing.T) {
	t.Run("treats a reply with text or tool calls as not empty", func(t *testing.T) {
		if got := corestream.ClassifyEmptyResponse("hello", "", 0, strPtr("stop")); got.Kind != "not_empty" {
			t.Fatalf("got %+v, want not_empty", got)
		}
		if got := corestream.ClassifyEmptyResponse("", "", 1, strPtr("stop")); got.Kind != "not_empty" {
			t.Fatalf("got %+v, want not_empty", got)
		}
	})

	t.Run("leaves max-tokens truncation to the length recovery layer", func(t *testing.T) {
		for _, finishReason := range []string{"length", "max_tokens", "max_output_tokens"} {
			got := corestream.ClassifyEmptyResponse("", "", 0, strPtr(finishReason))
			if got.Kind != "not_empty" {
				t.Fatalf("finishReason %q: got %+v, want not_empty", finishReason, got)
			}
		}
	})

	t.Run("recognizes a content filter and refuses to retry it", func(t *testing.T) {
		for _, finishReason := range []string{"content_filter", "content-filter", "refusal", "safety"} {
			got := corestream.ClassifyEmptyResponse("", "", 0, strPtr(finishReason))
			want := corestream.EmptyResponseClassification{Kind: "content_filter", Retryable: false}
			if got != want {
				t.Fatalf("finishReason %q: got %+v, want %+v", finishReason, got, want)
			}
		}
	})

	t.Run("recognizes a reply that only produced reasoning", func(t *testing.T) {
		got := corestream.ClassifyEmptyResponse("   ", "thinking...", 0, strPtr("stop"))
		want := corestream.EmptyResponseClassification{Kind: "reasoning_only", Retryable: true}
		if got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("recognizes a tool call the provider announced but never delivered", func(t *testing.T) {
		got := corestream.ClassifyEmptyResponse("", "", 0, strPtr("tool_calls"))
		want := corestream.EmptyResponseClassification{Kind: "tool_blocked", Retryable: true}
		if got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("treats a clean stop with nothing in it as a transient empty reply", func(t *testing.T) {
		got := corestream.ClassifyEmptyResponse("", "", 0, strPtr("stop"))
		want := corestream.EmptyResponseClassification{Kind: "transient_empty", Retryable: true}
		if got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("treats a stream with no finish reason as a transient empty reply", func(t *testing.T) {
		got := corestream.ClassifyEmptyResponse("", "", 0, nil)
		want := corestream.EmptyResponseClassification{Kind: "transient_empty", Retryable: true}
		if got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("reports an explicit unknown finish reason as unrecoverable", func(t *testing.T) {
		got := corestream.ClassifyEmptyResponse("", "", 0, strPtr("mystery"))
		want := corestream.EmptyResponseClassification{Kind: "unknown_finish", Retryable: false}
		if got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})
}

func TestEmptyResponseGuidance(t *testing.T) {
	t.Run("nudges reasoning-only and blocked-tool replies and nothing else", func(t *testing.T) {
		reasoning := corestream.EmptyResponseNudge(corestream.EmptyResponseReasoningOnly)
		if reasoning == nil || *reasoning != corestream.ReasoningOnlyNudge {
			t.Fatalf("reasoning_only nudge = %v, want REASONING_ONLY_NUDGE", reasoning)
		}
		blocked := corestream.EmptyResponseNudge(corestream.EmptyResponseToolBlocked)
		if blocked == nil || *blocked != corestream.ToolBlockedNudge {
			t.Fatalf("tool_blocked nudge = %v, want TOOL_BLOCKED_NUDGE", blocked)
		}
		if got := corestream.EmptyResponseNudge(corestream.EmptyResponseTransientEmpty); got != nil {
			t.Fatalf("transient_empty nudge = %v, want nil", got)
		}
		if got := corestream.EmptyResponseNudge(corestream.EmptyResponseContentFilter); got != nil {
			t.Fatalf("content_filter nudge = %v, want nil", got)
		}
	})

	t.Run("names the cause in the retry notice", func(t *testing.T) {
		first := corestream.EmptyResponseRetryNotice(corestream.EmptyResponseReasoningOnly, 1, corestream.MaxEmptyResponseRetries)
		if !strings.Contains(first, "only reasoning") {
			t.Fatalf("notice = %q, want it to name only reasoning", first)
		}
		second := corestream.EmptyResponseRetryNotice(corestream.EmptyResponseTransientEmpty, 2, corestream.MaxEmptyResponseRetries)
		if !strings.Contains(second, "2/2") {
			t.Fatalf("notice = %q, want 2/2", second)
		}
	})

	t.Run("gives every terminal kind a distinct user-facing notice", func(t *testing.T) {
		kinds := []corestream.EmptyResponseKind{
			corestream.EmptyResponseContentFilter,
			corestream.EmptyResponseReasoningOnly,
			corestream.EmptyResponseToolBlocked,
			corestream.EmptyResponseTransientEmpty,
			corestream.EmptyResponseUnknownFinish,
		}
		seen := map[string]bool{}
		for _, kind := range kinds {
			notice := corestream.EmptyResponseTerminalNotice(kind)
			if len(notice) == 0 {
				t.Fatalf("kind %q has an empty notice", kind)
			}
			if seen[notice] {
				t.Fatalf("kind %q repeats a notice", kind)
			}
			seen[notice] = true
		}
	})
}
