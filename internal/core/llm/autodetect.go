// 文件用途：按 provider/模型名自动识别提示词模板类型、编辑模板与模型能力（图片/并行/next-edit/推理）。
// 来源：core/llm/autodetect.ts
package llm

import (
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm/templates"
)

// providerHandlesTemplating 列表内的 provider 自己处理模板，不做自动模板拼接。
var providerHandlesTemplating = []string{
	"lmstudio", "lemonade", "openai", "nvidia", "ollama", "together", "novita",
	"msty", "anthropic", "bedrock", "cohere", "sagemaker", "mistral", "mimo",
	"sambanova", "vertexai", "watsonx", "nebius", "relace", "openrouter",
	"clawrouter", "opencode", "deepseek", "xAI", "minimax", "groq", "gemini",
	"docker", "nous", "zAI", "tensorix",
}

var providerSupportsImages = []string{
	"openai", "ollama", "lemonade", "cohere", "gemini", "msty", "anthropic",
	"bedrock", "sagemaker", "openrouter", "clawrouter", "venice", "sambanova",
	"vertexai", "azure", "scaleway", "nebius", "ovhcloud", "watsonx", "zAI",
	"tensorix",
}

var modelSupportsImagesRegexes = []*regexp.Regexp{
	regexp.MustCompile(`llava`),
	regexp.MustCompile(`gpt-4-turbo`),
	regexp.MustCompile(`gpt-4o`),
	regexp.MustCompile(`gpt-4o-mini`),
	regexp.MustCompile(`claude-3`),
	regexp.MustCompile(`gemini-ultra`),
	regexp.MustCompile(`gemini-1\.5-pro`),
	regexp.MustCompile(`gemini-1\.5-flash`),
	regexp.MustCompile(`sonnet`),
	regexp.MustCompile(`opus`),
	regexp.MustCompile(`haiku`),
	regexp.MustCompile(`pixtral`),
	regexp.MustCompile(`llama-?3\.2`),
	regexp.MustCompile(`llama-?4`),
	regexp.MustCompile(`\b(pali|med)gemma`),
	regexp.MustCompile(`qwen(.*)vl`),
	regexp.MustCompile(`mistral-small`),
	regexp.MustCompile(`mistral-medium`),
}

var parallelProviders = []string{
	"anthropic", "bedrock", "cohere", "sagemaker", "deepinfra", "gemini",
	"huggingface-inference-api", "huggingface-tgi", "mistral", "moonshot",
	"replicate", "together", "novita", "sambanova", "ovhcloud", "nebius",
	"vertexai", "function-network", "scaleway", "minimax", "tensorix",
}

var usesOSModelsEditPrompt = []core.TemplateType{
	"alpaca", "chatml", "deepseek", "gemma", "llama2", "llava", "neural-chat",
	"openchat", "phi2", "phind", "xwin-coder", "zephyr", "llama3",
}

// gemmaVisionRe 匹配 gemma3/gemma4，但不能匹配 gemma3n（RE2 无负向前瞻，单独判断后缀）。
var (
	gemmaVisionRe       = regexp.MustCompile(`\bgemma-?[34]`)
	oSeriesTemplatingRE = regexp.MustCompile(`^o\d`)
	oSeriesReasoningRE  = regexp.MustCompile(`^o[134]`)
)

func matchesGemmaVision(value string) bool {
	loc := gemmaVisionRe.FindStringIndex(value)
	if loc == nil {
		return false
	}
	return !strings.HasPrefix(value[loc[1]:], "n")
}

// ModelSupportsImages 判断 provider + 模型是否支持图片输入（能力声明优先）。
func ModelSupportsImages(provider, model, title string, capabilities *core.ModelCapability) bool {
	if capabilities != nil && capabilities.UploadImage != nil {
		return *capabilities.UploadImage
	}
	if !containsString(providerSupportsImages, provider) {
		return false
	}
	lowerModel := strings.ToLower(model)
	lowerTitle := strings.ToLower(title)
	if strings.Contains(lowerModel, "vision") || strings.Contains(lowerTitle, "vision") {
		return true
	}
	if matchesGemmaVision(lowerModel) || matchesGemmaVision(lowerTitle) {
		return true
	}
	for _, rx := range modelSupportsImagesRegexes {
		if rx.MatchString(lowerModel) || rx.MatchString(lowerTitle) {
			return true
		}
	}
	return false
}

