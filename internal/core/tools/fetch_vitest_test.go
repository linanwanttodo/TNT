// Fetch 工具行为测试：内容拼接、错误文案、分页缓存与 URL 守卫。
//
// 来源：core/tools/fetch.vitest.ts
package tools

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

type fetchImplRecorder struct {
	calls int
	args  map[string]any
	fetch FetchFunc
	run   func(args map[string]any) ([]core.ContextItem, error)
}

func withFetchImpl(t *testing.T, recorder *fetchImplRecorder) {
	t.Helper()
	previous := FetchURLContentImpl
	FetchURLContentImpl = func(_ context.Context, args map[string]any, fetch FetchFunc) ([]core.ContextItem, error) {
		recorder.calls++
		recorder.args = args
		recorder.fetch = fetch
		if recorder.run != nil {
			return recorder.run(args)
		}
		return nil, nil
	}
	t.Cleanup(func() { FetchURLContentImpl = previous })
}

func fetchPageItems(content string) []core.ContextItem {
	return []core.ContextItem{{
		Name:        "Page",
		Description: "https://example.com",
		Content:     content,
		URI:         &core.ContextItemUri{Type: "url", Value: "https://example.com"},
	}}
}

func resetFetchTestState(t *testing.T) {
	t.Helper()
	previousMaxChars, hadMaxChars := os.LookupEnv("TNT_FETCH_MAX_OUTPUT_LENGTH")
	ClearFetchCache()
	t.Cleanup(func() {
		if hadMaxChars {
			os.Setenv("TNT_FETCH_MAX_OUTPUT_LENGTH", previousMaxChars)
		} else {
			os.Unsetenv("TNT_FETCH_MAX_OUTPUT_LENGTH")
		}
		ClearFetchCache()
	})
}

