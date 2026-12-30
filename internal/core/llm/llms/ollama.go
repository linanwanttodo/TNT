// 文件用途：Ollama 本地 provider（/api/chat、/api/generate、/api/embed、/api/tags、
// 模型信息探测与拉取安装）。
// 来源：core/llm/llms/Ollama.ts
package llms

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"

	"github.com/google/uuid"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ollamaModelMap 把 continue 的模型短名映射到 Ollama 实际模型名。
var ollamaModelMap = map[string]string{
	"mistral-7b":          "mistral:7b",
	"mixtral-8x7b":        "mixtral:8x7b",
	"llama2-7b":           "llama2:7b",
	"llama2-13b":          "llama2:13b",
	"codellama-7b":        "codellama:7b",
	"codellama-13b":       "codellama:13b",
	"codellama-34b":       "codellama:34b",
	"codellama-70b":       "codellama:70b",
	"llama3-8b":           "llama3:8b",
	"llama3-70b":          "llama3:70b",
	"llama3.1-8b":         "llama3.1:8b",
	"llama3.1-70b":        "llama3.1:70b",
	"llama3.1-405b":       "llama3.1:405b",
	"llama3.2-1b":         "llama3.2:1b",
	"llama3.2-3b":         "llama3.2:3b",
	"llama3.2-11b":        "llama3.2:11b",
	"llama3.2-90b":        "llama3.2:90b",
	"phi-2":               "phi:2.7b",
	"phind-codellama-34b": "phind-codellama:34b-v2",
	"qwen2.5-coder-0.5b":  "qwen2.5-coder:0.5b",
	"qwen2.5-coder-1.5b":  "qwen2.5-coder:1.5b",
	"qwen2.5-coder-3b":    "qwen2.5-coder:3b",
	"qwen2.5-coder-7b":    "qwen2.5-coder:7b",
	"qwen2.5-coder-14b":   "qwen2.5-coder:14b",
	"qwen2.5-coder-32b":   "qwen2.5-coder:32b",
	"wizardcoder-7b":      "wizardcoder:7b-python",
	"wizardcoder-13b":     "wizardcoder:13b-python",
	"wizardcoder-34b":     "wizardcoder:34b-python",
	"zephyr-7b":           "zephyr:7b",
	"codeup-13b":          "codeup:13b",
	"deepseek-1b":         "deepseek-coder:1.3b",
	"deepseek-7b":         "deepseek-coder:6.7b",
	"deepseek-33b":        "deepseek-coder:33b",
	"neural-chat-7b":      "neural-chat:7b-v3.3",
	"starcoder-1b":        "starcoder:1b",
	"starcoder-3b":        "starcoder:3b",
	"starcoder2-3b":       "starcoder2:3b",
	"stable-code-3b":      "stable-code:3b",
	"granite-code-3b":     "granite-code:3b",
	"granite-code-8b":     "granite-code:8b",
	"granite-code-20b":    "granite-code:20b",
	"granite-code-34b":    "granite-code:34b",
}

// ollamaModelParamRE 匹配 /api/show parameters 里的 `key value` 行。
var ollamaModelParamRE = regexp.MustCompile(`^(\S+)\s+((?:".*")|\S+)$`)

// ollamaChatMessage 是发往 Ollama 的对话消息。
type ollamaChatMessage struct {
	Role      string           `json:"role"`
	Content   string           `json:"content"`
	Images    []string         `json:"images,omitempty"`
	Thinking  string           `json:"thinking,omitempty"`
	ToolCalls []ollamaToolCall `json:"tool_calls,omitempty"`
}

type ollamaToolCall struct {
	Function ollamaToolCallFunction `json:"function"`
}

type ollamaToolCallFunction struct {
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
}

// ollamaThinkLevel 把 reasoningEffort 映射到 Ollama 的 think 取值。
func ollamaThinkLevel(effort string) any {
	if effort == "" {
		return true
	}
	switch effort {
	case "off", "none":
		return false
	case "xhigh":
		return "max"
	case "minimal":
		return "low"
	}
	return effort
}

