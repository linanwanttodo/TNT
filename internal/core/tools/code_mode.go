// 文件用途：Code Mode 只读试点：一个 Code 工具，脚本在 workflow 沙箱里组合只读工具；
// 默认开启（settings.codeMode=false 或 TNT_CODE_MODE=0 回退关闭），每次 tools.* 调用重新走权限流程。
//
// 来源：core/tools/codeMode.ts
package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/codemode"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// CodeModeTools 是脚本可调用的只读工具集合。
var CodeModeTools = []*Tool{
	&readFileTool,
	listFilesTool,
	globFilesTool,
	&searchCodeTool,
	AstSearchTool,
	CodebaseSearchTool,
	ContextSearchTool,
	FetchTool,
	viewDiffTool,
	DiagnosticsTool,
	CheckBackgroundJobTool,
}

// IsCodeModeEnabled 判断是否启用 Code Mode：环境变量优先，其次设置项，默认开启。
func IsCodeModeEnabled() bool {
	if fromEnv, ok := os.LookupEnv("TNT_CODE_MODE"); ok {
		return codeModeValue(fromEnv, true, nil, false)
	}
	defer func() { _ = recover() }()
	settings := config.LoadSettings(workspaceRoot())
	if value, ok := settings["codeMode"]; ok {
		return codeModeValue("", false, value, true)
	}
	if experimental, ok := settings["experimental"].(map[string]any); ok {
		if value, ok := experimental["codeMode"]; ok {
			return codeModeValue("", false, value, true)
		}
	}
	return codeModeValue("", false, nil, false)
}

// codeModeValue 解析开关：环境变量接受 1/true，设置项只接受布尔值，两者都未给出时默认开启。
func codeModeValue(env string, hasEnv bool, setting any, hasSetting bool) bool {
	if hasEnv {
		value := strings.ToLower(strings.TrimSpace(env))
		return value == "1" || value == "true"
	}
	if hasSetting {
		if enabled, ok := setting.(bool); ok {
			return enabled
		}
	}
	return true
}

const (
	codeModeMetricsMaxBytes = 5 * 1024 * 1024
	codeModeMetricsMaxFiles = 3
)

func recordCodeModeMetrics(result codemode.CodeModeResult) {
	defer func() { _ = recover() }()
	dir := filepath.Join(util.Env.ContinueHome(), "code-mode")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	payload := map[string]any{
		"at":                formatCodeModeTime(),
		"success":           result.Metrics.Success,
		"durationMs":        result.Metrics.DurationMs,
		"calls":             result.Metrics.Calls,
		"denied":            result.Metrics.Denied,
		"errors":            result.Metrics.Errors,
		"intermediateChars": result.Metrics.IntermediateChars,
		"returnedChars":     result.Metrics.ReturnedChars,
		"filterRatio":       result.Metrics.FilterRatio,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return
	}
	_ = util.AppendRotatingFile(filepath.Join(dir, "metrics.jsonl"), append(encoded, '\n'), codeModeMetricsMaxBytes, codeModeMetricsMaxFiles, 0o644)
}

func formatCodeModeTime() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
}

// CodeModeApproval 是 Code Mode 内部工具调用的授权结论。
type CodeModeApproval struct {
	Approved         bool
	DenialReason     string
	Message          *string
	UpdatedArguments any
}

// CodeModePermissionChecker 由 stream 包注入完整权限流程（ask/hook/审批）。
type CodeModePermissionChecker func(
	ctx context.Context,
	perms permissions.ToolPermissions,
	call PreprocessedToolCall,
	isHeadless bool,
	signal context.Context,
	publish func(map[string]any),
) CodeModeApproval

var codeModePermissionCheckHook CodeModePermissionChecker

// SetCodeModePermissionCheckHook 注入 Code Mode 的权限检查实现。
func SetCodeModePermissionCheckHook(hook CodeModePermissionChecker) {
	codeModePermissionCheckHook = hook
}

