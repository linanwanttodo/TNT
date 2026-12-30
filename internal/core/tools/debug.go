// 文件用途：Debug 工具：驱动调试适配器（DAP）——启动/附加、断点、单步、
// 以及暂停时查看栈帧、变量与表达式。
//
// 来源：core/tools/debug.ts
package tools

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/dap"
)

// DebugActions 是 Debug 工具支持的动作。
var DebugActions = []string{
	"launch", "attach", "set_breakpoints", "clear_breakpoints", "continue",
	"step_over", "step_in", "step_out", "pause", "stack_trace", "scopes",
	"variables", "evaluate", "threads", "output", "sessions", "disconnect",
}

// DebugApprovalActions 是总是提示确认的动作（允许工具本身也要再确认）。
var DebugApprovalActions = map[string]struct{}{
	"launch": {}, "attach": {}, "evaluate": {},
}

// DebugToolPolicy 对 launch/attach/evaluate 升级为 allowedWithPermission。
func DebugToolPolicy(base any, parsedArgs map[string]any) any {
	if base == "disabled" {
		return "disabled"
	}
	action, _ := parsedArgs["action"].(string)
	if _, needsApproval := DebugApprovalActions[action]; needsApproval {
		return "allowedWithPermission"
	}
	return base
}

const (
	debugDefaultTimeoutSeconds = 30
	debugMaxTimeoutSeconds     = 120
)

type debugCallContext struct {
	signal  context.Context
	timeout int
}

func debugTimeoutMs(raw any) int {
	seconds := float64(debugDefaultTimeoutSeconds)
	if number, ok := asFloat(raw); ok && !math.IsNaN(number) && !math.IsInf(number, 0) && number > 0 {
		if number > debugMaxTimeoutSeconds {
			number = debugMaxTimeoutSeconds
		}
		seconds = number
	}
	return int(math.Round(seconds * 1000))
}

func debugWorkspacePath(raw any, field string) (string, error) {
	text, ok := raw.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("Debug %s is required.", field)
	}
	resolved := resolveWithinWorkspace(text)
	if resolved == nil {
		return "", fmt.Errorf("Debug %s must be inside the workspace: %s", field, text)
	}
	return *resolved, nil
}

func debugOptionalWorkspacePath(raw any, field string) (string, error) {
	if raw == nil {
		return workspaceRoot(), nil
	}
	return debugWorkspacePath(raw, field)
}

func debugNumberArg(raw any, field string) (int, error) {
	number, ok := asFloat(raw)
	if !ok || math.IsNaN(number) || math.IsInf(number, 0) {
		return 0, fmt.Errorf("Debug %s must be a number.", field)
	}
	return int(math.Round(number)), nil
}

func debugOptionalNumber(raw any, field string) (*int, error) {
	if raw == nil {
		return nil, nil
	}
	value, err := debugNumberArg(raw, field)
	if err != nil {
		return nil, err
	}
	return &value, nil
}

func debugLinesArg(raw any) ([]int, error) {
	values := make([]any, 0)
	switch v := raw.(type) {
	case nil:
	case []any:
		values = v
	case []int:
		for _, item := range v {
			values = append(values, item)
		}
	default:
		values = append(values, raw)
	}
	lines := make([]int, 0, len(values))
	for _, value := range values {
		number, ok := asFloat(value)
		if !ok || math.IsNaN(number) || math.IsInf(number, 0) {
			continue
		}
		if math.Trunc(number) == number && number > 0 {
			lines = append(lines, int(number))
		}
	}
	if len(lines) == 0 {
		return nil, fmt.Errorf("Debug lines must be a non-empty array of line numbers.")
	}
	return lines, nil
}

func debugStepTimeout(options debugCallContext) *dap.StepRequestOptions {
	return &dap.StepRequestOptions{TimeoutMs: options.timeout, Context: options.signal}
}

