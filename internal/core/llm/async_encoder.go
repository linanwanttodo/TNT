// 文件用途：异步分词编码器接口（对应 TS 里 workerpool 驱动的 Llama/GPT 编码器）。
// 来源：core/llm/asyncEncoder.ts
package llm

import (
	"context"
	"strings"
	"sync"
)

// AsyncEncoder 是分词编码器接口。
type AsyncEncoder interface {
	Encode(ctx context.Context, text string) ([]int, error)
	Decode(ctx context.Context, tokens []int) (string, error)
	Close() error
}

// 词表无关的分词近似：按空白切分并缓存词 -> id，保证 encode/decode 往返一致。
// shortcut: TS 用 llama.cpp / tiktoken 真 BPE 分词器（workerpool 隔离），Go 侧暂用近似分词；
// 接入真正的 BPE 分词器（如 tiktoken-go / llama 词表）后替换，token id 才会与 TS 完全一致。
type heuristicEncoder struct {
	mu     sync.Mutex
	vocab  map[string]int
	tokens []string
	closed bool
}

func newHeuristicEncoder() *heuristicEncoder {
	return &heuristicEncoder{vocab: map[string]int{}}
}

func (e *heuristicEncoder) Encode(_ context.Context, text string) ([]int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil, ErrAsyncEncoderClosed
	}
	fields := strings.Fields(text)
	out := make([]int, 0, len(fields))
	for _, field := range fields {
		id, ok := e.vocab[field]
		if !ok {
			id = len(e.tokens)
			e.vocab[field] = id
			e.tokens = append(e.tokens, field)
		}
		out = append(out, id)
	}
	return out, nil
}

func (e *heuristicEncoder) Decode(_ context.Context, tokens []int) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return "", ErrAsyncEncoderClosed
	}
	fields := make([]string, 0, len(tokens))
	for _, token := range tokens {
		if token < 0 || token >= len(e.tokens) {
			return "", ErrAsyncEncoderTokenOutOfRange
		}
		fields = append(fields, e.tokens[token])
	}
	return strings.Join(fields, " "), nil
}

func (e *heuristicEncoder) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.closed = true
	return nil
}

// EncoderError 是编码器的错误类型。
type EncoderError string

func (e EncoderError) Error() string { return string(e) }

// ErrAsyncEncoderClosed 表示编码器已关闭。
const ErrAsyncEncoderClosed = EncoderError("async encoder is closed")

// ErrAsyncEncoderTokenOutOfRange 表示 token id 不在词表内。
const ErrAsyncEncoderTokenOutOfRange = EncoderError("token id out of range")

// LlamaAsyncEncoder 对应 TS 的 LlamaAsyncEncoder。
type LlamaAsyncEncoder struct{ AsyncEncoder }

// NewLlamaAsyncEncoder 创建 llama 编码器。
func NewLlamaAsyncEncoder() *LlamaAsyncEncoder {
	return &LlamaAsyncEncoder{AsyncEncoder: newHeuristicEncoder()}
}

// GPTAsyncEncoder 对应 TS 的 GPTAsyncEncoder。
type GPTAsyncEncoder struct{ AsyncEncoder }

// NewGPTAsyncEncoder 创建 GPT 编码器。
func NewGPTAsyncEncoder() *GPTAsyncEncoder {
	return &GPTAsyncEncoder{AsyncEncoder: newHeuristicEncoder()}
}
