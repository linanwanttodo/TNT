// 文件用途：LLM provider 注册表（LLMClasses）与按描述/名称构造模型实例。
// 来源：core/llm/llms/index.ts
package llms

import (
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util/handlebars"
)

// LLMClass 是注册表里的一个 provider 条目。
type LLMClass struct {
	ProviderName   string
	DefaultOptions *core.LLMOptions
	New            func(options core.LLMOptions) any
}

// OpenAIAdapterPaths 返回 OpenAI（及子类）实例声明的适配器路径（供注册契约测试读取）。
func (o *OpenAI) OpenAIAdapterPaths() []string { return o.UseOpenAIAdapterFor }

// LLMClasses 是所有已注册 provider（顺序与 TS 保持一致）。
var LLMClasses = []LLMClass{
	{ProviderName: "anthropic", New: func(o core.LLMOptions) any { return NewAnthropic(o) }},
	{ProviderName: "cohere", New: func(o core.LLMOptions) any { return NewCohere(o) }},
	{ProviderName: "cometapi", New: func(o core.LLMOptions) any { return NewCometAPI(o) }},
	{ProviderName: "function-network", New: func(o core.LLMOptions) any { return NewFunctionNetwork(o) }},
	{ProviderName: "gemini", New: func(o core.LLMOptions) any { return NewGemini(o) }},
	{ProviderName: "llamafile", New: func(o core.LLMOptions) any { return NewLlamafile(o) }},
	{ProviderName: "moonshot", New: func(o core.LLMOptions) any { return NewMoonshot(o) }},
	{ProviderName: "ollama", New: func(o core.LLMOptions) any { return NewOllama(o) }},
	{ProviderName: "replicate", New: func(o core.LLMOptions) any { return NewReplicate(o) }},
	{ProviderName: "text-gen-webui", New: func(o core.LLMOptions) any { return NewTextGenWebUI(o) }},
	{ProviderName: "together", New: func(o core.LLMOptions) any { return NewTogether(o) }},
	{ProviderName: "novita", New: func(o core.LLMOptions) any { return NewNovita(o) }},
	{ProviderName: "huggingface-tgi", New: func(o core.LLMOptions) any { return NewHuggingFaceTGI(o) }},
	{ProviderName: "huggingface-tei", New: func(o core.LLMOptions) any { return NewHuggingFaceTEIEmbeddingsProvider(o) }},
	{ProviderName: "huggingface-inference-api", New: func(o core.LLMOptions) any { return NewHuggingFaceInferenceAPI(o) }},
	{ProviderName: "kindo", New: func(o core.LLMOptions) any { return NewKindo(o) }},
	{ProviderName: "llama.cpp", New: func(o core.LLMOptions) any { return NewLlamaCpp(o) }},
	{ProviderName: "openai", New: func(o core.LLMOptions) any { return NewOpenAI(o) }},
	{ProviderName: "ovhcloud", New: func(o core.LLMOptions) any { return NewOVHcloud(o) }},
	{ProviderName: "lemonade", New: func(o core.LLMOptions) any { return NewLemonade(o) }},
	{ProviderName: "lmstudio", New: func(o core.LLMOptions) any { return NewLMStudio(o) }},
	{ProviderName: "mistral", New: func(o core.LLMOptions) any { return NewMistral(o) }},
	{ProviderName: "mimo", New: func(o core.LLMOptions) any { return NewMimo(o) }},
	{ProviderName: "minimax", New: func(o core.LLMOptions) any { return NewMiniMax(o) }},
	{ProviderName: "bedrock", New: func(o core.LLMOptions) any { return NewBedrock(o) }},
	{ProviderName: "bedrockimport", New: func(o core.LLMOptions) any { return NewBedrockImport(o) }},
	{ProviderName: "sagemaker", New: func(o core.LLMOptions) any { return NewSageMaker(o) }},
	{ProviderName: "deepinfra", New: func(o core.LLMOptions) any { return NewDeepInfra(o) }},
	{ProviderName: "flowise", New: func(o core.LLMOptions) any { return NewFlowise(FlowiseProviderLLMOptions{LLMOptions: o}) }},
	{ProviderName: "groq", New: func(o core.LLMOptions) any { return NewGroq(o) }},
	{ProviderName: "fireworks", New: func(o core.LLMOptions) any { return NewFireworks(o) }},
	{ProviderName: "ncompass", New: func(o core.LLMOptions) any { return NewNCompass(o) }},
	{ProviderName: "cloudflare", New: func(o core.LLMOptions) any { return NewCloudflare(o) }},
	{ProviderName: "deepseek", New: func(o core.LLMOptions) any { return NewDeepseek(o) }},
	{ProviderName: "opencode", New: func(o core.LLMOptions) any { return NewOpenCode(o) }},
	{ProviderName: "docker", New: func(o core.LLMOptions) any { return NewDocker(o) }},
	{ProviderName: "msty", New: func(o core.LLMOptions) any { return NewMsty(o) }},
	{ProviderName: "azure", New: func(o core.LLMOptions) any { return NewAzure(o) }},
	{
		ProviderName:   "watsonx",
		DefaultOptions: &core.LLMOptions{MaxEmbeddingBatchSize: 1000},
		New:            func(o core.LLMOptions) any { return NewWatsonX(o) },
	},
	{ProviderName: "openrouter", New: func(o core.LLMOptions) any { return NewOpenRouter(o) }},
	{ProviderName: "clawrouter", New: func(o core.LLMOptions) any { return NewClawRouter(o) }},
	{ProviderName: "nvidia", New: func(o core.LLMOptions) any { return NewNvidia(o) }},
	{ProviderName: "vllm", New: func(o core.LLMOptions) any { return NewVllm(o) }},
	{ProviderName: "sambanova", New: func(o core.LLMOptions) any { return NewSambaNova(o) }},
	{ProviderName: "mock", New: func(o core.LLMOptions) any { return NewMockLLM(o) }},
	{ProviderName: "test", New: func(o core.LLMOptions) any { return NewTestLLM(o) }},
	{ProviderName: "cerebras", New: func(o core.LLMOptions) any { return NewCerebras(o) }},
	{ProviderName: "asksage", New: func(o core.LLMOptions) any { return NewAsksage(o) }},
	{ProviderName: "nebius", New: func(o core.LLMOptions) any { return NewNebius(o) }},
	{ProviderName: "nous", New: func(o core.LLMOptions) any { return NewNous(o) }},
	{ProviderName: "venice", New: func(o core.LLMOptions) any { return NewVenice(o) }},
	{
		ProviderName:   "vertexai",
		DefaultOptions: &core.LLMOptions{MaxEmbeddingBatchSize: 250, Region: "us-central1"},
		New:            func(o core.LLMOptions) any { return NewVertexAI(o) },
	},
	{
		ProviderName:   "xAI",
		DefaultOptions: &core.LLMOptions{APIBase: "https://api.x.ai/v1/"},
		New:            func(o core.LLMOptions) any { return NewXAI(o) },
	},
	{ProviderName: "siliconflow", New: func(o core.LLMOptions) any { return NewSiliconFlow(o) }},
	{ProviderName: "tensorix", New: func(o core.LLMOptions) any { return NewTensorix(o) }},
	{ProviderName: "scaleway", New: func(o core.LLMOptions) any { return NewScaleway(o) }},
	{ProviderName: "relace", New: func(o core.LLMOptions) any { return NewRelace(o) }},
	{ProviderName: "inception", New: func(o core.LLMOptions) any { return NewInception(o) }},
	{
		ProviderName:   "voyage",
		DefaultOptions: &core.LLMOptions{APIBase: "https://api.voyageai.com/v1/", MaxEmbeddingBatchSize: 128},
		New:            func(o core.LLMOptions) any { return NewVoyage(o) },
	},
	{ProviderName: "llamastack", New: func(o core.LLMOptions) any { return NewLlamaStack(o) }},
	{ProviderName: "tars", New: func(o core.LLMOptions) any { return NewTARS(o) }},
	{
		ProviderName:   "zAI",
		DefaultOptions: &core.LLMOptions{APIBase: "https://api.z.ai/api/paas/v4/"},
		New:            func(o core.LLMOptions) any { return NewZAI(o) },
	},
}

