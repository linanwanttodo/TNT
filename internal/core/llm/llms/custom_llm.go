// 文件用途：用户自定义 LLM（config.ts 里传入 streamCompletion / streamChat 回调）以及本包共用的
// SSE/JSON/消息内容小工具。
// 来源：core/llm/llms/CustomLLM.ts
package llms

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// CustomFetch 是注入到用户回调里的 fetch：与 BaseLLM.Fetch 语义一致。
type CustomFetch func(ctx context.Context, method, url string, body []byte, headers map[string]string) (*http.Response, error)

// CustomStreamCompletion 对应 TS 的 streamCompletion 异步生成器（改用 emit 回调表达）。
type CustomStreamCompletion func(ctx context.Context, prompt string, options core.CompletionOptions, doFetch CustomFetch, emit func(string) error) error

// CustomStreamChat 对应 TS 的 streamChat 异步生成器；回调可用 role=assistant 的文本或完整消息。
type CustomStreamChat func(ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, doFetch CustomFetch, emit func(core.ChatMessage) error) error

// CustomLLMConfig 是构造 CustomLLM 时的用户配置（对应 TS core.CustomLLM）。
type CustomLLMConfig struct {
	Options          llm.LLMOptions
	StreamCompletion CustomStreamCompletion
	StreamChat       CustomStreamChat
}

// CustomLLM 是用户自定义模型实现。
type CustomLLM struct {
	llm.BaseLLM
	customStreamCompletion CustomStreamCompletion
	customStreamChat       CustomStreamChat
}

// NewCustomLLM 构造自定义模型；未给 model 时用 "custom"。
func NewCustomLLM(custom CustomLLMConfig) *CustomLLM {
	options := custom.Options
	if options.Model == "" {
		options.Model = "custom"
	}
	c := &CustomLLM{
		BaseLLM:                llm.NewBaseLLM("custom", options),
		customStreamCompletion: custom.StreamCompletion,
		customStreamChat:       custom.StreamChat,
	}
	c.StreamChatHook = c.streamChat
	c.StreamCompleteHook = c.streamComplete
	return c
}

func (c *CustomLLM) streamChat(ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, emit func(core.ChatMessage) error) (core.PromptLog, error) {
	if c.customStreamChat == nil {
		return core.PromptLog{}, errors.New("Either streamCompletion or streamChat must be defined in a custom LLM in config.ts")
	}
	doFetch := func(ctx context.Context, method, url string, body []byte, headers map[string]string) (*http.Response, error) {
		return c.Fetch(ctx, method, url, body, headers)
	}
	err := c.customStreamChat(ctx, messages, options, doFetch, func(content core.ChatMessage) error {
		return emit(content)
	})
	return core.PromptLog{}, err
}

func (c *CustomLLM) streamComplete(ctx context.Context, prompt string, options core.CompletionOptions, emit func(string) error) (core.PromptLog, error) {
	doFetch := func(ctx context.Context, method, url string, body []byte, headers map[string]string) (*http.Response, error) {
		return c.Fetch(ctx, method, url, body, headers)
	}
	if c.customStreamCompletion != nil {
		err := c.customStreamCompletion(ctx, prompt, options, doFetch, emit)
		return core.PromptLog{}, err
	}
	if c.customStreamChat != nil {
		in := []core.ChatMessage{{Role: "user", Content: prompt}}
		err := c.customStreamChat(ctx, in, options, doFetch, func(content core.ChatMessage) error {
			return emit(util.RenderChatMessage(content))
		})
		return core.PromptLog{}, err
	}
	return core.PromptLog{}, errors.New("Either streamCompletion or streamChat must be defined in a custom LLM in config.ts")
}

// streamSSEJSON 逐帧读取 `data:` 负载并解析为 JSON 对象，供各 provider 复用。
// 遇到 `[DONE]` 结束；解析失败的帧直接跳过（与 @tnt/fetch 的 streamSse 行为一致）。
func streamSSEJSON(r io.Reader, emit func(map[string]any) error) error {
	scanner := bufio.NewScanner(r)
	// 单帧可能很大（大段文本或 base64），放宽扫描缓冲到 8MB。
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, ":") {
			continue
		}
		var data string
		if strings.HasPrefix(line, "data:") {
			data = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		} else {
			// 兼容未带 `data:` 前缀的原始 JSON 行（个别本地服务直接吐 NDJSON）。
			data = line
		}
		if data == "" || data == "[DONE]" {
			continue
		}
		var value map[string]any
		if err := json.Unmarshal([]byte(data), &value); err != nil {
			continue
		}
		if err := emit(value); err != nil {
			return err
		}
	}
	return scanner.Err()
}

