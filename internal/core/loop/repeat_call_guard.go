// 重复工具调用提示：同一工具用同样参数连续调用时给出建议文本，
// 但不是终止条件——重试外部变化后的调用也长这样。文本附着在下一个工具结果尾部（缓存前缀之后）。
// 身份由工具名和规范化参数文档组成：各层 key 排序，所以 {"a":1,"b":2} 与 {"b":2,"a":1} 同一次调用。
//
// 来源：core/loop/repeatCallGuard.ts
package loop

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// RepeatCallGuardOptions 自定义阈值（升序）。
type RepeatCallGuardOptions struct {
	Thresholds []int
}

var defaultRepeatThresholds = []int{3, 5, 8}

const (
	// maxRepeatNotices 同一个身份最多提醒这么多次。
	maxRepeatNotices = 3
	// argumentSummaryLimit 提示里引用的参数摘要长度上限。
	argumentSummaryLimit = 200
)

func sortJSONKeys(value any) any {
	switch v := value.(type) {
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = sortJSONKeys(item)
		}
		return out
	case map[string]any:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := make(map[string]any, len(v))
		for _, k := range keys {
			out[k] = sortJSONKeys(v[k])
		}
		return out
	default:
		return value
	}
}

// NormalizeRepeatCallArguments 返回参数文档的规范形式；不是合法 JSON 时保留原文 trim 后的结果。
// 解析失败不能清空连续计数，否则刚好漏掉要抓的重复。
func NormalizeRepeatCallArguments(argumentsJSON string) string {
	var parsed any
	if err := json.Unmarshal([]byte(argumentsJSON), &parsed); err != nil {
		return strings.TrimSpace(argumentsJSON)
	}
	encoded, err := json.Marshal(sortJSONKeys(parsed))
	if err != nil {
		return strings.TrimSpace(argumentsJSON)
	}
	return string(encoded)
}

func summarizeArguments(argumentsJSON string) string {
	collapsed := strings.Join(strings.Fields(argumentsJSON), " ")
	r := []rune(collapsed)
	if len(r) > argumentSummaryLimit {
		return string(r[:argumentSummaryLimit]) + "..."
	}
	return collapsed
}

// RepeatCallGuard 记录连续相同调用并在越过阈值时给出提醒。
type RepeatCallGuard struct {
	thresholds []int
	identity   string
	hasID      bool
	count      int
	notices    int
}

// NewRepeatCallGuard 创建守卫；options 为 nil 时使用默认阈值。
func NewRepeatCallGuard(options *RepeatCallGuardOptions) *RepeatCallGuard {
	thresholds := append([]int(nil), defaultRepeatThresholds...)
	if options != nil && len(options.Thresholds) > 0 {
		thresholds = append([]int(nil), options.Thresholds...)
	}
	sort.Ints(thresholds)
	return &RepeatCallGuard{thresholds: thresholds}
}

// ConsecutiveCalls 返回当前身份的连续调用次数。
func (g *RepeatCallGuard) ConsecutiveCalls() int {
	return g.count
}

// Record 记录一次完成的工具结果，返回要附在结果上的建议（越过阈值时）。
// 其他调用都保持沉默，包括最后一次提醒之后的：继续计数但不再说话。
func (g *RepeatCallGuard) Record(toolName string, argumentsJSON string) *string {
	identity := toolName + "\u001f" + NormalizeRepeatCallArguments(argumentsJSON)
	if g.hasID && identity == g.identity {
		g.count++
	} else {
		g.identity = identity
		g.hasID = true
		g.count = 1
		g.notices = 0
	}
	if !g.thresholdsMatch(g.count) {
		return nil
	}
	if g.notices >= maxRepeatNotices {
		return nil
	}
	g.notices++
	var message string
	if g.notices == 1 {
		message = fmt.Sprintf(
			"You have called %s %d times in a row with identical arguments. Read the previous result before calling it again; if the arguments are not going to change, try a different approach.",
			toolName, g.count,
		)
	} else {
		message = fmt.Sprintf(
			"%s has now been called %d times in a row with identical arguments, so the result is unlikely to change. Change the arguments or the approach. Arguments: %s",
			toolName, g.count, summarizeArguments(argumentsJSON),
		)
	}
	return &message
}

func (g *RepeatCallGuard) thresholdsMatch(count int) bool {
	for _, t := range g.thresholds {
		if t == count {
			return true
		}
	}
	return false
}

// ResetForNewTurn 清零连续计数。
func (g *RepeatCallGuard) ResetForNewTurn() {
	g.identity = ""
	g.hasID = false
	g.count = 0
	g.notices = 0
}
