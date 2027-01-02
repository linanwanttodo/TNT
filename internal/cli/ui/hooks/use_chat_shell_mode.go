// Shell 模式（以 ! 开头）：把输入当 Bash 工具调用处理，而不是普通提示。
// 与其他工具调用一样必须遵守 PreToolUse hook 与当前权限规则。
//
// 来源：extensions/cli/src/ui/hooks/useChat.shellMode.ts
package hooks

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"strings"
	"time"
	"unicode"

	"github.com/linanwanttodo/TNT/internal/cli/services"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/hooks"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/util"
	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
)

// ShellModeCallbacks 是 shell 模式向界面回调的权限请求处理器。
type ShellModeCallbacks struct {
	OnToolPermissionRequest func(toolName string, toolArgs any, requestID string, preview []core.PermissionPreview, details *stream.ToolPermissionRequestDetails)
}

// 测试注入点：对应 TS 测试里 vi.mock 的 runTerminalCommandTool.run / firePreToolUse / engineServices。
var (
	runTerminalCommandForShell = runTerminalCommandTool
	firePreToolUseForShell     = hooks.FirePreToolUse
	shellToolPermissions       = defaultShellToolPermissions
)

// defaultShellToolPermissions 读取默认引擎作用域的权限表与 headless 状态。
func defaultShellToolPermissions(ctx context.Context) (stream.ToolPermissions, bool) {
	servicesSet := engine.GetEngineServices(ctx)
	if servicesSet == nil || servicesSet.ToolPermissions == nil {
		return stream.ToolPermissions{}, false
	}
	state := servicesSet.ToolPermissions.GetState()
	perms, _ := state.Permissions.(permissions.ToolPermissions)
	return perms, servicesSet.ToolPermissions.IsHeadless()
}

// runTerminalCommandTool 通过工具注册表执行 run_terminal_command 工具。
func runTerminalCommandTool(ctx context.Context, args map[string]any, toolCallID string) (string, error) {
	available, err := tools.GetAllAvailableTools(ctx, false, true)
	if err != nil {
		return "", err
	}
	var runtimeTool *tools.Tool
	for index := range available {
		if available[index].Name == tools.BuiltInToolNamesRunTerminalCommand || available[index].Name == "Bash" {
			runtimeTool = &available[index]
			break
		}
	}
	if runtimeTool == nil {
		return "", fmt.Errorf("%s", i18n.T("uiHooks.terminalToolUnavailable", nil))
	}
	encoded, _ := json.Marshal(args)
	call := tools.PreprocessedToolCall{
		ToolCall: tools.ToolCall{
			ID:            toolCallID,
			Name:          "Bash",
			Arguments:     args,
			ArgumentsStr:  string(encoded),
			StartNotified: true,
		},
		Tool: *runtimeTool,
	}
	result, err := tools.ExecuteToolCall(call, &tools.ExecuteToolCallOptions{
		ParallelToolCallCount: 1,
		Signal:                ctx,
	})
	if err != nil {
		return "", err
	}
	return tools.ToolResultContent(result), nil
}

// randomBase36 生成 n 位 base36 随机串（对应 Math.random().toString(36).slice(2, 2+n)）。
func randomBase36(n int) string {
	const alphabet = "0123456789abcdefghijklmnopqrstuvwxyz"
	out := make([]byte, n)
	for i := range out {
		out[i] = alphabet[rand.Intn(len(alphabet))]
	}
	return string(out)
}

func isPlainObject(value any) (map[string]any, bool) {
	m, ok := value.(map[string]any)
	return m, ok && m != nil
}