func TestFetchTool(t *testing.T) {
	t.Run("should return clean content from successful fetch", func(t *testing.T) {
		resetFetchTestState(t)
		recorder := &fetchImplRecorder{run: func(map[string]any) ([]core.ContextItem, error) {
			return []core.ContextItem{{
				Name:        "Example Page",
				Description: "https://example.com",
				Content:     "# Example Page\n\nThis is some example content from a webpage.",
				URI:         &core.ContextItemUri{Type: "url", Value: "https://example.com"},
			}}, nil
		}}
		withFetchImpl(t, recorder)

		result, err := FetchTool.Run(map[string]any{"url": "https://example.com"}, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result != "# Example Page\n\nThis is some example content from a webpage." {
			t.Fatalf("unexpected result %q", result)
		}
		if recorder.args["url"] != "https://example.com" {
			t.Fatalf("unexpected args %v", recorder.args)
		}
		if recorder.fetch == nil {
			t.Fatal("expected fetch function")
		}
	})

	t.Run("should filter out truncation warnings from core implementation", func(t *testing.T) {
		resetFetchTestState(t)
		recorder := &fetchImplRecorder{run: func(map[string]any) ([]core.ContextItem, error) {
			return []core.ContextItem{
				{
					Name:        "Long Page",
					Description: "https://example.com",
					Content:     "This is the main content that was truncated.",
					URI:         &core.ContextItemUri{Type: "url", Value: "https://example.com"},
				},
				{
					Name:        "Truncation warning",
					Description: "",
					Content:     "The content from https://example.com was truncated because it exceeded the 20000 character limit.",
				},
			}, nil
		}}
		withFetchImpl(t, recorder)

		result, err := FetchTool.Run(map[string]any{"url": "https://example.com"}, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result != "This is the main content that was truncated." {
			t.Fatalf("unexpected result %q", result)
		}
	})

	t.Run("should handle multiple content items", func(t *testing.T) {
		resetFetchTestState(t)
		recorder := &fetchImplRecorder{run: func(map[string]any) ([]core.ContextItem, error) {
			return []core.ContextItem{
				{Name: "Page 1", Description: "https://example.com", Content: "Content from page 1"},
				{Name: "Page 2", Description: "https://example.com", Content: "Content from page 2"},
			}, nil
		}}
		withFetchImpl(t, recorder)

		result, err := FetchTool.Run(map[string]any{"url": "https://example.com"}, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result != "Content from page 1\n\nContent from page 2" {
			t.Fatalf("unexpected result %q", result)
		}
	})

	t.Run("should throw error when no content items returned", func(t *testing.T) {
		resetFetchTestState(t)
		recorder := &fetchImplRecorder{run: func(map[string]any) ([]core.ContextItem, error) {
			return []core.ContextItem{}, nil
		}}
		withFetchImpl(t, recorder)

		_, err := FetchTool.Run(map[string]any{"url": "https://example.com"}, nil)
		if err == nil || !strings.Contains(err.Error(), "Could not fetch content from https://example.com") {
			t.Fatalf("unexpected error %v", err)
		}
	})

	t.Run("should throw errors from core implementation", func(t *testing.T) {
		resetFetchTestState(t)
		recorder := &fetchImplRecorder{run: func(map[string]any) ([]core.ContextItem, error) {
			return nil, errors.New("Network error")
		}}
		withFetchImpl(t, recorder)

		_, err := FetchTool.Run(map[string]any{"url": "https://example.com"}, nil)
		if err == nil || !strings.Contains(err.Error(), "Error: Network error") {
			t.Fatalf("unexpected error %v", err)
		}
	})

	t.Run("should call fetchUrlContentImpl with correct arguments", func(t *testing.T) {
		resetFetchTestState(t)
		recorder := &fetchImplRecorder{run: func(map[string]any) ([]core.ContextItem, error) {
			return []core.ContextItem{{Name: "Test Page", Description: "https://example.com", Content: "Test content"}}, nil
		}}
		withFetchImpl(t, recorder)

		if _, err := FetchTool.Run(map[string]any{"url": "https://example.com"}, nil); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if recorder.calls != 1 || recorder.args["url"] != "https://example.com" || recorder.fetch == nil {
			t.Fatalf("unexpected call %+v", recorder)
		}
	})

	t.Run("should have correct tool metadata", func(t *testing.T) {
		if FetchTool.Name != "Fetch" || FetchTool.DisplayName != "Fetch" {
			t.Fatalf("unexpected names %q / %q", FetchTool.Name, FetchTool.DisplayName)
		}
		// 文案本身由 toolGuidance 测试守护；这里只检查描述仍描述了这个工具。
		if !strings.Contains(FetchTool.Description, "markdown") || !strings.Contains(FetchTool.Description, "one URL per call") {
			t.Fatalf("unexpected description %q", FetchTool.Description)
		}
		if !FetchTool.Readonly || !FetchTool.IsBuiltIn {
			t.Fatal("expected readonly built-in tool")
		}
		parameters := FetchTool.Parameters
		if parameters.Type != "object" || len(parameters.Required) != 1 || parameters.Required[0] != "url" {
			t.Fatalf("unexpected parameters %+v", parameters)
		}
		urlProperty := parameters.Properties["url"]
		if urlProperty.Type != "string" || urlProperty.Description != "The URL to fetch content from" {
			t.Fatalf("unexpected url property %+v", urlProperty)
		}
		offsetProperty := parameters.Properties["offset"]
		if offsetProperty.Type != "integer" || offsetProperty.Description != "Character offset to start reading from, zero or more; use the value the previous result reported" {
			t.Fatalf("unexpected offset property %+v", offsetProperty)
		}
	})

	t.Run("should provide correct preview in preprocess", func(t *testing.T) {
		args := map[string]any{"url": "https://example.com"}
		result, err := FetchTool.Preprocess(args)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(result.Preview) != 1 || result.Preview[0].Type != "text" || result.Preview[0].Content != "Will fetch: https://example.com" {
			t.Fatalf("unexpected preview %+v", result.Preview)
		}
		if result.Args["url"] != "https://example.com" {
			t.Fatalf("unexpected args %v", result.Args)
		}
	})
}

func TestFetchToolPagingAndCaching(t *testing.T) {
	resetFetchTestState(t)
	os.Setenv("TNT_FETCH_MAX_OUTPUT_LENGTH", "10")

	t.Run("returns one page and says where the next one starts", func(t *testing.T) {
		ClearFetchCache()
		recorder := &fetchImplRecorder{run: func(map[string]any) ([]core.ContextItem, error) {
			return fetchPageItems("abcdefghijklmnopqrstuvwxyz"), nil
		}}
		withFetchImpl(t, recorder)

		first, err := FetchTool.Run(map[string]any{"url": "https://example.com"}, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		expected := "abcdefghij\n\n[characters 0-10 of 26; fetch again with offset 10 for the rest]"
		if first != expected {
			t.Fatalf("expected %q, got %q", expected, first)
		}
		second, err := FetchTool.Run(map[string]any{"url": "https://example.com", "offset": 10}, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		secondText := fmt.Sprint(second)
		if !strings.Contains(secondText, "klmnopqrst") || !strings.Contains(secondText, "offset 20") {
			t.Fatalf("unexpected second page %q", secondText)
		}
	})

	t.Run("answers a page read again from the cache", func(t *testing.T) {
		ClearFetchCache()
		recorder := &fetchImplRecorder{run: func(map[string]any) ([]core.ContextItem, error) {
			return fetchPageItems("short page"), nil
		}}
		withFetchImpl(t, recorder)

		first, err := FetchTool.Run(map[string]any{"url": "https://example.com"}, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		second, err := FetchTool.Run(map[string]any{"url": "https://example.com"}, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if second != first {
			t.Fatalf("expected cached answer, got %q vs %q", second, first)
		}
		if recorder.calls != 1 {
			t.Fatalf("expected 1 fetch, got %d", recorder.calls)
		}
	})

	t.Run("says how much the page had when the offset is past its end", func(t *testing.T) {
		ClearFetchCache()
		recorder := &fetchImplRecorder{run: func(map[string]any) ([]core.ContextItem, error) {
			return fetchPageItems("short"), nil
		}}
		withFetchImpl(t, recorder)

		result, err := FetchTool.Run(map[string]any{"url": "https://example.com", "offset": 99}, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result != "[no content at offset 99: the page has 5 characters]" {
			t.Fatalf("unexpected result %q", result)
		}
	})

	t.Run("reads from the start when the offset is not a whole number", func(t *testing.T) {
		ClearFetchCache()
		recorder := &fetchImplRecorder{run: func(map[string]any) ([]core.ContextItem, error) {
			return fetchPageItems("abcdefghijklmnopqrstuvwxyz"), nil
		}}
		withFetchImpl(t, recorder)

		result, err := FetchTool.Run(map[string]any{"url": "https://example.com", "offset": 3.5}, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(fmt.Sprint(result), "abcdefghij") {
			t.Fatalf("unexpected result %q", result)
		}
	})

	t.Run("does not remember a fetch that failed", func(t *testing.T) {
		ClearFetchCache()
		recorder := &fetchImplRecorder{run: func(map[string]any) ([]core.ContextItem, error) {
			return nil, errors.New("network down")
		}}
		withFetchImpl(t, recorder)

		if _, err := FetchTool.Run(map[string]any{"url": "https://example.com"}, nil); err == nil || !strings.Contains(err.Error(), "network down") {
			t.Fatalf("expected network down, got %v", err)
		}
		if _, err := FetchTool.Run(map[string]any{"url": "https://example.com"}, nil); err == nil || !strings.Contains(err.Error(), "network down") {
			t.Fatalf("expected network down, got %v", err)
		}
		if recorder.calls != 2 {
			t.Fatalf("expected 2 fetches, got %d", recorder.calls)
		}
	})
}

func TestFetchToolURLGuard(t *testing.T) {
	resetFetchTestState(t)
	recorder := &fetchImplRecorder{}
	withFetchImpl(t, recorder)

	for attempt := 0; attempt < 2; attempt++ {
		_, err := FetchTool.Run(map[string]any{"url": "file:///etc/passwd"}, nil)
		if err == nil || !strings.Contains(err.Error(), "http and https") {
			t.Fatalf("attempt %d: expected scheme refusal, got %v", attempt, err)
		}
	}
	if recorder.calls != 0 {
		t.Fatalf("expected fetch implementation not to be called, got %d", recorder.calls)
	}
}