// ModelSupportsReasoning 判断模型是否默认开启推理。
func ModelSupportsReasoning(model *core.ModelDescription) bool {
	if model == nil {
		return false
	}
	if model.CompletionOptions != nil && model.CompletionOptions.Reasoning != nil {
		return *model.CompletionOptions.Reasoning
	}
	name := model.Model
	if strings.Contains(name, "claude") && !strings.Contains(name, "-3-") && !strings.Contains(name, "-3.5-") {
		return true
	}
	if strings.Contains(name, "command-a-reasoning") || strings.Contains(name, "deepseek-r") ||
		strings.Contains(name, "codex") || strings.Contains(name, "magistral") || strings.Contains(name, "grok-4") {
		return true
	}
	return oSeriesReasoningRE.MatchString(name)
}

// LLMCanGenerateInParallel 判断模型是否可并行生成。
func LLMCanGenerateInParallel(provider, model string) bool {
	if provider == "openai" {
		return strings.Contains(model, "gpt")
	}
	return containsString(parallelProviders, provider)
}

func isProviderHandlesTemplatingOrNoTemplateTypeRequired(modelName string) bool {
	for _, needle := range []string{"gpt", "command", "aya", "chat-bison", "pplx", "gemini", "grok", "moonshot", "kimi", "mercury", "glm"} {
		if strings.Contains(modelName, needle) {
			return true
		}
	}
	return oSeriesTemplatingRE.MatchString(modelName)
}

// ModelSupportsNextEdit 判断模型是否支持 next-edit。
func ModelSupportsNextEdit(capabilities *core.ModelCapability, model, title string) bool {
	if capabilities != nil && capabilities.NextEdit != nil {
		return *capabilities.NextEdit
	}
	lower := strings.ToLower(model)
	for _, name := range []string{NextEditModelMercuryCoder, NextEditModelInstinct} {
		if strings.Contains(lower, name) || strings.Contains(title, name) {
			return true
		}
	}
	return false
}

// AutodetectTemplateType 按模型名推断模板类型；空串表示由 provider 自行处理。
func AutodetectTemplateType(model string) core.TemplateType {
	lower := strings.ToLower(model)

	if strings.Contains(lower, "codellama") && strings.Contains(lower, "70b") {
		return "codellama-70b"
	}
	if isProviderHandlesTemplatingOrNoTemplateTypeRequired(lower) {
		return ""
	}
	if strings.Contains(lower, "llama3") || strings.Contains(lower, "llama-3") {
		return "llama3"
	}
	if strings.Contains(lower, "llava") {
		return "llava"
	}
	if strings.Contains(lower, "tinyllama") {
		return "zephyr"
	}
	if strings.Contains(lower, "xwin") {
		return "xwin-coder"
	}
	if strings.Contains(lower, "dolphin") {
		return "chatml"
	}
	if strings.Contains(lower, "gemma") {
		return "gemma"
	}
	if strings.Contains(lower, "phi2") {
		return "phi2"
	}
	if strings.Contains(lower, "phind") {
		return "phind"
	}
	if strings.Contains(lower, "llama") {
		return "llama2"
	}
	if strings.Contains(lower, "zephyr") {
		return "zephyr"
	}
	// Claude 走 Messages API、Nova 走 Converse API，都无需模板拼接。
	if strings.Contains(lower, "claude") || strings.Contains(lower, "nova") || strings.Contains(lower, "codestral") {
		return "none"
	}
	if strings.Contains(lower, "alpaca") || strings.Contains(lower, "wizard") {
		return "alpaca"
	}
	if strings.Contains(lower, "mistral") || strings.Contains(lower, "mixtral") {
		return "llama2"
	}
	if strings.Contains(lower, "deepseek") {
		return "deepseek"
	}
	if strings.Contains(lower, "hermes") {
		return "chatml"
	}
	if strings.Contains(lower, "ninja") || strings.Contains(lower, "openchat") {
		return "openchat"
	}
	if strings.Contains(lower, "neural-chat") {
		return "neural-chat"
	}
	if strings.Contains(lower, "granite") {
		return "granite"
	}
	return "chatml"
}

