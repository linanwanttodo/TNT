// 文件用途：TestLLM，按提示词回显可预期回复的测试模型（支持 NEXT_EDIT 与 TEST_USER_MESSAGE_<n>）。
// 来源：core/llm/llms/Test.ts
package llms

import (
	"context"
	"regexp"

	"github.com/linanwanttodo/TNT/internal/core"
)

const (
	hardcodedChatResponse = "THIS IS A HARDCODED RESPONSE"
	nextEditCompletion    = "<|editable_region_start|>\nHELLO\n"
	nextEditPrompt        = "<|im_start|>user\nNEXT_EDIT<|im_end|>\n<|im_start|>assistant\n"
)

var testUserMessageRE = regexp.MustCompile(`[^0-9]*TEST_USER_MESSAGE_(\d+)[^0-9]*`)

// TestLLM 是测试用模型。
type TestLLM struct {
	*providerBase
}

// NewTestLLM 创建 TestLLM 实例。
func NewTestLLM(options core.LLMOptions) *TestLLM {
	b := newProviderBase("test", core.LLMOptions{}, options)
	t := &TestLLM{providerBase: b}
	b.streamCompleteHook = func(ctx context.Context, prompt string, options core.CompletionOptions, emit func(string) error) error {
		if prompt == "NEXT_EDIT" || prompt == nextEditPrompt {
			return emit(nextEditCompletion)
		}
		if resp, ok := t.findResponse(prompt); ok {
			return emit(resp)
		}
		return emit("PROMPT: " + prompt)
	}
	b.streamChatHook = func(ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, emit func(core.ChatMessage) error) error {
		for _, ch := range hardcodedChatResponse {
			if err := emit(core.ChatMessage{Role: "assistant", Content: string(ch)}); err != nil {
				return err
			}
		}
		return nil
	}
	return t
}

// findResponse 取最后一个 TEST_USER_MESSAGE_<n> 的编号。
func (t *TestLLM) findResponse(prompt string) (string, bool) {
	matches := testUserMessageRE.FindAllStringSubmatch(prompt, -1)
	if len(matches) == 0 {
		return "", false
	}
	last := matches[len(matches)-1]
	return "TEST_LLM_RESPONSE_" + last[1], true
}
