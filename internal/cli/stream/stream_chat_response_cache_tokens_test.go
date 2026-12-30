// 缓存 token 解析测试：兼容规范字段名与 OpenAI 字段名。
//
// 来源：extensions/cli/src/stream/streamChatResponse.cacheTokens.test.ts
package stream_test

import (
	"testing"

	stream "github.com/linanwanttodo/TNT/internal/core/stream"
)

func assertCacheTokens(t *testing.T, got stream.CacheTokens, read, write *int) {
	t.Helper()
	if read == nil {
		if got.CacheReadTokens != nil {
			t.Fatalf("cacheReadTokens = %d, want nil", *got.CacheReadTokens)
		}
	} else if got.CacheReadTokens == nil || *got.CacheReadTokens != *read {
		t.Fatalf("cacheReadTokens = %v, want %d", got.CacheReadTokens, *read)
	}
	if write == nil {
		if got.CacheWriteTokens != nil {
			t.Fatalf("cacheWriteTokens = %d, want nil", *got.CacheWriteTokens)
		}
	} else if got.CacheWriteTokens == nil || *got.CacheWriteTokens != *write {
		t.Fatalf("cacheWriteTokens = %v, want %d", got.CacheWriteTokens, *write)
	}
}

func intPtr(v int) *int { return &v }

func TestCacheTokensFrom(t *testing.T) {
	tests := []struct {
		name  string
		usage any
		read  *int
		write *int
	}{
		{
			name: "reads canonical cache names",
			usage: map[string]any{
				"prompt_tokens_details": map[string]any{
					"cache_read_tokens":  800,
					"cache_write_tokens": 20,
				},
			},
			read: intPtr(800), write: intPtr(20),
		},
		{
			name: "falls back to OpenAI name",
			usage: map[string]any{
				"prompt_tokens_details": map[string]any{"cached_tokens": 640},
			},
			read: intPtr(640),
		},
		{
			name: "prefers canonical name when both sent",
			usage: map[string]any{
				"prompt_tokens_details": map[string]any{
					"cached_tokens":     1,
					"cache_read_tokens": 900,
				},
			},
			read: intPtr(900),
		},
		{
			name: "keeps reported zero",
			usage: map[string]any{
				"prompt_tokens_details": map[string]any{"cached_tokens": 0},
			},
			read: intPtr(0),
		},
		{
			name:  "says nothing when usage holds nothing",
			usage: nil,
		},
		{
			name:  "empty object",
			usage: map[string]any{},
		},
		{
			name:  "empty details",
			usage: map[string]any{"prompt_tokens_details": map[string]any{}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertCacheTokens(t, stream.CacheTokensFrom(tt.usage), tt.read, tt.write)
		})
	}
}
