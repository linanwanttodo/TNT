// Package llm_info 提供内置模型元数据（上下文窗口、输出上限、推荐用途、匹配正则）。
// 用途：类型与常量对外统一从 llm_info 导出，实际定义位于 providers 包以避免循环引用。
// 来源：packages/llm-info/src/types.ts
package llm_info

import "github.com/linanwanttodo/TNT/internal/packages/llm_info/providers"

// 类型别名保持 TS 中 `import { LlmInfo } from "@tnt/llm-info"` 的使用方式。
type (
	UseCase                 = providers.UseCase
	ParameterType           = providers.ParameterType
	Parameter               = providers.Parameter
	ChatTemplate            = providers.ChatTemplate
	MediaType               = providers.MediaType
	LlmInfo                 = providers.LlmInfo
	LlmInfoWithProvider     = providers.LlmInfoWithProvider
	ApiProviderInfo         = providers.ApiProviderInfo
	ModelProviderCapability = providers.ModelProviderCapability
	ModelProvider           = providers.ModelProvider
)

const (
	UseCaseChat         = providers.UseCaseChat
	UseCaseAutocomplete = providers.UseCaseAutocomplete
	UseCaseRerank       = providers.UseCaseRerank
	UseCaseEmbed        = providers.UseCaseEmbed

	ParameterTypeString  = providers.ParameterTypeString
	ParameterTypeNumber  = providers.ParameterTypeNumber
	ParameterTypeBoolean = providers.ParameterTypeBoolean

	ChatTemplateNone = providers.ChatTemplateNone

	MediaTypeText  = providers.MediaTypeText
	MediaTypeImage = providers.MediaTypeImage
	MediaTypeAudio = providers.MediaTypeAudio
	MediaTypeVideo = providers.MediaTypeVideo

	ModelProviderCapabilityStream       = providers.ModelProviderCapabilityStream
	ModelProviderCapabilityFim          = providers.ModelProviderCapabilityFim
	ModelProviderCapabilityImage        = providers.ModelProviderCapabilityImage
	ModelProviderCapabilityTemplateChat = providers.ModelProviderCapabilityTemplateChat
	ModelProviderCapabilityTools        = providers.ModelProviderCapabilityTools
)

// AllMediaTypes 是全部媒体类型，供全模态模型声明使用。
var AllMediaTypes = providers.AllMediaTypes
