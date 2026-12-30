// 文件用途：子代理控制工具：TaskOutput（读运行报告/列出运行）、TaskStop（停止子运行）、
// SendMessage（给子会话发短消息、向父级求输入、向团队共享简报）。
//
// 来源：core/tools/subagentControls.ts
package tools

import (
	"encoding/json"
	"fmt"
	"strings"
)

// SubagentRun 是一次已派发的子代理运行记录。
type SubagentRun struct {
	RunID              string
	SessionID          string
	ParentSessionID    string
	AgentType          string
	Status             string
	TeamRunID          string
	Result             *SubagentRunResult
	Agent              *ModelAgentState
	ParentContext      any
	MaxDelegationDepth int
}

// DispatchScope 是当前派发作用域（运行时、上下文与父会话）。
type DispatchScope struct {
	Runtime       *SubagentRun
	Context       any
	SessionID     string
	ParentSession string
	ParentContext any
	MaxDepth      int
	RequesterID   string
}

// ChildSession 是恢复子会话需要的会话元数据。
type ChildSession struct {
	SubagentType    string
	HasSubagentType bool
	ParentSessionID string
}

// ShareTeamBriefInput 是共享团队简报的入参。
type ShareTeamBriefInput struct {
	TeamRunID string
	From      string
	To        string
	Type      string
	Content   string
	Sender    *SubagentRun
}

// 以下是 core/subagent、core/session、core/team 未落盘模块的注入点。
// shortcut: batch 15 的 core/subagent/*、core/team/intercom 与 batch 14 的 core/session
// 尚未落盘；落盘后接入 listSubagentRuns / stopSubagentRun / currentDispatchScope 等。
var (
	ListSubagentRunsHook          func(parentSessionID string) []SubagentRun
	StopSubagentRunHook           func(runID, parentSessionID string) bool
	CurrentDispatchScopeHook      func() *DispatchScope
	RequestParentInputHook        func(runtime *SubagentRun, message string)
	ReadSubagentTranscriptHook    func(sessionID, parentSessionID string) any
	LoadSessionByIDHook           func(sessionID string) *ChildSession
	CanControlSubagentSessionHook func(child *ChildSession, parent string, scope *DispatchScope) bool
	ShareTeamBriefHook            func(input ShareTeamBriefInput) *TeamBrief
)

func parentSessionID() (string, error) {
	id := currentEngineSessionIDForRun()
	if id == "" {
		return "", fmt.Errorf("%s", toolText("tools.noActiveParentSession", "No active parent session.", nil))
	}
	return id, nil
}

func runMatches(run *SubagentRun, runID, sessionID string) bool {
	if run == nil {
		return false
	}
	if runID != "" && run.RunID == runID {
		return true
	}
	return sessionID != "" && run.SessionID == sessionID
}

func findRun(parent, runID, sessionID string, requester *SubagentRun) *SubagentRun {
	if ListSubagentRunsHook == nil {
		return nil
	}
	var direct *SubagentRun
	parentRuns := ListSubagentRunsHook(parent)
	for i := range parentRuns {
		run := &parentRuns[i]
		if runMatches(run, runID, sessionID) {
			direct = run
			break
		}
	}
	if direct != nil || requester == nil {
		return direct
	}
	runs := ListSubagentRunsHook(requester.ParentSessionID)
	for i := range runs {
		run := &runs[i]
		if run.RunID != requester.RunID && run.TeamRunID != "" && run.TeamRunID == requester.TeamRunID && runMatches(run, runID, sessionID) {
			return run
		}
	}
	return nil
}

func jsonStringPretty(value any) string {
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return "null"
	}
	return string(encoded)
}

// TASK_OUTPUT_TOOL_META 是 TaskOutput 工具元信息。
var TASK_OUTPUT_TOOL_META = &Tool{
	Name:          "TaskOutput",
	DisplayName:   "Task Output",
	Description:   "Read one delegated run's status and final report, or list the parent session's live and persisted child runs.",
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySelf,
	Parameters: ToolParametersSchema{
		Type: "object",
		Properties: map[string]ParameterSchema{
			"run_id":             {Type: "string", Description: "Run id returned by Subagent."},
			"session_id":         {Type: "string", Description: "Child session id."},
			"include_transcript": {Type: "boolean", Description: "Include the child transcript's text messages."},
		},
	},
	Run: func(args map[string]any, context *ToolRunContext) (ToolRunResult, error) {
		return "", nil
	},
}

// TASK_STOP_TOOL_META 是 TaskStop 工具元信息。
var TASK_STOP_TOOL_META = &Tool{
	Name:          "TaskStop",
	DisplayName:   "Task Stop",
	Description:   "Stop a running delegated child without stopping the parent turn.",
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySelf,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"run_id"},
		Properties: map[string]ParameterSchema{
			"run_id": {Type: "string", Description: "Run id returned by Subagent."},
		},
	},
	Run: func(args map[string]any, context *ToolRunContext) (ToolRunResult, error) {
		return "", nil
	},
}