// Ollama 是 ollama provider。
type Ollama struct {
	*providerBase

	explicitContextLength bool
	fimSupported          bool
	modelInfoOnce         sync.Once
	modelInfoDone         chan struct{}

	installMu       sync.Mutex
	installingModel map[string]bool
}

// NewOllama 创建 Ollama 实例。
func NewOllama(options core.LLMOptions) *Ollama {
	defaults := core.LLMOptions{
		APIBase:               "http://localhost:11434/",
		Model:                 "codellama-7b",
		MaxEmbeddingBatchSize: 64,
	}
	b := newProviderBase("ollama", defaults, options)
	o := &Ollama{
		providerBase:    b,
		installingModel: map[string]bool{},
	}
	o.explicitContextLength = options.ContextLength > 0
	// Ollama 自身窗口语义：显式声明优先，否则等 /api/show 的 num_ctx，缺省 8192。
	b.DeclaredContextLength = 0
	if options.ContextLength > 0 {
		b.ContextLengthValue = options.ContextLength
	} else if b.ContextLengthValue == 0 {
		b.ContextLengthValue = 8192
	}

	b.streamChatHook = o.ollamaStreamChat
	b.streamCompleteHook = o.ollamaStreamComplete
	b.streamFimHook = o.ollamaStreamFim
	b.embedHook = o.ollamaEmbed
	b.listModelsHook = o.ollamaListModels
	b.supportsFimHook = func() bool { return o.fimSupported }
	return o
}

// ensureModelInfo 读取 /api/show 的 num_ctx、stop 与模板（FIM 推断），只执行一次。
func (o *Ollama) ensureModelInfo(ctx context.Context) {
	if o.Model == "AUTODETECT" {
		return
	}
	o.modelInfoOnce.Do(func() {
		o.modelInfoDone = make(chan struct{})
		defer close(o.modelInfoDone)
		headers := map[string]string{"Content-Type": "application/json"}
		if o.APIKey != "" {
			headers["Authorization"] = "Bearer " + o.APIKey
		}
		payload, _ := json.Marshal(map[string]any{"name": o.getModel()})
		resp, err := o.fetch(ctx, http.MethodPost, o.getEndpoint("api/show"), headers, payload)
		if err != nil || resp.StatusCode != http.StatusOK {
			return
		}
		var body struct {
			Parameters string `json:"parameters"`
			Template   string `json:"template"`
		}
		if err := readJSON(resp, &body); err != nil {
			return
		}
		if body.Parameters != "" {
			for _, line := range strings.Split(body.Parameters, "\n") {
				parts := ollamaModelParamRE.FindStringSubmatch(line)
				if len(parts) < 3 {
					continue
				}
				key, value := parts[1], parts[2]
				switch key {
				case "num_ctx":
					if !o.explicitContextLength {
						o.ContextLengthValue = parseIntSafe(value)
					}
				case "stop":
					var parsed string
					if err := json.Unmarshal([]byte(value), &parsed); err == nil {
						o.CompletionOptions.Stop = append(o.CompletionOptions.Stop, parsed)
					}
				}
			}
		}
		// 无接口查询 FIM 能力：模板中出现 ".Suffix" 即认为支持。
		o.fimSupported = strings.Contains(body.Template, ".Suffix")
	})
}

func (o *Ollama) getModel() string {
	if mapped, ok := ollamaModelMap[o.Model]; ok {
		return mapped
	}
	return o.Model
}

// getEndpoint 解析 Ollama 端点；二进制环境下 localhost 换 127.0.0.1。
func (o *Ollama) getEndpoint(endpoint string) string {
	base := o.APIBase
	if os.Getenv("IS_BINARY") != "" {
		base = strings.Replace(base, "localhost", "127.0.0.1", 1)
	}
	u, err := url.Parse(base)
	if err != nil {
		return base + endpoint
	}
	ref, err := url.Parse(endpoint)
	if err != nil {
		return base + endpoint
	}
	return u.ResolveReference(ref).String()
}

