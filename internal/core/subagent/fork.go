// fork 子代理上下文：从父会话继承系统提示与最近历史，按 token 预算截断父历史，
// 让子 agent 不用重述背景，并与父请求共享同一个系统提示前缀（缓存命中靠它）。
//
// 来源：core/subagent/fork.ts
package subagent

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

const (
	// DefaultForkRecentTurns 是 fork 默认继承的最近用户轮数量。
	DefaultForkRecentTurns = 6
	// DefaultForkContextTokens 是 fork 默认继承的父历史 token 预算。
	DefaultForkContextTokens = 32000
)

// ForkInstructionNotice 追加在父系统提示后面，说明继承来的对话只是背景。
const ForkInstructionNotice = "You are a forked subagent sharing the conversation above with the parent session. The inherited conversation is background: do not repeat or redo it. Carry out the instruction in the last user message."

// ForkInstructionPrefix 标出最后一条给 fork 子 agent 的指令。
const ForkInstructionPrefix = "Instruction for this forked run (the conversation above is shared background; act on this now):\n"

// ForkContextOptions 是构造 fork 上下文的选项。
type ForkContextOptions struct {
	// ParentSystemMessage 是父系统提示，原样作为子系统提示前缀。
	ParentSystemMessage string
	// Persona 是子 agent 自身的角色说明，追在共享前缀之后。
	Persona string
	// MaxContextTokens 是继承父历史的 token 预算，<=0 用默认值。
	MaxContextTokens int
	// RecentTurns 是最多继承的最近用户轮数，<=0 用默认值。
	RecentTurns int
	Model       utils.ModelConfig
	// Summary 是可选的历史摘要；父历史被截断时插在保留历史之前。
	Summary string
}

// ForkContext 是 fork 后的系统提示与历史。
type ForkContext struct {
	// SystemMessage 以父系统提示原样开头，随后是 persona 与 fork 说明。
	SystemMessage string
	// History 是保留的父历史（从用户轮次边界开始），末尾追加本次指令。
	History []core.ChatHistoryItem
	// DroppedItems 是被预算或轮数上限截掉的父历史条数。
	DroppedItems int
	// Truncated 表示父历史被截断。
	Truncated bool
}

// ForkSystemMessage 拼出 fork 子代理的系统提示：父系统提示逐字保留在前，
// persona 与 fork 说明只追在后面，父请求的缓存前缀不受影响。
func ForkSystemMessage(parentSystemMessage, persona string) string {
	parts := make([]string, 0, 3)
	if strings.TrimSpace(parentSystemMessage) != "" {
		parts = append(parts, parentSystemMessage)
	}
	if strings.TrimSpace(persona) != "" {
		parts = append(parts, persona)
	}
	parts = append(parts, ForkInstructionNotice)
	return strings.Join(parts, "\n\n")
}

// ForkRestriction 决定 fork 子代理的工具限制：调用方显式指定时沿用，
// 否则默认只读，父工具池里写入类与执行类工具被切掉。
func ForkRestriction(caller *SubagentRestriction, allowWrites bool) *SubagentRestriction {
	if caller != nil {
		return caller
	}
	if allowWrites {
		return nil
	}
	readonly := RestrictionReadonly
	return &readonly
}

func isForkTurnStart(item *core.ChatHistoryItem) bool {
	return item != nil && item.Message.Role == "user" && !item.Hidden
}

// BuildForkContext 继承父历史并按 token 预算截断：从最新一条往回收，
// 超过预算或轮数上限就停；截断点落在轮次中间时后移到下一个用户轮起点，
// 避免保留孤儿工具结果。最后一条用户消息承载本次指令。
func BuildForkContext(parentHistory []core.ChatHistoryItem, prompt string, options ForkContextOptions) ForkContext {
	maxTokens := options.MaxContextTokens
	if maxTokens <= 0 {
		maxTokens = DefaultForkContextTokens
	}
	maxTurns := options.RecentTurns
	if maxTurns <= 0 {
		maxTurns = DefaultForkRecentTurns
	}
	history := cloneHistory(parentHistory)
	start := len(history)
	usedTokens := 0
	turns := 0
	for i := len(history) - 1; i >= 0; i-- {
		itemTokens := utils.CountChatHistoryTokens(history[i:i+1], options.Model)
		if usedTokens+itemTokens > maxTokens {
			break
		}
		if isForkTurnStart(&history[i]) {
			if turns >= maxTurns {
				break
			}
			turns++
		}
		usedTokens += itemTokens
		start = i
	}
	if start > 0 && start < len(history) && !isForkTurnStart(&history[start]) {
		for start < len(history) && !isForkTurnStart(&history[start]) {
			start++
		}
	}
	kept := append([]core.ChatHistoryItem{}, history[start:]...)
	if options.Summary != "" && start > 0 {
		kept = append([]core.ChatHistoryItem{userMessage("Summary of earlier conversation (truncated):\n" + strings.TrimSpace(options.Summary))}, kept...)
	}
	instruction := strings.TrimSpace(prompt)
	if instruction == "" {
		instruction = "Continue the task from the conversation above."
	}
	kept = append(kept, userMessage(ForkInstructionPrefix+instruction))
	return ForkContext{
		SystemMessage: ForkSystemMessage(options.ParentSystemMessage, options.Persona),
		History:       kept,
		DroppedItems:  start,
		Truncated:     start > 0,
	}
}
