// MockLlmApi：最小 LLM API 替身（只够不报错）。
//
// Minimal mock for LLM API (just enough to prevent errors)
//
// 来源：extensions/cli/test-utils/mocks/MockLlmApi.ts
package mocks

import "errors"

// errMockNotImplemented 对应 TS 里一把 throw new Error("Not implemented")。
var errMockNotImplemented = errors.New("Not implemented")

// MockLlmApi 是 LLM API 的替身。
type MockLlmApi struct{}

// ChatCompletionStream 返回一个只产出空增量并以 stop 结束的流。
func (m *MockLlmApi) ChatCompletionStream() <-chan map[string]any {
	ch := make(chan map[string]any, 1)
	ch <- map[string]any{
		"choices": []any{
			map[string]any{"delta": map[string]any{}, "index": 0, "finish_reason": "stop"},
		},
	}
	close(ch)
	return ch
}

// ChatCompletionNonStream 未实现。
func (m *MockLlmApi) ChatCompletionNonStream() (any, error) { return nil, errMockNotImplemented }

// CompletionStream 未实现。
func (m *MockLlmApi) CompletionStream() (any, error) { return nil, errMockNotImplemented }

// CompletionNonStream 未实现。
func (m *MockLlmApi) CompletionNonStream() (any, error) { return nil, errMockNotImplemented }

// StreamChat 委托给 ChatCompletionStream。
func (m *MockLlmApi) StreamChat() (<-chan map[string]any, error) {
	return m.ChatCompletionStream(), nil
}

// Completions 未实现。
func (m *MockLlmApi) Completions() (any, error) { return nil, errMockNotImplemented }

// StreamCompletion 未实现。
func (m *MockLlmApi) StreamCompletion() (any, error) { return nil, errMockNotImplemented }

// Chat 未实现。
func (m *MockLlmApi) Chat() (any, error) { return nil, errMockNotImplemented }

// Rerank 返回空结果。
func (m *MockLlmApi) Rerank() (map[string]any, error) {
	return map[string]any{"results": []any{}}, nil
}

// Embed 返回空向量。
func (m *MockLlmApi) Embed() (map[string]any, error) {
	return map[string]any{"data": []any{}, "usage": map[string]any{}}, nil
}

// FimComplete 未实现。
func (m *MockLlmApi) FimComplete() (any, error) { return nil, errMockNotImplemented }
