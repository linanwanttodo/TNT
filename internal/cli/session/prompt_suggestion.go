// 轮次结束后的输入建议（模型预测用户下一句会输入什么）：一个极小的外部 store，
// 轮次循环写入，composer 读取并在首次渲染与任意按键时更新/清除。
//
// 来源：extensions/cli/src/session/promptSuggestion.ts
package session

import (
	"strings"
	"sync"
	"time"
)

// PromptSuggestion 是一条输入建议。
type PromptSuggestion struct {
	Text string `json:"text"`
	// ShownAt 在 composer 首次渲染时设为毫秒时间戳；0 表示尚未展示。
	ShownAt int64 `json:"shownAt"`
}

var (
	promptSuggestionMu     sync.Mutex
	promptSuggestion       *PromptSuggestion
	promptSuggestionNextID int
	promptSuggestionListen = map[int]func(){}
)

func promptSuggestionListenersLocked() []func() {
	listeners := make([]func(), 0, len(promptSuggestionListen))
	for _, listener := range promptSuggestionListen {
		listeners = append(listeners, listener)
	}
	return listeners
}

// SubscribePromptSuggestion 订阅建议变化，返回取消订阅函数。
func SubscribePromptSuggestion(listener func()) func() {
	promptSuggestionMu.Lock()
	promptSuggestionNextID++
	id := promptSuggestionNextID
	promptSuggestionListen[id] = listener
	promptSuggestionMu.Unlock()
	return func() {
		promptSuggestionMu.Lock()
		delete(promptSuggestionListen, id)
		promptSuggestionMu.Unlock()
	}
}

// SetPromptSuggestion 提供一条新建议，替换旧建议；空白文本视为清除。
func SetPromptSuggestion(text string) {
	trimmed := strings.TrimSpace(text)
	promptSuggestionMu.Lock()
	if trimmed != "" {
		promptSuggestion = &PromptSuggestion{Text: trimmed, ShownAt: 0}
	} else {
		promptSuggestion = nil
	}
	listeners := promptSuggestionListenersLocked()
	promptSuggestionMu.Unlock()
	for _, listener := range listeners {
		listener()
	}
}

// MarkPromptSuggestionShown 在 composer 首次渲染时记录展示时间。
func MarkPromptSuggestionShown() {
	promptSuggestionMu.Lock()
	listeners := []func(){}
	if promptSuggestion != nil && promptSuggestion.ShownAt == 0 {
		updated := *promptSuggestion
		updated.ShownAt = time.Now().UnixMilli()
		promptSuggestion = &updated
		listeners = promptSuggestionListenersLocked()
	}
	promptSuggestionMu.Unlock()
	for _, listener := range listeners {
		listener()
	}
}

// ClearPromptSuggestion 清除建议（任意按键或提交时调用）。
func ClearPromptSuggestion() {
	promptSuggestionMu.Lock()
	if promptSuggestion == nil {
		promptSuggestionMu.Unlock()
		return
	}
	promptSuggestion = nil
	listeners := promptSuggestionListenersLocked()
	promptSuggestionMu.Unlock()
	for _, listener := range listeners {
		listener()
	}
}

// GetPromptSuggestion 返回当前建议的副本；没有时返回 nil。
func GetPromptSuggestion() *PromptSuggestion {
	promptSuggestionMu.Lock()
	defer promptSuggestionMu.Unlock()
	if promptSuggestion == nil {
		return nil
	}
	copied := *promptSuggestion
	return &copied
}
