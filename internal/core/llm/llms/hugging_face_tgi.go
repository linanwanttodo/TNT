// 文件用途：Hugging Face TGI（Text Generation Inference）provider，构造时异步拉取 /info 补全模型与窗口。
// 来源：core/llm/llms/HuggingFaceTGI.ts
package llms

import (
	"context"
	"fmt"
	"net/url"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
)

const huggingFaceTGIMaxStopTokens = 4

// HuggingFaceTGI 是 Hugging Face TGI provider。
type HuggingFaceTGI struct {
	llm.BaseLLM
}

// NewHuggingFaceTGI 构造 TGI provider 并异步请求 /info。
func NewHuggingFaceTGI(options llm.LLMOptions) *HuggingFaceTGI {
	if options.APIBase == "" {
		options.APIBase = "http://localhost:8080/"
	}
	t := &HuggingFaceTGI{BaseLLM: llm.NewBaseLLM("huggingface-tgi", options)}
	t.StreamCompleteHook = t.streamComplete
	go func() {
		ctx := context.Background()
		base, err := url.Parse(ensureTrailingSlash(t.APIBase))
		if err != nil {
			fmt.Printf("Failed to list models for HuggingFace TGI: %s\n", err.Error())
			return
		}
		endpoint := base.ResolveReference(&url.URL{Path: "info"}).String()
		resp, err := t.Fetch(ctx, "GET", endpoint, nil, nil)
		if err != nil {
			fmt.Printf("Failed to list models for HuggingFace TGI: %s\n", err.Error())
			return
		}
		if resp.StatusCode != 200 {
			text, _ := responseText(resp)
			fmt.Println("Error calling Hugging Face TGI /info endpoint: ", text)
			return
		}
		json, err := responseJSON(resp)
		if err != nil {
			fmt.Printf("Failed to list models for HuggingFace TGI: %s\n", err.Error())
			return
		}
		t.Model = str(json["model_id"])
		// max_input_length 作为声明的上下文窗口（解析失败时保持原值）。
		if maxInput, ok := json["max_input_length"].(float64); ok {
			t.ContextLengthOverride = int(maxInput)
		}
	}()
	return t
}

func (t *HuggingFaceTGI) convertArgs(options core.CompletionOptions, _ string) map[string]any {
	maxStop := huggingFaceTGIMaxStopTokens
	if t.MaxStopWords > 0 {
		maxStop = t.MaxStopWords
	}
	var stop []string
	if len(options.Stop) > maxStop {
		stop = options.Stop[:maxStop]
	} else {
		stop = options.Stop
	}
	args := map[string]any{"best_of": 1}
	setPointer(args, "max_new_tokens", options.MaxTokens)
	setPointer(args, "temperature", options.Temperature)
	setPointer(args, "top_p", options.TopP)
	setPointer(args, "top_k", options.TopK)
	setPointer(args, "presence_penalty", options.PresencePenalty)
	setPointer(args, "frequency_penalty", options.FrequencyPenalty)
	setSlice(args, "stop", stop)
	return args
}

func (t *HuggingFaceTGI) streamComplete(ctx context.Context, prompt string, options core.CompletionOptions, emit func(string) error) (core.PromptLog, error) {
	args := t.convertArgs(options, prompt)
	base, err := url.Parse(ensureTrailingSlash(t.APIBase))
	if err != nil {
		return core.PromptLog{}, err
	}
	endpoint := base.ResolveReference(&url.URL{Path: "generate_stream"}).String()
	body := map[string]any{"inputs": prompt, "parameters": args}
	headers := map[string]string{"Content-Type": "application/json"}
	resp, err := t.Fetch(ctx, "POST", endpoint, encodeJSON(body), headers)
	if err != nil {
		return core.PromptLog{}, err
	}
	defer resp.Body.Close()
	err = streamSSEJSON(resp.Body, func(value map[string]any) error {
		token, _ := value["token"].(map[string]any)
		return emit(str(token["text"]))
	})
	return core.PromptLog{}, err
}