// HandleBashModeProcessing 处理以 ! 开头的 shell 模式消息。
// 非 shell 模式原样返回消息；已作为工具调用处理时返回 nil。
func HandleBashModeProcessing(message string, callbacks *ShellModeCallbacks) *string {
	trimmedStart := strings.TrimLeftFunc(message, unicode.IsSpace)
	if !strings.HasPrefix(trimmedStart, "!") {
		return &message
	}

	bashCommand := strings.TrimSpace(trimmedStart[1:])
	if bashCommand == "" {
		return &message
	}

	// 立刻显示工具调用，再异步运行并回填结果。
	toolCallID := fmt.Sprintf("shell-%d-%s", time.Now().UnixMilli(), randomBase36(6))
	argumentsJSON, _ := json.Marshal(map[string]any{"command": bashCommand})
	toolCall := map[string]any{
		"id":   toolCallID,
		"type": "function",
		"function": map[string]any{
			"name":      "Bash",
			"arguments": string(argumentsJSON),
		},
	}

	chatHistory := services.Services.ChatHistory
	chatHistory.AddAssistantMessage("", []any{toolCall}, nil, "")
	chatHistory.UpdateToolStatus(toolCallID, "calling")

	args := map[string]any{"command": bashCommand}
	preprocessedCall := tools.PreprocessedToolCall{
		ToolCall: tools.ToolCall{
			ID:            toolCallID,
			Name:          "Bash",
			Arguments:     args,
			ArgumentsStr:  string(argumentsJSON),
			StartNotified: true,
		},
	}

	preHook := firePreToolUseForShell(context.Background(), "Bash", args, toolCallID)
	if preHook.Blocked {
		blockMessage := preHook.BlockReason
		if blockMessage == "" {
			blockMessage = i18n.T("uiHooks.hookBlockedBash", nil)
		}
		chatHistory.AddToolResult(toolCallID, blockMessage, "canceled")
		return nil
	}

	effectiveArgs := args
	if updated, ok := isPlainObject(preHook.UpdatedInput); ok {
		effectiveArgs = updated
		preprocessedCall.Arguments = updated
		encoded, _ := json.Marshal(updated)
		preprocessedCall.ArgumentsStr = string(encoded)
	}

	var permissionResult stream.PermissionApprovalResult
	panicked := false
	func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				panicked = true
				errText := coreutils.FormatError(recovered)
				errorMessage := util.RedactToolResultForModel(i18n.T("uiHooks.bashCommandFailed", map[string]any{"message": errText}), "Bash")
				chatHistory.AddToolResult(toolCallID, errorMessage, "errored")
			}
		}()
		perms, isHeadless := shellToolPermissions(context.Background())
		var streamCallbacks *stream.StreamCallbacks
		if callbacks != nil && callbacks.OnToolPermissionRequest != nil {
			streamCallbacks = &stream.StreamCallbacks{OnToolPermissionRequest: callbacks.OnToolPermissionRequest}
		}
		var hookAskReason *string
		if preHook.PermissionDecision == "ask" {
			reason := preHook.PermissionDecisionReason
			if reason == "" {
				reason = i18n.T("uiHooks.preToolUseConfirm", nil)
			}
			hookAskReason = &reason
		}
		permissionResult = stream.CheckToolPermissionApproval(
			context.Background(),
			perms,
			preprocessedCall,
			streamCallbacks,
			isHeadless,
			&stream.CheckToolPermissionOptions{
				HookAllowSkipPrompt: preHook.PermissionDecision == "allow",
				HookAskReason:       hookAskReason,
			},
		)
	}()

	if panicked {
		return nil
	}
	if !permissionResult.Approved {
		deniedMessage := tools.MARKER_PERMISSION_DENIED
		if permissionResult.Message != nil {
			deniedMessage = *permissionResult.Message
		} else if permissionResult.DenialReason == "policy" {
			deniedMessage = i18n.T("uiHooks.commandBlockedByPolicy", nil)
		}
		chatHistory.AddToolResult(toolCallID, deniedMessage, "canceled")
		return nil
	}

	if updated, ok := isPlainObject(permissionResult.UpdatedArguments); ok {
		effectiveArgs = updated
		preprocessedCall.Arguments = updated
		encoded, _ := json.Marshal(updated)
		preprocessedCall.ArgumentsStr = string(encoded)
	}

	finalArgs := map[string]any{"command": bashCommand}
	if objectArgs, ok := isPlainObject(effectiveArgs); ok {
		finalArgs = objectArgs
	}

	// 已批准的异步执行，不阻塞界面。
	go func() {
		content, err := runTerminalCommandForShell(context.Background(), finalArgs, toolCallID)
		if err != nil {
			errorMessage := util.RedactToolResultForModel(i18n.T("uiHooks.bashCommandFailed", map[string]any{"message": coreutils.GetErrorString(err)}), "Bash")
			services.Services.ChatHistory.AddToolResult(toolCallID, errorMessage, "errored")
			return
		}
		services.Services.ChatHistory.AddToolResult(toolCallID, util.RedactToolResultForModel(content, "Bash"), "done")
	}()

	return nil
}