func debugDispatch(action string, args map[string]any, callCtx debugCallContext) (string, error) {
	ctx := callCtx.signal
	if ctx == nil {
		ctx = context.Background()
	}
	manager := dap.DebugSessions()
	switch action {
	case "launch":
		program, err := debugWorkspacePath(args["program"], "program")
		if err != nil {
			return "", err
		}
		cwd, err := debugOptionalWorkspacePath(args["cwd"], "cwd")
		if err != nil {
			return "", err
		}
		options := dap.LaunchOptions{
			Program:   program,
			Cwd:       cwd,
			TimeoutMs: callCtx.timeout,
			Context:   ctx,
		}
		if rawArgs, ok := args["args"].([]any); ok {
			for _, entry := range rawArgs {
				options.Args = append(options.Args, fmt.Sprint(entry))
			}
		} else if stringArgs, ok := args["args"].([]string); ok {
			options.Args = append(options.Args, stringArgs...)
		}
		if adapter, ok := args["adapter"].(string); ok && adapter != "" {
			options.Adapter = adapter
		}
		if stop, ok := args["stop_on_entry"].(bool); ok && stop {
			options.StopOnEntry = true
		}
		summary, err := manager.Launch(ctx, options)
		if err != nil {
			return "", err
		}
		return dap.FormatSummary(summary), nil
	case "attach":
		cwd, err := debugOptionalWorkspacePath(args["cwd"], "cwd")
		if err != nil {
			return "", err
		}
		pid, err := debugOptionalNumber(args["pid"], "pid")
		if err != nil {
			return "", err
		}
		port, err := debugOptionalNumber(args["port"], "port")
		if err != nil {
			return "", err
		}
		options := dap.AttachOptions{
			Cwd:       cwd,
			Pid:       pid,
			Port:      port,
			TimeoutMs: callCtx.timeout,
			Context:   ctx,
		}
		if adapter, ok := args["adapter"].(string); ok && adapter != "" {
			options.Adapter = adapter
		}
		if host, ok := args["host"].(string); ok && host != "" {
			options.Host = host
		}
		summary, err := manager.Attach(ctx, options)
		if err != nil {
			return "", err
		}
		return dap.FormatSummary(summary), nil
	case "set_breakpoints":
		file, err := debugWorkspacePath(args["file"], "file")
		if err != nil {
			return "", err
		}
		lines, err := debugLinesArg(args["lines"])
		if err != nil {
			return "", err
		}
		condition, _ := args["condition"].(string)
		breakpoints, err := manager.SetBreakpoints(file, lines, condition)
		if err != nil {
			return "", err
		}
		return dap.FormatBreakpoints(breakpoints, file), nil
	case "clear_breakpoints":
		file := ""
		if raw, ok := args["file"]; ok && raw != nil {
			resolved, err := debugWorkspacePath(raw, "file")
			if err != nil {
				return "", err
			}
			file = resolved
		}
		if err := manager.ClearBreakpoints(ctx, file); err != nil {
			return "", err
		}
		if file != "" {
			return fmt.Sprintf("Cleared breakpoints for %s.", file), nil
		}
		return "Cleared all breakpoints.", nil
	case "continue":
		outcome, err := manager.Continue(ctx, debugStepTimeout(callCtx))
		if err != nil {
			return "", err
		}
		return dap.FormatOutcome(outcome, "Resumed", callCtx.timeout), nil
	case "step_over", "step_in", "step_out":
		verb := map[string]string{"step_over": "Step over", "step_in": "Step in", "step_out": "Step out"}[action]
		outcome, err := manager.Step(ctx, action, debugStepTimeout(callCtx))
		if err != nil {
			return "", err
		}
		return dap.FormatOutcome(outcome, verb, callCtx.timeout), nil
	case "pause":
		summary, err := manager.Pause(ctx, debugStepTimeout(callCtx))
		if err != nil {
			return "", err
		}
		return dap.FormatSummary(summary), nil
	case "stack_trace":
		levels, err := debugOptionalNumber(args["levels"], "levels")
		if err != nil {
			return "", err
		}
		var frames []dap.DapStackFrame
		if levels != nil {
			frames, err = manager.StackTrace(ctx, *levels)
		} else {
			frames, err = manager.StackTrace(ctx)
		}
		if err != nil {
			return "", err
		}
		return dap.FormatStackFrames(frames), nil
	case "scopes":
		frameID, err := debugOptionalNumber(args["frame_id"], "frame_id")
		if err != nil {
			return "", err
		}
		scopes, err := manager.Scopes(ctx, frameID)
		if err != nil {
			return "", err
		}
		return dap.FormatScopes(scopes), nil
	case "variables":
		rawRef, exists := args["variable_ref"]
		if !exists || rawRef == nil {
			return "", fmt.Errorf("Debug variables requires variable_ref (from scopes or a parent variable).")
		}
		reference, err := debugNumberArg(rawRef, "variable_ref")
		if err != nil {
			return "", err
		}
		depth, err := debugOptionalNumber(args["depth"], "depth")
		if err != nil {
			return "", err
		}
		depthValue := 1
		if depth != nil {
			depthValue = *depth
		}
		nodes, err := manager.Variables(ctx, reference, depthValue)
		if err != nil {
			return "", err
		}
		return "Variables:\n" + dap.FormatVariableNodes(nodes), nil
	case "evaluate":
		expression, _ := args["expression"].(string)
		if expression == "" {
			return "", fmt.Errorf("Debug evaluate requires expression.")
		}
		frameID, err := debugOptionalNumber(args["frame_id"], "frame_id")
		if err != nil {
			return "", err
		}
		evalContext := "repl"
		if value, ok := args["context"].(string); ok && value != "" {
			evalContext = value
		}
		evaluation, err := manager.Evaluate(ctx, expression, frameID, evalContext)
		if err != nil {
			return "", err
		}
		return dap.FormatEvaluation(evaluation), nil
	case "threads":
		threads, err := manager.Threads(ctx)
		if err != nil {
			return "", err
		}
		return dap.FormatThreads(threads), nil
	case "output":
		_, output, err := manager.GetOutput()
		if err != nil {
			return "", err
		}
		if len(output) > 0 {
			return output, nil
		}
		return "(no output captured)", nil
	case "sessions":
		return dap.FormatSessionList(manager.ListSessions()), nil
	case "disconnect":
		summary, err := manager.Terminate(ctx)
		if err != nil {
			return "", err
		}
		if summary == nil {
			return "No debug session to disconnect.", nil
		}
		return dap.FormatSummary(*summary) + "\nDebug session terminated.", nil
	default:
		return "", fmt.Errorf("Unsupported debug action: %s", action)
	}
}