// AutodetectTemplateFunction 返回模型对应的对话模板函数；nil 表示不需要模板。
func AutodetectTemplateFunction(model, provider string, explicitTemplate core.TemplateType) func([]core.ChatMessage) string {
	if explicitTemplate == "" && containsString(providerHandlesTemplating, provider) {
		return nil
	}
	templateType := explicitTemplate
	if templateType == "" {
		templateType = AutodetectTemplateType(model)
	}
	if templateType == "" {
		return nil
	}
	mapping := map[core.TemplateType]func([]core.ChatMessage) string{
		"llama2":        templates.Llama2TemplateMessages,
		"alpaca":        templates.TemplateAlpacaMessages,
		"phi2":          templates.Phi2TemplateMessages,
		"phind":         templates.PhindTemplateMessages,
		"zephyr":        templates.ZephyrTemplateMessages,
		"anthropic":     templates.AnthropicTemplateMessages,
		"chatml":        templates.ChatmlTemplateMessages,
		"deepseek":      templates.DeepseekTemplateMessages,
		"openchat":      templates.OpenchatTemplateMessages,
		"xwin-coder":    templates.XWinCoderTemplateMessages,
		"neural-chat":   templates.NeuralChatTemplateMessages,
		"llava":         templates.LlavaTemplateMessages,
		"codellama-70b": templates.CodeLlama70bTemplateMessages,
		"gemma":         templates.GemmaTemplateMessage,
		"granite":       templates.GraniteTemplateMessages,
		"llama3":        templates.Llama3TemplateMessages,
		"codestral":     templates.CodestralTemplateMessages,
		"none":          nil,
	}
	if fn, ok := mapping[templateType]; ok {
		return fn
	}
	return nil
}

// AutodetectPromptTemplates 返回模型的编辑（edit）模板映射。
func AutodetectPromptTemplates(model string, explicitTemplate core.TemplateType) map[string]any {
	templateType := explicitTemplate
	if templateType == "" {
		templateType = AutodetectTemplateType(model)
	}
	tpls := map[string]any{}
	var editTemplate any
	switch {
	case templateType != "" && containsString(usesOSModelsEditPrompt, templateType):
		editTemplate = templates.OsModelsEditPrompt
	case templateType == "phind":
		editTemplate = templates.PhindEditPrompt
	case templateType == "phi2":
		editTemplate = templates.SimplifiedEditPrompt
	case templateType == "zephyr":
		editTemplate = templates.ZephyrEditPrompt
	case templateType == "llama2":
		if strings.Contains(model, "mistral") {
			editTemplate = templates.MistralEditPrompt
		} else {
			editTemplate = templates.OsModelsEditPrompt
		}
	case templateType == "alpaca":
		editTemplate = templates.AlpacaEditPrompt
	case templateType == "deepseek":
		editTemplate = templates.DeepseekEditPrompt
	case templateType == "openchat":
		editTemplate = templates.OpenchatEditPrompt
	case templateType == "xwin-coder":
		editTemplate = templates.XWinCoderEditPrompt
	case templateType == "neural-chat":
		editTemplate = templates.NeuralChatEditPrompt
	case templateType == "codellama-70b":
		editTemplate = templates.CodeLlama70bEditPrompt
	case templateType == "anthropic":
		editTemplate = templates.ClaudeEditPrompt
	case templateType == "gemma":
		editTemplate = templates.GemmaEditPrompt
	case templateType == "llama3":
		editTemplate = templates.Llama3EditPrompt
	case templateType == "none":
		editTemplate = nil
	case templateType != "":
		editTemplate = templates.GptEditPrompt
	case strings.Contains(model, "codestral"):
		editTemplate = templates.OsModelsEditPrompt
	}
	if editTemplate != nil {
		tpls["edit"] = editTemplate
	}
	return tpls
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}
