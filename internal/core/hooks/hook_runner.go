// Hook 执行器：命令、HTTP、prompt、agent 四种处理器，依赖去重、once 去重、
// 并行执行与事件结果聚合。
//
// 来源：core/hooks/hookRunner.ts
package hooks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

const (
	defaultCommandTimeoutSeconds = 600
	defaultHTTPTimeoutSeconds    = 30
	defaultPromptTimeoutSeconds  = 30
	// DefaultAgentTimeoutSeconds 与 types.go 的处理器契约一致：agent 默认 60s。
	DefaultAgentTimeoutSeconds = 60
	// maxCommandOutputChars 是 hook 输出上限，超过即视为失控并终止。
	maxCommandOutputChars = 10 * 1024 * 1024
)

// HookLLMPort 是 prompt/agent 类 hook 的模型端口（ModelService 与 subagent 执行器
// 尚未落盘，先以注入点承接）。
// shortcut: core/services/ModelService.ts 与 core/subagent/executor.ts 未落盘，
// 模型解析与流式调用由端口实现；它们落盘后在此接线。
type HookLLMPort interface {
	RunPromptHook(ctx context.Context, handler HookHandler, prompt string) (string, error)
	RunAgentHook(ctx context.Context, handler HookHandler, prompt string, sessionID string) (string, error)
}

var (
	hookLLMPortMu sync.RWMutex
	hookLLMPort   HookLLMPort
)

// SetHookLLMPort 注入 prompt/agent hook 的模型端口。
func SetHookLLMPort(port HookLLMPort) {
	hookLLMPortMu.Lock()
	hookLLMPort = port
	hookLLMPortMu.Unlock()
}

func currentHookLLMPort() HookLLMPort {
	hookLLMPortMu.RLock()
	port := hookLLMPort
	hookLLMPortMu.RUnlock()
	return port
}

func abortedResult() HookExecutionResult {
	return HookExecutionResult{
		Output:   nil,
		Stdout:   "",
		Stderr:   "Hook aborted by caller",
		ExitCode: 1,
		Blocked:  false,
	}
}

// HookShellCommand 返回命令字符串如何交给 shell 执行。
// cmd.exe 的 /s 会剥掉 /c 之后整段的首尾引号，所以命令只包一层引号。
func HookShellCommand(command, platform string) (shell string, args []string, verbatim bool) {
	if platform == "" {
		platform = runtime.GOOS
	}
	if platform == "win32" || platform == "windows" {
		return "cmd.exe", []string{"/d", "/s", "/c", `"` + command + `"`}, true
	}
	return "/bin/sh", []string{"-c", command}, false
}

// cappedOutput 记录子进程输出；超出上限时通知调用方终止进程（stdout）或丢弃（stderr）。
type cappedOutput struct {
	mu       sync.Mutex
	builder  strings.Builder
	limit    int
	exceeded bool
	onExceed func()
	drop     bool
}

func (c *cappedOutput) Write(p []byte) (int, error) {
	c.mu.Lock()
	if c.builder.Len()+len(p) > c.limit {
		c.exceeded = true
		c.mu.Unlock()
		if !c.drop && c.onExceed != nil {
			c.onExceed()
		}
		return len(p), nil
	}
	c.builder.Write(p)
	c.mu.Unlock()
	return len(p), nil
}

func (c *cappedOutput) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.builder.String()
}

func (c *cappedOutput) Exceeded() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.exceeded
}

func hookEnv(cwd string) []string {
	overridden := map[string]struct{}{
		"CLAUDE_PROJECT_DIR":   {},
		"TNT_PROJECT_DIR":      {},
		"CONTINUE_PROJECT_DIR": {},
	}
	env := make([]string, 0, len(os.Environ())+3)
	for _, entry := range os.Environ() {
		key := entry
		if idx := strings.IndexByte(entry, '='); idx >= 0 {
			key = entry[:idx]
		}
		if _, skip := overridden[key]; skip {
			continue
		}
		env = append(env, entry)
	}
	env = append(env,
		"CLAUDE_PROJECT_DIR="+cwd,
		"TNT_PROJECT_DIR="+cwd,
		// 旧拼写是要交给用户脚本的契约，和新拼写并存一个大版本。
		"CONTINUE_PROJECT_DIR="+cwd,
	)
	return env
}