// getModelFileParams 把补全参数映射成 Ollama Modelfile options。
func (o *Ollama) getModelFileParams(options core.CompletionOptions) map[string]any {
	params := map[string]any{}
	if options.Temperature != nil {
		params["temperature"] = *options.Temperature
	}
	if options.TopP != nil {
		params["top_p"] = *options.TopP
	}
	if options.TopK != nil {
		params["top_k"] = *options.TopK
	}
	if options.MaxTokens != nil {
		params["num_predict"] = *options.MaxTokens
	}
	if len(options.Stop) > 0 {
		params["stop"] = options.Stop
	}
	params["num_ctx"] = o.ContextLength()
	if options.Mirostat != nil {
		params["mirostat"] = *options.Mirostat
	}
	if options.NumThreads != nil {
		params["num_thread"] = *options.NumThreads
	}
	if options.UseMmap != nil {
		params["use_mmap"] = *options.UseMmap
	}
	if options.MinP != nil {
		params["min_p"] = *options.MinP
	}
	if options.NumGpu != nil {
		params["num_gpu"] = *options.NumGpu
	}
	return params
}

// convertToOllamaMessage 把内部消息转成 Ollama 消息（含工具调用与图片）。
func (o *Ollama) convertToOllamaMessage(message core.ChatMessage) ollamaChatMessage {
	ollamaMessage := ollamaChatMessage{
		Role:    message.Role,
		Content: util.RenderChatMessage(message),
	}
	if message.Role == "assistant" && len(message.ToolCalls) > 0 {
		calls := make([]ollamaToolCall, 0, len(message.ToolCalls))
		for _, tc := range message.ToolCalls {
			if tc.Function == nil || tc.Function.Name == "" {
				continue
			}
			args := map[string]any{}
			if tc.Function.Arguments != "" {
				if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil {
					args = map[string]any{}
				}
			}
			calls = append(calls, ollamaToolCall{
				Function: ollamaToolCallFunction{
					Name:      tc.Function.Name,
					Arguments: args,
				},
			})
		}
		if len(calls) > 0 {
			ollamaMessage.ToolCalls = calls
		}
	}
	if parts, ok := message.Content.([]core.MessagePart); ok {
		var images []string
		for _, part := range parts {
			if part.Type == "imageUrl" && part.ImageURL != nil && part.ImageURL.URL != "" {
				if image, ok := util.ExtractBase64FromDataURL(part.ImageURL.URL); ok && image != "" {
					images = append(images, image)
				}
			}
		}
		if len(images) > 0 {
			ollamaMessage.Images = images
		}
	}
	return ollamaMessage
}

// reorderMessagesForToolCompat 把紧跟 tool 消息之后的 system 消息前移，
// 避免 Mistral/Ministral 拒绝 `tool → system` 序列。
func (o *Ollama) reorderMessagesForToolCompat(messages []ollamaChatMessage) []ollamaChatMessage {
	result := make([]ollamaChatMessage, len(messages))
	copy(result, messages)
	for i := 1; i < len(result); i++ {
		if result[i].Role == "system" && result[i-1].Role == "tool" {
			insertIdx := i - 1
			for insertIdx > 0 && result[insertIdx-1].Role == "tool" {
				insertIdx--
			}
			if insertIdx > 0 && result[insertIdx-1].Role == "assistant" {
				insertIdx--
			}
			sysMsg := result[i]
			result = append(result[:i], result[i+1:]...)
			result = append(result[:insertIdx], append([]ollamaChatMessage{sysMsg}, result[insertIdx:]...)...)
		}
	}
	return result
}

// getGenerateOptions 构造 /api/generate 请求体。
func (o *Ollama) getGenerateOptions(options core.CompletionOptions, prompt, suffix string) map[string]any {
	keepAlive := 1800
	if options.KeepAlive != nil {
		keepAlive = *options.KeepAlive
	}
	body := map[string]any{
		"model":      o.getModel(),
		"prompt":     prompt,
		"options":    o.getModelFileParams(options),
		"keep_alive": keepAlive,
		"stream":     options.Stream == nil || *options.Stream,
	}
	if suffix != "" {
		body["suffix"] = suffix
	}
	if options.Raw != nil {
		body["raw"] = *options.Raw
	}
	return body
}