// SEND_MESSAGE_TOOL_META 是 SendMessage 工具元信息。
var SEND_MESSAGE_TOOL_META = &Tool{
	Name:          "SendMessage",
	DisplayName:   "Send Message",
	Description:   "Send a short steer to a child session, ask the parent for input, or share a brief with the active team. Child-to-parent messages pause the child until the parent replies.",
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySelf,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"message"},
		Properties: map[string]ParameterSchema{
			"run_id":      {Type: "string", Description: "Target run id."},
			"session_id":  {Type: "string", Description: "Target child session id."},
			"team_run_id": {Type: "string", Description: "Target team run id."},
			"recipient": {
				Type:        "string",
				Description: "Use parent for a child help request, team for a broadcast, or a member name for a direct brief.",
			},
			"type": {
				Type:        "string",
				Enum:        []string{"task", "question", "sync", "verdict"},
				Description: "Kind of team brief; defaults to sync.",
			},
			"message": {Type: "string", Description: "Short message or brief."},
		},
	},
	Run: func(args map[string]any, context *ToolRunContext) (ToolRunResult, error) {
		return "", nil
	},
}

// taskOutputTool 构造 TaskOutput 工具。
func taskOutputTool() *Tool {
	tool := *TASK_OUTPUT_TOOL_META
	tool.Interruptible = ToolInterruptibilitySelf
	tool.Run = func(args map[string]any, context *ToolRunContext) (ToolRunResult, error) {
		parent, err := parentSessionID()
		if err != nil {
			return nil, err
		}
		runID, _ := args["run_id"].(string)
		sessionID, _ := args["session_id"].(string)
		selected := findRun(parent, runID, sessionID, nil)
		if selected == nil && runID == "" && sessionID == "" {
			live := []SubagentRun{}
			if ListSubagentRunsHook != nil {
				live = ListSubagentRunsHook(parent)
			}
			if len(live) == 0 {
				return "No delegated runs for this session.", nil
			}
			lines := make([]string, len(live))
			for i, run := range live {
				lines[i] = fmt.Sprintf("%s\t%s\t%s\t%s", run.RunID, run.SessionID, run.AgentType, run.Status)
			}
			return strings.Join(lines, "\n"), nil
		}
		if selected == nil {
			var transcript any
			if sessionID != "" && ReadSubagentTranscriptHook != nil {
				transcript = ReadSubagentTranscriptHook(sessionID, parent)
			}
			if transcript == nil {
				target := runID
				if target == "" {
					target = sessionID
				}
				return fmt.Sprintf("Delegated run not found or not owned by this session: %s", target), nil
			}
			return jsonStringPretty(transcript), nil
		}
		result := selected.Result
		lines := []string{
			"run_id: " + selected.RunID,
			"session_id: " + selected.SessionID,
			"agent: " + selected.AgentType,
			"status: " + selected.Status,
		}
		if result != nil && result.Response != "" {
			lines = append(lines, "report:\n"+result.Response)
		}
		if result != nil && result.Error != "" {
			lines = append(lines, "error: "+result.Error)
		}
		if include, ok := args["include_transcript"].(bool); ok && include {
			var transcript any
			if ReadSubagentTranscriptHook != nil {
				transcript = ReadSubagentTranscriptHook(selected.SessionID, parent)
			}
			messages := any([]any{})
			if value, ok := transcript.(map[string]any); ok {
				if raw, exists := value["messages"]; exists {
					messages = raw
				}
			}
			lines = append(lines, "transcript:\n"+jsonStringPretty(messages))
		}
		return strings.Join(lines, "\n"), nil
	}
	return &tool
}

// taskStopTool 构造 TaskStop 工具。
func taskStopTool() *Tool {
	tool := *TASK_STOP_TOOL_META
	tool.Interruptible = ToolInterruptibilitySelf
	tool.Run = func(args map[string]any, context *ToolRunContext) (ToolRunResult, error) {
		runID, _ := args["run_id"].(string)
		if runID == "" {
			return "TaskStop needs a run_id.", nil
		}
		parent, err := parentSessionID()
		if err != nil {
			return nil, err
		}
		if StopSubagentRunHook != nil && StopSubagentRunHook(runID, parent) {
			return fmt.Sprintf("Stopped delegated run %s.", runID), nil
		}
		return fmt.Sprintf("Delegated run %s is not running.", runID), nil
	}
	return &tool
}

