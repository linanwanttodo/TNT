// 文件用途：Peer 工具测试：委派门槛、同模型副本调度、超预算拒绝、失败摘要上报与父轮次取消传播。
//
// 来源：extensions/cli/src/tools/peer.test.ts
package tools_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/peer"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

type t247ModelPort struct {
	state engine.ModelState
}

func (m t247ModelPort) GetState() engine.ModelState { return m.state }

type t247ChatHistory struct {
	sessionID string
	mu        sync.Mutex
	added     []string
}

func (h *t247ChatHistory) IsReady() bool                      { return true }
func (h *t247ChatHistory) GetHistory() []core.ChatHistoryItem { return nil }
func (h *t247ChatHistory) GetHistoryForLLM(*int) []core.ChatHistoryItem {
	return nil
}
func (h *t247ChatHistory) AddUserMessage(content core.MessageContent, contextItems ...any) core.ChatHistoryItem {
	return core.ChatHistoryItem{}
}
func (h *t247ChatHistory) AddAssistantMessage(content string, toolCalls any, usage any, reasoning string) core.ChatHistoryItem {
	return core.ChatHistoryItem{}
}
func (h *t247ChatHistory) AddToolResult(toolCallID string, result string, status string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.added = append(h.added, toolCallID)
}
func (h *t247ChatHistory) AddHistoryItem(item core.ChatHistoryItem) core.ChatHistoryItem {
	return item
}
func (h *t247ChatHistory) SetHistory([]core.ChatHistoryItem) {}
func (h *t247ChatHistory) UpdateToolStatus(string, string)   {}
func (h *t247ChatHistory) GetSessionID() string              { return h.sessionID }

func t247IntPtr(v int) *int { return &v }

func t247IntFromAny(value any) *int {
	switch v := value.(type) {
	case float64:
		i := int(v)
		return &i
	case int:
		return &v
	}
	return nil
}

var t247PeerHooksOnce sync.Once

var (
	t247LastPeerRequestMu sync.Mutex
	t247LastPeerRequest   peer.NormalizedPeerRequest
)

func t247WirePeerHooks() {
	t247PeerHooksOnce.Do(func() {
		tools.SetPeerHooks(
			func(raw tools.PeerRequestInput) tools.NormalizedPeerRequest {
				normalized, err := peer.NormalizePeerRequest(peer.PeerRequest{
					Task:               raw.Task,
					Angles:             raw.Angles,
					Replicas:           t247IntFromAny(raw.Replicas),
					Rounds:             t247IntFromAny(raw.Rounds),
					MaxStepsPerReplica: t247IntFromAny(raw.MaxStepsPerReplica),
					MaxTotalCalls:      t247IntFromAny(raw.MaxTotalCalls),
				})
				if err != nil {
					return tools.NormalizedPeerRequest{Ok: false, Error: err.Error()}
				}
				t247LastPeerRequestMu.Lock()
				t247LastPeerRequest = normalized
				t247LastPeerRequestMu.Unlock()
				return tools.NormalizedPeerRequest{
					Ok: true,
					Request: tools.PeerRequest{
						Replicas:     normalized.Replicas,
						Rounds:       normalized.Rounds,
						PlannedCalls: normalized.PlannedCalls,
					},
				}
			},
			func(options tools.PeerRunOptions) tools.PeerResult {
				t247LastPeerRequestMu.Lock()
				request := t247LastPeerRequest
				t247LastPeerRequestMu.Unlock()
				request.Replicas = options.Request.Replicas
				request.Rounds = options.Request.Rounds
				request.PlannedCalls = options.Request.PlannedCalls
				runOptions := peer.PeerRunOptions{
					Request: request,
					Runner: func(call peer.PeerReplicaCall) (peer.PeerReplicaOutcome, error) {
						result := options.Runner(tools.PeerReplicaCall{
							Role:     call.Role,
							Replica:  call.Replica,
							Prompt:   call.Prompt,
							MaxSteps: call.MaxSteps,
							Signal:   call.Ctx,
						})
						return peer.PeerReplicaOutcome{Success: result.Success, Response: result.Response, Error: result.Error}, nil
					},
					Signal:     options.Signal,
					OnProgress: options.OnProgress,
				}
				result := peer.RunPeerExploration(runOptions)
				return tools.PeerResult{Summary: peer.FormatPeerResult(result), Raw: result}
			},
			func(result tools.PeerResult) string {
				return result.Summary
			},
			func(options tools.SubagentExecuteOptions) (tools.SubagentExecuteResult, error) {
				t247PeerExecuteHookMu.Lock()
				hook := t247PeerExecuteHook
				t247PeerExecuteHookMu.Unlock()
				if hook == nil {
					return tools.SubagentExecuteResult{}, errors.New("no subagent executor in this test")
				}
				return hook(options)
			},
		)
	})
}

