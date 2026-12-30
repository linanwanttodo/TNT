// 文件用途：advisorReview 的等价测试（JSON 合约解析、去重、超时与失败兜底）。
// 来源：core/advisor/advisorReview.vitest.ts
package advisor

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
)

var reviewHistory = []core.ChatHistoryItem{histItem("user", "Make the build pass")}

type fakeLlm struct {
	calls   []AdvisorChatRequest
	answer  func(ctx context.Context, request AdvisorChatRequest) (any, error)
	onCall  func(ctx context.Context, signal *context.Context)
	hasSeen bool
}

func (f *fakeLlm) ChatCompletionNonStream(ctx context.Context, request AdvisorChatRequest) (any, error) {
	f.calls = append(f.calls, request)
	if f.answer != nil {
		return f.answer(ctx, request)
	}
	return nil, nil
}

func textAnswer(content string) *fakeLlm {
	return &fakeLlm{answer: func(context.Context, AdvisorChatRequest) (any, error) {
		return map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": content}}}}, nil
	}}
}

func TestRunAdvisorReviewReturnsNotes(t *testing.T) {
	content, _ := json.Marshal(map[string]any{"notes": []map[string]string{{"severity": "concern", "note": "The Linux path was never run."}}})
	llm := textAnswer(string(content))
	result := RunAdvisorReview(context.Background(), AdvisorReviewInput{LlmAPI: llm, Model: "reviewer-1", History: reviewHistory, Task: "Make the build pass"})
	if result.Reason != "" {
		t.Fatalf("unexpected reason %q", result.Reason)
	}
	if len(result.Notes) != 1 || result.Notes[0].Severity != "concern" || result.Notes[0].Note != "The Linux path was never run." {
		t.Fatalf("notes = %+v", result.Notes)
	}
	if !strings.Contains(result.Text, `<advisory severity="concern"`) || !strings.Contains(result.Text, "The Linux path was never run.") {
		t.Fatalf("text = %q", result.Text)
	}
	if len(llm.calls) != 1 {
		t.Fatalf("calls = %d", len(llm.calls))
	}
	req := llm.calls[0]
	if req.Model != "reviewer-1" || len(req.Messages) != 2 || req.Messages[0].Role != "system" || !strings.Contains(req.Messages[1].Content, "Make the build pass") {
		t.Fatalf("request = %+v", req)
	}
}

func TestRunAdvisorReviewParedCases(t *testing.T) {
	cases := []struct {
		name       string
		content    string
		delivered  []AdvisorNote
		wantNotes  []AdvisorNote
		wantReason string
	}{
		{
			name:      "reads the answer wrapped in prose",
			content:   "Here is my review:\n{\"notes\":[{\"severity\":\"nit\",\"note\":\"Rename the helper.\"}]}\nDone.",
			wantNotes: []AdvisorNote{{Severity: "nit", Note: "Rename the helper."}},
		},
		{
			name:      "coerces an unknown severity to nit",
			content:   `{"notes":[{"severity":"critical","note":"The lock is unlocked twice."}]}`,
			wantNotes: []AdvisorNote{{Severity: "nit", Note: "The lock is unlocked twice."}},
		},
		{
			name:       "drops a note already delivered",
			content:    `{"notes":[{"severity":"nit","note":"The lock is unlocked twice."}]}`,
			delivered:  []AdvisorNote{{Severity: "blocker", Note: "The lock is unlocked twice."}},
			wantReason: "nothingToSay",
		},
		{
			name:       "treats an empty review as a valid answer",
			content:    `{"notes":[]}`,
			wantReason: "nothingToSay",
		},
		{
			name:       "fails open when the answer is outside the contract",
			content:    "not json at all",
			wantReason: "noUsableAnswer",
		},
		{
			name:       "fails open when notes is not an array",
			content:    `{"notes":"none"}`,
			wantReason: "noUsableAnswer",
		},
		{
			name:       "fails open when notes is missing",
			content:    `{}`,
			wantReason: "noUsableAnswer",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := RunAdvisorReview(context.Background(), AdvisorReviewInput{
				LlmAPI: textAnswer(tc.content), Model: "reviewer-1", History: reviewHistory, Delivered: tc.delivered,
			})
			if result.Reason != tc.wantReason {
				t.Fatalf("reason = %q, want %q", result.Reason, tc.wantReason)
			}
			if len(result.Notes) != len(tc.wantNotes) {
				t.Fatalf("notes = %+v, want %+v", result.Notes, tc.wantNotes)
			}
			for i := range tc.wantNotes {
				if result.Notes[i] != tc.wantNotes[i] {
					t.Fatalf("note %d = %+v, want %+v", i, result.Notes[i], tc.wantNotes[i])
				}
			}
		})
	}
}

func TestRunAdvisorReviewFailsOpen(t *testing.T) {
	t.Run("when the reviewer call rejects", func(t *testing.T) {
		llm := &fakeLlm{answer: func(context.Context, AdvisorChatRequest) (any, error) { return nil, errors.New("502") }}
		result := RunAdvisorReview(context.Background(), AdvisorReviewInput{LlmAPI: llm, Model: "reviewer-1", History: reviewHistory})
		if result.Reason != "unavailable" || result.Text != "" {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("when the reviewer returns no message content", func(t *testing.T) {
		llm := &fakeLlm{answer: func(context.Context, AdvisorChatRequest) (any, error) {
			return map[string]any{"choices": []any{}}, nil
		}}
		result := RunAdvisorReview(context.Background(), AdvisorReviewInput{LlmAPI: llm, Model: "reviewer-1", History: reviewHistory})
		if result.Reason != "noUsableAnswer" {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("when there is no model", func(t *testing.T) {
		llm := &fakeLlm{}
		result := RunAdvisorReview(context.Background(), AdvisorReviewInput{LlmAPI: llm, Model: "", History: reviewHistory})
		if result.Reason != "noModel" || len(llm.calls) != 0 {
			t.Fatalf("result = %+v, calls = %d", result, len(llm.calls))
		}
	})
}

func TestRunAdvisorReviewTimeout(t *testing.T) {
	llm := &fakeLlm{answer: func(ctx context.Context, _ AdvisorChatRequest) (any, error) {
		select {
		case <-ctx.Done():
			return nil, errors.New("aborted")
		case <-time.After(5 * time.Second):
			return nil, nil
		}
	}}
	started := time.Now()
	result := RunAdvisorReview(context.Background(), AdvisorReviewInput{LlmAPI: llm, Model: "reviewer-1", History: reviewHistory, TimeoutMs: 25})
	if result.Reason != "unavailable" {
		t.Fatalf("reason = %q", result.Reason)
	}
	if time.Since(started) > 2*time.Second {
		t.Fatalf("review did not respect its timeout: %v", time.Since(started))
	}
}

func TestRunAdvisorReviewHonoursCallerSignal(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var seenCtx context.Context
	llm := &fakeLlm{answer: func(reviewCtx context.Context, _ AdvisorChatRequest) (any, error) {
		seenCtx = reviewCtx
		cancel()
		return nil, errors.New("aborted")
	}}
	result := RunAdvisorReview(ctx, AdvisorReviewInput{LlmAPI: llm, Model: "reviewer-1", History: reviewHistory, TimeoutMs: 60_000})
	if seenCtx == nil || seenCtx.Err() == nil {
		t.Fatalf("expected the review context to be aborted")
	}
	if result.Reason != "unavailable" {
		t.Fatalf("reason = %q", result.Reason)
	}
}
