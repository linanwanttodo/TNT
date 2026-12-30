// 原生搜索的错误类型：非法的搜索正则。
// 来源：core/tools/nativeSearch/errors.ts
package nativesearch

import (
	"encoding/json"
	"fmt"
)

// InvalidSearchPatternError 表示搜索模式不是合法的正则表达式。
type InvalidSearchPatternError struct {
	Pattern string
	Message string
	Cause   error
}

// NewInvalidSearchPatternError 构造模式错误，文案与 TS 一致。
func NewInvalidSearchPatternError(pattern string, cause error) *InvalidSearchPatternError {
	quoted, _ := json.Marshal(pattern)
	reason := ""
	if cause != nil {
		reason = cause.Error()
	}
	return &InvalidSearchPatternError{
		Pattern: pattern,
		Message: fmt.Sprintf("Invalid regular expression %s: %s", quoted, reason),
		Cause:   cause,
	}
}

func (e *InvalidSearchPatternError) Error() string { return e.Message }

// Name 返回错误名，与 TS 的 error.name 一致。
func (e *InvalidSearchPatternError) Name() string { return "InvalidSearchPatternError" }

func (e *InvalidSearchPatternError) Unwrap() error { return e.Cause }
