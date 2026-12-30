// Token 估算：模型上下文窗口/输出上限解析、聊天历史与工具定义 token 计数、上下文长度校验。
// 来源：core/utils/tokenizer.ts
package utils

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strings"
	"sync"
	"unicode/utf16"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// 未知模型共享的默认窗口（对应 packages/llm-info 的常量，重导出方便调用方）。
const (
	DefaultContextLength       = 200_000
	DefaultOllamaContextLength = 8192
	DefaultMaxOutputTokensCap  = 128_000
)

// ModelCompletionOptions 是模型级补全选项里 tokenizer 关心的字段。
type ModelCompletionOptions struct {
	ContextLength *float64 `json:"contextLength,omitempty"`
	MaxTokens     *float64 `json:"maxTokens,omitempty"`
}

// ModelConfig 是 tokenizer 需要的最小模型配置视图。
// shortcut: packages/config-yaml（batch 04）未落盘，先镜像用到的最小字段；
// 落盘后在调用方做一次类型转换或改为引用其 ModelConfig。
type ModelConfig struct {
	Name                     string                  `json:"name,omitempty"`
	Model                    string                  `json:"model,omitempty"`
	Provider                 string                  `json:"provider,omitempty"`
	ContextLength            *float64                `json:"contextLength,omitempty"`
	MaxTokens                *float64                `json:"maxTokens,omitempty"`
	DefaultCompletionOptions *ModelCompletionOptions `json:"defaultCompletionOptions,omitempty"`
}

// ModelCapabilityDefaults 是设置层的未知窗口默认值（见 config/settings）。
type ModelCapabilityDefaults struct {
	ContextWindow        *float64
	DefaultContextLength *float64
	OllamaContextLength  *float64
}

// ModelCapabilities 是解析出的窗口与输出上限。
type ModelCapabilities struct {
	ContextLength        int
	MaxOutputTokens      int
	ContextLengthKnown   bool
	MaxOutputTokensKnown bool
}

// ChatCompletionToolFunction / ChatCompletionTool 是发给 API 的工具定义（对应 openai 类型）。
type ChatCompletionToolFunction struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Parameters  map[string]any `json:"parameters,omitempty"`
}

type ChatCompletionTool struct {
	Type     string                      `json:"type"`
	Function *ChatCompletionToolFunction `json:"function,omitempty"`
}

var (
	tokenizerMu          sync.Mutex
	registeredDefaults   ModelCapabilityDefaults
	warnedOllamaFallback bool
)

// ModelCatalogueLookup 接入 packages/llm-info 的模型目录查询；
// 返回该模型目录声明的上下文窗口与最大输出 token。
// shortcut: llm-info（batch 05）未落盘时保持 nil，模型目录上限暂按未知模型回退。
var ModelCatalogueLookup func(model, provider string) (contextLength int, maxCompletionTokens int, ok bool)

// tokenizerWarn 记录告警（TS 里走 core/util/log 的 logger.warn 写 tnt.log）。
// shortcut: log.ts（batch 02.3）未落盘，先写 stderr；落盘后可替换为 logger.warn。
var tokenizerWarn = func(message string) {
	fmt.Fprintln(os.Stderr, message)
}

// SetModelCapabilityDefaults 注册设置层的默认窗口（由 config/settings 加载时调用）。
func SetModelCapabilityDefaults(defaults ModelCapabilityDefaults) {
	tokenizerMu.Lock()
	defer tokenizerMu.Unlock()
	registeredDefaults = defaults
}

func positiveFloat(v *float64) (float64, bool) {
	if v == nil {
		return 0, false
	}
	if math.IsNaN(*v) || math.IsInf(*v, 0) || *v <= 0 {
		return 0, false
	}
	return *v, true
}

func defaultMaxOutputTokens(contextLength float64) int {
	if math.IsNaN(contextLength) || math.IsInf(contextLength, 0) || contextLength <= 0 {
		return DefaultMaxOutputTokensCap
	}
	return int(math.Max(1024, math.Min(math.Floor(contextLength/2), DefaultMaxOutputTokensCap)))
}

