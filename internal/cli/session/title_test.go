// 会话标题生成的 parity 测试：描述器命中、已有标题保留、失败回退首条用户提示与截断。
// 来源：extensions/cli/src/session/title.test.ts
package session

import (
	"context"
	"errors"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

type stubTitleLlm struct{ apis.BaseLlmApi }

func makeTitleSession(history []core.ChatHistoryItem, title string) *core.Session {
	return &core.Session{SessionID: "t", Title: title, History: history}
}

func TestSessionTitles(t *testing.T) {
	origDescribe := DescribeWithBaseLlmAPI
	origUpdate := UpdateSessionTitleForTitle
	t.Cleanup(func() {
		DescribeWithBaseLlmAPI = origDescribe
		UpdateSessionTitleForTitle = origUpdate
	})

	ctx := context.Background()

	t.Run("uses the describer for an untitled session", func(t *testing.T) {
		calls := 0
		DescribeWithBaseLlmAPI = func(context.Context, apis.BaseLlmApi, schemas.ModelConfig, string) (string, error) {
			calls++
			return "Auth flow map", nil
		}
		title := GenerateSessionTitle(ctx, "reply", &stubTitleLlm{}, struct{}{}, "Untitled Session", nil)
		if title == nil || *title != "Auth flow map" {
			t.Fatalf("title = %v, want Auth flow map", title)
		}
		if calls != 1 {
			t.Fatalf("describer calls = %d, want 1", calls)
		}
	})

	t.Run("keeps a title the user already has", func(t *testing.T) {
		calls := 0
		DescribeWithBaseLlmAPI = func(context.Context, apis.BaseLlmApi, schemas.ModelConfig, string) (string, error) {
			calls++
			return "should not be used", nil
		}
		title := GenerateSessionTitle(ctx, "reply", &stubTitleLlm{}, struct{}{}, "Existing", nil)
		if title != nil {
			t.Fatalf("title = %q, want nil", *title)
		}
		if calls != 0 {
			t.Fatalf("describer calls = %d, want 0", calls)
		}
	})

	t.Run("falls back to the first prompt when the describer fails", func(t *testing.T) {
		DescribeWithBaseLlmAPI = func(context.Context, apis.BaseLlmApi, schemas.ModelConfig, string) (string, error) {
			return "", errors.New("rate limited")
		}
		var updated string
		UpdateSessionTitleForTitle = func(title string) { updated = title }
		session := makeTitleSession([]core.ChatHistoryItem{{
			Message: core.ChatMessage{
				Role:    "user",
				Content: "<system-reminder>notes</system-reminder>\n\nfix the login bug",
			},
			ContextItems: []core.ContextItemWithID{},
		}}, "Untitled Session")

		title := TitleSessionIfUntitled(ctx, TitleSessionOptions{
			Session:           session,
			AssistantResponse: "reply",
			LlmAPI:            &stubTitleLlm{},
			Model:             struct{}{},
		})

		if title == nil || *title != "fix the login bug" {
			t.Fatalf("title = %v, want fix the login bug", title)
		}
		if updated != "fix the login bug" {
			t.Fatalf("updateSessionTitle(%q), want fix the login bug", updated)
		}
	})

	t.Run("reads the first user text without hook notes and skips hidden items", func(t *testing.T) {
		got := FirstUserText([]core.ChatHistoryItem{
			{Message: core.ChatMessage{Role: "system", Content: "sys"}},
			{Message: core.ChatMessage{Role: "user", Content: "hidden prompt"}, Hidden: true},
			{Message: core.ChatMessage{Role: "user", Content: "do it"}},
		})
		if got == nil || *got != "do it" {
			t.Fatalf("FirstUserText = %v, want do it", got)
		}
	})

	t.Run("truncates a long fallback to a single line", func(t *testing.T) {
		DescribeWithBaseLlmAPI = func(context.Context, apis.BaseLlmApi, schemas.ModelConfig, string) (string, error) {
			return "", errors.New("rate limited")
		}
		var updated string
		UpdateSessionTitleForTitle = func(title string) { updated = title }
		session := makeTitleSession([]core.ChatHistoryItem{{
			Message: core.ChatMessage{
				Role:    "user",
				Content: "please investigate the flaky e2e test that fails on the first run and passes on the second",
			},
			ContextItems: []core.ContextItemWithID{},
		}}, "Untitled Session")

		title := TitleSessionIfUntitled(ctx, TitleSessionOptions{
			Session:           session,
			AssistantResponse: "reply",
			LlmAPI:            &stubTitleLlm{},
			Model:             struct{}{},
		})

		want := "please investigate the flaky e2e test that fails on the f..."
		if title == nil || *title != want {
			t.Fatalf("title = %v, want %q", title, want)
		}
		if updated != want {
			t.Fatalf("updateSessionTitle(%q), want %q", updated, want)
		}
	})
}
