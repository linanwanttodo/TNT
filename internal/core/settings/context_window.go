// 可配置上下文窗口的边界与校验文案；settings 校验、写入策略、/config 与模型解析共用同一规则。
//
// 来源：core/settings/contextWindow.ts
package settings

import (
	"encoding/json"
	"fmt"
	"math"
	"sync/atomic"
)

const (
	MIN_CONTEXT_WINDOW_TOKENS = 1_024
	MAX_CONTEXT_WINDOW_TOKENS = 10_000_000
)

// contextWindowShown 把输入渲染成 JSON 字符串形式用于报错文案。
func contextWindowShown(value any) string {
	switch v := value.(type) {
	case string:
		encoded, _ := json.Marshal(v)
		return string(encoded)
	case nil:
		return "undefined"
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Sprint(v)
		}
		encoded, err := json.Marshal(v)
		if err == nil {
			return string(encoded)
		}
		return fmt.Sprint(v)
	default:
		encoded, err := json.Marshal(value)
		if err == nil && string(encoded) != "null" {
			return string(encoded)
		}
		return fmt.Sprint(value)
	}
}

// ContextWindowValueError 返回配置窗口可读的问题说明；合法时返回空串。
func ContextWindowValueError(value any) string {
	bounds := fmt.Sprintf("an integer between %d and %d tokens", MIN_CONTEXT_WINDOW_TOKENS, MAX_CONTEXT_WINDOW_TOKENS)
	number, ok := asNumber(value)
	if !ok || math.IsNaN(number) || math.IsInf(number, 0) {
		return fmt.Sprintf("must be %s (got %s)", bounds, contextWindowShown(value))
	}
	if number != math.Trunc(number) {
		return fmt.Sprintf("must be %s (got %v)", bounds, number)
	}
	if number < MIN_CONTEXT_WINDOW_TOKENS || number > MAX_CONTEXT_WINDOW_TOKENS {
		return fmt.Sprintf("must be %s (got %v)", bounds, number)
	}
	return ""
}

// ValidContextWindow 在值合法时返回值与 true，否则返回 0 与 false。
func ValidContextWindow(value any) (int, bool) {
	if ContextWindowValueError(value) != "" {
		return 0, false
	}
	number, _ := asNumber(value)
	return int(number), true
}

// configuredContextWindow 是进程级上下文窗口覆盖值（0 表示未设置）。
// 这是唯一存储：llm.SetGlobalContextWindow / GetGlobalContextWindow 委托到本包。
var configuredContextWindow atomic.Int64

// SetGlobalContextWindow 注册全局上下文窗口覆盖值；非法值清空。
func SetGlobalContextWindow(value any) {
	if valid, ok := ValidContextWindow(value); ok {
		configuredContextWindow.Store(int64(valid))
		return
	}
	configuredContextWindow.Store(0)
}

// GetGlobalContextWindow 返回当前全局上下文窗口覆盖值。
func GetGlobalContextWindow() (int, bool) {
	value := configuredContextWindow.Load()
	if value == 0 {
		return 0, false
	}
	return int(value), true
}
