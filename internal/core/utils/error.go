// 错误转字符串工具：优先取 error 的 message。
//
// 来源：core/utils/error.ts
package utils

import "fmt"

// GetErrorString 返回 error 的 message；非 error 值按 JS String() 语义格式化。
func GetErrorString(err any) string {
	switch v := err.(type) {
	case nil:
		return "undefined"
	case error:
		return v.Error()
	case string:
		return v
	default:
		return fmt.Sprint(v)
	}
}
