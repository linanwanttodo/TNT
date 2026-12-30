// 文件用途：core 侧 llm/streamChat 协议处理（配置加载、slash command / 模型流式对话、TTS 与缓存前缀变化日志）。
// 来源：core/llm/streamChat.ts
package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/config_types"
	"github.com/linanwanttodo/TNT/internal/packages/fetch"
)

// LegacySlashCommandData 是旧版 slash command 请求数据。
type LegacySlashCommandData struct {
	Command      core.SlashCommandDescription
	ContextItems []core.ContextItemWithID
	HistoryIndex int
	Input        string
	SelectedCode []core.RangeInFile
}

// StreamChatMessageData 是 llm/streamChat 请求的 msg.data。
type StreamChatMessageData struct {
	LegacySlashCommandData *LegacySlashCommandData
	CompletionOptions      core.CompletionOptions
	Messages               []core.ChatMessage
	MessageOptions         *core.MessageOption
}

// StreamChatMessenger 是 core 向协议层回发请求的最小接口。
type StreamChatMessenger interface {
	Request(method string, data any) error
}

// logCacheBreak 记录提示词前缀（系统提示词/工具定义/模型）变化。
func logCacheBreak(messages []core.ChatMessage, completionOptions core.CompletionOptions, title, modelName string) {
	resolvedModel := completionOptions.Model
	if resolvedModel == "" {
		resolvedModel = modelName
	}
	fingerprint := util.BuildCacheFingerprint(messages, completionOptions.Tools, resolvedModel)
	conversationKey := util.CacheBreakConversationKey(messages, resolvedModel)
	cacheBreak := util.CompareStoredCacheFingerprint(conversationKey, fingerprint)
	if cacheBreak != nil {
		suffix := ""
		if len(cacheBreak.ChangedTools) > 0 {
			suffix = ": " + strings.Join(cacheBreak.ChangedTools, ", ")
		}
		util.GetLogger().Debug(fmt.Sprintf("[prompt-cache] prefix changed (%s)%s", cacheBreak.Reason, suffix))
	}
}

func findModelField(model any, name string) any {
	if model == nil {
		return nil
	}
	v := reflect.ValueOf(model)
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return nil
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return nil
	}
	for i := 0; i < v.NumField(); i++ {
		field := v.Type().Field(i)
		fieldValue := v.Field(i)
		if field.Name == name {
			if fieldValue.CanInterface() {
				return fieldValue.Interface()
			}
			return nil
		}
		if field.Anonymous {
			var embedded any
			if fieldValue.CanInterface() {
				embedded = fieldValue.Interface()
			}
			if found := findModelField(embedded, name); found != nil {
				return found
			}
		}
	}
	return nil
}

func modelStringField(model any, name string) string {
	if value, ok := findModelField(model, name).(string); ok {
		return value
	}
	return ""
}

