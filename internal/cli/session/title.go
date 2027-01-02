// 会话标题生成：用模型从首条助手回复生成任务式标题，失败时退回首条用户提示。
// 所有入口（TUI、headless、serve、ACP）共用这里的唯一实现。
//
// 来源：extensions/cli/src/session/title.ts
package session

import (
	"context"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	coresession "github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// TitleRoleModel 是标题角色使用的模型与 API。
type TitleRoleModel struct {
	Model  schemas.ModelConfig
	LlmApi apis.BaseLlmApi
}

// ResolveTitleRoleModel 按角色查找模型（对应 core/services/modelRouting.ts）。
// shortcut: core/services/ModelService（batch 06 services）未落盘前回退到给定模型。
var ResolveTitleRoleModel = func(role string, fallback TitleRoleModel, getModelState func() *engine.ModelState) TitleRoleModel {
	return fallback
}

// DescribeWithBaseLlmAPI 生成标题文本；测试可替换（对应 ChatDescriber.describeWithBaseLlmApi）。
var DescribeWithBaseLlmAPI = describeTitleWithBaseLlmAPI

func describeTitleWithBaseLlmAPI(ctx context.Context, llmAPI apis.BaseLlmApi, model schemas.ModelConfig, message string) (string, error) {
	if util.Describer.Prompt == nil || *util.Describer.Prompt == "" {
		return "", nil
	}
	message = util.RemoveCodeBlocksAndTrim(message)
	if message == "" {
		return "", nil
	}
	maxTokens := util.Describer.MaxTokens
	response, err := llmAPI.ChatCompletionNonStream(ctx, apis.ChatCompletionCreateParams{
		Model:     model.Model,
		Messages:  []apis.ChatCompletionMessageParam{{Role: "user", Content: *util.Describer.Prompt + message}},
		MaxTokens: &maxTokens,
		// TS 描述器在请求体里显式传 stream:false（core/util/chatDescriber.ts）；
		// Go 的 bool + omitempty 会丢掉 false，所以放进 Extra 保留该字段。
		Extra: map[string]any{"stream": false},
	})
	if err != nil {
		return "", nil
	}
	if response != nil && len(response.Choices) > 0 && response.Choices[0].Message.Content != nil {
		content := *response.Choices[0].Message.Content
		if content != "" {
			return util.RemoveQuotesAndEscapes(content), nil
		}
	}
	return "", nil
}

// UpdateSessionTitleForTitle 更新当前会话标题（对应 core/session 的 updateSessionTitle）。
// 保留为可替换钩子以便测试隔离；默认调用 core/session 的导出函数。
var UpdateSessionTitleForTitle = func(title string) {
	coresession.UpdateSessionTitle(title)
}

// GenerateSessionTitle 为未命名会话生成标题；已有自定义标题时返回 nil（对应 undefined）。
func GenerateSessionTitle(
	ctx context.Context,
	assistantResponse string,
	llmAPI apis.BaseLlmApi,
	model any,
	currentSessionTitle string,
	fallbackText *string,
) *string {
	if currentSessionTitle != "" && currentSessionTitle != config.DefaultSessionTitle {
		return nil
	}

	var generated string
	if assistantResponse != "" && llmAPI != nil && model != nil {
		func() {
			defer func() {
				// 描述器失败不影响本轮；回退文本仍会给它命名。
				if recovered := recover(); recovered != nil {
					util.GetLogger().Debug("Session title generation failed", map[string]any{"error": recovered})
				}
			}()
			modelConfig := titleModelConfig(model)
			routed := ResolveTitleRoleModel("title", TitleRoleModel{Model: modelConfig, LlmApi: llmAPI}, func() *engine.ModelState {
				if services, ok := engine.TryEngineServices(ctx); ok && services != nil && services.Model != nil {
					state := services.Model.GetState()
					return &state
				}
				return nil
			})
			text, err := DescribeWithBaseLlmAPI(ctx, routed.LlmApi, routed.Model, assistantResponse)
			if err != nil {
				util.GetLogger().Debug("Session title generation failed", map[string]any{"error": err})
				return
			}
			generated = text
		}()
	}

	if strings.TrimSpace(generated) == "" {
		generated = oneLineTitle(fallbackText)
	}
	if generated == "" {
		return nil
	}
	return &generated
}

// titleModelConfig 从调用方传入的模型（ModelConfig 结构体或 map）提取标题模型字段。
func titleModelConfig(model any) schemas.ModelConfig {
	switch value := model.(type) {
	case schemas.ModelConfig:
		return value
	case *schemas.ModelConfig:
		if value != nil {
			return *value
		}
	case utils.ModelConfig:
		out := schemas.ModelConfig{Name: value.Name, Model: value.Model, Provider: value.Provider}
		return out
	case map[string]any:
		out := schemas.ModelConfig{}
		if name, ok := value["name"].(string); ok {
			out.Name = name
		}
		if name, ok := value["model"].(string); ok {
			out.Model = name
		}
		if provider, ok := value["provider"].(string); ok {
			out.Provider = provider
		}
		return out
	}
	return schemas.ModelConfig{}
}

// TitleSessionFromUserMessage 在首条用户消息发出时用消息的一行摘要立即命名未命名会话。
func TitleSessionFromUserMessage(userMessage string) *string {
	current := coresession.GetCurrentSession()
	if current.Title != "" && current.Title != config.DefaultSessionTitle {
		return nil
	}
	text := strings.TrimSpace(userMessage)
	title := oneLineTitle(&text)
	if title == "" {
		return nil
	}
	UpdateSessionTitleForTitle(title)
	return &title
}

// TitleSessionOptions 是 TitleSessionIfUntitled 的入参。
type TitleSessionOptions struct {
	Session           *core.Session
	AssistantResponse string
	LlmAPI            apis.BaseLlmApi
	Model             any
	FallbackText      *string
}

// TitleSessionIfUntitled 在描述器与回退都有结果时更新会话标题。
func TitleSessionIfUntitled(ctx context.Context, options TitleSessionOptions) *string {
	if strings.TrimSpace(options.AssistantResponse) == "" {
		return nil
	}
	fallback := options.FallbackText
	if fallback == nil && options.Session != nil {
		first := FirstUserText(options.Session.History)
		fallback = first
	}
	currentTitle := ""
	if options.Session != nil {
		currentTitle = options.Session.Title
	}
	generated := GenerateSessionTitle(ctx, options.AssistantResponse, options.LlmAPI, options.Model, currentTitle, fallback)
	if generated != nil && *generated != "" {
		UpdateSessionTitleForTitle(*generated)
	}
	return generated
}

var whitespaceRunPattern = regexp.MustCompile(`\s+`)

// FirstUserText 返回会话第一条用户提示（去掉 hook 注记、跳过隐藏项）。
func FirstUserText(history []core.ChatHistoryItem) *string {
	for _, item := range history {
		if item.Hidden || item.Message.Role != "user" {
			continue
		}
		text := contentText(item.Message.Content)
		served, _ := utils.SplitServedPrompt(text)
		served = strings.TrimSpace(served)
		if served != "" {
			normalized := whitespaceRunPattern.ReplaceAllString(served, " ")
			return &normalized
		}
	}
	return nil
}

// contentText 把 string | 分段数组形式的 content 拼成文本。
func contentText(content any) string {
	switch value := content.(type) {
	case string:
		return value
	case []any:
		parts := make([]string, 0, len(value))
		for _, part := range value {
			switch typed := part.(type) {
			case string:
				parts = append(parts, typed)
			case map[string]any:
				if text, ok := typed["text"].(string); ok {
					parts = append(parts, text)
				} else {
					parts = append(parts, "")
				}
			}
		}
		return strings.Join(parts, " ")
	case []map[string]any:
		parts := make([]string, 0, len(value))
		for _, part := range value {
			if text, ok := part["text"].(string); ok {
				parts = append(parts, text)
			} else {
				parts = append(parts, "")
			}
		}
		return strings.Join(parts, " ")
	}
	return ""
}

func oneLineTitle(text *string) string {
	if text == nil {
		return ""
	}
	trimmed := strings.TrimSpace(whitespaceRunPattern.ReplaceAllString(*text, " "))
	if trimmed == "" {
		return ""
	}
	// 按 JS 字符串长度（UTF-16 码元）截断到 57 + "..."。
	if utf16Length(trimmed) > 60 {
		return sliceUTF16(trimmed, 57) + "..."
	}
	return trimmed
}

// sliceUTF16 按 UTF-16 码元切片，避免在多字节字符中间截断。
func sliceUTF16(text string, maxUnits int) string {
	units := 0
	for index, r := range text {
		width := 1
		if r >= 0x10000 {
			width = 2
		}
		if units+width > maxUnits {
			return text[:index]
		}
		units += width
	}
	return text
}

var _ = utf8.RuneLen