// resolveModelCapabilities 按统一优先级解析模型窗口与输出上限：
// 用户模型配置 → 模型目录 → 设置默认 → 未知模型共享默认。
func resolveModelCapabilities(input ModelCapabilitiesInput) ModelCapabilities {
	var catalogueContext, catalogueMax float64
	var hasCatalogueContext, hasCatalogueMax bool
	if input.Model != "" && ModelCatalogueLookup != nil {
		if ctxLen, maxOut, ok := ModelCatalogueLookup(input.Model, input.Provider); ok {
			if ctxLen > 0 {
				catalogueContext, hasCatalogueContext = float64(ctxLen), true
			}
			if maxOut > 0 {
				catalogueMax, hasCatalogueMax = float64(maxOut), true
			}
		}
	}

	userContext, hasUserContext := positiveFloat(input.ContextLength)
	var contextLength float64
	switch {
	case hasUserContext:
		contextLength = userContext
	case hasCatalogueContext:
		contextLength = catalogueContext
	case input.Provider == "ollama":
		if v, ok := positiveFloat(input.OllamaContextLength); ok {
			contextLength = v
		} else {
			contextLength = DefaultOllamaContextLength
		}
	default:
		if v, ok := positiveFloat(input.DefaultContextLength); ok {
			contextLength = v
		} else {
			contextLength = DefaultContextLength
		}
	}

	userMax, hasUserMax := positiveFloat(input.MaxTokens)
	var maxOutputTokens int
	switch {
	case hasUserMax:
		maxOutputTokens = int(userMax)
	case hasCatalogueMax:
		maxOutputTokens = int(catalogueMax)
	default:
		maxOutputTokens = defaultMaxOutputTokens(contextLength)
	}

	return ModelCapabilities{
		ContextLength:        int(contextLength),
		MaxOutputTokens:      maxOutputTokens,
		ContextLengthKnown:   hasUserContext || hasCatalogueContext,
		MaxOutputTokensKnown: hasUserMax || hasCatalogueMax,
	}
}

// ModelCapabilitiesInput 是 resolveModelCapabilities 的入参。
type ModelCapabilitiesInput struct {
	Provider             string
	Model                string
	ContextLength        *float64
	MaxTokens            *float64
	DefaultContextLength *float64
	OllamaContextLength  *float64
}

func capabilitiesFor(model ModelConfig, defaults ModelCapabilityDefaults) ModelCapabilities {
	// 模型级 contextLength 显式声明优先于 defaultCompletionOptions 里的值。
	var declaredContext *float64
	if model.ContextLength != nil {
		declaredContext = model.ContextLength
	} else if model.DefaultCompletionOptions != nil {
		declaredContext = model.DefaultCompletionOptions.ContextLength
	}
	var declaredContextLength *float64
	if v, ok := positiveFloat(declaredContext); ok {
		declaredContextLength = &v
	}

	var maxTokens *float64
	if model.MaxTokens != nil {
		maxTokens = model.MaxTokens
	} else if model.DefaultCompletionOptions != nil {
		maxTokens = model.DefaultCompletionOptions.MaxTokens
	}

	tokenizerMu.Lock()
	globalWindow := defaults.ContextWindow
	if globalWindow == nil {
		globalWindow = registeredDefaults.ContextWindow
	}
	defaultContextLength := defaults.DefaultContextLength
	if defaultContextLength == nil {
		defaultContextLength = registeredDefaults.DefaultContextLength
	}
	ollamaContextLength := defaults.OllamaContextLength
	if ollamaContextLength == nil {
		ollamaContextLength = registeredDefaults.OllamaContextLength
	}
	tokenizerMu.Unlock()

	if declaredContextLength == nil {
		declaredContextLength = globalWindow
	}
	return resolveModelCapabilities(ModelCapabilitiesInput{
		Provider:             model.Provider,
		Model:                model.Model,
		ContextLength:        declaredContextLength,
		MaxTokens:            maxTokens,
		DefaultContextLength: defaultContextLength,
		OllamaContextLength:  ollamaContextLength,
	})
}

// GetModelContextLimit 返回模型的上下文窗口上限（tokens）。
func GetModelContextLimit(model ModelConfig, defaults *ModelCapabilityDefaults) int {
	d := ModelCapabilityDefaults{}
	if defaults != nil {
		d = *defaults
	}
	capabilities := capabilitiesFor(model, d)
	if model.Provider == "ollama" && !capabilities.ContextLengthKnown {
		tokenizerMu.Lock()
		warn := !warnedOllamaFallback
		warnedOllamaFallback = true
		tokenizerMu.Unlock()
		if warn {
			tokenizerWarn(fmt.Sprintf(
				"Ollama context window is unknown (the /api/show probe found nothing); assuming %d. Set contextLength in config.yaml to override.",
				capabilities.ContextLength,
			))
		}
	}
	return capabilities.ContextLength
}

