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
	// 与同步版 wordEncoding 相同的 4 字符切分近似，保证同步/异步计数一致。
	pieces := []string{}
	for _, piece := range wordPattern.FindAllString(text, -1) {
		if !strings.HasPrefix(piece, " ") && !strings.ContainsAny(piece, " \t\n\r") {
			for len(piece) > 4 {
				pieces = append(pieces, piece[:4])
				piece = piece[4:]
			}
		}
		if piece != "" {
			pieces = append(pieces, piece)
		}
	}
	out := make([]int, 0, len(pieces))
	for _, piece := range pieces {
		id, ok := e.vocab[piece]
		if !ok {
			id = len(e.tokens)
			e.vocab[piece] = id
			e.tokens = append(e.tokens, piece)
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
	var sb strings.Builder
	for _, token := range tokens {
		if token < 0 || token >= len(e.tokens) {
			return "", ErrAsyncEncoderTokenOutOfRange
		}
		sb.WriteString(e.tokens[token])
	}
	return sb.String(), nil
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