func timeoutSeconds(handler HookHandler, fallback float64) time.Duration {
	seconds := handler.Timeout
	if seconds <= 0 {
		seconds = fallback
	}
	return time.Duration(seconds * float64(time.Second))
}

func executeCommandHook(ctx context.Context, handler HookHandler, input HookInput, cwd string) HookExecutionResult {
	timeout := timeoutSeconds(handler, defaultCommandTimeoutSeconds)
	if ctx.Err() != nil {
		return abortedResult()
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	shell, args, verbatim := HookShellCommand(handler.Command, runtime.GOOS)
	cmd := exec.Command(shell, args...)
	// cmd.exe 需要参数向量原样到达进程，否则内嵌引号会被转义成 \"。
	if verbatim {
		setVerbatimCommandLine(cmd, shell, args)
	}
	cmd.Dir = cwd
	cmd.Env = hookEnv(cwd)
	inputJSON, _ := json.Marshal(input)
	cmd.Stdin = strings.NewReader(string(inputJSON))

	stdoutBuf := &cappedOutput{limit: maxCommandOutputChars}
	stdoutBuf.onExceed = func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}
	stderrBuf := &cappedOutput{limit: maxCommandOutputChars, drop: true}
	cmd.Stdout = stdoutBuf
	cmd.Stderr = stderrBuf

	if err := cmd.Start(); err != nil {
		util.SessionLog.Warn(fmt.Sprintf("Hook command failed: %s", handler.Command), map[string]any{"error": err.Error()})
		return HookExecutionResult{
			Output:   nil,
			Stdout:   "",
			Stderr:   err.Error(),
			ExitCode: 1,
			Blocked:  false,
		}
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	var waitErr error
	aborted := false
	timedOut := false
	select {
	case waitErr = <-done:
	case <-runCtx.Done():
		if ctx.Err() != nil {
			aborted = true
		} else {
			timedOut = true
		}
		_ = cmd.Process.Kill()
		waitErr = <-done
	}

	outputExceeded := stdoutBuf.Exceeded()
	stdout := stdoutBuf.String()
	stderr := stderrBuf.String()

	// 被终止的 hook 没有正常退出码，超时/调用方停止/输出失控本身就是失败；
	// 它们都不 block：调用方已经在停止，block 只会把停止伪装成策略拒绝。
	killedBecause := ""
	if aborted {
		killedBecause = "Hook aborted by caller"
	} else if timedOut {
		seconds := handler.Timeout
		if seconds <= 0 {
			seconds = defaultCommandTimeoutSeconds
		}
		killedBecause = "Hook timed out after " + strconv.FormatFloat(seconds, 'f', -1, 64) + "s"
	} else if outputExceeded {
		killedBecause = "Hook output exceeded the size limit"
	}

	exitCode := 0
	if killedBecause != "" {
		exitCode = 1
	} else if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) && exitErr.ExitCode() >= 0 {
			exitCode = exitErr.ExitCode()
		}
	}
	output := tryParseJSON(stdout)

	blocked := false
	blockReason := ""
	if !aborted && exitCode == 2 {
		blocked = true
		blockReason = strings.TrimSpace(stderr)
		if blockReason == "" {
			blockReason = "Blocked by hook"
		}
	} else if !aborted && output != nil && output.Decision == "block" {
		blocked = true
		blockReason = output.Reason
		if blockReason == "" {
			blockReason = strings.TrimSpace(stderr)
		}
		if blockReason == "" {
			blockReason = "Blocked by hook"
		}
	}

	trimmedStderr := strings.TrimSpace(stderr)
	if killedBecause != "" {
		parts := make([]string, 0, 2)
		if trimmedStderr != "" {
			parts = append(parts, trimmedStderr)
		}
		parts = append(parts, killedBecause)
		trimmedStderr = strings.Join(parts, "\n")
	}

	return HookExecutionResult{
		Output:      output,
		Stdout:      strings.TrimSpace(stdout),
		Stderr:      trimmedStderr,
		ExitCode:    exitCode,
		Blocked:     blocked,
		BlockReason: blockReason,
	}
}

