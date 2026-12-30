// 文件用途：transformers.js 内置向量化 provider（Go 侧无本地 ONNX 管线，
// 仅测试环境返回固定向量，其余情况报未初始化）。
// 来源：core/llm/llms/TransformersJsEmbeddingsProvider.ts
package llms

import (
	"context"
	"errors"
	"os"

	"github.com/linanwanttodo/TNT/internal/core"
)

// TransformersJsEmbeddingsProvider 是内置向量化 provider。
type TransformersJsEmbeddingsProvider struct {
	*providerBase
}

// TransformersJsModel 是内置模型名。
const TransformersJsModel = "all-MiniLM-L6-v2"

// TransformersJsMaxGroupSize 是一次送入管线的分块数。
const TransformersJsMaxGroupSize = 1

// TransformersJsMockVector 是测试环境使用的 384 维固定向量。
func TransformersJsMockVector() []float64 {
	v := make([]float64, 384)
	for i := range v {
		v[i] = 2
	}
	return v
}

// NewTransformersJsEmbeddingsProvider 创建实例。
func NewTransformersJsEmbeddingsProvider(options core.LLMOptions) *TransformersJsEmbeddingsProvider {
	opts := options
	opts.Model = TransformersJsModel
	if opts.Title == "" {
		opts.Title = "Transformers.js (Built-In)"
	}
	defaults := core.LLMOptions{Model: TransformersJsModel}
	b := newProviderBase("transformers.js", defaults, opts)
	p := &TransformersJsEmbeddingsProvider{providerBase: b}
	b.embedHook = func(ctx context.Context, chunks []string) ([][]float64, error) {
		// 沿用原实现的测试短路：NODE_ENV=test 时返回固定向量。
		if os.Getenv("NODE_ENV") == "test" {
			out := make([][]float64, len(chunks))
			for i := range chunks {
				out[i] = TransformersJsMockVector()
			}
			return out, nil
		}
		// shortcut: vendored transformers.js 管线以 ONNX/HTTP provider 替代，尚未接入。
		return nil, errors.New("TransformerJS embeddings pipeline is not initialized")
	}
	return p
}
