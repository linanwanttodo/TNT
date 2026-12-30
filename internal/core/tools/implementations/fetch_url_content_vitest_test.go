// 读取 URL 内容实现测试：不截断、截断、多条目截断与错误传播。
// 来源：core/tools/implementations/fetchUrlContent.vitest.ts
package implementations

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func withURLContextItems(t *testing.T, fn func(ctx context.Context, query string, fetchFn core.FetchFunction) ([]core.ContextItem, error)) {
	t.Helper()
	original := getUrlContextItemsFn
	getUrlContextItemsFn = fn
	t.Cleanup(func() { getUrlContextItemsFn = original })
}

func TestFetchUrlContentImpl(t *testing.T) {
	longContent := strings.Repeat("a", defaultFetchURLCharLimit+1000)
	longContent1 := strings.Repeat("a", defaultFetchURLCharLimit+500)
	longContent2 := strings.Repeat("b", defaultFetchURLCharLimit+1000)

	t.Run("does not truncate content under character limit", func(t *testing.T) {
		shortContent := "This is a short content"
		withURLContextItems(t, func(context.Context, string, core.FetchFunction) ([]core.ContextItem, error) {
			return []core.ContextItem{{Name: "Test URL", Description: "Test URL description", Content: shortContent}}, nil
		})
		result, err := FetchUrlContentImpl(context.Background(), map[string]any{"url": "https://example.com"}, core.ToolExtras{})
		if err != nil {
			t.Fatal(err)
		}
		if len(result) != 1 || result[0].Content != shortContent {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("truncates content exceeding character limit", func(t *testing.T) {
		withURLContextItems(t, func(context.Context, string, core.FetchFunction) ([]core.ContextItem, error) {
			return []core.ContextItem{{Name: "Test URL", Description: "Test URL description", Content: longContent}}, nil
		})
		result, err := FetchUrlContentImpl(context.Background(), map[string]any{"url": "https://example.com"}, core.ToolExtras{})
		if err != nil {
			t.Fatal(err)
		}
		if len(result) != 2 {
			t.Fatalf("len = %d, want 2", len(result))
		}
		if len(result[0].Content) != defaultFetchURLCharLimit {
			t.Fatalf("content length = %d", len(result[0].Content))
		}
		if result[1].Name != "Truncation warning" {
			t.Fatalf("warning name = %q", result[1].Name)
		}
		if !strings.Contains(result[1].Content, "was truncated") || !strings.Contains(result[1].Content, "20000 character limit") {
			t.Fatalf("warning content = %q", result[1].Content)
		}
	})

	t.Run("adds truncation warning with multiple truncated items", func(t *testing.T) {
		withURLContextItems(t, func(context.Context, string, core.FetchFunction) ([]core.ContextItem, error) {
			return []core.ContextItem{
				{Name: "Test URL 1", Description: "Test URL description 1", Content: longContent1},
				{Name: "Test URL 2", Description: "Test URL description 2", Content: longContent2},
			}, nil
		})
		result, err := FetchUrlContentImpl(context.Background(), map[string]any{"url": "https://example.com"}, core.ToolExtras{})
		if err != nil {
			t.Fatal(err)
		}
		if len(result) != 3 {
			t.Fatalf("len = %d, want 3", len(result))
		}
		if len(result[0].Content) != defaultFetchURLCharLimit || len(result[1].Content) != defaultFetchURLCharLimit {
			t.Fatalf("truncated lengths = %d, %d", len(result[0].Content), len(result[1].Content))
		}
		if result[2].Name != "Truncation warning" {
			t.Fatalf("warning name = %q", result[2].Name)
		}
	})

	t.Run("propagates errors when URL fetch fails", func(t *testing.T) {
		errorMessage := "HTTP 404 Not Found"
		withURLContextItems(t, func(context.Context, string, core.FetchFunction) ([]core.ContextItem, error) {
			return nil, errors.New(errorMessage)
		})
		_, err := FetchUrlContentImpl(context.Background(), map[string]any{"url": "https://example.com/404"}, core.ToolExtras{})
		if err == nil || !strings.Contains(err.Error(), errorMessage) {
			t.Fatalf("err = %v, want contains %q", err, errorMessage)
		}
	})
}