// LLMStreamChat 处理一次 chat 流请求：加载配置、选择 chat 模型、走 slash command 或模型流式对话。
func LLMStreamChat(
	ctx context.Context,
	configHandler *config.ConfigHandler,
	data StreamChatMessageData,
	ide core.IDE,
	messenger StreamChatMessenger,
	emit func(core.ChatMessage) error,
) (core.PromptLog, error) {
	configResult := configHandler.LoadConfig(ctx)
	if configResult.Config == nil {
		return core.PromptLog{}, errors.New("Config not loaded")
	}
	currentConfig := configResult.Config

	if currentConfig.Experimental != nil && currentConfig.Experimental.ReadResponseTTS {
		_ = util.TTSKill()
	}

	completionOptions := data.CompletionOptions
	messages := data.Messages

	model := currentConfig.SelectedModelByRole["chat"]
	if model == nil {
		return core.PromptLog{}, errors.New("No chat model selected")
	}

	modelTitle := modelStringField(model, "Title")
	modelName := modelStringField(model, "Model")
	providerName := model.UnderlyingProviderName()
	if providerName == "" {
		providerName = "unknown"
	}
	if modelTitle == "" {
		modelTitle = modelName
	}
	errorCompletionOptions := completionOptions
	if modelName != "" {
		errorCompletionOptions.Model = modelName
	}
	errorPromptLog := core.PromptLog{
		ModelTitle:    modelTitle,
		ModelProvider: providerName,
		Completion:    "",
		Prompt:        "",
	}

	if legacy := data.LegacySlashCommandData; legacy != nil {
		var slashCommand *core.SlashCommandWithSource
		for i := range currentConfig.SlashCommands {
			if currentConfig.SlashCommands[i].Name == legacy.Command.Name {
				slashCommand = &currentConfig.SlashCommands[i]
				break
			}
		}
		if slashCommand == nil {
			return core.PromptLog{}, fmt.Errorf("Unknown slash command %s", legacy.Command.Name)
		}
		if slashCommand.Run == nil {
			util.GetLogger().Error(fmt.Errorf("Slash command %s (%s) has no run function", legacy.Command.Name, slashCommand.Source), nil)
			return core.PromptLog{}, errors.New("Slash command not found")
		}

		modelRequestOptions, _ := findModelField(model, "RequestOptions").(*core.RequestOptions)
		var requestOptions *config_types.RequestOptions
		if modelRequestOptions != nil {
			raw, _ := json.Marshal(modelRequestOptions)
			var converted config_types.RequestOptions
			if json.Unmarshal(raw, &converted) == nil {
				requestOptions = &converted
			}
		}
		sdk := core.TntSDK{
			IDE:          ide,
			LLM:          model,
			History:      messages,
			Input:        legacy.Input,
			Params:       legacy.Command.Params,
			ContextItems: legacy.ContextItems,
			SelectedCode: legacy.SelectedCode,
			Config:       *currentConfig,
			CompletionOptions: &core.LLMFullCompletionOptions{
				BaseCompletionOptions: completionOptions.BaseCompletionOptions,
				Model:                 completionOptions.Model,
			},
			AddContextItem: func(item core.ContextItemWithID) {
				if messenger != nil {
					_ = messenger.Request("addContextItem", map[string]any{
						"item":         item,
						"historyIndex": legacy.HistoryIndex,
					})
				}
			},
			Fetch: func(url string, init any) (any, error) {
				requestInit := &fetch.RequestInit{Context: ctx}
				if given, ok := init.(*fetch.RequestInit); ok && given != nil {
					copyInit := *given
					copyInit.Context = ctx
					requestInit = &copyInit
				} else if given, ok := init.(fetch.RequestInit); ok {
					copyInit := given
					copyInit.Context = ctx
					requestInit = &copyInit
				}
				return fetch.FetchwithRequestOptions(url, requestInit, requestOptions)
			},
		}

		stream, err := slashCommand.Run(ctx, sdk)
		if err != nil {
			return core.PromptLog{}, err
		}
		for {
			select {
			case <-ctx.Done():
				return errorPromptLog, nil
			case value, ok := <-stream:
				if !ok {
					return errorPromptLog, nil
				}
				if value == nil {
					continue
				}
				if emitErr := emit(core.ChatMessage{Role: "assistant", Content: *value}); emitErr != nil {
					return core.PromptLog{}, emitErr
				}
			}
		}
	}

	logCacheBreak(messages, completionOptions, modelTitle, modelName)

	promptLog, err := model.StreamChat(ctx, messages, &core.LLMFullCompletionOptions{
		BaseCompletionOptions: completionOptions.BaseCompletionOptions,
		Model:                 completionOptions.Model,
	}, data.MessageOptions, func(chunk core.ChatMessage) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return emit(chunk)
	})
	if err != nil {
		if ctx.Err() != nil {
			return errorPromptLog, nil
		}
		return core.PromptLog{}, err
	}

	if currentConfig.Experimental != nil && currentConfig.Experimental.ReadResponseTTS && promptLog.Completion != "" {
		go util.TTSRead(promptLog.Completion)
	}
	return promptLog, nil
}