// GetModelMaxTokens 返回模型的输出上限：用户 maxTokens → 目录上限 → 按窗口缩放默认值。
func GetModelMaxTokens(model ModelConfig, defaults *ModelCapabilityDefaults) int {
	d := ModelCapabilityDefaults{}
	if defaults != nil {
		d = *defaults
	}
	return capabilitiesFor(model, d).MaxOutputTokens
}

// encodeTokenCount 估算文本的 token 数。
// shortcut: gpt-tokenizer 是 JS 侧 BPE 实现；Go 侧先用 ceil(UTF-16 长度/4) 近似，
// 与 TS 测试 mock 口径一致，接入真正 BPE 分词器后替换。
func encodeTokenCount(text string) int {
	if text == "" {
		return 0
	}
	n := len(utf16.Encode([]rune(text)))
	return (n + 3) / 4
}

const (
	anthropicTokenMultiplier = 1.23
	geminiTokenMultiplier    = 1.18
	mistralTokenMultiplier   = 1.26
)

// adjustTokenCountForModel 按模型系列对基础 token 数乘安全系数并向上取整
// （对应 core/llm/getAdjustedTokenCount.ts，batch 06.1 落盘后可改为直接调用）。
func adjustTokenCountForModel(baseTokens int, modelName string) int {
	multiplier := 1.0
	lower := strings.ToLower(modelName)
	switch {
	case strings.Contains(lower, "claude"):
		multiplier = anthropicTokenMultiplier
	case strings.Contains(lower, "gemini"):
		multiplier = geminiTokenMultiplier
	case strings.Contains(lower, "stral") || strings.Contains(lower, "mixtral"):
		multiplier = mistralTokenMultiplier
	}
	return int(math.Ceil(float64(baseTokens) * multiplier))
}

// countContentTokens 统计消息内容（字符串或多模态数组）的 token 数。
func countContentTokens(content any, model ModelConfig) int {
	switch c := content.(type) {
	case string:
		return adjustTokenCountForModel(encodeTokenCount(c), model.Model)
	case []core.MessagePart:
		tokenCount := 0
		for _, part := range c {
			switch part.Type {
			case "text":
				if part.Text != "" {
					tokenCount += encodeTokenCount(part.Text)
				}
			case "imageUrl":
				tokenCount += 1024
			case "attachment":
				if part.Attachment != nil && part.Attachment.Kind == "image" {
					tokenCount += 1024
				}
			case "audio":
				tokenCount += 1024
			}
		}
		return adjustTokenCountForModel(tokenCount, model.Model)
	case []any:
		tokenCount := 0
		for _, raw := range c {
			part, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			partType, _ := part["type"].(string)
			switch partType {
			case "text":
				if text, _ := part["text"].(string); text != "" {
					tokenCount += encodeTokenCount(text)
				}
			case "imageUrl":
				tokenCount += 1024
			case "attachment":
				if attachment, ok := part["attachment"].(map[string]any); ok {
					if kind, _ := attachment["kind"].(string); kind == "image" {
						tokenCount += 1024
					}
				}
			case "audio":
				tokenCount += 1024
			}
		}
		return adjustTokenCountForModel(tokenCount, model.Model)
	}
	return 0
}

// countToolCallFunctionTokens 统计单个工具调用函数（名称 + 参数 + 结构开销）。
func countToolCallFunctionTokens(fn *core.ToolCallFunction) int {
	if fn == nil {
		return 0
	}
	return encodeTokenCount(fn.Name) + 10 + encodeTokenCount(fn.Arguments)
}

// countToolOutputTokens 统计工具调用输出的 token 数（每条含 5 token 结构开销）。
func countToolOutputTokens(output []core.ContextItem) int {
	tokenCount := 0
	for _, item := range output {
		if item.Content != "" {
			tokenCount += encodeTokenCount(item.Content)
		}
		tokenCount += 5
	}
	return tokenCount
}

