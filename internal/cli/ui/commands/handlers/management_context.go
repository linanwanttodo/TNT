// /context 的上下文占用报告：把会话最近请求快照（或历史估算）格式化成多行文本，
// 并解析 `/context <tokens>` 的窗口参数。
//
// 来源：extensions/cli/src/ui/commands/handlers/managementContext.ts
package handlers

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/services"
	uiutils "github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/context"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/settings"
	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
)

// FormatContextTokens 以千分位逗号格式化上下文 token 数。
func FormatContextTokens(value float64) string {
	digits := strconv.FormatInt(int64(math.Round(value)), 10)
	negative := strings.HasPrefix(digits, "-")
	if negative {
		digits = digits[1:]
	}
	var builder strings.Builder
	for i, r := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			builder.WriteByte(',')
		}
		builder.WriteRune(r)
	}
	if negative {
		return "-" + builder.String()
	}
	return builder.String()
}

// ParseContextWindowArgument 解析 `/context [set] window <tokens>` 参数。
// 返回 (value, problem)：problem 非空表示用法/校验错误，value 为 nil 表示没有数值。
func ParseContextWindowArgument(args []string) (*float64, string) {
	filtered := make([]string, 0, len(args))
	for _, arg := range args {
		lowered := strings.ToLower(arg)
		if lowered != "set" && lowered != "window" {
			filtered = append(filtered, arg)
		}
	}
	raw := strings.TrimSpace(strings.Join(filtered, " "))
	if raw == "" {
		return nil, i18n.T("context.usage", nil)
	}
	numeric, err := parseContextWindowNumber(raw)
	if err != nil || math.IsNaN(numeric) || math.IsInf(numeric, 0) {
		return nil, i18n.T("context.invalidWindow", map[string]any{
			"min": settings.MIN_CONTEXT_WINDOW_TOKENS,
			"max": settings.MAX_CONTEXT_WINDOW_TOKENS,
			"raw": strconv.Quote(raw),
		})
	}
	problem := settings.ContextWindowValueError(numeric)
	if problem != "" {
		return nil, i18n.T("context.windowProblem", map[string]any{"problem": problem})
	}
	return &numeric, ""
}

// parseContextWindowNumber 解析数字与 k/M 后缀（128k、1M）的窗口档位。
func parseContextWindowNumber(raw string) (float64, error) {
	trimmed := strings.TrimSpace(raw)
	multiplier := 1.0
	lower := strings.ToLower(trimmed)
	switch {
	case strings.HasSuffix(lower, "k"):
		multiplier = 1000
		trimmed = strings.TrimSpace(trimmed[:len(trimmed)-1])
	case strings.HasSuffix(lower, "m"):
		multiplier = 1_000_000
		trimmed = strings.TrimSpace(trimmed[:len(trimmed)-1])
	}
	numeric, err := strconv.ParseFloat(trimmed, 64)
	if err != nil {
		return 0, err
	}
	return numeric * multiplier, nil
}

// ReportContextUsage 生成 /context 报告文本。
func ReportContextUsage(currentSession core.Session, limit *int, deps ManagementDeps) SlashCommandResult {
	usage := session.GetSessionUsage()
	sessionID := currentSession.SessionID
	snapshot := context.GetContextUsage(&sessionID)
	var report context.ContextUsage
	if snapshot != nil {
		contextWindow := snapshot.ContextWindow
		if limit != nil {
			contextWindow = *limit
		}
		messageCount := len(currentSession.History)
		report = context.BuildContextUsage(context.ContextUsageInput{
			ContextWindow:        &contextWindow,
			SystemPrompt:         &snapshot.SystemPrompt,
			Tools:                &snapshot.Tools,
			MCP:                  &snapshot.MCP,
			Skills:               &snapshot.Skills,
			Conversation:         &snapshot.Conversation,
			MessageCount:         &messageCount,
			MeasuredPromptTokens: snapshot.MeasuredPromptTokens,
			CompletionTokens:     snapshot.CompletionTokens,
			CacheReadTokens:      snapshot.CacheReadTokens,
			CacheWriteTokens:     snapshot.CacheWriteTokens,
		})
	} else {
		report = context.ContextUsageFromHistory(context.ContextUsageFromHistoryInput{
			History:       historyItemsForUsage(currentSession.History),
			ContextWindow: limit,
		})
	}

	lines := []string{}
	if report.ContextWindow > 0 {
		lines = append(lines, i18n.T("context.window", map[string]any{
			"tokens": uiutils.CompactTokenCount(report.ContextWindow),
			"exact":  FormatContextTokens(float64(report.ContextWindow)),
		}))
	}
	if usage.PromptTokens > 0 || report.MeasuredPromptTokens != nil {
		measured := usage.PromptTokens
		if report.MeasuredPromptTokens != nil {
			measured = *report.MeasuredPromptTokens
		}
		of := ""
		if report.ContextWindow > 0 {
			of = i18n.T("context.of", map[string]any{
				"limit":   uiutils.CompactTokenCount(report.ContextWindow),
				"percent": fmt.Sprintf("%.1f", float64(measured)/float64(report.ContextWindow)*100),
			})
		}
		lines = append(lines, i18n.T("context.measured", map[string]any{
			"tokens": uiutils.CompactTokenCount(measured),
			"of":     of,
		}))
	}
	historyOf := ""
	if report.ContextWindow > 0 {
		historyOf = i18n.T("context.of", map[string]any{
			"limit":   uiutils.CompactTokenCount(report.ContextWindow),
			"percent": fmt.Sprintf("%.1f", report.UsedPercent),
		})
	}
	lines = append(lines, i18n.T("context.history", map[string]any{
		"tokens": uiutils.CompactTokenCount(report.Used),
		"items":  len(currentSession.History),
		"of":     historyOf,
	}))
	lines = append(lines,
		i18n.T("context.systemPrompt", map[string]any{"tokens": uiutils.CompactTokenCount(report.SystemPrompt)}),
		i18n.T("context.toolDefs", map[string]any{"tokens": uiutils.CompactTokenCount(report.Tools)}),
		i18n.T("context.conversation", map[string]any{
			"tokens": uiutils.CompactTokenCount(report.Conversation),
			"items":  len(currentSession.History),
		}),
	)
	if report.ContextWindow > 0 {
		lines = append(lines, i18n.T("context.remaining", map[string]any{
			"tokens":  uiutils.CompactTokenCount(report.Remaining),
			"percent": fmt.Sprintf("%.1f", report.RemainingPercent),
		}))
	}
	cacheRead := 0
	if report.CacheReadTokens != nil {
		cacheRead = *report.CacheReadTokens
	} else if usage.PromptTokensDetails != nil {
		cacheRead = usage.PromptTokensDetails.CachedTokens
	}
	cacheWrite := 0
	if report.CacheWriteTokens != nil {
		cacheWrite = *report.CacheWriteTokens
	} else if usage.PromptTokensDetails != nil {
		cacheWrite = usage.PromptTokensDetails.CacheWriteTokens
	}
	if cacheRead > 0 || cacheWrite > 0 {
		hit := ""
		if report.CacheHitRate != nil {
			hit = i18n.T("context.cacheHit", map[string]any{
				"percent": fmt.Sprintf("%.1f", *report.CacheHitRate*100),
			})
		}
		lines = append(lines, i18n.T("context.cache", map[string]any{
			"read":  uiutils.CompactTokenCount(cacheRead),
			"write": uiutils.CompactTokenCount(cacheWrite),
			"hit":   hit,
		}))
	}
	if usage.CompletionTokens > 0 {
		lines = append(lines, i18n.T("context.output", map[string]any{
			"tokens": uiutils.CompactTokenCount(usage.CompletionTokens),
		}))
	}
	file := settings.GetUserSettingsPath(deps.HomeDir)
	lines = append(lines,
		i18n.T("context.hint", nil),
		i18n.T("context.windowHint", map[string]any{
			"min":  settings.MIN_CONTEXT_WINDOW_TOKENS,
			"max":  settings.MAX_CONTEXT_WINDOW_TOKENS,
			"file": file,
		}),
	)
	return SlashCommandResult{Output: strings.Join(lines, "\n"), LocalOnly: true}
}