// ollamaHeaders 返回 Ollama 请求头。
func (o *Ollama) ollamaHeaders() map[string]string {
	headers := map[string]string{"Content-Type": "application/json"}
	if o.APIKey != "" {
		headers["Authorization"] = "Bearer " + o.APIKey
	}
	return headers
}

// ollamaStreamComplete 调用 /api/generate 并解析 NDJSON 响应。
func (o *Ollama) ollamaStreamComplete(ctx context.Context, prompt string, options core.CompletionOptions, emit func(string) error) error {
	o.ensureModelInfo(ctx)
	payload, err := json.Marshal(o.getGenerateOptions(options, prompt, ""))
	if err != nil {
		return err
	}
	resp, err := o.fetch(ctx, http.MethodPost, o.getEndpoint("api/generate"), o.ollamaHeaders(), payload)
	if err != nil {
		return err
	}
	return o.scanNDJSON(resp, func(line string) error {
		var parsed map[string]any
		if err := json.Unmarshal([]byte(line), &parsed); err != nil {
			return fmt.Errorf("Error parsing Ollama response: %v %s", err, line)
		}
		if errMsg, ok := parsed["error"].(string); ok {
			return errors.New(errMsg)
		}
		text, _ := parsed["response"].(string)
		return emit(text)
	})
}

// scanNDJSON 按行解析响应体中的 JSON 行。
func (o *Ollama) scanNDJSON(resp *http.Response, onLine func(string) error) error {
	defer resp.Body.Close()
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if err := onLine(line); err != nil {
			return err
		}
	}
	return scanner.Err()
}