// LLMFromDescription 按模型描述构造 provider 实例；未知 provider 返回 nil。
func LLMFromDescription(
	desc core.ModelDescription,
	readFile func(filepath string) (string, error),
	getURIFromPath func(path string) (string, bool),
	uniqueID string,
	ideSettings core.IdeSettings,
	llmLogger core.ILLMLogger,
	completionOptions *core.BaseCompletionOptions,
) any {
	var cls *LLMClass
	for i := range LLMClasses {
		if LLMClasses[i].ProviderName == desc.Provider {
			cls = &LLMClasses[i]
			break
		}
	}
	if cls == nil {
		return nil
	}

	finalCompletionOptions := core.BaseCompletionOptions{}
	if completionOptions != nil {
		finalCompletionOptions = *completionOptions
	}
	if desc.CompletionOptions != nil {
		overlay := *desc.CompletionOptions
		if overlay.Temperature != nil {
			finalCompletionOptions.Temperature = overlay.Temperature
		}
		if overlay.TopP != nil {
			finalCompletionOptions.TopP = overlay.TopP
		}
		if overlay.TopK != nil {
			finalCompletionOptions.TopK = overlay.TopK
		}
		if overlay.MinP != nil {
			finalCompletionOptions.MinP = overlay.MinP
		}
		if overlay.PresencePenalty != nil {
			finalCompletionOptions.PresencePenalty = overlay.PresencePenalty
		}
		if overlay.FrequencyPenalty != nil {
			finalCompletionOptions.FrequencyPenalty = overlay.FrequencyPenalty
		}
		if overlay.Mirostat != nil {
			finalCompletionOptions.Mirostat = overlay.Mirostat
		}
		if len(overlay.Stop) > 0 {
			finalCompletionOptions.Stop = overlay.Stop
		}
		if overlay.MaxTokens != nil {
			finalCompletionOptions.MaxTokens = overlay.MaxTokens
		}
		if overlay.NumThreads != nil {
			finalCompletionOptions.NumThreads = overlay.NumThreads
		}
		if overlay.UseMmap != nil {
			finalCompletionOptions.UseMmap = overlay.UseMmap
		}
		if overlay.KeepAlive != nil {
			finalCompletionOptions.KeepAlive = overlay.KeepAlive
		}
		if overlay.NumGpu != nil {
			finalCompletionOptions.NumGpu = overlay.NumGpu
		}
		if overlay.Raw != nil {
			finalCompletionOptions.Raw = overlay.Raw
		}
		if overlay.Stream != nil {
			finalCompletionOptions.Stream = overlay.Stream
		}
		if overlay.Prediction != nil {
			finalCompletionOptions.Prediction = overlay.Prediction
		}
		if len(overlay.Tools) > 0 {
			finalCompletionOptions.Tools = overlay.Tools
		}
		if overlay.ToolChoice != nil {
			finalCompletionOptions.ToolChoice = overlay.ToolChoice
		}
		if overlay.Reasoning != nil {
			finalCompletionOptions.Reasoning = overlay.Reasoning
		}
		if overlay.ReasoningBudgetTokens != nil {
			finalCompletionOptions.ReasoningBudgetTokens = overlay.ReasoningBudgetTokens
		}
		if overlay.ReasoningEffort != "" {
			finalCompletionOptions.ReasoningEffort = overlay.ReasoningEffort
		}
		if overlay.ResponseFormat != nil {
			finalCompletionOptions.ResponseFormat = overlay.ResponseFormat
		}
		if overlay.ContextManagement != nil {
			finalCompletionOptions.ContextManagement = overlay.ContextManagement
		}
		if overlay.OpenAIRequestOptions != nil {
			finalCompletionOptions.OpenAIRequestOptions = overlay.OpenAIRequestOptions
		}
		if overlay.PromptCaching != nil {
			finalCompletionOptions.PromptCaching = overlay.PromptCaching
		}
	}

	baseChatSystemMessage := ""
	if desc.BaseChatSystemMessage != "" {
		rendered, err := handlebars.RenderTemplatedString(desc.BaseChatSystemMessage, map[string]string{}, nil, readFile, getURIFromPath)
		if err == nil {
			baseChatSystemMessage = rendered
		} else {
			baseChatSystemMessage = desc.BaseChatSystemMessage
		}
	}

	modelName := desc.Model
	if modelName == "" && cls.DefaultOptions != nil {
		modelName = cls.DefaultOptions.Model
	}
	if modelName == "" {
		modelName = "codellama-7b"
	}

	options := core.LLMOptions{
		Model:                  modelName,
		Title:                  desc.Title,
		UniqueID:               uniqueID,
		APIKey:                 desc.APIKey,
		APIBase:                desc.APIBase,
		APIKeyLocation:         desc.APIKeyLocation,
		EnvSecretLocations:     desc.EnvSecretLocations,
		OnPremProxyURL:         desc.OnPremProxyURL,
		ContextLength:          desc.ContextLength,
		MaxStopWords:           desc.MaxStopWords,
		Template:               desc.Template,
		RequestOptions:         desc.RequestOptions,
		CacheBehavior:          desc.CacheBehavior,
		Capabilities:           desc.Capabilities,
		Roles:                  desc.Roles,
		SourceFile:             desc.SourceFile,
		IsFromAutoDetect:       desc.IsFromAutoDetect,
		ToolOverrides:          desc.ToolOverrides,
		BaseChatSystemMessage:  baseChatSystemMessage,
		BasePlanSystemMessage:  baseChatSystemMessage,
		BaseAgentSystemMessage: baseChatSystemMessage,
		Logger:                 llmLogger,
		CompletionOptions:      &core.CompletionOptions{BaseCompletionOptions: finalCompletionOptions, Model: modelName},
	}
	for name, tpl := range desc.PromptTemplates {
		if options.PromptTemplates == nil {
			options.PromptTemplates = map[string]core.PromptTemplate{}
		}
		options.PromptTemplates[name] = tpl
	}

	return cls.New(options)
}

// LLMFromProviderAndOptions 按 provider 名构造模型实例；未知 provider 返回错误。
func LLMFromProviderAndOptions(providerName string, llmOptions core.LLMOptions) (any, error) {
	for _, cls := range LLMClasses {
		if cls.ProviderName == providerName {
			return cls.New(llmOptions), nil
		}
	}
	return nil, fmt.Errorf(`Unknown LLM provider type "%s"`, providerName)
}
