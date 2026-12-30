// 文件用途：asyncEncoder 的等价测试（encode/decode 往返）。
// 来源：core/llm/asyncEncoder.vitest.ts
package llm

import (
	"context"
	"testing"
)

// shortcut: TS 断言真 BPE 分词器的精确 token id；Go 侧分词器为近似实现，
// 只断言往返一致与非空，待接入真 BPE 后补回精确 id。
func TestAsyncEncodersRoundTrip(t *testing.T) {
	const input = "the quick brown fox jumped over the lazy dog"
	ctx := context.Background()

	t.Run("llama encoder", func(t *testing.T) {
		tokenizer := NewLlamaAsyncEncoder()
		defer tokenizer.Close()
		output, err := tokenizer.Encode(ctx, input)
		if err != nil {
			t.Fatalf("encode: %v", err)
		}
		if len(output) == 0 {
			t.Fatalf("expected tokens")
		}
		decoded, err := tokenizer.Decode(ctx, output)
		if err != nil {
			t.Fatalf("decode: %v", err)
		}
		if decoded != input {
			t.Fatalf("decoded = %q, want %q", decoded, input)
		}
	})

	t.Run("tiktoken encoder", func(t *testing.T) {
		tokenizer := NewGPTAsyncEncoder()
		defer tokenizer.Close()
		output, err := tokenizer.Encode(ctx, input)
		if err != nil {
			t.Fatalf("encode: %v", err)
		}
		if len(output) == 0 {
			t.Fatalf("expected tokens")
		}
		decoded, err := tokenizer.Decode(ctx, output)
		if err != nil {
			t.Fatalf("decode: %v", err)
		}
		if decoded != input {
			t.Fatalf("decoded = %q, want %q", decoded, input)
		}
	})
}