// CountChatHistoryItemTokens 估算单条聊天历史记录的 token 数。
func CountChatHistoryItemTokens(historyItem core.ChatHistoryItem, model ModelConfig) int {
	tokenCount := 0
	message := historyItem.Message

	tokenCount += countContentTokens(message.Content, model)
	// 角色字段约 1-2 token。
	tokenCount += 2

	// 有 toolCallStates 时工具调用已在其中统计，跳过 message.toolCalls 避免重复计数。
	if len(message.ToolCalls) > 0 && len(historyItem.ToolCallStates) == 0 {
		for _, toolCall := range message.ToolCalls {
			tokenCount += countToolCallFunctionTokens(toolCall.Function)
		}
	}

	if message.Role == "tool" {
		tokenCount += 5
	}

	for _, contextItem := range historyItem.ContextItems {
		tokenCount += encodeTokenCount(contextItem.Content)
		tokenCount += encodeTokenCount(contextItem.Name)
		tokenCount += 5
	}

	for _, toolState := range historyItem.ToolCallStates {
		fn := toolState.ToolCall.Function
		tokenCount += countToolCallFunctionTokens(&fn)
		tokenCount += countToolOutputTokens(toolState.Output)
	}
	return tokenCount
}

// CountChatHistoryTokens 估算整个聊天历史的 token 总数（含每条消息 3 token 结构开销）。
func CountChatHistoryTokens(chatHistory []core.ChatHistoryItem, model ModelConfig) int {
	totalTokens := 0
	for _, historyItem := range chatHistory {
		totalTokens += CountChatHistoryItemTokens(historyItem, model)
	}
	totalTokens += len(chatHistory) * 3
	return totalTokens
}

// CalculateContextUsagePercentage 返回上下文使用百分比（0-100，四舍五入后封顶 100）。
func CalculateContextUsagePercentage(tokenCount int, model ModelConfig) int {
	limit := GetModelContextLimit(model, nil)
	if limit <= 0 {
		return 0
	}
	return int(math.Min(100, math.Round(float64(tokenCount)/float64(limit)*100)))
}

// countParameterFieldTokens 统计工具参数字段（type/description/enum）的 token 数。
func countParameterFieldTokens(fields map[string]any) int {
	if fields == nil {
		return 0
	}
	tokens := 0
	if fieldType, ok := fields["type"].(string); ok && fieldType != "" {
		tokens += 2
		tokens += encodeTokenCount(fieldType)
	}
	if fieldDesc, ok := fields["description"].(string); ok && fieldDesc != "" {
		tokens += 2
		tokens += encodeTokenCount(fieldDesc)
	}
	if fieldEnum, ok := fields["enum"]; ok && fieldEnum != nil {
		switch values := fieldEnum.(type) {
		case []string:
			if len(values) > 0 {
				tokens -= 3
				for _, e := range values {
					tokens += 3 + encodeTokenCount(e)
				}
			}
		case []any:
			if len(values) > 0 {
				tokens -= 3
				for _, e := range values {
					tokens += 3
					if s, ok := e.(string); ok {
						tokens += encodeTokenCount(s)
					} else {
						tokens += 5
					}
				}
			}
		}
	}
	return tokens
}

// countSingleToolTokens 统计单个工具函数定义的 token 数。
func countSingleToolTokens(tool ChatCompletionTool) int {
	if tool.Function == nil {
		return 0
	}
	fn := tool.Function
	tokens := encodeTokenCount(fn.Name)
	if fn.Description != "" {
		tokens += encodeTokenCount(fn.Description)
	}
	if fn.Parameters != nil {
		if props, ok := fn.Parameters["properties"].(map[string]any); ok {
			for key, rawField := range props {
				tokens += encodeTokenCount(key)
				field, _ := rawField.(map[string]any)
				tokens += countParameterFieldTokens(field)
			}
		}
	}
	return tokens
}

// CountToolDefinitionTokens 统计发给 API 的工具定义 token 数（含数组与包装开销）。
func CountToolDefinitionTokens(tools []ChatCompletionTool) int {
	if len(tools) == 0 {
		return 0
	}
	numTokens := 12
	for _, tool := range tools {
		numTokens += countSingleToolTokens(tool)
	}
	return numTokens + 12
}

// TotalInputTokenParams 是计算总输入 token 的入参。
type TotalInputTokenParams struct {
	ChatHistory   []core.ChatHistoryItem
	Model         ModelConfig
	SystemMessage string
	Tools         []ChatCompletionTool
}

