// HTTP 提供者测试：响应里 uri 缺失/为 null/不完整时不应触发异常。
//
// 来源：core/context/providers/HttpContextProvider.vitest.ts
package providers

import (
	"context"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

type httpTestIDE struct {
	core.IDE
	currentFile *core.CurrentFile
}

func (f *httpTestIDE) GetCurrentFile(ctx context.Context) (*core.CurrentFile, error) {
	return f.currentFile, nil
}

func (f *httpTestIDE) GetWorkspaceDirs(ctx context.Context) ([]string, error) {
	return []string{"/test/"}, nil
}

func httpProviderForTest(t *testing.T, payload any) (*HttpContextProvider, core.ContextProviderExtras) {
	t.Helper()
	provider := NewHttpContextProvider(map[string]any{
		"title": "Test HTTP Provider",
		"url":   "http://localhost:3000/context",
	})
	fetch := func(url string, init any) (any, error) {
		return map[string]any{"json": payload}, nil
	}
	extras := core.ContextProviderExtras{
		FullInput:    "test input",
		Fetch:        fetch,
		IDE:          &httpTestIDE{currentFile: &core.CurrentFile{Path: "/test/file.ts"}},
		SelectedCode: []core.RangeInFile{},
	}
	return provider, extras
}

func TestHttpContextProviderHandlesResponseWithValidURI(t *testing.T) {
	provider, extras := httpProviderForTest(t, map[string]any{
		"description": "Test item",
		"content":     "Test content",
		"name":        "Test",
		"uri":         map[string]any{"type": "file", "value": "/test/file.ts"},
	})
	result, err := provider.GetContextItems(context.Background(), "test query", extras)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if len(result) != 1 {
		t.Fatalf("expected 1 item, got %d", len(result))
	}
	item := result[0]
	if item.Description != "Test item" || item.Content != "Test content" || item.Name != "Test" {
		t.Fatalf("item = %+v", item)
	}
	if item.URI == nil || item.URI.Type != "file" || item.URI.Value != "/test/file.ts" {
		t.Fatalf("uri = %+v", item.URI)
	}
}

func TestHttpContextProviderHandlesResponseWithNullURI(t *testing.T) {
	provider, extras := httpProviderForTest(t, map[string]any{
		"description": "Test item",
		"content":     "Test content",
		"name":        "Test",
		"uri":         nil,
	})
	result, err := provider.GetContextItems(context.Background(), "test query", extras)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if len(result) != 1 || result[0].URI != nil {
		t.Fatalf("result = %+v", result)
	}
}

func TestHttpContextProviderHandlesResponseWithMissingURI(t *testing.T) {
	provider, extras := httpProviderForTest(t, map[string]any{
		"description": "Test item",
		"content":     "Test content",
		"name":        "Test",
	})
	result, err := provider.GetContextItems(context.Background(), "test query", extras)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if len(result) != 1 || result[0].URI != nil {
		t.Fatalf("result = %+v", result)
	}
}

func TestHttpContextProviderHandlesArrayResponseWithMixedURIFields(t *testing.T) {
	provider, extras := httpProviderForTest(t, []any{
		map[string]any{
			"description": "Item with uri",
			"content":     "Content 1",
			"name":        "Item1",
			"uri":         map[string]any{"type": "file", "value": "/test/file1.ts"},
		},
		map[string]any{
			"description": "Item without uri",
			"content":     "Content 2",
			"name":        "Item2",
		},
		map[string]any{
			"description": "Item with null uri",
			"content":     "Content 3",
			"name":        "Item3",
			"uri":         nil,
		},
	})
	result, err := provider.GetContextItems(context.Background(), "test query", extras)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if len(result) != 3 {
		t.Fatalf("expected 3 items, got %d", len(result))
	}
	if result[0].URI == nil || result[0].URI.Type != "file" || result[0].URI.Value != "/test/file1.ts" {
		t.Fatalf("uri[0] = %+v", result[0].URI)
	}
	if result[1].URI != nil {
		t.Fatalf("uri[1] should be nil, got %+v", result[1].URI)
	}
	if result[2].URI != nil {
		t.Fatalf("uri[2] should be nil, got %+v", result[2].URI)
	}
}

func TestHttpContextProviderUsesDefaultValuesForMissingFields(t *testing.T) {
	provider, extras := httpProviderForTest(t, map[string]any{
		"uri": map[string]any{"type": "file", "value": "/test/file.ts"},
	})
	result, err := provider.GetContextItems(context.Background(), "test query", extras)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if len(result) != 1 {
		t.Fatalf("expected 1 item, got %d", len(result))
	}
	item := result[0]
	if item.Description != "HTTP Context Item" || item.Content != "" || item.Name != "Test HTTP Provider" {
		t.Fatalf("item = %+v", item)
	}
	if item.URI == nil || item.URI.Type != "file" || item.URI.Value != "/test/file.ts" {
		t.Fatalf("uri = %+v", item.URI)
	}
}

func TestHttpContextProviderHandlesPartialURIObjectsGracefully(t *testing.T) {
	provider, extras := httpProviderForTest(t, map[string]any{
		"description": "Test item",
		"content":     "Test content",
		"name":        "Test",
		"uri":         map[string]any{"type": "file"},
	})
	result, err := provider.GetContextItems(context.Background(), "test query", extras)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if len(result) != 1 {
		t.Fatalf("expected 1 item, got %d", len(result))
	}
	item := result[0]
	if item.Description != "Test item" || item.Content != "Test content" || item.Name != "Test" {
		t.Fatalf("item = %+v", item)
	}
	// TS 断言 value 为 undefined；Go 用空字符串表示缺失。
	if item.URI == nil || item.URI.Type != "file" || item.URI.Value != "" {
		t.Fatalf("uri = %+v", item.URI)
	}
}
