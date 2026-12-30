// config 包 API 的 vitest mock 等价物（记录调用的函数桩）。
// 来源：core/config/__mocks__/index.ts
package mocks

// Call 是一次 mock 调用的参数记录。
type Call struct {
	Args []any
}

// Recorder 是简单的可配置函数桩，对应 vitest 的 vi.fn。
type Recorder struct {
	Calls []Call
	Impl  func(args ...any) any
}

// NewRecorder 创建函数桩；impl 为空时返回 nil。
func NewRecorder(impl func(args ...any) any) *Recorder {
	return &Recorder{Impl: impl}
}

// Invoke 记录调用并按 Impl 返回。
func (r *Recorder) Invoke(args ...any) any {
	r.Calls = append(r.Calls, Call{Args: args})
	if r.Impl == nil {
		return nil
	}
	return r.Impl(args...)
}

var (
	// GetApiClient 对应 getApiClient 的 mock：默认返回 nil。
	GetApiClient = NewRecorder(func(args ...any) any { return nil })
	// GetLlmApi 对应 getLlmApi(config, authConfig, modelConfig?, orgScopeId?) 的 mock。
	GetLlmApi = NewRecorder(nil)
	// GetModel 对应 getModel(config, modelName) 的 mock。
	GetModel = NewRecorder(nil)
	// CreateLlmApi 对应 createLlmApi(model) 的 mock。
	CreateLlmApi = NewRecorder(nil)
	// ApplyOllamaContextWindow 对应 applyOllamaContextWindow 的 mock：原样返回模型。
	ApplyOllamaContextWindow = NewRecorder(func(args ...any) any {
		if len(args) > 0 {
			return args[0]
		}
		return nil
	})
)
