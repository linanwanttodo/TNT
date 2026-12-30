// 文件用途：Replicate provider（HTTP predictions API，含模型别名表、流式输出与错误映射）。
// 来源：core/llm/llms/Replicate.ts
package llms

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

var replicateModelIDs = map[string]string{
	"codellama-7b":           "meta/codellama-7b-instruct:aac3ab196f8a75729aab9368cd45ea6ad3fc793b6cda93b1ded17299df369332",
	"codellama-13b":          "meta/codellama-13b-instruct:a5e2d67630195a09b96932f5fa541fe64069c97d40cd0b69cdd91919987d0e7f",
	"codellama-34b":          "meta/codellama-34b-instruct:eeb928567781f4e90d2aba57a51baef235de53f907c214a4ab42adabf5bb9736",
	"codellama-70b":          "meta/codellama-70b-instruct:a279116fe47a0f65701a8817188601e2fe8f4b9e04a518789655ea7b995851bf",
	"llama2-7b":              "meta/llama-2-7b-chat",
	"llama2-13b":             "meta/llama-2-13b-chat",
	"llama3-8b":              "meta/meta-llama-3-8b-instruct",
	"llama3-70b":             "meta/meta-llama-3-70b-instruct",
	"llama3.1-8b":            "meta/meta-llama-3.1-8b-instruct",
	"llama3.1-70b":           "meta/meta-llama-3.1-70b-instruct",
	"llama3.1-405b":          "meta/meta-llama-3.1-405b-instruct",
	"zephyr-7b":              "nateraw/zephyr-7b-beta:b79f33de5c6c4e34087d44eaea4a9d98ce5d3f3a09522f7328eea0685003a931",
	"mistral-7b":             "mistralai/mistral-7b-instruct-v0.1:83b6a56e7c828e667f21fd596c338fd4f0039b46bcfa18d973e8e70e455fda70",
	"mistral-8x7b":           "mistralai/mixtral-8x7b-instruct-v0.1",
	"wizardcoder-34b":        "andreasjansson/wizardcoder-python-34b-v1-gguf:67eed332a5389263b8ede41be3ee7dc119fa984e2bde287814c4abed19a45e54",
	"neural-chat-7b":         "tomasmcm/neural-chat-7b-v3-1:acb450496b49e19a1e410b50c574a34acacd54820bc36c19cbfe05148de2ba57",
	"deepseek-7b":            "kcaverly/deepseek-coder-33b-instruct-gguf",
	"phind-codellama-34b":    "kcaverly/phind-codellama-34b-v2-gguf",
	"claude-4-sonnet-latest": "anthropic/claude-4-sonnet",
}

// Replicate 是 replicate provider。
type Replicate struct {
	*providerBase
}

// NewReplicate 创建 Replicate 实例。
func NewReplicate(options core.LLMOptions) *Replicate {
	b := newProviderBase("replicate", core.LLMOptions{}, options)
	r := &Replicate{providerBase: b}
	b.streamCompleteHook = func(ctx context.Context, prompt string, options core.CompletionOptions, emit func(string) error) error {
		model, args := r.convertArgs(options, prompt)
		return r.streamPrediction(ctx, model, args, func(text string) error {
			return emit(text)
		})
	}
	b.completeHook = func(ctx context.Context, prompt string, options core.CompletionOptions) (string, error) {
		model, args := r.convertArgs(options, prompt)
		return r.runPrediction(ctx, model, args)
	}
	b.streamChatHook = func(ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, emit func(core.ChatMessage) error) error {
		if b.APIKey == "" {
			return errors.New("You need to use an API key")
		}
		model, args := r.convertChatArgs(options, messages)
		err := r.streamPrediction(ctx, model, args, func(text string) error {
			return emit(core.ChatMessage{Role: "assistant", Content: text})
		})
		if err != nil {
			msg := err.Error()
			if strings.Contains(msg, "authentication") {
				return errors.New("Replicate API authentication failed. Please check your API key")
			}
			if strings.Contains(msg, "model not found") {
				return fmt.Errorf("Model \"%s\" not found on Replicate. Please check the model name or use another model.", options.Model)
			}
			return err
		}
		return nil
	}
	return r
}