// RunDebugAction 执行一个 Debug 动作。
func RunDebugAction(args map[string]any, runCtx *ToolRunContext) (string, error) {
	action, _ := args["action"].(string)
	known := false
	for _, candidate := range DebugActions {
		if candidate == action {
			known = true
			break
		}
	}
	if !known {
		return "", fmt.Errorf("Unsupported debug action: %s", action)
	}
	var signal context.Context
	if runCtx != nil {
		signal = runCtx.Signal
	}
	return debugDispatch(action, args, debugCallContext{
		signal:  signal,
		timeout: debugTimeoutMs(args["timeout"]),
	})
}

// DebugTool 是 Debug 工具定义。
var DebugTool = &Tool{
	Name:        "Debug",
	DisplayName: "Debug",
	Description: `Drive a debug adapter (DAP): launch or attach a program, set breakpoints, step, and inspect stack frames, variables and expressions while it is paused.

Actions:
- launch {program, args?, cwd?, adapter?, stop_on_entry?} - start a program under a debug adapter (adapter picked by file extension)
- attach {adapter?, pid?|port?, host?, cwd?} - attach to a running process or an adapter listening on a port
- set_breakpoints {file, lines, condition?} - replace that file's breakpoints
- clear_breakpoints {file?} - clear one file or all breakpoints
- continue | step_over | step_in | step_out - resume or step; returns where the program stopped
- pause - interrupt a running program
- stack_trace {levels?} - frames of the stopped thread
- scopes {frame_id?} - variable scopes of a frame (top frame by default)
- variables {variable_ref, depth?} - variables of a scope or a reference from a previous call
- evaluate {expression, frame_id?, context?} - evaluate an expression in the debuggee
- threads, output, sessions - list threads, read captured program output, list sessions
- disconnect - end the session and terminate the debuggee

Breakpoints persist across a restart and are applied during launch, so set_breakpoints can be called before launch or while stopped. All paths must be inside the workspace.`,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"action"},
		Properties: map[string]ParameterSchema{
			"action": {Type: "string", Description: "The debug operation to perform.", Enum: DebugActions},
			"program": {
				Type:        "string",
				Description: "Program path to debug (workspace-relative or absolute).",
			},
			"args": {
				Type:        "array",
				Description: "Arguments passed to the program.",
				Items:       &ParameterSchemaItems{Type: "string"},
			},
			"cwd": {
				Type:        "string",
				Description: "Working directory for the program; defaults to the workspace root.",
			},
			"adapter": {
				Type:        "string",
				Description: "Adapter name: debugpy, dlv, gdb, lldb-dap, or one from .tnt/dap.json. Inferred from the program when omitted.",
			},
			"stop_on_entry": {Type: "boolean", Description: "Pause at the first line of the program."},
			"pid":           {Type: "number", Description: "Process id to attach to."},
			"port":          {Type: "number", Description: "Port to attach to."},
			"host":          {Type: "string", Description: "Host for a port attach."},
			"file": {
				Type:        "string",
				Description: "Source file for a breakpoint (workspace-relative or absolute).",
			},
			"lines": {
				Type:        "array",
				Description: "1-based line numbers for breakpoints in that file.",
				Items:       &ParameterSchemaItems{Type: "number"},
			},
			"condition":  {Type: "string", Description: "Optional breakpoint condition expression."},
			"expression": {Type: "string", Description: "Expression to evaluate in the debuggee."},
			"frame_id":   {Type: "number", Description: "Stack frame id from stack_trace."},
			"context": {
				Type:        "string",
				Description: "Evaluation context.",
				Enum:        []string{"repl", "watch", "hover", "variables"},
			},
			"variable_ref": {
				Type:        "number",
				Description: "Variables reference from scopes or a parent variable's [ref=N].",
			},
			"depth":   {Type: "number", Description: "Levels of nested variables to expand (default 1)."},
			"levels":  {Type: "number", Description: "Maximum stack frames to return (default 20)."},
			"timeout": {Type: "number", Description: "Per-request timeout in seconds (default 30, max 120); continue/step report still-running on timeout instead of failing."},
		},
	},
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySignal,
	EvaluateToolCallPolicy: func(basePolicy any, parsedArgs map[string]any) any {
		return DebugToolPolicy(basePolicy, parsedArgs)
	},
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		return RunDebugAction(args, runCtx)
	},
}
