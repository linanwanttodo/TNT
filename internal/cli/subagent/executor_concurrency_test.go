// executeSubAgent 的全局并发与用量记账测试（对应 extensions/cli/src/subagent/
// executor.concurrency.test.ts）。
//
// Go 侧没有 vi.mock：模型轮次由 RunAgentTurnHook 假实现，会话存储由会话钩子
// 假实现并报告累计用量（TS 用例里 updateSubagentSession 的返回值）。
//
// 来源：extensions/cli/src/subagent/executor.concurrency.test.ts
package subagent

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/subagent"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func ecParentContext() *subagent.AgentRunContext {
	policies := []permissions.ToolPermissionPolicy{{Tool: "*", Permission: permissions.PermissionAllow}}
	return &subagent.AgentRunContext{
		ID:              "parent",
		DelegationDepth: 0,
		SystemMessage:   "base prompt",
		Permissions:     permissions.ToolPermissions{Policies: policies},
		Advertise: permissions.AdvertiseBasis{
			Permissions: permissions.ToolPermissions{Policies: policies},
			IsHeadless:  false,
			Mode:        "default",
		},
		Mode:        "default",
		AbortSignal: context.Background(),
	}
}

func ecAgent() *subagent.ModelServiceState {
	return &subagent.ModelServiceState{
		Model: &subagent.SubAgentModel{
			Name:        "worker",
			Model:       "claude-sonnet-4-6",
			ChatOptions: &subagent.ChatOptions{BaseSystemMessage: "do the work"},
		},
	}
}

type ecSessionHarness struct {
	mu     sync.Mutex
	seq    int
	events int
}

func installECSessionHooks(t *testing.T) *ecSessionHarness {
	t.Helper()
	h := &ecSessionHarness{}
	prevSave := subagent.SaveSubagentSessionHook
	prevUpdate := subagent.UpdateSubagentSessionHook
	prevLoad := subagent.LoadSessionHook
	prevTurn := subagent.RunAgentTurnHook
	prevScope := subagent.GetCurrentTeamRunMemberHook
	subagent.GetCurrentTeamRunMemberHook = nil
	sessions := map[string]string{}
	subagent.SaveSubagentSessionHook = func(parentSessionID, subagentType string, history []core.ChatHistoryItem, delegationDepth int) *subagent.SessionSnapshot {
		h.mu.Lock()
		h.seq++
		id := "child-" + itoaInt(h.seq)
		sessions[id] = parentSessionID
		h.mu.Unlock()
		return &subagent.SessionSnapshot{SessionID: id, ParentSessionID: parentSessionID, SubagentType: subagentType, History: history}
	}
	subagent.UpdateSubagentSessionHook = func(sessionID string, patch subagent.SubagentSessionPatch) *subagent.SessionSnapshot {
		h.mu.Lock()
		h.events++
		parent := sessions[sessionID]
		h.mu.Unlock()
		return &subagent.SessionSnapshot{
			SessionID:       sessionID,
			ParentSessionID: parent,
			History:         patch.History,
			Usage: &core.SessionUsage{
				Usage:     core.Usage{PromptTokens: 100, CompletionTokens: 10, PromptTokensDetails: &core.PromptTokensDetail{}},
				TotalCost: 0.5,
			},
		}
	}
	subagent.LoadSessionHook = func(sessionID string) *subagent.SessionSnapshot {
		h.mu.Lock()
		defer h.mu.Unlock()
		parent, ok := sessions[sessionID]
		if !ok {
			return nil
		}
		return &subagent.SessionSnapshot{SessionID: sessionID, ParentSessionID: parent}
	}
	t.Cleanup(func() {
		subagent.SaveSubagentSessionHook = prevSave
		subagent.UpdateSubagentSessionHook = prevUpdate
		subagent.LoadSessionHook = prevLoad
		subagent.RunAgentTurnHook = prevTurn
		subagent.GetCurrentTeamRunMemberHook = prevScope
		subagent.ResetSubagentLimiter(8)
		subagent.ResetSessionSubagentBudgets()
		subagent.ResetPowerPolicyRuntime()
		subagent.PublishAgentEvent = func(map[string]any) {}
	})
	subagent.PublishAgentEvent = func(map[string]any) {}
	return h
}

