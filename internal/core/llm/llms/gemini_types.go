// 文件用途：Gemini 类型与工具转换的再导出（单一实现位于 openai_adapters/util）。
// 来源：core/llm/llms/gemini-types.ts
package llms

import (
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/util"
)

// 以下类型别名保持 TS 侧从 @tnt/openai-adapters 再导出的类型面。
type (
	GeminiChatContent                 = util.GeminiChatContent
	GeminiChatContentPart             = util.GeminiChatContentPart
	GeminiChatRequestBody             = util.GeminiChatRequestBody
	GeminiChatResponse                = util.GeminiChatResponse
	GeminiChatResponseError           = util.GeminiChatResponseError
	GeminiChatResponseSuccess         = util.GeminiChatResponseSuccess
	GeminiFileDataContentPart         = util.GeminiFileDataContentPart
	GeminiFunctionCallContentPart     = util.GeminiFunctionCallContentPart
	GeminiFunctionResponseContentPart = util.GeminiFunctionResponseContentPart
	GeminiGenerationConfig            = util.GeminiGenerationConfig
	GeminiInlineDataContentPart       = util.GeminiInlineDataContentPart
	GeminiObjectSchema                = util.GeminiObjectSchema
	GeminiObjectSchemaType            = util.GeminiObjectSchemaType
	GeminiTextContentPart             = util.GeminiTextContentPart
	GeminiTool                        = util.GeminiTool
	GeminiToolConfig                  = util.GeminiToolConfig
	GeminiToolFunctionDeclaration     = util.GeminiToolFunctionDeclaration
)

// MergeConsecutiveGeminiMessages 合并相邻同角色消息。
func MergeConsecutiveGeminiMessages(contents []GeminiChatContent) []GeminiChatContent {
	return util.MergeConsecutiveGeminiMessages(contents)
}

// ConvertToolToGeminiFunction 把 core.Tool 转成 Gemini 函数声明。
func ConvertToolToGeminiFunction(tool core.Tool) (GeminiToolFunctionDeclaration, error) {
	toolType := tool.Type
	if toolType == "" {
		toolType = "function"
	}
	return util.ConvertOpenAIToolToGeminiFunction(apis.ChatCompletionTool{
		Type: toolType,
		Function: apis.ChatCompletionFunction{
			Name:        tool.Function.Name,
			Description: tool.Function.Description,
			Parameters:  tool.Function.Parameters,
		},
	})
}
