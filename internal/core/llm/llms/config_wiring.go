// 把 LLM provider 注册表接入 config 包的传统 JSON 配置加载与 settings 模型合并路径。
package llms

import (
	"context"
	"fmt"
	"os"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/config"
)

func classByName(name string) func(core.LLMOptions) core.ILLM {
	for i := range LLMClasses {
		if LLMClasses[i].ProviderName != name {
			continue
		}
		cls := LLMClasses[i]
		return func(options core.LLMOptions) core.ILLM {
			if instance, ok := cls.New(options).(core.ILLM); ok {
				return instance
			}
			return nil
		}
	}
	return nil
}

func jsonDescriptionToModelDescription(desc core.JSONModelDescription) core.ModelDescription {
	return core.ModelDescription{
		Title:                  desc.Title,
		Provider:               desc.Provider,
		UnderlyingProviderName: desc.UnderlyingProviderName,
		Model:                  desc.Model,
		APIKey:                 desc.APIKey,
		APIBase:                desc.APIBase,
		Template:               desc.Template,
		ContextLength:          desc.ContextLength,
		MaxStopWords:           desc.MaxStopWords,
		CompletionOptions:      desc.CompletionOptions,
		BaseChatSystemMessage:  desc.SystemMessage,
		RequestOptions:         desc.RequestOptions,
		CacheBehavior:          desc.CacheBehavior,
		Capabilities:           desc.Capabilities,
		IsFromAutoDetect:       desc.IsFromAutoDetect,
	}
}

func modelConfigToModelDescription(model config.ModelConfig) core.ModelDescription {
	desc := core.ModelDescription{
		Title:            model.Name,
		Provider:         model.Provider,
		Model:            model.Model,
		APIKey:           model.APIKey,
		APIBase:          model.APIBase,
		RequestOptions:   model.RequestOptions,
		SourceFile:       model.SourceFile,
		IsFromAutoDetect: model.IsFromAutoDetect,
	}
	if model.ContextLength != nil {
		desc.ContextLength = *model.ContextLength
	}
	if model.DefaultCompletionOptions != nil && model.DefaultCompletionOptions.MaxTokens != nil {
		desc.CompletionOptions = &core.BaseCompletionOptions{MaxTokens: model.DefaultCompletionOptions.MaxTokens}
	}
	for _, role := range model.Roles {
		desc.Roles = append(desc.Roles, core.ModelRole(role))
	}
	return desc
}

func init() {
	readFile := func(path string) (string, error) {
		data, err := os.ReadFile(path)
		return string(data), err
	}
	getURI := func(path string) (string, bool) { return path, true }

	config.SetLLMFromDescriptionResolver(func(
		ctx context.Context,
		desc core.JSONModelDescription,
		uniqueID string,
		ideSettings core.IdeSettings,
		llmLogger core.ILLMLogger,
		completionOptions *core.BaseCompletionOptions,
	) (core.ILLM, error) {
		instance := LLMFromDescription(jsonDescriptionToModelDescription(desc), readFile, getURI, uniqueID, ideSettings, llmLogger, completionOptions)
		model, ok := instance.(core.ILLM)
		if !ok || model == nil {
			return nil, fmt.Errorf("unknown LLM provider %q", desc.Provider)
		}
		return model, nil
	})
	config.SetLLMClassByNameResolver(classByName)
	config.SetTransformersEmbeddingsProvider(func(title string) core.ILLM {
		return NewTransformersJsEmbeddingsProvider(core.LLMOptions{Title: title})
	})
	config.SetSettingsModelLoader(func(
		ctx context.Context,
		model config.ModelConfig,
		roles []string,
		uniqueID string,
		llmLogger core.ILLMLogger,
		_ *core.TntConfig,
	) ([]core.ILLM, error) {
		if model.Provider == "transformers.js" {
			return []core.ILLM{NewTransformersJsEmbeddingsProvider(core.LLMOptions{Title: model.Name})}, nil
		}
		instance := LLMFromDescription(modelConfigToModelDescription(model), readFile, getURI, uniqueID, core.IdeSettings{}, llmLogger, nil)
		if llmModel, ok := instance.(core.ILLM); ok && llmModel != nil {
			return []core.ILLM{llmModel}, nil
		}
		return nil, fmt.Errorf("unknown LLM provider %q", model.Provider)
	})
}
