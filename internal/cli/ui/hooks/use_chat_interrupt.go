// 一次 Esc 该做什么，取决于真实运行状态（中止控制器与轮次标记），
// 而不是会滞后一帧、又被中断自身清掉的显示状态。
//
//   - compaction：中止压缩控制器（它优先于轮次：正在跑的是摘要调用）。
//   - turn：中止轮次控制器。
//   - force：相关控制器已中止但工作还没收尾；再中止一次、清空队列并
//     拒绝待处理的权限请求，避免工具闸门把轮次卡住。
//   - pending：工作在进行（hook、格式化、流前阶段）但尚无控制器；
//     记下意图留给下一个检查点。
//   - none：没有在跑的事情。
//
// 中断从不结算显示状态；由轮次自身的 finally 在引擎真正返回时清理。
//
// 来源：extensions/cli/src/ui/hooks/useChat.interrupt.ts
package hooks

import (
	"context"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core"
)

// InterruptOutcome 是一次 Esc 的结果分类。
type InterruptOutcome string

const (
	InterruptOutcomeCompaction InterruptOutcome = "compaction"
	InterruptOutcomeTurn       InterruptOutcome = "turn"
	InterruptOutcomeForce      InterruptOutcome = "force"
	InterruptOutcomePending    InterruptOutcome = "pending"
	InterruptOutcomeNone       InterruptOutcome = "none"
)

// InterruptController 替代 TS 的 AbortController：可被多次中止且保留
// 已中止状态，供二次 Esc 判断 force。
type InterruptController struct {
	mu      sync.Mutex
	aborted bool
	ctx     context.Context
	cancel  context.CancelFunc
}

// NewInterruptController 创建控制器及其可取消的上下文。
func NewInterruptController() (*InterruptController, context.Context) {
	ctx, cancel := context.WithCancel(context.Background())
	return &InterruptController{ctx: ctx, cancel: cancel}, ctx
}

// Context 返回该控制器的可取消上下文（中止时随之中止）。
func (c *InterruptController) Context() context.Context {
	if c == nil {
		return context.Background()
	}
	return c.ctx
}

// Abort 中止控制器（可重复调用）。
func (c *InterruptController) Abort() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.aborted = true
	cancel := c.cancel
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Aborted 报告控制器是否已中止。
func (c *InterruptController) Aborted() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.aborted
}

// InterruptInput 是判断中断所需的状态。
type InterruptInput struct {
	// CompactionController 是正在运行的压缩控制器；非空即表示在跑。
	CompactionController *InterruptController
	// TurnController 是正在运行的轮次控制器；非空即表示在跑。
	TurnController *InterruptController
	// TurnRunning 表示轮次（含流前阶段）在进行。
	TurnRunning bool
	// CompactionRunning 表示压缩（含控制器出现前阶段）在进行。
	CompactionRunning bool
}

// InterruptEffects 是中断对界面的副作用。
type InterruptEffects struct {
	ClearQueue              func()
	RejectPendingPermission func()
	RecordPendingIntent     func()
}

// ApplyInterrupt 根据真实运行状态决定一次 Esc 的行为。
func ApplyInterrupt(input InterruptInput, effects InterruptEffects) InterruptOutcome {
	clearQueue := effects.ClearQueue
	reject := effects.RejectPendingPermission
	record := effects.RecordPendingIntent

	if input.CompactionController != nil {
		alreadyAborted := input.CompactionController.Aborted()
		input.CompactionController.Abort()
		// 压缩之后排着的轮次不能在它收尾后启动。
		input.TurnController.Abort()
		if clearQueue != nil {
			clearQueue()
		}
		if alreadyAborted {
			if reject != nil {
				reject()
			}
			return InterruptOutcomeForce
		}
		return InterruptOutcomeCompaction
	}

	if input.TurnController != nil {
		alreadyAborted := input.TurnController.Aborted()
		input.TurnController.Abort()
		if clearQueue != nil {
			clearQueue()
		}
		if alreadyAborted {
			if reject != nil {
				reject()
			}
			return InterruptOutcomeForce
		}
		return InterruptOutcomeTurn
	}

	if input.TurnRunning || input.CompactionRunning {
		if record != nil {
			record()
		}
		if clearQueue != nil {
			clearQueue()
		}
		return InterruptOutcomePending
	}

	return InterruptOutcomeNone
}