func ecAnswerTurn(request subagent.AgentTurnRequest, content string) {
	request.ChatHistory.AddAssistantMessage(content, nil, nil, "")
}

func TestExecuteSubAgentGlobalConcurrencyAndUsage(t *testing.T) {
	t.Run("holds one global slot for the outermost run and reports usage", func(t *testing.T) {
		installECSessionHooks(t)
		subagent.ResetSessionSubagentBudgets()
		subagent.ResetSubagentLimiter(1)
		var activeDuringRun int32 = -1
		subagent.RunAgentTurnHook = func(ctx context.Context, request subagent.AgentTurnRequest) error {
			atomic.StoreInt32(&activeDuringRun, int32(subagent.GetActiveSubagentCount()))
			ecAnswerTurn(request, "done")
			return nil
		}
		result := subagent.ExecuteSubAgent(context.Background(), subagent.SubAgentExecutionOptions{
			Agent:           ecAgent(),
			Prompt:          "outer task",
			ParentSessionID: "parent",
			ParentContext:   ecParentContext(),
			AbortContext:    context.Background(),
		})
		if result == nil || !result.Success {
			t.Fatalf("result = %+v", result)
		}
		if atomic.LoadInt32(&activeDuringRun) != 1 {
			t.Fatalf("activeDuringRun = %d", activeDuringRun)
		}
		if subagent.GetActiveSubagentCount() != 0 {
			t.Fatalf("active = %d", subagent.GetActiveSubagentCount())
		}
		if result.Usage == nil || result.Usage.PromptTokens != 100 || result.Usage.CompletionTokens != 10 || result.Usage.CostUsd != 0.5 || result.Usage.SessionID != "child-1" {
			t.Fatalf("usage = %+v", result.Usage)
		}
		budget := subagent.GetSessionSubagentBudget("parent")
		if budget == nil || budget.CostUsd-0.5 > 1e-6 || budget.CostUsd-0.5 < -1e-6 || budget.Tokens != 110 {
			t.Fatalf("budget = %+v", budget)
		}
	})

	t.Run("lets a nested dispatch run while the lead holds the only slot", func(t *testing.T) {
		installECSessionHooks(t)
		subagent.ResetSessionSubagentBudgets()
		subagent.ResetSubagentLimiter(1)
		subagent.RunAgentTurnHook = func(ctx context.Context, request subagent.AgentTurnRequest) error {
			history := request.ChatHistory.GetHistory()
			prompt := ""
			if len(history) > 0 {
				prompt, _ = history[0].Message.Content.(string)
			}
			if strings.Contains(prompt, "outer task") {
				// 领队运行内部派发：没有显式父上下文，环境派发作用域把它标为
				// 嵌套。全局上限为 1 时，如果成员还要排全局槽就会死锁。
				// 这里给内层派发加超时护栏，死锁时报告失败而不是挂起整个套件。
				innerCh := make(chan *subagent.SubAgentResult, 1)
				go func() {
					innerCh <- subagent.ExecuteSubAgent(ctx, subagent.SubAgentExecutionOptions{
						Agent:           ecAgent(),
						Prompt:          "inner task",
						ParentSessionID: "parent",
						AbortContext:    context.Background(),
					})
				}()
				select {
				case inner := <-innerCh:
					if inner == nil || !inner.Success {
						t.Errorf("inner = %+v", inner)
					}
					if subagent.GetActiveSubagentCount() != 1 {
						t.Errorf("active during inner = %d", subagent.GetActiveSubagentCount())
					}
				case <-time.After(2 * time.Second):
					t.Fatalf("nested dispatch blocked on the global slot while the lead holds it (deadlock)")
				}
				ecAnswerTurn(request, "outer done")
				return nil
			}
			ecAnswerTurn(request, "inner done")
			return nil
		}
		maxDepth := 2
		result := subagent.ExecuteSubAgent(context.Background(), subagent.SubAgentExecutionOptions{
			Agent:              ecAgent(),
			Prompt:             "outer task",
			ParentSessionID:    "parent",
			ParentContext:      ecParentContext(),
			MaxDelegationDepth: &maxDepth,
			AbortContext:       context.Background(),
		})
		if result == nil || !result.Success || result.Response != "outer done" {
			t.Fatalf("result = %+v", result)
		}
		if subagent.GetActiveSubagentCount() != 0 {
			t.Fatalf("active = %d", subagent.GetActiveSubagentCount())
		}
		budget := subagent.GetSessionSubagentBudget("parent")
		if budget == nil || budget.CostUsd-1 > 1e-6 || budget.CostUsd-1 < -1e-6 || budget.Tokens != 220 {
			t.Fatalf("budget = %+v", budget)
		}
	})

	t.Run("applies the low-battery cap to dispatches at executor entry", func(t *testing.T) {
		installECSessionHooks(t)
		percent := 20.0
		charging := false
		plugged := false
		subagent.ConfigurePowerPolicyRuntime(&subagent.PowerPolicyRuntimeDeps{
			GetPowerState: func() (util.PowerState, error) {
				return util.PowerState{Percent: &percent, Charging: &charging, Plugged: &plugged, Source: "battery"}, nil
			},
			Now:  func() int64 { return 0 },
			Warn: func(string) {},
		})
		var subagentLimitDuringRun, memberLimitDuringRun int32 = -1, -1
		subagent.RunAgentTurnHook = func(ctx context.Context, request subagent.AgentTurnRequest) error {
			atomic.StoreInt32(&subagentLimitDuringRun, int32(subagent.GetSubagentConcurrencyLimit()))
			atomic.StoreInt32(&memberLimitDuringRun, int32(subagent.GetTeamMemberConcurrencyLimit()))
			ecAnswerTurn(request, "done")
			return nil
		}
		result := subagent.ExecuteSubAgent(context.Background(), subagent.SubAgentExecutionOptions{
			Agent:           ecAgent(),
			Prompt:          "low battery task",
			ParentSessionID: "parent",
			ParentContext:   ecParentContext(),
			AbortContext:    context.Background(),
		})
		if result == nil || !result.Success {
			t.Fatalf("result = %+v", result)
		}
		if atomic.LoadInt32(&subagentLimitDuringRun) != 2 || atomic.LoadInt32(&memberLimitDuringRun) != 2 {
			t.Fatalf("limits = %d/%d", subagentLimitDuringRun, memberLimitDuringRun)
		}
	})

	t.Run("settles as cancelled when aborted while queued for a slot", func(t *testing.T) {
		installECSessionHooks(t)
		subagent.ResetSubagentLimiter(1)
		if err := subagent.AcquireSubagentSlot(context.Background()); err != nil {
			t.Fatal(err)
		}
		ran := false
		subagent.RunAgentTurnHook = func(ctx context.Context, request subagent.AgentTurnRequest) error {
			ran = true
			ecAnswerTurn(request, "never runs")
			return nil
		}
		abortCtx, cancel := context.WithCancel(context.Background())
		done := make(chan *subagent.SubAgentResult, 1)
		go func() {
			done <- subagent.ExecuteSubAgent(context.Background(), subagent.SubAgentExecutionOptions{
				Agent:           ecAgent(),
				Prompt:          "queued task",
				ParentSessionID: "parent",
				ParentContext:   ecParentContext(),
				AbortContext:    abortCtx,
			})
		}()
		time.Sleep(10 * time.Millisecond)
		cancel()
		var result *subagent.SubAgentResult
		select {
		case result = <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("executeSubAgent did not settle")
		}
		if result.Success || !strings.Contains(strings.ToLower(result.Error), "cancelled by the user") {
			t.Fatalf("result = %+v", result)
		}
		if ran {
			t.Fatal("turn ran for queued cancelled dispatch")
		}
		subagent.ReleaseSubagentSlot()
		if subagent.GetActiveSubagentCount() != 0 {
			t.Fatalf("active = %d", subagent.GetActiveSubagentCount())
		}
	})
}
