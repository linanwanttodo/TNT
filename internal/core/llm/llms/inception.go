// 文件用途：Inception Labs provider（OpenAI 子类，FIM 与 next-edit/apply 走自有端点）。
// 来源：core/llm/llms/Inception.ts
package llms

import (
	"context"
	"net/url"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// applyUniqueToken 对应 core/edit/constants.ts 的 APPLY_UNIQUE_TOKEN。
const iapplyUniqueToken = "<|apply|>"

// nextEditUniqueToken 对应 core/llm/nextEditConstants.ts 的 UNIQUE_TOKEN。
const inceptionNextEditUniqueToken = "<|next_edit|>"

// NewInception 构造 Inception provider。
func NewInception(options core.LLMOptions) *OpenAI {
	defaults := core.LLMOptions{
		APIBase: "https://api.inceptionlabs.ai/v1/",
		Model:   "mercury-coder-small",
		CompletionOptions: &core.CompletionOptions{
			BaseCompletionOptions: core.BaseCompletionOptions{
				Temperature:     ptrFloat(0.0),
				PresencePenalty: ptrFloat(1.5),
				Stop:            []string{"<|endoftext|>"},
			},
			Model: "mercury-editor-small-experimental",
		},
	}
	o := NewOpenAIWithDefaults("inception", defaults, options)
	o.SupportsFimFn = func(*OpenAI) bool { return true }
	o.UseOpenAIAdapterFor = []string{}

	o.ModifyChatBodyFn = func(self *OpenAI, body map[string]any) map[string]any {
		hasNextEdit := self.Capabilities != nil && self.Capabilities.NextEdit != nil && *self.Capabilities.NextEdit
		body["nextEdit"] = hasNextEdit
		return body
	}

	o.StreamFimFn = func(self *OpenAI, ctx context.Context, prefix, suffix string, opts core.CompletionOptions, emit func(string) error) error {
		endpoint, err := url.Parse(self.APIBase)
		if err != nil {
			return err
		}
		fimURL := endpoint.ResolveReference(&url.URL{Path: strings.TrimSuffix(endpoint.Path, "/") + "/completions"}).String()
		if strings.TrimSpace(suffix) == "" {
			suffix = "<|endoftext|>"
		}
		maxTokens := opts.MaxTokens
		if maxTokens == nil {
			maxTokens = ptrInt(150)
		}
		stop := append([]string{}, opts.Stop...)
		stop = append(stop, "\n\n", "\n \n")
		headers := map[string]string{
			"Content-Type":  "application/json",
			"Accept":        "application/json",
			"Authorization": "Bearer " + self.APIKey,
		}
		body := map[string]any{
			"model":             opts.Model,
			"prompt":            prefix,
			"suffix":            suffix,
			"max_tokens":        maxTokens,
			"temperature":       opts.Temperature,
			"top_p":             opts.TopP,
			"frequency_penalty": opts.FrequencyPenalty,
			"presence_penalty":  opts.PresencePenalty,
			"stop":              stop,
			"stream":            true,
		}
		resp, err := fetchWithClient(ctx, self.HTTPClient, "POST", fimURL, encodeJSON(body), headers)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		return streamSSEJSON(resp.Body, func(chunk map[string]any) error {
			choices, _ := chunk["choices"].([]any)
			if len(choices) == 0 {
				return nil
			}
			choice, _ := choices[0].(map[string]any)
			return emit(str(choice["text"]))
		})
	}

	o.StreamChatFn = func(self *OpenAI, ctx context.Context, messages []core.ChatMessage, opts core.CompletionOptions, emit func(core.ChatMessage) error) error {
		if isInceptionNextEdit(messages) {
			messages = removeInceptionToken(messages, inceptionNextEditUniqueToken)
			return streamInceptionSpecialEndpoint(self, ctx, "edit/completions", messages, opts, emit)
		}
		if isInceptionApply(messages) {
			messages = removeInceptionToken(messages, iapplyUniqueToken)
			return streamInceptionSpecialEndpoint(self, ctx, "apply/completions", messages, opts, emit)
		}
		return self.DefaultStreamChat(ctx, messages, opts, emit)
	}
	return o
}

func isInceptionNextEdit(messages []core.ChatMessage) bool {
	for _, message := range messages {
		if text, ok := message.Content.(string); ok && strings.HasSuffix(text, inceptionNextEditUniqueToken) {
			return true
		}
	}
	return false
}

func isInceptionApply(messages []core.ChatMessage) bool {
	for _, message := range messages {
		if text, ok := message.Content.(string); ok && strings.HasSuffix(text, iapplyUniqueToken) {
			return true
		}
	}
	return false
}

func removeInceptionToken(messages []core.ChatMessage, token string) []core.ChatMessage {
	if len(messages) == 0 {
		return messages
	}
	last := messages[len(messages)-1]
	text, ok := last.Content.(string)
	if !ok || !strings.HasSuffix(text, token) {
		return messages
	}
	cleaned := make([]core.ChatMessage, len(messages))
	copy(cleaned, messages)
	last.Content = text[:len(text)-len(token)]
	cleaned[len(cleaned)-1] = last
	return cleaned
}

func streamInceptionSpecialEndpoint(self *OpenAI, ctx context.Context, path string, messages []core.ChatMessage, opts core.CompletionOptions, emit func(core.ChatMessage) error) error {
	base, err := url.Parse(self.APIBase)
	if err != nil {
		return err
	}
	endpoint := base.ResolveReference(&url.URL{Path: strings.TrimSuffix(base.Path, "/") + "/" + path}).String()
	headers := map[string]string{
		"Content-Type":  "application/json",
		"Accept":        "application/json",
		"Authorization": "Bearer " + self.APIKey,
	}
	body := map[string]any{
		"model":             opts.Model,
		"messages":          messages,
		"max_tokens":        opts.MaxTokens,
		"temperature":       opts.Temperature,
		"top_p":             opts.TopP,
		"frequency_penalty": opts.FrequencyPenalty,
		"presence_penalty":  opts.PresencePenalty,
		"stop":              opts.Stop,
		"stream":            true,
	}
	resp, err := fetchWithClient(ctx, self.HTTPClient, "POST", endpoint, encodeJSON(body), headers)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return streamSSEJSON(resp.Body, func(chunk map[string]any) error {
		choices, _ := chunk["choices"].([]any)
		if len(choices) == 0 {
			return nil
		}
		choice, _ := choices[0].(map[string]any)
		delta, _ := choice["delta"].(map[string]any)
		if content := str(delta["content"]); content != "" {
			return emit(core.ChatMessage{Role: "assistant", Content: content})
		}
		return nil
	})
}

func ptrFloat(v float64) *float64 { return &v }

func ptrInt(v int) *int { return &v }