// streamResponseLines 逐行读取响应体（Gemini 流式响应是 JSON 数组分片，按行解析）。
func streamResponseLines(r io.Reader, emit func(string) error) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		if err := emit(scanner.Text()); err != nil {
			return err
		}
	}
	return scanner.Err()
}

// encodeJSON 把请求体编码为 JSON 字节，失败时返回空串。
func encodeJSON(v any) []byte {
	data, err := json.Marshal(v)
	if err != nil {
		return []byte("null")
	}
	return data
}

// decodeJSONMap 解析响应体为 map（失败返回空 map）。
func decodeJSONMap(data []byte) map[string]any {
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return map[string]any{}
	}
	return out
}

// messageContentText 把 string / []MessagePart 形态的 content 统一抽取纯文本（分片换行拼接）。
func messageContentText(content any) (string, bool) {
	if text, ok := content.(string); ok {
		return text, true
	}
	return "", false
}

// messageContentParts 把 content 统一为分片数组；string 会被包成一个文本分片。
func messageContentParts(content any) []core.MessagePart {
	if text, ok := content.(string); ok {
		return []core.MessagePart{{Type: "text", Text: text}}
	}
	switch parts := content.(type) {
	case []core.MessagePart:
		return parts
	case []any:
		out := make([]core.MessagePart, 0, len(parts))
		for _, item := range parts {
			switch p := item.(type) {
			case core.MessagePart:
				out = append(out, p)
			case *core.MessagePart:
				if p != nil {
					out = append(out, *p)
				}
			case map[string]any:
				part := core.MessagePart{Type: str(p["type"]), Text: str(p["text"])}
				if img, ok := p["imageUrl"].(map[string]any); ok {
					part.ImageURL = &core.ImageURLPart{URL: str(img["url"])}
				}
				if audio, ok := p["audio"].(map[string]any); ok {
					part.Audio = &core.AudioPart{Data: str(audio["data"]), Format: str(audio["format"])}
				}
				out = append(out, part)
			}
		}
		return out
	}
	return nil
}

// str 把小工具：把 JSON 解码出的 any 转成字符串。
func str(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// number 把 JSON 解码出的 any 转成 float64；bool/字符串数字返回 0。
func number(v any) float64 {
	if n, ok := v.(float64); ok {
		return n
	}
	return 0
}

// mergeHeaders 合并请求头，后者覆盖前者；值为空串的键也会保留（与 TS 的对象展开一致）。
func mergeHeaders(base, extra map[string]string) map[string]string {
	out := make(map[string]string, len(base)+len(extra))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

// responseJSON 读取整个响应体并解析为 map。
func responseJSON(resp *http.Response) (map[string]any, error) {
	if resp == nil || resp.Body == nil {
		return map[string]any{}, nil
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	return decodeJSONMap(data), nil
}

// responseText 读取整个响应体为字符串。
func responseText(resp *http.Response) (string, error) {
	if resp == nil || resp.Body == nil {
		return "", nil
	}
	defer resp.Body.Close()
	buf := new(bytes.Buffer)
	_, err := buf.ReadFrom(resp.Body)
	return buf.String(), err
}

// okResponse 判断 HTTP 状态码是否为 2xx。
func okResponse(resp *http.Response) bool {
	return resp != nil && resp.StatusCode >= 200 && resp.StatusCode < 300
}

// fetchWithClient 用注入的 http.Client 发请求，供 OpenAI 子类文件里自建的端点（embed 等）使用。
func fetchWithClient(ctx context.Context, client *http.Client, method, rawURL string, body []byte, headers map[string]string) (*http.Response, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, reader)
	if err != nil {
		return nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if client == nil {
		client = http.DefaultClient
	}
	return client.Do(req)
}

// setPointer 仅当指针非 nil 时写入 map，与 TS 中 JSON.stringify 省略 undefined 的行为一致。
func setPointer[T any](m map[string]any, key string, p *T) {
	if p != nil {
		m[key] = *p
	}
}

// setSlice 仅当切片非 nil 时写入 map。
func setSlice[T any](m map[string]any, key string, s []T) {
	if s != nil {
		m[key] = s
	}
}