// ollamaStreamChat 调用 /api/chat 并解析流式或整包响应。
func (o *Ollama) ollamaStreamChat(ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, emit func(core.ChatMessage) error) error {
	o.ensureModelInfo(ctx)
	converted := make([]ollamaChatMessage, 0, len(messages))
	for _, message := range messages {
		converted = append(converted, o.convertToOllamaMessage(message))
	}
	ollamaMessages := o.reorderMessagesForToolCompat(converted)
	keepAlive := 1800
	if options.KeepAlive != nil {
		keepAlive = *options.KeepAlive
	}
	stream := options.Stream == nil || *options.Stream
	chatOptions := map[string]any{
		"model":      o.getModel(),
		"messages":   ollamaMessages,
		"options":    o.getModelFileParams(options),
		"keep_alive": keepAlive,
		"stream":     stream,
	}
	if options.Reasoning != nil {
		if *options.Reasoning {
			chatOptions["think"] = ollamaThinkLevel(options.ReasoningEffort)
		} else {
			chatOptions["think"] = false
		}
	}
	if options.ResponseFormat != nil {
		chatOptions["format"] = options.ResponseFormat
	}
	if len(options.Tools) > 0 && len(ollamaMessages) > 0 && ollamaMessages[len(ollamaMessages)-1].Role == "user" {
		tools := make([]map[string]any, 0, len(options.Tools))
		for _, tool := range options.Tools {
			fn := map[string]any{"name": tool.Function.Name}
			if tool.Function.Description != "" {
				fn["description"] = tool.Function.Description
			}
			if tool.Function.Parameters != nil {
				fn["parameters"] = tool.Function.Parameters
			}
			tools = append(tools, map[string]any{"type": "function", "function": fn})
		}
		chatOptions["tools"] = tools
	}
	payload, err := json.Marshal(chatOptions)
	if err != nil {
		return err
	}
	resp, err := o.fetch(ctx, http.MethodPost, o.getEndpoint("api/chat"), o.ollamaHeaders(), payload)
	if err != nil {
		return err
	}
	isThinking := false
	convert := func(raw map[string]any) ([]core.ChatMessage, error) {
		if errMsg, ok := raw["error"].(string); ok {
			return nil, errors.New(errMsg)
		}
		// n8n 风格事件：{"type": ..., "content": ...}
		if _, ok := raw["type"]; ok {
			content, _ := raw["content"].(string)
			if content == "<think>" {
				isThinking = true
			}
			if isThinking && content != "" {
				if content == "</think>" {
					isThinking = false
				}
				return []core.ChatMessage{{Role: "thinking", Content: content}}, nil
			}
			if content != "" {
				return []core.ChatMessage{{Role: "assistant", Content: content}}, nil
			}
			return nil, nil
		}
		message, _ := raw["message"].(map[string]any)
		if message == nil {
			return nil, nil
		}
		role, _ := message["role"].(string)
		content, _ := message["content"].(string)
		thinking, _ := message["thinking"].(string)
		if role == "tool" {
			return nil, errors.New("Unexpected message received from Ollama with role = tool")
		}
		if role == "assistant" {
			var thinkingMessage *core.ChatMessage
			if thinking != "" {
				thinkingMessage = &core.ChatMessage{Role: "thinking", Content: thinking}
			}
			rawToolCalls, _ := message["tool_calls"].([]any)
			if thinkingMessage != nil && content == "" && len(rawToolCalls) == 0 {
				return []core.ChatMessage{*thinkingMessage}, nil
			}
			chatMessage := core.ChatMessage{Role: "assistant", Content: content}
			if len(rawToolCalls) > 0 {
				for _, item := range rawToolCalls {
					tc, _ := item.(map[string]any)
					if tc == nil {
						continue
					}
					fn, _ := tc["function"].(map[string]any)
					if fn == nil {
						continue
					}
					name, _ := fn["name"].(string)
					argsBytes, _ := json.Marshal(fn["arguments"])
					chatMessage.ToolCalls = append(chatMessage.ToolCalls, core.ToolCallDelta{
						Type: "function",
						ID:   "tc_" + uuid.NewString(),
						Function: &core.ToolCallFunction{
							Name:      name,
							Arguments: string(argsBytes),
						},
					})
				}
			}
			if done, _ := raw["done"].(bool); done {
				completionTokens := parseIntSafe(fmt.Sprintf("%v", raw["eval_count"]))
				promptTokens := parseIntSafe(fmt.Sprintf("%v", raw["prompt_eval_count"]))
				chatMessage.Usage = &core.Usage{
					CompletionTokens: completionTokens,
					PromptTokens:     promptTokens,
				}
			}
			if thinkingMessage != nil {
				return []core.ChatMessage{*thinkingMessage, chatMessage}, nil
			}
			return []core.ChatMessage{chatMessage}, nil
		}
		return []core.ChatMessage{{Role: role, Content: content}}, nil
	}

	if !stream {
		if resp.StatusCode == 499 {
			return nil
		}
		var raw map[string]any
		if err := readJSON(resp, &raw); err != nil {
			return err
		}
		msgs, err := convert(raw)
		if err != nil {
			return err
		}
		for _, msg := range msgs {
			if err := emit(msg); err != nil {
				return err
			}
		}
		return nil
	}
	return o.scanNDJSON(resp, func(line string) error {
		var raw map[string]any
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			return fmt.Errorf("Error parsing Ollama response: %v %s", err, line)
		}
		msgs, err := convert(raw)
		if err != nil {
			return err
		}
		for _, msg := range msgs {
			if err := emit(msg); err != nil {
				return err
			}
		}
		return nil
	})
}

// ollamaStreamFim 调用 /api/generate（带 suffix）做 FIM。
func (o *Ollama) ollamaStreamFim(ctx context.Context, prefix, suffix string, options core.CompletionOptions, emit func(string) error) error {
	o.ensureModelInfo(ctx)
	payload, err := json.Marshal(o.getGenerateOptions(options, prefix, suffix))
	if err != nil {
		return err
	}
	resp, err := o.fetch(ctx, http.MethodPost, o.getEndpoint("api/generate"), o.ollamaHeaders(), payload)
	if err != nil {
		return err
	}
	return o.scanNDJSON(resp, func(line string) error {
		var parsed map[string]any
		if err := json.Unmarshal([]byte(line), &parsed); err != nil {
			return fmt.Errorf("Error parsing Ollama response: %v %s", err, line)
		}
		if text, ok := parsed["response"].(string); ok {
			return emit(text)
		}
		if errMsg, ok := parsed["error"].(string); ok {
			return errors.New(errMsg)
		}
		return nil
	})
}