// historyItemsForUsage 把历史条目投影成 context 包接受的形状。
func historyItemsForUsage(history []core.ChatHistoryItem) []context.ContextHistoryItemLike {
	items := make([]context.ContextHistoryItemLike, 0, len(history))
	for _, item := range history {
		projected := context.ContextHistoryItemLike{
			ConversationSummary: item.ConversationSummary,
		}
		message := &context.ContextHistoryMessageLike{
			Role:    item.Message.Role,
			Content: item.Message.Content,
		}
		if item.Message.Usage != nil {
			messageUsage := &context.ContextUsageMessageUsage{
				PromptTokens:     item.Message.Usage.PromptTokens,
				CompletionTokens: item.Message.Usage.CompletionTokens,
			}
			if details := item.Message.Usage.PromptTokensDetails; details != nil {
				cached := details.CachedTokens
				cacheWrite := details.CacheWriteTokens
				messageUsage.PromptTokensDetails = &context.ContextUsagePromptTokensDetails{
					CachedTokens:     &cached,
					CacheWriteTokens: &cacheWrite,
				}
			}
			message.Usage = messageUsage
		}
		projected.Message = message
		for _, contextItem := range item.ContextItems {
			projected.ContextItems = append(projected.ContextItems, context.ContextUsageContentLike{
				Content: contextItem.Content,
				Name:    contextItem.Name,
			})
		}
		for _, state := range item.ToolCallStates {
			toolCallState := context.ContextUsageToolCallStateLike{}
			if state.ToolCall.ID != "" || state.ToolCall.Function.Name != "" || state.ToolCall.Function.Arguments != "" {
				arguments := state.ToolCall.Function.Arguments
				toolCallState.ToolCall = &context.ContextUsageToolCallLike{
					Function: &struct {
						Arguments string `json:"arguments,omitempty"`
					}{Arguments: arguments},
				}
			}
			for _, output := range state.Output {
				toolCallState.Output = append(toolCallState.Output, context.ContextUsageContentLike{
					Content: output.Content,
					Name:    output.Name,
				})
			}
			projected.ToolCallStates = append(projected.ToolCallStates, toolCallState)
		}
		items = append(items, projected)
	}
	return items
}

// modelContextLimit 把 config.ModelConfig 投影为 tokenizer 的 ModelConfig 后取上限。
func modelContextLimit(model config.ModelConfig) int {
	utilsModel := coreutils.ModelConfig{Name: model.Name, Model: model.Model, Provider: model.Provider}
	if model.ContextLength != nil {
		value := float64(*model.ContextLength)
		utilsModel.ContextLength = &value
	}
	if model.MaxTokens != nil {
		value := float64(*model.MaxTokens)
		utilsModel.MaxTokens = &value
	}
	return coreutils.GetModelContextLimit(utilsModel, nil)
}

// ResolveContextLimit 返回当前模型配置的上下文上限；没有模型时返回 nil。
func ResolveContextLimit() *int {
	if services.Services.Model == nil {
		return nil
	}
	model := services.Services.Model.GetState().Model
	if model == nil {
		return nil
	}
	limit := modelContextLimit(*model)
	return &limit
}