// InterruptedSettlePlan 描述被中止轮次如何收尾。
type InterruptedSettlePlan struct {
	// RollbackText 是交回输入框的用户消息（轮次没产出值得保留的内容时）。
	RollbackText *string
	// KeepPartial 表示已有部分输出，保留在转录里。
	KeepPartial bool
}

// Accumulated 是流式回调当前累计的未写入历史的内容。
type Accumulated struct {
	Text      string `json:"text"`
	Reasoning string `json:"reasoning"`
}

// lastVisibleIndex 返回读者能看到的最新条目索引；隐藏的 harness 行不算。
func lastVisibleIndex(history []core.ChatHistoryItem, before ...int) int {
	limit := len(history)
	if len(before) > 0 {
		limit = before[0]
	}
	for index := limit - 1; index >= 0; index-- {
		if !history[index].Hidden {
			return index
		}
	}
	return -1
}

// messageContentString 取字符串内容；非字符串视为空串（TS 的 typeof === "string" 分支）。
func messageContentString(content any) string {
	if text, ok := content.(string); ok {
		return text
	}
	return ""
}

// messageContentEmpty 对应 JS 的 !content：nil 或空串为真，其余为假。
func messageContentEmpty(content any) bool {
	if content == nil {
		return true
	}
	if text, ok := content.(string); ok {
		return text == ""
	}
	return false
}

// PlanInterruptedSettle 在引擎真正返回后决定中止轮次如何收尾。
// 没有答案的轮次把消息交回编辑；产出了正文、推理或工具调用的轮次保留部分答案。
func PlanInterruptedSettle(history []core.ChatHistoryItem, accumulated Accumulated, lastUserText *string) InterruptedSettlePlan {
	if accumulated.Text != "" || accumulated.Reasoning != "" {
		return InterruptedSettlePlan{KeepPartial: true}
	}

	lastIndex := lastVisibleIndex(history)
	if lastIndex < 0 {
		return InterruptedSettlePlan{KeepPartial: false}
	}
	last := history[lastIndex]
	if last.Message.Role == "user" {
		text := messageContentString(last.Message.Content)
		if lastUserText != nil {
			text = *lastUserText
		}
		return InterruptedSettlePlan{RollbackText: &text, KeepPartial: false}
	}
	if last.Message.Role == "assistant" && messageContentEmpty(last.Message.Content) && len(last.ToolCallStates) == 0 {
		previousIndex := lastVisibleIndex(history, lastIndex)
		if previousIndex >= 0 && history[previousIndex].Message.Role == "user" {
			text := messageContentString(history[previousIndex].Message.Content)
			if lastUserText != nil {
				text = *lastUserText
			}
			return InterruptedSettlePlan{RollbackText: &text, KeepPartial: false}
		}
		return InterruptedSettlePlan{KeepPartial: false}
	}
	return InterruptedSettlePlan{KeepPartial: true}
}

// ApplyRollback 按收尾计划移除被回滚的尾部；尾随的隐藏提醒随所属轮次一起去掉。
func ApplyRollback(history []core.ChatHistoryItem) []core.ChatHistoryItem {
	lastIndex := lastVisibleIndex(history)
	if lastIndex < 0 {
		return append([]core.ChatHistoryItem{}, history...)
	}
	last := history[lastIndex]
	if last.Message.Role == "user" {
		return append([]core.ChatHistoryItem{}, history[:lastIndex]...)
	}
	if last.Message.Role == "assistant" && messageContentEmpty(last.Message.Content) && len(last.ToolCallStates) == 0 {
		previousIndex := lastVisibleIndex(history, lastIndex)
		if previousIndex >= 0 && history[previousIndex].Message.Role == "user" {
			return append([]core.ChatHistoryItem{}, history[:previousIndex]...)
		}
	}
	return append([]core.ChatHistoryItem{}, history...)
}
