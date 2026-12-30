// 打开会话并塑造首个请求的统一入口：系统提示词播种、历史剥离、恢复判定。
// 来源：core/session/prepareTurn.ts
package session

import (
	"context"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/agent"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/prompt"
)

// SystemMessageSeed 是宿主希望播种到历史头的系统提示词描述。
type SystemMessageSeed struct {
	Mode     permissions.PermissionMode
	Rules    []string
	Format   *config.OutputFormat
	Headless bool
	Profile  string
}

// PrepareTurnOptions 是准备一轮的参数。
type PrepareTurnOptions struct {
	Session               *core.Session
	SessionID             string
	InitialHistory        []core.ChatHistoryItem
	Create                CreateSessionOptions
	SeedSystemMessage     *SystemMessageSeed
	InitializeChatHistory bool
	History               []core.ChatHistoryItem
}

// PreparedTurn 是准备结果。
type PreparedTurn struct {
	Session       core.Session
	SystemMessage string
	History       []core.ChatHistoryItem
	Resumed       bool
}

// LeadingSystemMessage 返回头部系统消息文本（不修改历史）。
func LeadingSystemMessage(history []core.ChatHistoryItem) string {
	if len(history) == 0 {
		return ""
	}
	first := history[0]
	if first.Message.Role != "system" {
		return ""
	}
	return MessageContentText(first.Message.Content)
}

// RequestHistory 去掉头部系统条目：流式层自己注入提示词。
func RequestHistory(history []core.ChatHistoryItem) []core.ChatHistoryItem {
	if len(history) > 0 && history[0].Message.Role == "system" {
		return history[1:]
	}
	return history
}

// PrepareTurn 打开会话并塑造首个请求。
func PrepareTurn(ctx context.Context, options PrepareTurnOptions) PreparedTurn {
	var session core.Session
	if options.Session != nil {
		session = *options.Session
	} else if options.SessionID != "" {
		history := options.InitialHistory
		if history == nil {
			history = []core.ChatHistoryItem{}
		}
		session = LoadOrCreateSessionByID(options.SessionID, history, options.Create)
	} else {
		history := options.InitialHistory
		if history == nil {
			history = []core.ChatHistoryItem{}
		}
		session = CreateSession(history, "", options.Create)
	}
	systemMessage := LeadingSystemMessage(session.History)
	if systemMessage == "" && options.SeedSystemMessage != nil {
		seed := options.SeedSystemMessage
		stored := GetSessionPromptProfile()
		profile := ""
		if seed.Profile != "" && prompt.IsPromptProfile(seed.Profile) {
			profile = seed.Profile
		} else if stored != "" && prompt.IsPromptProfile(stored) {
			profile = stored
		}
		additional := []string{}
		if len(seed.Rules) > 0 {
			additional = append(additional, seed.Rules...)
		}
		_ = additional
		systemMessage = agent.ConstructSystemMessage(seed.Mode, seed.Rules, seed.Format, seed.Headless, profile)
		if systemMessage != "" {
			session.History = append([]core.ChatHistoryItem{{
				Message:      core.ChatMessage{Role: "system", Content: systemMessage},
				ContextItems: []core.ContextItemWithID{},
			}}, session.History...)
		}
	}
	if options.Session != nil {
		// TS 原地 unshift 调用方传入的 session.history，调用方随后能看到种子消息。
		options.Session.History = session.History
	}
	if options.InitializeChatHistory {
		if services, ok := engine.TryEngineServices(ctx); ok && services.ChatHistory != nil {
			if initializer, ok := services.ChatHistory.(interface {
				Initialize(context.Context, core.Session, bool) error
			}); ok {
				_ = initializer.Initialize(ctx, session, false)
			}
		}
	}
	history := options.History
	if history == nil {
		history = session.History
	}
	resumed := false
	for _, item := range history {
		if item.Message.Role != "system" {
			resumed = true
			break
		}
	}
	return PreparedTurn{
		Session:       session,
		SystemMessage: systemMessage,
		History:       RequestHistory(history),
		Resumed:       resumed,
	}
}

var _ = strings.TrimSpace