func resumeChild(sessionID, message string, known *SubagentRun) string {
	parent, err := parentSessionID()
	if err != nil {
		return err.Error()
	}
	var ambient *DispatchScope
	if CurrentDispatchScopeHook != nil {
		ambient = CurrentDispatchScopeHook()
	}
	var child *ChildSession
	if LoadSessionByIDHook != nil {
		child = LoadSessionByIDHook(sessionID)
	}
	if child == nil || !child.HasSubagentType || child.SubagentType == "" {
		return fmt.Sprintf("Child session not found: %s", sessionID)
	}
	canControl := true
	if CanControlSubagentSessionHook != nil {
		canControl = CanControlSubagentSessionHook(child, parent, ambient)
	}
	if !canControl {
		return fmt.Sprintf("Child session not found or not owned by this session: %s", sessionID)
	}
	var agent *ModelAgentState
	if known != nil {
		agent = known.Agent
	}
	if agent == nil {
		agent = ResolveAgentState(child.SubagentType)
	}
	if agent == nil {
		return fmt.Sprintf("Could not resolve agent for child session %s.", sessionID)
	}
	parentSession := child.ParentSessionID
	if known != nil && known.ParentSessionID != "" {
		parentSession = known.ParentSessionID
	}
	if ResumeSubagentRunHook == nil {
		return fmt.Sprintf("Could not resume child session %s.", sessionID)
	}
	resumed := ResumeSubagentRunHook(sessionID, message, agent, parentSession, "", SubagentRuntimeConfig{})
	if resumed != nil {
		return fmt.Sprintf("Message sent to %s (run %s, status %s).", sessionID, resumed.RunID, resumed.Status)
	}
	return fmt.Sprintf("Could not resume child session %s.", sessionID)
}

func shareBrief(input ShareTeamBriefInput) string {
	if ShareTeamBriefHook == nil {
		return "Team run is not active or the brief is empty."
	}
	brief := ShareTeamBriefHook(input)
	if brief == nil {
		return "Team run is not active or the brief is empty."
	}
	recipients := []SubagentRun{}
	if ListSubagentRunsHook != nil && input.Sender != nil {
		for _, run := range ListSubagentRunsHook(input.Sender.ParentSessionID) {
			if run.TeamRunID == input.TeamRunID && run.RunID != input.Sender.RunID &&
				(input.To == "team" || run.AgentType == input.To) {
				recipients = append(recipients, run)
			}
		}
	}
	for i := range recipients {
		run := recipients[i]
		resumeChild(run.SessionID, fmt.Sprintf("Team brief from %s:\n%s", brief.From, brief.Content), &run)
	}
	return fmt.Sprintf("Brief shared with %s.", input.To)
}

// sendMessageTool 构造 SendMessage 工具。
func sendMessageTool() *Tool {
	tool := *SEND_MESSAGE_TOOL_META
	tool.Interruptible = ToolInterruptibilitySelf
	tool.Run = func(args map[string]any, context *ToolRunContext) (ToolRunResult, error) {
		message := ""
		if raw, ok := args["message"].(string); ok {
			message = strings.TrimSpace(raw)
		}
		if message == "" {
			return "SendMessage needs a message.", nil
		}
		var runtime *SubagentRun
		var scope *DispatchScope
		if CurrentDispatchScopeHook != nil {
			scope = CurrentDispatchScopeHook()
			if scope != nil {
				runtime = scope.Runtime
			}
		}
		recipient := ""
		if raw, ok := args["recipient"].(string); ok {
			recipient = strings.TrimSpace(raw)
		}
		if runtime != nil && recipient == "parent" {
			if RequestParentInputHook != nil {
				RequestParentInputHook(runtime, message)
			}
			return "Waiting for parent input. The parent can reply with SendMessage.", nil
		}

		parent, err := parentSessionID()
		if err != nil {
			return nil, err
		}
		runID, _ := args["run_id"].(string)
		sessionID, _ := args["session_id"].(string)
		hasDirectTarget := runID != "" || sessionID != ""
		var target *SubagentRun
		if hasDirectTarget {
			target = findRun(parent, runID, sessionID, runtime)
		}
		if hasDirectTarget {
			if target == nil && sessionID == "" {
				return fmt.Sprintf("Delegated run not found or not owned by this session: %s", runID), nil
			}
			targetSession := sessionID
			if target != nil {
				targetSession = target.SessionID
			}
			return resumeChild(targetSession, message, target), nil
		}

		teamRunID, _ := args["team_run_id"].(string)
		if teamRunID == "" && runtime != nil {
			teamRunID = runtime.TeamRunID
		}
		briefType, _ := args["type"].(string)
		if briefType == "" {
			briefType = "sync"
		}
		if teamRunID != "" && (recipient == "team" || recipient == "") {
			from := "parent"
			if runtime != nil && runtime.AgentType != "" {
				from = runtime.AgentType
			}
			return shareBrief(ShareTeamBriefInput{
				TeamRunID: teamRunID,
				From:      from,
				To:        "team",
				Type:      briefType,
				Content:   message,
				Sender:    runtime,
			}), nil
		}
		if runtime != nil && teamRunID != "" && recipient != "" {
			return shareBrief(ShareTeamBriefInput{
				TeamRunID: teamRunID,
				From:      runtime.AgentType,
				To:        recipient,
				Type:      briefType,
				Content:   message,
				Sender:    runtime,
			}), nil
		}
		return "SendMessage needs a child session or a team recipient.", nil
	}
	return &tool
}

// TaskOutputTool / TaskStopTool / SendMessageTool 是三个控制工具实例。
var (
	TaskOutputTool  = taskOutputTool()
	TaskStopTool    = taskStopTool()
	SendMessageTool = sendMessageTool()
)