var (
	t247PeerExecuteHookMu sync.Mutex
	t247PeerExecuteHook   func(tools.SubagentExecuteOptions) (tools.SubagentExecuteResult, error)
)

func t247SetPeerExecute(t *testing.T, hook func(tools.SubagentExecuteOptions) (tools.SubagentExecuteResult, error)) {
	t.Helper()
	t247WirePeerHooks()
	t247PeerExecuteHookMu.Lock()
	t247PeerExecuteHook = hook
	t247PeerExecuteHookMu.Unlock()
	t.Cleanup(func() {
		t247PeerExecuteHookMu.Lock()
		t247PeerExecuteHook = nil
		t247PeerExecuteHookMu.Unlock()
	})
}

func t247PeerServices(history engine.ChatHistoryPort) *engine.EngineServices {
	sessionModel := &utils.ModelConfig{
		Name:     "work-model",
		Provider: "openai",
		Model:    "model-x",
	}
	return &engine.EngineServices{
		Model:       t247ModelPort{state: engine.ModelState{Model: sessionModel}},
		ChatHistory: history,
	}
}

func t247PeerBuildTool(t *testing.T, services *engine.EngineServices) tools.Tool {
	t.Helper()
	// PeerTool 在构造期从进程级默认服务读取会话模型，与 TS 的 serviceContainer 一致。
	engine.RegisterDefaultEngineServices(func() *engine.EngineServices { return services })
	t.Cleanup(engine.ResetDefaultEngineServices)
	return tools.PeerTool()
}

func t247PeerRun(t *testing.T, ctx context.Context, services *engine.EngineServices, tool tools.Tool, args map[string]any, toolCallID string) (string, error) {
	t.Helper()
	var result tools.ToolRunResult
	var runErr error
	engine.RunWithEngineServices(ctx, services, func(runCtx context.Context) {
		result, runErr = tool.Run(args, &tools.ToolRunContext{
			ToolCallID:            toolCallID,
			ParallelToolCallCount: 1,
			Signal:                runCtx,
		})
	})
	if runErr != nil {
		return "", runErr
	}
	return tools.ToolResultContent(result), nil
}