func (r *Replicate) convertArgs(options core.CompletionOptions, prompt string) (string, map[string]any) {
	model := resolveReplicateModel(replicateModelIDs[options.Model], options.Model)
	return model, map[string]any{
		"input": map[string]any{"prompt": prompt, "message": prompt},
	}
}

func resolveReplicateModel(mapped, fallback string) string {
	if mapped != "" {
		return mapped
	}
	return fallback
}

func (r *Replicate) convertChatArgs(options core.CompletionOptions, messages []core.ChatMessage) (string, map[string]any) {
	var prompt strings.Builder
	var systemPrompt strings.Builder
	for _, message := range messages {
		content := util.RenderChatMessage(message)
		switch message.Role {
		case "system":
			systemPrompt.WriteString("System: " + content + "\n\n")
		case "user":
			prompt.WriteString("Human: " + content + "\n\n")
		case "assistant":
			prompt.WriteString("Assistant: " + content + "\n\n")
		}
	}
	if !strings.HasSuffix(prompt.String(), "Assistant: ") {
		prompt.WriteString("Assistant: ")
	}
	maxTokens := 2048
	if options.MaxTokens != nil && *options.MaxTokens != 0 {
		maxTokens = *options.MaxTokens
	}
	input := map[string]any{
		"prompt":            prompt.String(),
		"system_prompt":     systemPrompt.String(),
		"max_tokens":        maxTokens,
		"extended_thinking": derefBool(options.Reasoning),
	}
	if rb := options.ReasoningBudgetTokens; rb != nil && *rb != 0 {
		input["thinking_budget_tokens"] = *rb
	}
	model := resolveReplicateModel(replicateModelIDs[options.Model], options.Model)
	return model, map[string]any{"input": input}
}

func derefBool(v *bool) any {
	if v == nil {
		return nil
	}
	return *v
}

// predictionRequest 构造 predictions 请求体：带版本哈希走 version，否则走 model。
func (r *Replicate) predictionRequest(model string, args map[string]any) map[string]any {
	body := map[string]any{"input": args["input"]}
	if name, version, ok := strings.Cut(model, ":"); ok {
		body["version"] = version
	} else {
		body["model"] = name
	}
	return body
}

func (r *Replicate) streamPrediction(ctx context.Context, model string, args map[string]any, onOutput func(string) error) error {
	payload, err := json.Marshal(r.predictionRequest(model, args))
	if err != nil {
		return err
	}
	headers := map[string]string{
		"Authorization": "Bearer " + r.APIKey,
		"Content-Type":  "application/json",
		"Accept":        "text/event-stream",
		"Prefer":        "wait=60",
	}
	resp, err := r.fetch(ctx, http.MethodPost, "https://api.replicate.com/v1/predictions", headers, payload)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	event := ""
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		switch {
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if event == "output" {
				var text string
				if json.Unmarshal([]byte(payload), &text) == nil {
					if err := onOutput(text); err != nil {
						return err
					}
				} else {
					if err := onOutput(payload); err != nil {
						return err
					}
				}
			}
		}
	}
	return scanner.Err()
}

func (r *Replicate) runPrediction(ctx context.Context, model string, args map[string]any) (string, error) {
	payload, err := json.Marshal(r.predictionRequest(model, args))
	if err != nil {
		return "", err
	}
	headers := map[string]string{
		"Authorization": "Bearer " + r.APIKey,
		"Content-Type":  "application/json",
		"Prefer":        "wait=60",
	}
	resp, err := r.fetch(ctx, http.MethodPost, "https://api.replicate.com/v1/predictions", headers, payload)
	if err != nil {
		return "", err
	}
	var out struct {
		Output any `json:"output"`
	}
	if err := readJSON(resp, &out); err != nil {
		return "", err
	}
	switch v := out.Output.(type) {
	case string:
		return v, nil
	case []any:
		if len(v) > 0 {
			if s, ok := v[0].(string); ok {
				return s, nil
			}
		}
	}
	return "", nil
}
