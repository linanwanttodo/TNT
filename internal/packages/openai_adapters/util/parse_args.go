// 本文件：安全解析工具调用参数（非法 JSON 记日志并回退为空对象）。
// 来源：packages/openai-adapters/src/util/parseArgs.ts
package util

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// SafeParseArgs 把工具调用参数字符串解析为 JSON 对象；空串按 "{}" 处理。
// 解析失败时把错误与 errorId 打到 stderr，并返回空对象。
func SafeParseArgs(args string, errorID string) map[string]any {
	trimmed := strings.TrimSpace(args)
	if trimmed == "" {
		trimmed = "{}"
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(trimmed), &out); err != nil {
		identifier := ""
		if errorID != "" {
			identifier = fmt.Sprintf("Call: %s\nArgs:%s\n", errorID, args)
		}
		fmt.Fprintf(os.Stderr, "Failed to parse tool call arguments\n%sError: %v\n", identifier, err)
		return map[string]any{}
	}
	if out == nil {
		return map[string]any{}
	}
	return out
}