var envVarInterpolationRe = regexp.MustCompile(`\$\{(\w+)\}|\$(\w+)`)

func interpolateEnvVars(value string, allowedVars []string) string {
	return envVarInterpolationRe.ReplaceAllStringFunc(value, func(match string) string {
		sub := envVarInterpolationRe.FindStringSubmatch(match)
		varName := sub[1]
		if varName == "" {
			varName = sub[2]
		}
		for _, allowed := range allowedVars {
			if allowed == varName {
				return os.Getenv(varName)
			}
		}
		return ""
	})
}

func executeHTTPHook(ctx context.Context, handler HookHandler, input HookInput) HookExecutionResult {
	timeout := timeoutSeconds(handler, defaultHTTPTimeoutSeconds)
	if ctx.Err() != nil {
		return abortedResult()
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	headers := map[string]string{"Content-Type": "application/json"}
	if handler.Headers != nil {
		allowedVars := handler.AllowedEnvVars
		for key, value := range handler.Headers {
			headers[key] = interpolateEnvVars(value, allowedVars)
		}
	}

	if _, err := util.AssertConfiguredHTTPURL(handler.URL); err != nil {
		util.SessionLog.Warn(fmt.Sprintf("HTTP hook failed: %s", handler.URL), map[string]any{"error": err.Error()})
		return HookExecutionResult{Output: nil, Stdout: "", Stderr: err.Error(), ExitCode: 1, Blocked: false}
	}
	if ctx.Err() != nil {
		return abortedResult()
	}

	inputJSON, _ := json.Marshal(input)
	req, err := http.NewRequestWithContext(runCtx, http.MethodPost, handler.URL, strings.NewReader(string(inputJSON)))
	if err != nil {
		util.SessionLog.Warn(fmt.Sprintf("HTTP hook failed: %s", handler.URL), map[string]any{"error": err.Error()})
		return HookExecutionResult{Output: nil, Stdout: "", Stderr: err.Error(), ExitCode: 1, Blocked: false}
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		util.SessionLog.Warn(fmt.Sprintf("HTTP hook failed: %s", handler.URL), map[string]any{"error": err.Error()})
		return HookExecutionResult{Output: nil, Stdout: "", Stderr: err.Error(), ExitCode: 1, Blocked: false}
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// 非 2xx 是非阻塞错误。
		util.SessionLog.Warn(fmt.Sprintf("HTTP hook returned %d: %s", resp.StatusCode, handler.URL))
		return HookExecutionResult{
			Output:   nil,
			Stdout:   "",
			Stderr:   "HTTP " + strconv.Itoa(resp.StatusCode),
			ExitCode: 1,
			Blocked:  false,
		}
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		util.SessionLog.Warn(fmt.Sprintf("HTTP hook failed: %s", handler.URL), map[string]any{"error": err.Error()})
		return HookExecutionResult{Output: nil, Stdout: "", Stderr: err.Error(), ExitCode: 1, Blocked: false}
	}
	bodyText := string(body)
	output := tryParseJSON(bodyText)

	blocked := false
	blockReason := ""
	if output != nil && output.Decision == "block" {
		blocked = true
		blockReason = output.Reason
		if blockReason == "" {
			blockReason = "Blocked by hook"
		}
	}
	return HookExecutionResult{
		Output:      output,
		Stdout:      strings.TrimSpace(bodyText),
		Stderr:      "",
		ExitCode:    0,
		Blocked:     blocked,
		BlockReason: blockReason,
	}
}

func executePromptHook(ctx context.Context, handler HookHandler, input HookInput) HookExecutionResult {
	timeout := timeoutSeconds(handler, defaultPromptTimeoutSeconds)
	if ctx.Err() != nil {
		return abortedResult()
	}
	port := currentHookLLMPort()
	if port == nil {
		util.SessionLog.Warn("Prompt hook skipped: no model available")
		return HookExecutionResult{
			Output:   nil,
			Stdout:   "",
			Stderr:   "No model available for prompt hook",
			ExitCode: 1,
			Blocked:  false,
		}
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	inputJSON, _ := json.Marshal(input)
	prompt := strings.ReplaceAll(handler.Prompt, "$ARGUMENTS", string(inputJSON))
	text, err := port.RunPromptHook(runCtx, handler, prompt)
	if err != nil {
		util.SessionLog.Warn("Prompt hook failed", map[string]any{"error": err.Error()})
		return HookExecutionResult{Output: nil, Stdout: "", Stderr: err.Error(), ExitCode: 1, Blocked: false}
	}
	output := tryParseJSON(text)
	blocked := output != nil && output.Decision == "block"
	blockReason := ""
	if blocked {
		blockReason = output.Reason
		if blockReason == "" {
			blockReason = "Blocked by hook"
		}
	}
	return HookExecutionResult{
		Output:      output,
		Stdout:      strings.TrimSpace(text),
		Stderr:      "",
		ExitCode:    0,
		Blocked:     blocked,
		BlockReason: blockReason,
	}
}

func executeAgentHook(ctx context.Context, handler HookHandler, input HookInput) HookExecutionResult {
	timeout := timeoutSeconds(handler, DefaultAgentTimeoutSeconds)
	if ctx.Err() != nil {
		return abortedResult()
	}
	port := currentHookLLMPort()
	if port == nil {
		util.SessionLog.Warn("Agent hook skipped: no model available")
		return HookExecutionResult{
			Output:   nil,
			Stdout:   "",
			Stderr:   "No model available for agent hook",
			ExitCode: 1,
			Blocked:  false,
		}
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	inputJSON, _ := json.Marshal(input)
	prompt := strings.ReplaceAll(handler.Prompt, "$ARGUMENTS", string(inputJSON))
	sessionID := input.Base().SessionID
	if sessionID == "" {
		sessionID = "hook"
	}
	response, err := port.RunAgentHook(runCtx, handler, prompt, sessionID)
	if err != nil {
		util.SessionLog.Warn("Agent hook failed", map[string]any{"error": err.Error()})
		return HookExecutionResult{Output: nil, Stdout: "", Stderr: err.Error(), ExitCode: 1, Blocked: false}
	}
	output := tryParseJSON(response)
	blocked := output != nil && output.Decision == "block"
	blockReason := ""
	if blocked {
		blockReason = output.Reason
		if blockReason == "" {
			blockReason = "Blocked by hook"
		}
	}
	return HookExecutionResult{
		Output:      output,
		Stdout:      strings.TrimSpace(response),
		Stderr:      "",
		ExitCode:    0,
		Blocked:     blocked,
		BlockReason: blockReason,
	}
}

func executeHandler(ctx context.Context, handler HookHandler, input HookInput, cwd string) HookExecutionResult {
	var result HookExecutionResult
	switch handler.Type {
	case "command":
		result = executeCommandHook(ctx, handler, input, cwd)
	case "http":
		result = executeHTTPHook(ctx, handler, input)
	case "prompt":
		result = executePromptHook(ctx, handler, input)
	case "agent":
		result = executeAgentHook(ctx, handler, input)
	default:
		util.SessionLog.Warn(fmt.Sprintf("Unknown hook handler type: %s", handler.Type))
		result = HookExecutionResult{Output: nil, Stdout: "", Stderr: "", ExitCode: 0, Blocked: false}
	}
	result.HookSource = handlerDedupeKey(handler)
	return result
}

func handlerDedupeKey(handler HookHandler) string {
	switch handler.Type {
	case "command":
		return "command:" + handler.Command
	case "http":
		return "http:" + handler.URL
	case "prompt":
		return "prompt:" + handler.Prompt
	case "agent":
		return "agent:" + handler.Prompt
	default:
		encoded, _ := json.Marshal(handler)
		return "unknown:" + string(encoded)
	}
}

func getMatcherValue(input HookInput) *string {
	eventName := HookEventName(input.EventName())
	for _, noMatcher := range NoMatcherEvents {
		if noMatcher == eventName {
			return nil
		}
	}
	field := MatcherFieldMap[eventName]
	if field == "" {
		return nil
	}
	value := ""
	switch typed := input.(type) {
	case PreToolUseInput:
		value = typed.ToolName
	case PostToolUseInput:
		value = typed.ToolName
	case PostToolUseFailureInput:
		value = typed.ToolName
	case PermissionRequestInput:
		value = typed.ToolName
	case SessionStartInput:
		value = string(typed.Source)
	case SessionEndInput:
		value = string(typed.Reason)
	case NotificationInput:
		value = typed.NotificationType
	case SubagentStartInput:
		value = typed.AgentType
	case SubagentStopInput:
		value = typed.AgentType
	case PreCompactInput:
		value = typed.Trigger
	case ConfigChangeInput:
		value = typed.Source
	default:
		return nil
	}
	return &value
}

// RunHooks 运行某个事件匹配的全部 hook 并聚合结果。
// onceKeys 记录本进程已经用掉的 once 处理器；在运行前标记，避免两个并发事件都拿到它。
func RunHooks(config HooksConfig, input HookInput, cwd string, onceKeys map[string]struct{}, ctx context.Context) HookEventResult {
	if ctx == nil {
		ctx = context.Background()
	}
	// 已经停止：不运行处理器，也不为没人等待的事件消耗 once。
	if ctx.Err() != nil {
		return noopResult()
	}
	if cwd == "" {
		if current, err := os.Getwd(); err == nil {
			cwd = current
		}
	}
	eventName := input.EventName()
	matchingGroups := GetMatchingHookGroups(config, eventName, getMatcherValue(input))
	if len(matchingGroups) == 0 {
		return noopResult()
	}

	seen := make(map[string]struct{})
	handlers := make([]HookHandler, 0)
	for _, group := range matchingGroups {
		for _, handler := range group.Hooks {
			// 禁用的处理器保留声明（设置可重新启用），但不花子进程也不响应事件。
			if !handler.isEnabled() {
				continue
			}
			key := handlerDedupeKey(handler)
			if _, dup := seen[key]; dup {
				continue
			}
			if handler.Once && onceKeys != nil {
				if _, spent := onceKeys[key]; spent {
					continue
				}
			}
			seen[key] = struct{}{}
			handlers = append(handlers, handler)
		}
	}
	if len(handlers) == 0 {
		return noopResult()
	}

	if onceKeys != nil {
		for _, handler := range handlers {
			if handler.Once {
				onceKeys[handlerDedupeKey(handler)] = struct{}{}
			}
		}
	}

	syncHandlers := make([]HookHandler, 0, len(handlers))
	asyncHandlers := make([]HookHandler, 0)
	for _, handler := range handlers {
		if handler.Type == "command" && handler.Async {
			asyncHandlers = append(asyncHandlers, handler)
		} else {
			syncHandlers = append(syncHandlers, handler)
		}
	}

	// 异步 hook 不等待结果，但仍携带调用方 ctx：fire-and-forget 描述谁等待，不代表可越过停止。
	for _, handler := range asyncHandlers {
		go func(handler HookHandler) {
			defer func() {
				if recovered := recover(); recovered != nil {
					util.SessionLog.Warn("Async hook failed:", map[string]any{"error": fmt.Sprint(recovered)})
				}
			}()
			executeHandler(ctx, handler, input, cwd)
		}(handler)
	}

	results := make([]HookExecutionResult, len(syncHandlers))
	var wg sync.WaitGroup
	for index, handler := range syncHandlers {
		wg.Add(1)
		go func(index int, handler HookHandler) {
			defer wg.Done()
			results[index] = executeHandler(ctx, handler, input, cwd)
		}(index, handler)
	}
	wg.Wait()

	return aggregateResults(results, eventName)
}

func parsePermissionDecision(raw json.RawMessage) (*PermissionRequestDecision, bool) {
	if len(raw) == 0 {
		return nil, false
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return nil, false
	}
	behavior, _ := obj["behavior"].(string)
	if behavior != "allow" && behavior != "deny" {
		return nil, false
	}
	decision := &PermissionRequestDecision{Behavior: behavior}
	if updated, ok := obj["updatedInput"].(map[string]any); ok {
		decision.UpdatedInput = updated
	}
	if message, ok := obj["message"].(string); ok {
		decision.Message = message
	}
	if interrupt, ok := obj["interrupt"].(bool); ok {
		decision.Interrupt = interrupt
	}
	return decision, true
}

func aggregateResults(results []HookExecutionResult, eventName string) HookEventResult {
	eventResult := HookEventResult{Blocked: false, Results: results}
	additionalContextParts := make([]string, 0)

	for _, result := range results {
		if result.Blocked {
			eventResult.Blocked = true
			if eventResult.BlockReason == "" {
				eventResult.BlockReason = result.BlockReason
			}
		}

		output := result.Output
		if output == nil || output.HookSpecificOutput == nil {
			// exit 0 且无 JSON 输出时，UserPromptSubmit/SessionStart 的 stdout 就是上下文。
			if result.ExitCode == 0 && result.Stdout != "" && (eventName == "UserPromptSubmit" || eventName == "SessionStart") {
				if output != nil && output.AdditionalContext != "" {
					additionalContextParts = append(additionalContextParts, output.AdditionalContext)
				} else {
					additionalContextParts = append(additionalContextParts, result.Stdout)
				}
			}
			continue
		}

		specific := output.HookSpecificOutput
		if specific.AdditionalContext != "" {
			additionalContextParts = append(additionalContextParts, specific.AdditionalContext)
		}

		// hook 回答的是别的事件：其事件特定字段描述的是本事件没有的形状，按名字套用会串事件。
		if specific.HookEventName != eventName {
			hook := result.HookSource
			if hook == "" {
				hook = "unknown"
			}
			util.SessionLog.Warn(fmt.Sprintf("Hook answered %s for a %s event; ignoring its event-specific fields", specific.HookEventName, eventName), map[string]any{"hook": hook})
			continue
		}

		switch specific.HookEventName {
		case "PreToolUse":
			if specific.PermissionDecision != "" {
				eventResult.PermissionDecision = specific.PermissionDecision
				eventResult.PermissionDecisionReason = specific.PermissionDecisionReason
				if specific.PermissionDecision == "deny" {
					eventResult.Blocked = true
					eventResult.BlockReason = specific.PermissionDecisionReason
					if eventResult.BlockReason == "" {
						eventResult.BlockReason = output.Reason
					}
					if eventResult.BlockReason == "" {
						eventResult.BlockReason = "Blocked by hook"
					}
				}
			}
			if specific.UpdatedInput != nil {
				eventResult.UpdatedInput = specific.UpdatedInput
			}
		case "PermissionRequest":
			decision, ok := parsePermissionDecision(specific.Decision)
			if !ok {
				hook := result.HookSource
				if hook == "" {
					hook = "unknown"
				}
				util.SessionLog.Warn("PermissionRequest hook returned no usable decision; ignoring it", map[string]any{"hook": hook})
				break
			}
			eventResult.PermissionRequestDecision = decision
			if decision.Behavior == "deny" {
				eventResult.Blocked = true
				if decision.Message != "" {
					eventResult.BlockReason = decision.Message
				} else {
					eventResult.BlockReason = "Denied by hook"
				}
			}
		case "PostToolUse":
			if specific.UpdatedMCPToolOutput != nil {
				eventResult.UpdatedMCPToolOutput = specific.UpdatedMCPToolOutput
			}
		}
	}

	if len(additionalContextParts) > 0 {
		eventResult.AdditionalContext = strings.Join(additionalContextParts, "\n")
	}
	return eventResult
}

func tryParseJSON(str string) *HookOutput {
	trimmed := strings.TrimSpace(str)
	if trimmed == "" || !strings.HasPrefix(trimmed, "{") {
		return nil
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &raw); err != nil || raw == nil {
		return nil
	}
	output := &HookOutput{}
	if err := output.UnmarshalJSON([]byte(trimmed)); err != nil {
		return nil
	}
	return output
}
