// Peer 工具：主代理按需发起的并行同模型探索，多个副本只回结论并写入共享面板，由 lead 综合。
// 来源：core/tools/peer.ts
package tools

import (
	"context"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// peerDeniedTools 是副本禁止持有的工具（在 no-writes 限制之上）。
var peerDeniedTools = []string{
	"Peer", "Subagent",
	// Bash 可写文件（echo x > f），Workflow 可派发写文件的代理，都不允许只读副本使用。
	"Bash", "Workflow", "SummonTeam", "AssignTeamModel", "ListSubagents",
	"TaskOutput", "TaskStop", "SendMessage", "AskQuestion", "Exit", "Delete",
	"NotebookEdit", "Browser", "Todo", "EnterPlanMode", "ExitPlanMode",
}

const peerSystemMessage = `You are a peer replica: one of several copies of the same model exploring one question in parallel from different angles, coordinated through a shared board that carries conclusions only.

Explore with evidence. Read the workspace, search, and run read-only checks where they settle a claim; you cannot modify files and must not try. Your tool output stays in this session - the other replicas and the lead see only the conclusion you return, so put the finding, its evidence (file:line or the command and what it printed), and what remains unknown into that conclusion. Never invent a path, a line or a result you did not observe. If another replica's board conclusion is wrong, say which claim and what evidence contradicts it; agreement without evidence is worth nothing.`

const leadSystemMessage = `You are the lead for a peer exploration: several replicas of the same model explored one question from different angles and posted conclusions to a shared board. You synthesize; you do not re-explore from scratch and you cannot modify files.

Weigh evidence, not votes. Where replicas agree on evidenced claims, state the consensus. Where they disagree, say which side the reported evidence favors and why. Name what none of them verified. Attribute claims to peer-1, peer-2 and so on. The main agent acts on your synthesis, so end with a concrete recommendation and the unknowns that could overturn it.`

// -----------------------------------------------------------------------------
// core/peer 引擎与 core/subagent 执行器（batch 14/15）尚未落盘的最小契约与注入点。
// shortcut: 对应包落盘后改为直接调用其实现并删除这些本地类型。
// -----------------------------------------------------------------------------

// PeerRequestInput 是归一化前的请求参数。
type PeerRequestInput struct {
	Task               string
	Angles             []string
	Replicas           any
	Rounds             any
	MaxStepsPerReplica any
	MaxTotalCalls      any
}

// PeerRequest 是归一化后的请求。
type PeerRequest struct {
	Replicas     int
	Rounds       int
	PlannedCalls int
}

// NormalizedPeerRequest 是归一化结果。
type NormalizedPeerRequest struct {
	Ok      bool
	Request PeerRequest
	Error   string
}

// PeerReplicaCall 是一次副本（或 lead）调用。
type PeerReplicaCall struct {
	Role     string
	Replica  int
	Prompt   string
	MaxSteps int
	Signal   context.Context
}

// PeerReplicaResult 是副本调用结果。
type PeerReplicaResult struct {
	Success  bool
	Response string
	Error    string
}

// PeerRunOptions 是探索运行参数。
type PeerRunOptions struct {
	Request    PeerRequest
	Runner     func(PeerReplicaCall) PeerReplicaResult
	Signal     context.Context
	OnProgress func(line string)
}

// PeerResult 是探索结果。
type PeerResult struct {
	Summary string
	Raw     any
}

// SubagentExecuteOptions 是副本执行器入参。
type SubagentExecuteOptions struct {
	Agent           engine.ModelState
	Prompt          string
	ParentSessionID string
	AbortContext    context.Context
	MaxTurns        int
	Restriction     string
	DeniedTools     []string
}

// SubagentExecuteResult 是副本执行器结果。
type SubagentExecuteResult struct {
	Success  bool
	Response string
	Error    string
}

var (
	peerNormalizeRequestHook func(raw PeerRequestInput) NormalizedPeerRequest
	peerRunExplorationHook   func(options PeerRunOptions) PeerResult
	peerFormatResultHook     func(result PeerResult) string
	peerExecuteSubAgentHook  func(options SubagentExecuteOptions) (SubagentExecuteResult, error)
)

// SetPeerHooks 供 core/peer 与 core/subagent 落盘后注入实现（测试也可替换）。
func SetPeerHooks(
	normalize func(PeerRequestInput) NormalizedPeerRequest,
	run func(PeerRunOptions) PeerResult,
	format func(PeerResult) string,
	executeSubAgent func(SubagentExecuteOptions) (SubagentExecuteResult, error),
) {
	if normalize != nil {
		peerNormalizeRequestHook = normalize
	}
	if run != nil {
		peerRunExplorationHook = run
	}
	if format != nil {
		peerFormatResultHook = format
	}
	if executeSubAgent != nil {
		peerExecuteSubAgentHook = executeSubAgent
	}
}

// PeerAgentState 给副本构造与主会话同模型的 agent 状态。
// 副本是会话自己的模型换一个 peer 名，因此不查子代理模型、角色或覆盖配置。
func PeerAgentState(modelState engine.ModelState, name, systemMessage string) *engine.ModelState {
	inheritFrom := modelState.Model
	if inheritFrom == nil {
		return nil
	}
	model := *inheritFrom
	model.Name = name
	// shortcut: Go 的 utils.ModelConfig 尚未承载 roles/chatOptions.baseSystemMessage；
	// 同模型属性通过复制模型名表达，副本系统提示由 peer 引擎侧使用。
	return &engine.ModelState{
		LlmAPI:    modelState.LlmAPI,
		Model:     &model,
		Assistant: modelState.Assistant,
	}
}

func normalizePeerRequestFallback(raw PeerRequestInput) NormalizedPeerRequest {
	return NormalizedPeerRequest{Ok: false, Error: "peer engine is not available in this build"}
}

// PeerTool 构建 Peer 工具。
func PeerTool() Tool {
	var modelState engine.ModelState
	func() {
		defer func() { recover() }()
		services := engine.GetEngineServices(context.Background())
		if services.Model != nil {
			modelState = services.Model.GetState()
		}
	}()

	tool := PEER_TOOL_META
	tool.Interruptible = ToolInterruptibilitySelf

	normalize := func(args map[string]any) NormalizedPeerRequest {
		input := PeerRequestInput{Task: ""}
		if task, ok := args["task"].(string); ok {
			input.Task = task
		}
		if rawAngles, ok := args["angles"].([]any); ok {
			for _, item := range rawAngles {
				if s, ok := item.(string); ok {
					input.Angles = append(input.Angles, s)
				}
			}
		}
		input.Replicas = args["replicas"]
		input.Rounds = args["rounds"]
		input.MaxStepsPerReplica = args["max_steps_per_replica"]
		input.MaxTotalCalls = args["max_total_calls"]
		if peerNormalizeRequestHook != nil {
			return peerNormalizeRequestHook(input)
		}
		return normalizePeerRequestFallback(input)
	}

	tool.Preprocess = func(args map[string]any) (PreprocessToolCallResult, error) {
		normalized := normalize(args)
		content := "Peer exploration refused: " + normalized.Error
		if normalized.Ok {
			content = fmt.Sprintf("Peer exploration: %d replicas x %d rounds + lead (%d calls)",
				normalized.Request.Replicas, normalized.Request.Rounds, normalized.Request.PlannedCalls)
		}
		return PreprocessToolCallResult{
			Args:    args,
			Preview: []ToolCallPreview{{Type: "text", Content: content}},
		}, nil
	}

	tool.Run = func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		ctx := ctxSignal(runCtx)
		normalized := normalize(args)
		if !normalized.Ok {
			return "Peer exploration not run. " + normalized.Error, nil
		}
		request := normalized.Request

		services, _ := engine.TryEngineServices(ctx)
		parentSessionID := ""
		if services != nil && services.ChatHistory != nil {
			parentSessionID = services.ChatHistory.GetSessionID()
		}
		if parentSessionID == "" {
			return "Peer exploration not run. " + i18n.T("tools.noActiveSession", nil), nil
		}
		if modelState.Model == nil {
			return "Peer exploration not run. No session model is configured for the replicas to copy.", nil
		}

		progress := []string{}
		runner := func(call PeerReplicaCall) PeerReplicaResult {
			roleName := fmt.Sprintf("peer-%d", call.Replica+1)
			systemMessage := peerSystemMessage
			if call.Role == "lead" {
				roleName = "peer-lead"
				systemMessage = leadSystemMessage
			}
			agent := PeerAgentState(modelState, roleName, systemMessage)
			if agent == nil {
				return PeerReplicaResult{Success: false, Error: "session model unavailable"}
			}
			callCtx := call.Signal
			if callCtx == nil {
				callCtx = context.Background()
			}
			childCtx, cancel := context.WithCancel(callCtx)
			defer cancel()
			if peerExecuteSubAgentHook == nil {
				return PeerReplicaResult{Success: false, Error: "subagent executor unavailable"}
			}
			result, err := peerExecuteSubAgentHook(SubagentExecuteOptions{
				Agent:           *agent,
				Prompt:          call.Prompt,
				ParentSessionID: parentSessionID,
				AbortContext:    childCtx,
				MaxTurns:        call.MaxSteps,
				Restriction:     "no-writes",
				DeniedTools:     peerDeniedTools,
			})
			if err != nil {
				return PeerReplicaResult{Success: false, Error: err.Error()}
			}
			return PeerReplicaResult{Success: result.Success, Response: result.Response, Error: result.Error}
		}

		runOptions := PeerRunOptions{
			Request: request,
			Runner:  runner,
			Signal:  ctx,
			OnProgress: func(line string) {
				progress = append(progress, line)
				if runCtx != nil && runCtx.ToolCallID != "" && services != nil && services.ChatHistory != nil {
					func() {
						defer func() { recover() }()
						services.ChatHistory.AddToolResult(runCtx.ToolCallID, joinWithNewline(progress), "calling")
					}()
				}
			},
		}
		var result PeerResult
		if peerRunExplorationHook != nil {
			result = peerRunExplorationHook(runOptions)
		} else {
			return "Peer exploration not run. peer engine is not available in this build", nil
		}
		if peerFormatResultHook != nil {
			return peerFormatResultHook(result), nil
		}
		return result.Summary, nil
	}
	return tool
}

func joinWithNewline(lines []string) string {
	out := ""
	for i, line := range lines {
		if i > 0 {
			out += "\n"
		}
		out += line
	}
	return out
}