func TestT247PeerTool(t *testing.T) {
	t.Run("is offered with delegation and withheld at the depth limit", func(t *testing.T) {
		services := t247PeerServices(&t247ChatHistory{sessionID: "parent-session-id"})
		offered := engine.RunWithEngineServicesResult(context.Background(), services, func(ctx context.Context) []string {
			list, err := tools.GetAllAvailableTools(ctx, false, true)
			if err != nil {
				t.Fatalf("GetAllAvailableTools: %v", err)
			}
			names := []string{}
			for _, tool := range list {
				names = append(names, tool.Name)
			}
			return names
		})
		found := false
		for _, name := range offered {
			if name == "Peer" {
				found = true
			}
		}
		if !found {
			t.Fatalf("Peer should be offered with delegation: %v", offered)
		}
		withheld := engine.RunWithEngineServicesResult(context.Background(), services, func(ctx context.Context) []string {
			list, err := tools.GetAllAvailableTools(ctx, false, false)
			if err != nil {
				t.Fatalf("GetAllAvailableTools: %v", err)
			}
			names := []string{}
			for _, tool := range list {
				names = append(names, tool.Name)
			}
			return names
		})
		for _, name := range withheld {
			if name == "Peer" {
				t.Fatalf("Peer should be withheld without delegation: %v", withheld)
			}
		}
	})

	t.Run("runs same-model replicas through the subagent executor", func(t *testing.T) {
		services := t247PeerServices(&t247ChatHistory{sessionID: "parent-session-id"})
		var mu sync.Mutex
		names := []string{}
		seenOptions := []tools.SubagentExecuteOptions{}
		t247SetPeerExecute(t, func(options tools.SubagentExecuteOptions) (tools.SubagentExecuteResult, error) {
			mu.Lock()
			defer mu.Unlock()
			name := ""
			if options.Agent.Model != nil {
				name = options.Agent.Model.Name
			}
			names = append(names, name)
			seenOptions = append(seenOptions, options)
			if name == "peer-lead" {
				return tools.SubagentExecuteResult{Success: true, Response: "Lead synthesis text."}, nil
			}
			return tools.SubagentExecuteResult{Success: true, Response: name + " conclusion"}, nil
		})

		tool := t247PeerBuildTool(t, services)
		text, err := t247PeerRun(t, context.Background(), services, tool, map[string]any{"task": "Which queue design?", "replicas": float64(2), "rounds": float64(1)}, "call-1")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(text, "Peer exploration completed") || !strings.Contains(text, "Lead synthesis text.") {
			t.Fatalf("result = %q", text)
		}
		if len(names) != 3 {
			t.Fatalf("execute calls = %d, want 3", len(names))
		}
		for _, want := range []string{"peer-1", "peer-2", "peer-lead"} {
			found := false
			for _, name := range names {
				if name == want {
					found = true
				}
			}
			if !found {
				t.Fatalf("names = %v, missing %s", names, want)
			}
		}
		for _, options := range seenOptions {
			if options.Agent.Model == nil || options.Agent.Model.Model != "model-x" {
				t.Fatalf("replica model = %#v", options.Agent.Model)
			}
			if options.ParentSessionID != "parent-session-id" {
				t.Fatalf("parentSessionId = %q", options.ParentSessionID)
			}
			if options.Restriction != "no-writes" {
				t.Fatalf("restriction = %q", options.Restriction)
			}
			if options.MaxTurns != 40 {
				t.Fatalf("maxTurns = %d", options.MaxTurns)
			}
			for _, denied := range []string{"Peer", "Subagent", "Delete"} {
				found := false
				for _, name := range options.DeniedTools {
					if name == denied {
						found = true
					}
				}
				if !found {
					t.Fatalf("deniedTools = %v, missing %s", options.DeniedTools, denied)
				}
			}
		}
	})

	t.Run("refuses an over-budget plan without dispatching anything", func(t *testing.T) {
		services := t247PeerServices(&t247ChatHistory{sessionID: "parent-session-id"})
		called := 0
		t247SetPeerExecute(t, func(tools.SubagentExecuteOptions) (tools.SubagentExecuteResult, error) {
			called++
			return tools.SubagentExecuteResult{Success: true}, nil
		})
		tool := t247PeerBuildTool(t, services)
		text, err := t247PeerRun(t, context.Background(), services, tool, map[string]any{"task": "q", "replicas": float64(5), "rounds": float64(3), "max_total_calls": float64(4)}, "call-2")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(text, "not run") || !strings.Contains(text, "No calls were made") {
			t.Fatalf("result = %q", text)
		}
		if called != 0 {
			t.Fatalf("dispatched %d calls despite over-budget plan", called)
		}
	})

	t.Run("reports replica failure in the digest instead of hiding it", func(t *testing.T) {
		services := t247PeerServices(&t247ChatHistory{sessionID: "parent-session-id"})
		t247SetPeerExecute(t, func(options tools.SubagentExecuteOptions) (tools.SubagentExecuteResult, error) {
			name := ""
			if options.Agent.Model != nil {
				name = options.Agent.Model.Name
			}
			if name == "peer-2" {
				return tools.SubagentExecuteResult{Success: false, Response: "", Error: "provider down"}, nil
			}
			if name == "peer-lead" {
				return tools.SubagentExecuteResult{Success: true, Response: "synthesis"}, nil
			}
			return tools.SubagentExecuteResult{Success: true, Response: "conclusion"}, nil
		})
		tool := t247PeerBuildTool(t, services)
		text, err := t247PeerRun(t, context.Background(), services, tool, map[string]any{"task": "q", "replicas": float64(2), "rounds": float64(1)}, "call-3")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"Peer exploration partial", "peer-2 [failed", "provider down"} {
			if !strings.Contains(text, want) {
				t.Fatalf("result %q missing %q", text, want)
			}
		}
	})

	t.Run("fans the parent turn's abort out to replicas in flight", func(t *testing.T) {
		services := t247PeerServices(&t247ChatHistory{sessionID: "parent-session-id"})
		var mu sync.Mutex
		contexts := []context.Context{}
		t247SetPeerExecute(t, func(options tools.SubagentExecuteOptions) (tools.SubagentExecuteResult, error) {
			mu.Lock()
			contexts = append(contexts, options.AbortContext)
			mu.Unlock()
			if options.AbortContext != nil {
				<-options.AbortContext.Done()
			}
			return tools.SubagentExecuteResult{Success: false, Error: "cancelled"}, nil
		})
		tool := t247PeerBuildTool(t, services)
		controller, cancel := context.WithCancel(context.Background())
		running := make(chan string, 1)
		go func() {
			text, err := t247PeerRun(t, controller, services, tool, map[string]any{"task": "q", "replicas": float64(2), "rounds": float64(1)}, "call-4")
			if err != nil {
				running <- "error: " + err.Error()
				return
			}
			running <- text
		}()
		time.Sleep(20 * time.Millisecond)
		cancel()
		text := <-running
		if !strings.Contains(text, "Peer exploration cancelled") {
			t.Fatalf("result = %q", text)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(contexts) == 0 {
			t.Fatal("no replica context captured")
		}
		for _, ctx := range contexts {
			if ctx == nil || ctx.Err() == nil {
				t.Fatalf("replica context was not aborted")
			}
		}
	})
}
