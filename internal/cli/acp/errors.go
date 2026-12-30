// ACP 协议错误构造：JSON-RPC 参数错误与内部错误。
// 来源：extensions/cli/src/acp/errors.ts
package acp

import "fmt"

// RequestError 是带 JSON-RPC 错误码的请求错误。
type RequestError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *RequestError) Error() string { return e.Message }

// InvalidParams 构造 -32602 参数错误。
func InvalidParams(message string) *RequestError {
	return &RequestError{Code: -32602, Message: message}
}

// InternalError 构造 -32603 内部错误。
func InternalError(message string) *RequestError {
	return &RequestError{Code: -32603, Message: message}
}

// SessionNotFound 构造会话不存在的参数错误。
func SessionNotFound(sessionID string) *RequestError {
	return &RequestError{Code: -32602, Message: fmt.Sprintf("Session %s was not found", sessionID)}
}
