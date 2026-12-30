// 文件用途：Cloudflare Workers AI LLM provider（OpenAI 兼容但自有前缀的流式聊天）。
// 来源：core/llm/llms/Cloudflare.ts
package llms

import (
	"context"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// Cloudflare 是 Cloudflare Workers AI provider。
type Cloudflare struct {
	llm.BaseLLM
	accountID     string
	aiGatewaySlug string
}

// NewCloudflare 构造 Cloudflare provider。
func NewCloudflare(options llm.LLMOptions) *Cloudflare {
	c := &Cloudflare{
		BaseLLM:       llm.NewBaseLLM("cloudflare", options),
		accountID:     options.AccountID,
		aiGatewaySlug: options.AIGatewaySlug,
	}
	c.StreamChatHook = c.streamChat
	c.StreamCompleteHook = c.streamComplete
	return c
}

func (c *Cloudflare) convertArgs(options core.CompletionOptions) map[string]any {
	return map[string]any{"max_tokens": options.MaxTokens}
}

func (c *Cloudflare) streamChat(ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, emit func(core.ChatMessage) error) (core.PromptLog, error) {
	headers := map[string]string{
		"Content-Type":  "application/json",
		"Authorization": "Bearer " + c.APIKey,
	}
	if c.RequestOptions != nil {
		headers = mergeHeaders(headers, c.RequestOptions.Headers)
	}
	var url string
	if c.aiGatewaySlug != "" {
		url = fmt.Sprintf("https://gateway.ai.cloudflare.com/v1/%s/%s/workers-ai/v1/chat/completions", c.accountID, c.aiGatewaySlug)
	} else {
		url = fmt.Sprintf("https://api.cloudflare.com/client/v4/accounts/%s/ai/v1/chat/completions", c.accountID)
	}
	body := map[string]any{
		"messages": messages,
		"stream":   true,
		"model":    c.Model,
	}
	for k, v := range c.convertArgs(options) {
		body[k] = v
	}
	resp, err := c.Fetch(ctx, "POST", url, encodeJSON(body), headers)
	if err != nil {
		return core.PromptLog{}, err
	}
	defer resp.Body.Close()
	err = streamSSEJSON(resp.Body, func(value map[string]any) error {
		choices, _ := value["choices"].([]any)
		if len(choices) == 0 {
			return nil
		}
		choice, _ := choices[0].(map[string]any)
		delta, _ := choice["delta"].(map[string]any)
		content := str(delta["content"])
		if content == "" {
			return nil
		}
		return emit(core.ChatMessage{Role: "assistant", Content: content})
	})
	return core.PromptLog{}, err
}

func (c *Cloudflare) streamComplete(ctx context.Context, prompt string, options core.CompletionOptions, emit func(string) error) (core.PromptLog, error) {
	_, err := c.streamChat(ctx, []core.ChatMessage{{Role: "user", Content: prompt}}, options, func(chunk core.ChatMessage) error {
		return emit(util.RenderChatMessage(chunk))
	})
	return core.PromptLog{}, err
}
