// Webview 消息响应包装类型。
// 来源：core/protocol/util.ts
package protocol

// ErrorWebviewMessage 是失败的单次响应。
type ErrorWebviewMessage struct {
	Status string `json:"status"`
	Error  string `json:"error"`
	Done   bool   `json:"done"`
}

// SuccessWebviewSingleMessage 是成功的单次响应。
type SuccessWebviewSingleMessage[T any] struct {
	Done    bool   `json:"done"`
	Status  string `json:"status"`
	Content T      `json:"content"`
}

// WebviewSingleMessage 是单次响应的联合（TS 联合用任选其一结构表达）。
type WebviewSingleMessage[T any] struct {
	Status  string `json:"status"`
	Error   string `json:"error,omitempty"`
	Done    bool   `json:"done"`
	Content T      `json:"content,omitempty"`
}

// SuccessWebviewGeneratorMessage 是生成器消息的成功分支。
type SuccessWebviewGeneratorMessage[T any, R any] struct {
	Status  string `json:"status"`
	Done    bool   `json:"done"`
	Content any    `json:"content"`
	Yield   T      `json:"-"`
	Return  R      `json:"-"`
}

// WebviewGeneratorMessage 是生成器消息的成功/失败联合。
type WebviewGeneratorMessage[T any, R any] struct {
	Status  string `json:"status"`
	Done    bool   `json:"done"`
	Content any    `json:"content,omitempty"`
	Error   string `json:"error,omitempty"`
}

// WebviewMessage 是单次与生成器响应的联合。
type WebviewMessage[T any, R any] struct {
	Status  string `json:"status"`
	Done    bool   `json:"done"`
	Content any    `json:"content,omitempty"`
	Error   string `json:"error,omitempty"`
}

// 注：TS 的 GeneratorYieldType/GeneratorReturnType 是条件类型，Go 无等价物，编译期省略。