// CodeModeTool 是 Code 工具定义。
var CodeModeTool = &Tool{
	Name:        "Code",
	DisplayName: "Code",
	Description: `Run a short JavaScript program that composes READ-ONLY tools with loops, branches and concurrency, returning only a compact synthesis. Use it when a task needs dependent steps over large intermediate results (search many files then read the few that match, glob then inspect each hit and aggregate) — intermediate results stay in script variables instead of entering your context. For a single lookup, call the tool directly; a script is more expensive there.

The script is an async function body (top-level await/return). No filesystem, network or shell access except through tools.*. Available, each returning text:
- tools.Read({filepath, startLine?, endLine?})
- tools.List({dirpath?})
- tools.Glob({pattern})
- tools.Search({pattern, path?})
- tools.AstSearch({pattern, language?})
- tools.CodebaseSearch({query})
- tools.ContextSearch({action?, query?, id?, start_line?, end_line?, n?}) searches/reads large saved tool outputs
- tools.Fetch({url})
- tools.Diff({path?})
- tools.Diagnostics({filepath?})
- tools.CheckBackgroundJob({job_id})
- parallel(thunks) runs () => tools.X(...) thunks concurrently; log(message) records progress for failure reports.

Write operations are not available in scripts. Each tools.* call goes through the normal permission policy; a denied call throws a catchable PermissionDenied error, and repeated denied calls cut the run off. At most 100 tool calls per script. Return a compact synthesis, not raw tool output.`,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"script"},
		Properties: map[string]ParameterSchema{
			"script": {
				Type:        "string",
				Description: "Async function body using tools.* / parallel / log, returning a compact synthesis.",
			},
		},
	},
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySignal,
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		script, _ := args["script"].(string)
		if strings.TrimSpace(script) == "" {
			return nil, errors.New("Code requires a non-empty script")
		}
		byName := make(map[string]*Tool, len(CodeModeTools))
		names := make([]string, 0, len(CodeModeTools))
		for _, tool := range CodeModeTools {
			if tool == nil {
				continue
			}
			byName[tool.Name] = tool
			names = append(names, tool.Name)
		}
		ctx := context.Background()
		if runCtx != nil && runCtx.Signal != nil {
			ctx = runCtx.Signal
		}
		services, ok := engine.TryEngineServices(ctx)
		if !ok || services == nil {
			return nil, errors.New("Code requires engine services")
		}
		isHeadless := false
		if services.ToolPermissions != nil {
			isHeadless = services.ToolPermissions.IsHeadless()
		}
		parentToolCallID := ""
		if runCtx != nil {
			parentToolCallID = runCtx.ToolCallID
		}
		publish := services.PublishEvent
		publishChild := func(event map[string]any) {
			if publish == nil {
				return
			}
			defer func() { _ = recover() }()
			publish(event)
		}
		root := workspaceRoot()
		var callIndex int
		var callIndexMu sync.Mutex
		var signalChan <-chan struct{}
		if ctx.Done() != nil {
			done := make(chan struct{})
			stop := context.AfterFunc(ctx, func() { close(done) })
			defer stop()
			signalChan = done
		}

		result, runErr := codemode.RunCodeScript(script, codemode.RunCodeScriptOptions{
			Tools:  names,
			Signal: signalChan,
			Dispatch: func(toolName string, toolArgs map[string]any, _ <-chan struct{}) (string, error) {
				type dispatchResult struct {
					output string
					err    error
				}
				res := engine.RunWithEngineServicesResult(ctx, services, func(runCtx context.Context) dispatchResult {
					return util.RunInWorkspaceScope(runCtx, root, func(scopedCtx context.Context) dispatchResult {
						callIndexMu.Lock()
						index := callIndex
						callIndex++
						callIndexMu.Unlock()
						tool := byName[toolName]
						if tool == nil {
							return dispatchResult{err: fmt.Errorf("Tool %q not found", toolName)}
						}
						argumentsStr := "{}"
						if encoded, err := json.Marshal(toolArgs); err == nil {
							argumentsStr = string(encoded)
						}
						prefix := parentToolCallID
						if prefix == "" {
							prefix = "code"
						}
						callID := fmt.Sprintf("%s-%d", prefix, index)
						call := PreprocessedToolCall{
							ToolCall: ToolCall{
								ID:            callID,
								Name:          toolName,
								Arguments:     toolArgs,
								ArgumentsStr:  argumentsStr,
								StartNotified: true,
							},
							Tool: *tool,
						}
						publishChild(map[string]any{
							"type":             "tool.started",
							"toolCallId":       callID,
							"toolName":         toolName,
							"args":             toolArgs,
							"parentToolCallId": parentToolCallID,
						})
						var perms permissions.ToolPermissions
						if services.ToolPermissions != nil {
							if typed, ok := services.ToolPermissions.GetState().Permissions.(permissions.ToolPermissions); ok {
								perms = typed
							}
						}
						var approval CodeModeApproval
						if codeModePermissionCheckHook != nil {
							approval = codeModePermissionCheckHook(scopedCtx, perms, call, isHeadless, scopedCtx, publishChild)
						} else {
							// 没有注入完整权限流程时退化为纯策略检查（fail-closed，不弹窗）。
							check := permissions.CheckToolPermissionCLI(permissions.ToolCallRequest{
								Name:       toolName,
								Arguments:  toolArgs,
								ToolCallID: callID,
							}, perms)
							approval = CodeModeApproval{
								Approved:     check.Permission == permissions.PermissionAllow,
								DenialReason: "policy",
							}
							if check.Reason != "" {
								reason := check.Reason
								approval.Message = &reason
							}
						}
						if !approval.Approved {
							reason := approval.DenialReason
							if reason == "" {
								reason = "policy"
							}
							message := fmt.Sprintf("permission denied for %s (%s)", toolName, reason)
							if approval.Message != nil {
								message = *approval.Message
							}
							publishChild(map[string]any{
								"type":             "tool.finished",
								"toolCallId":       callID,
								"toolName":         toolName,
								"args":             toolArgs,
								"status":           "canceled",
								"result":           util.RedactSecretsForModel(message, nil).Text,
								"parentToolCallId": parentToolCallID,
							})
							return dispatchResult{err: &codemode.NamedError{Name: "PermissionDenied", Message: message}}
						}
						effectiveArgs := toolArgs
						if approval.UpdatedArguments != nil {
							if updated, ok := approval.UpdatedArguments.(map[string]any); ok {
								effectiveArgs = updated
							}
						}
						output, toolErr := tool.Run(effectiveArgs, &ToolRunContext{
							ToolCallID:            callID,
							ParallelToolCallCount: 1,
							Signal:                scopedCtx,
						})
						if toolErr != nil {
							message := toolErr.Error()
							publishChild(map[string]any{
								"type":             "tool.finished",
								"toolCallId":       callID,
								"toolName":         toolName,
								"args":             toolArgs,
								"status":           "errored",
								"result":           util.RedactSecretsForModel(message, nil).Text,
								"parentToolCallId": parentToolCallID,
							})
							return dispatchResult{err: toolErr}
						}
						text := ToolResultContent(output)
						safeText := util.RedactSecretsForModel(text, nil).Text
						resultText := safeText
						if len([]rune(safeText)) > 2000 {
							resultText = string([]rune(safeText)[:2000]) + fmt.Sprintf("\n[truncated: %d chars total]", len([]rune(safeText)))
						}
						publishChild(map[string]any{
							"type":             "tool.finished",
							"toolCallId":       callID,
							"toolName":         toolName,
							"args":             effectiveArgs,
							"status":           "done",
							"result":           resultText,
							"parentToolCallId": parentToolCallID,
						})
						return dispatchResult{output: text}
					})
				})
				return res.output, res.err
			},
		})
		if runErr != nil {
			var codeErr *codemode.CodeModeError
			if errors.As(runErr, &codeErr) && codeErr.CodeMode != nil {
				recordCodeModeMetrics(*codeErr.CodeMode)
			}
			return nil, runErr
		}
		recordCodeModeMetrics(result)
		summary := fmt.Sprintf("[Code: %d calls, intermediate %d chars, returned %d chars, filter ratio %vx, %dms]",
			result.Metrics.Calls, result.Metrics.IntermediateChars, result.Metrics.ReturnedChars, result.Metrics.FilterRatio, result.Metrics.DurationMs)
		body := ""
		switch value := result.Value.(type) {
		case string:
			body = value
		case nil:
			body = ""
		default:
			if encoded, err := json.MarshalIndent(value, "", "  "); err == nil {
				body = string(encoded)
			}
		}
		return body + "\n" + summary, nil
	},
}