// CountTotalInputTokens 汇总聊天历史、系统消息与工具定义的输入 token。
func CountTotalInputTokens(params TotalInputTokenParams) int {
	totalTokens := CountChatHistoryTokens(params.ChatHistory, params.Model)

	// 系统消息未出现在历史里时才单独计入，避免重复。
	if params.SystemMessage != "" {
		hasSystemInHistory := false
		for _, item := range params.ChatHistory {
			if item.Message.Role == "system" {
				hasSystemInHistory = true
				break
			}
		}
		if !hasSystemInHistory {
			totalTokens += encodeTokenCount(params.SystemMessage)
			totalTokens += 4
		}
	}

	if len(params.Tools) > 0 {
		totalTokens += CountToolDefinitionTokens(params.Tools)
	}
	return totalTokens
}

// ValidateContextLengthParams 是上下文长度校验的入参。
type ValidateContextLengthParams struct {
	ChatHistory   []core.ChatHistoryItem
	Model         ModelConfig
	SafetyBuffer  float64
	SystemMessage string
	Tools         []ChatCompletionTool
}

// ValidateContextLengthResult 是上下文长度校验的结果。
type ValidateContextLengthResult struct {
	IsValid      bool
	Error        string
	InputTokens  int
	ContextLimit int
	MaxTokens    int
}

// formatThousands 复刻 JS toLocaleString() 的千分位逗号。
func formatThousands(n int) string {
	s := fmt.Sprintf("%d", n)
	negative := strings.HasPrefix(s, "-")
	if negative {
		s = s[1:]
	}
	var out strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			out.WriteByte(',')
		}
		out.WriteRune(r)
	}
	if negative {
		return "-" + out.String()
	}
	return out.String()
}

// ValidateContextLength 校验输入 token + 输出预留 + 安全缓冲是否超过上下文窗口。
func ValidateContextLength(params ValidateContextLengthParams) ValidateContextLengthResult {
	inputTokens := CountTotalInputTokens(TotalInputTokenParams{
		ChatHistory:   params.ChatHistory,
		SystemMessage: params.SystemMessage,
		Tools:         params.Tools,
		Model:         params.Model,
	})
	contextLimit := GetModelContextLimit(params.Model, nil)
	configuredMaxTokens := GetModelMaxTokens(params.Model, nil)
	reservedForOutput, err := coreutil.CalculateMaxOutputTokens(
		float64(contextLimit),
		float64(inputTokens),
		float64(configuredMaxTokens),
		math.Max(params.SafetyBuffer, 64),
	)
	if err != nil {
		reservedForOutput = 0
	}
	totalRequired := float64(inputTokens+reservedForOutput) + params.SafetyBuffer

	if reservedForOutput <= 0 || totalRequired > float64(contextLimit) {
		var message string
		if reservedForOutput <= 0 {
			message = i18n.T("No output capacity remains after reserving context headroom", nil)
		} else {
			buffer := ""
			if params.SafetyBuffer > 0 {
				buffer = fmt.Sprintf(" + buffer (%s)", formatNumberForMessage(params.SafetyBuffer))
			}
			message = i18n.T(
				"Context length exceeded: input ({inputTokens}) + max_tokens ({maxTokens}){buffer} = {totalRequired} > context_limit ({contextLimit})",
				map[string]any{
					"inputTokens":   formatThousands(inputTokens),
					"maxTokens":     formatThousands(reservedForOutput),
					"buffer":        buffer,
					"totalRequired": formatThousands(int(totalRequired)),
					"contextLimit":  formatThousands(contextLimit),
				},
			)
		}
		return ValidateContextLengthResult{
			IsValid:      false,
			Error:        message,
			InputTokens:  inputTokens,
			ContextLimit: contextLimit,
			MaxTokens:    reservedForOutput,
		}
	}

	return ValidateContextLengthResult{
		IsValid:      true,
		InputTokens:  inputTokens,
		ContextLimit: contextLimit,
		MaxTokens:    reservedForOutput,
	}
}

// formatNumberForMessage 按 JS 数字字符串形态输出安全缓冲值（整数不带小数点）。
func formatNumberForMessage(v float64) string {
	if v == math.Trunc(v) {
		return fmt.Sprintf("%.0f", v)
	}
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(data)
}