// ollamaListModels 调用 /api/tags 列出本地模型。
func (o *Ollama) ollamaListModels(ctx context.Context) ([]string, error) {
	resp, err := o.fetch(ctx, http.MethodGet, o.getEndpoint("api/tags"), o.ollamaHeaders(), nil)
	if err != nil {
		return nil, err
	}
	var data struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := readJSON(resp, &data); err != nil {
		return nil, err
	}
	if !respIsOK(resp) {
		return nil, errors.New("Failed to list Ollama models. Make sure Ollama is running.")
	}
	out := make([]string, 0, len(data.Models))
	for _, m := range data.Models {
		out = append(out, m.Name)
	}
	return out, nil
}

// ollamaEmbed 调用 /api/embed 生成向量。
func (o *Ollama) ollamaEmbed(ctx context.Context, chunks []string) ([][]float64, error) {
	payload, err := json.Marshal(map[string]any{
		"model": o.Model,
		"input": chunks,
	})
	if err != nil {
		return nil, err
	}
	resp, err := o.fetch(ctx, http.MethodPost, o.getEndpoint("api/embed"), o.ollamaHeaders(), payload)
	if err != nil {
		return nil, err
	}
	if !respIsOK(resp) {
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return nil, fmt.Errorf("Failed to embed chunk: %s", string(raw))
	}
	var data struct {
		Embeddings [][]float64 `json:"embeddings"`
	}
	if err := readJSON(resp, &data); err != nil {
		return nil, err
	}
	if len(data.Embeddings) == 0 {
		return nil, errors.New("Ollama generated empty embedding")
	}
	return data.Embeddings, nil
}

// InstallModel 从 Ollama registry 拉取模型并上报进度。
func (o *Ollama) InstallModel(ctx context.Context, modelName string, progressReporter func(task string, increment, total float64)) error {
	info := util.GetRemoteModelInfo(ctx, modelName)
	if info == nil {
		return fmt.Errorf("'%s' not found in the Ollama registry!", modelName)
	}
	if err := o.beginInstall(modelName); err != nil {
		return err
	}
	defer o.endInstall(modelName)

	payload, _ := json.Marshal(map[string]any{"name": modelName})
	headers := map[string]string{
		"Content-Type":  "application/json",
		"Authorization": "Bearer " + o.APIKey,
	}
	resp, err := o.fetch(ctx, http.MethodPost, o.getEndpoint("api/pull"), headers, payload)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var data map[string]any
		if err := json.Unmarshal([]byte(line), &data); err != nil {
			continue
		}
		if progressReporter != nil {
			status, _ := data["status"].(string)
			completed, _ := data["completed"].(float64)
			total, _ := data["total"].(float64)
			progressReporter(status, completed, total)
		}
	}
	return scanner.Err()
}

// IsInstallingModel 报告模型是否正在安装。
func (o *Ollama) IsInstallingModel(_ context.Context, modelName string) (bool, error) {
	o.installMu.Lock()
	defer o.installMu.Unlock()
	return o.installingModel[modelName], nil
}

func (o *Ollama) beginInstall(modelName string) error {
	o.installMu.Lock()
	defer o.installMu.Unlock()
	if o.installingModel[modelName] {
		return fmt.Errorf("Model '%s' is already being installed.", modelName)
	}
	o.installingModel[modelName] = true
	return nil
}

func (o *Ollama) endInstall(modelName string) {
	o.installMu.Lock()
	defer o.installMu.Unlock()
	delete(o.installingModel, modelName)
}
