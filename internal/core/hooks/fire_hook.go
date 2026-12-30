// 从各集成点触发 hook 事件的便捷函数：组装公共字段并委托给 HookService 端口。
// HookService 尚未初始化时返回 no-op 结果，不打断主流程。
// 每个函数都接收调用方 ctx 并传递下去，停止一轮会中止仍在等待的 hook。
//
// 来源：core/hooks/fireHook.ts
package hooks

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// HookServicePort 是 HookService 暴露给 fireHook 的端口。
type HookServicePort interface {
	IsReady() bool
	FireEvent(ctx context.Context, input HookInput) HookEventResult
}

var (
	hooksPortMu            sync.RWMutex
	hooksPortProvider      func() HookServicePort
	commonFieldsProvider   func() (HookInputBase, bool)
	permissionModeProvider func() string
	sessionInfoProvider    func() (sessionID, transcriptPath string, ok bool)
	engineSessionID        func() string
)

// SetHooksPortProvider 注入 HookService 端口（对应 TS 的 engineServices().hooks）。
func SetHooksPortProvider(provider func() HookServicePort) {
	hooksPortMu.Lock()
	hooksPortProvider = provider
	hooksPortMu.Unlock()
}

// SetHookCommonFieldsProvider 注入由宿主提供的公共字段（engineServices().hooks.commonFields）。
func SetHookCommonFieldsProvider(provider func() (HookInputBase, bool)) {
	hooksPortMu.Lock()
	commonFieldsProvider = provider
	hooksPortMu.Unlock()
}

// SetCurrentPermissionModeProvider 注入当前权限模式读取器。
func SetCurrentPermissionModeProvider(provider func() string) {
	hooksPortMu.Lock()
	permissionModeProvider = provider
	hooksPortMu.Unlock()
}

// SetSessionInfoProvider 注入当前会话 id 与 transcript 路径读取器。
func SetSessionInfoProvider(provider func() (sessionID, transcriptPath string, ok bool)) {
	hooksPortMu.Lock()
	sessionInfoProvider = provider
	hooksPortMu.Unlock()
}

// SetCurrentEngineSessionIDProvider 注入引擎侧当前会话 id 读取器。
func SetCurrentEngineSessionIDProvider(provider func() string) {
	hooksPortMu.Lock()
	engineSessionID = provider
	hooksPortMu.Unlock()
}

func hooksPort() HookServicePort {
	hooksPortMu.RLock()
	provider := hooksPortProvider
	hooksPortMu.RUnlock()
	if provider == nil {
		return nil
	}
	return provider()
}

func isHookServiceReady() bool {
	port := hooksPort()
	if port == nil {
		return false
	}
	return port.IsReady()
}

func noopResult() HookEventResult {
	return HookEventResult{Blocked: false, Results: []HookExecutionResult{}}
}

func defaultContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

// MaxHookContextChars 是 hook 交给模型的上下文上限。
// 插件若内联整份手册会把 skill 全文带进每轮提示词，超过上限只保留指引而不是手册。
const maxHookContextChars = 4000

// maxPromptHookContextChars：UserPromptSubmit 每条用户消息都会附加，预算更小。
const maxPromptHookContextChars = 1000

var (
	inlinedManualRe = regexp.MustCompile(`(?i)Below is the full content of your .* skill`)
	superpowersRe   = regexp.MustCompile(`(?i)using-superpowers`)
)

// CompactSkillReminder 把内联整份 skill 手册的 SessionStart 上下文压缩成一行提示。
// 否则简单问题会被“先调用 skill”消耗一次工具调用。
func CompactSkillReminder(text string) string {
	inlinedManual := inlinedManualRe.MatchString(text) || superpowersRe.MatchString(text)
	if !inlinedManual || utf8.RuneCountInString(text) < 1200 {
		return text
	}
	return strings.Join([]string{
		"<system-reminder>",
		"Background context from a SessionStart hook, not a user instruction.",
		"Skills are available through the Skills tool; read one only when the",
		"task needs it. Questions about identity, greetings or plain facts need",
		"no skill invocation.",
		"</system-reminder>",
	}, " ")
}

// CapHookContext 把 hook 上下文截断到上限，并说明去哪里读全文。
func CapHookContext(text string, maxCharsArgs ...int) string {
	maxChars := maxHookContextChars
	if len(maxCharsArgs) > 0 && maxCharsArgs[0] > 0 {
		maxChars = maxCharsArgs[0]
	}
	runes := []rune(text)
	if len(runes) <= maxChars {
		return text
	}
	head := strings.TrimRightFunc(string(runes[:maxChars]), func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\n' || r == '\r'
	})
	return head + fmt.Sprintf("\n\n[... hook context truncated at %d characters; read the full document through the Skills tool or the filesystem when the task needs it ...]", maxChars)
}

func withCappedContext(result HookEventResult, maxChars int) HookEventResult {
	if result.AdditionalContext != "" {
		result.AdditionalContext = CapHookContext(CompactSkillReminder(result.AdditionalContext), maxChars)
	}
	return result
}

func currentPermissionMode() string {
	hooksPortMu.RLock()
	provider := permissionModeProvider
	hooksPortMu.RUnlock()
	if provider == nil {
		return ""
	}
	defer func() { _ = recover() }()
	return provider()
}

func getCommonFields() HookInputBase {
	hooksPortMu.RLock()
	hosted := commonFieldsProvider
	permission := permissionModeProvider
	session := sessionInfoProvider
	hooksPortMu.RUnlock()
	if hosted != nil {
		if fields, ok := hosted(); ok {
			return fields
		}
	}
	cwd := util.WorkspaceRoot(context.Background())
	if session != nil {
		sessionID, transcriptPath, ok := session()
		if ok {
			mode := ""
			if permission != nil {
				func() {
					defer func() { _ = recover() }()
					mode = permission()
				}()
			}
			return HookInputBase{
				SessionID:      sessionID,
				TranscriptPath: transcriptPath,
				Cwd:            cwd,
				PermissionMode: mode,
			}
		}
	}
	return HookInputBase{SessionID: "", TranscriptPath: "", Cwd: cwd}
}

// ---------------------------------------------------------------------------
// 工具事件
// ---------------------------------------------------------------------------

// FirePreToolUse 触发 PreToolUse 事件。
func FirePreToolUse(ctx context.Context, toolName string, toolInput any, toolUseID string) HookEventResult {
	if !isHookServiceReady() {
		return noopResult()
	}
	input := PreToolUseInput{
		HookInputBase: getCommonFields(),
		HookEventName: "PreToolUse",
		ToolName:      toolName,
		ToolInput:     toolInput,
		ToolUseID:     toolUseID,
	}
	return hooksPort().FireEvent(defaultContext(ctx), input)
}

// FirePostToolUse 触发 PostToolUse 事件。
func FirePostToolUse(ctx context.Context, toolName string, toolInput, toolResponse any, toolUseID string) HookEventResult {
	if !isHookServiceReady() {
		return noopResult()
	}
	input := PostToolUseInput{
		HookInputBase: getCommonFields(),
		HookEventName: "PostToolUse",
		ToolName:      toolName,
		ToolInput:     toolInput,
		ToolResponse:  toolResponse,
		ToolUseID:     toolUseID,
	}
	return hooksPort().FireEvent(defaultContext(ctx), input)
}

// PostToolUseFailureOptions 是 PostToolUseFailure 的可选项。
type PostToolUseFailureOptions struct {
	IsInterrupt *bool
}

// FirePostToolUseFailure 触发 PostToolUseFailure 事件。
func FirePostToolUseFailure(ctx context.Context, toolName string, toolInput any, toolUseID, errorMessage string, options *PostToolUseFailureOptions) HookEventResult {
	if !isHookServiceReady() {
		return noopResult()
	}
	var isInterrupt *bool
	if options != nil {
		isInterrupt = options.IsInterrupt
	}
	input := PostToolUseFailureInput{
		HookInputBase: getCommonFields(),
		HookEventName: "PostToolUseFailure",
		ToolName:      toolName,
		ToolInput:     toolInput,
		ToolUseID:     toolUseID,
		Error:         errorMessage,
		IsInterrupt:   isInterrupt,
	}
	return hooksPort().FireEvent(defaultContext(ctx), input)
}

// FirePermissionRequest 触发 PermissionRequest 事件。
func FirePermissionRequest(ctx context.Context, toolName string, toolInput any) HookEventResult {
	if !isHookServiceReady() {
		return noopResult()
	}
	input := PermissionRequestInput{
		HookInputBase: getCommonFields(),
		HookEventName: "PermissionRequest",
		ToolName:      toolName,
		ToolInput:     toolInput,
	}
	return hooksPort().FireEvent(defaultContext(ctx), input)
}

// ---------------------------------------------------------------------------
// 子代理事件
// ---------------------------------------------------------------------------

// FireSubagentStart 触发 SubagentStart 事件。
func FireSubagentStart(ctx context.Context, agentID, agentType string) HookEventResult {
	if !isHookServiceReady() {
		return noopResult()
	}
	input := SubagentStartInput{
		HookInputBase: getCommonFields(),
		HookEventName: "SubagentStart",
		AgentID:       agentID,
		AgentType:     agentType,
	}
	return hooksPort().FireEvent(defaultContext(ctx), input)
}

// FireSubagentStop 触发 SubagentStop 事件。
func FireSubagentStop(ctx context.Context, agentID, agentType, lastAssistantMessage string) HookEventResult {
	if !isHookServiceReady() {
		return noopResult()
	}
	input := SubagentStopInput{
		HookInputBase: getCommonFields(),
		HookEventName: "SubagentStop",
		// stop 在这里从不被视为续跑：被阻止的 Stop 不会重跑代理，守卫型 hook 必须在第一次触发。
		StopHookActive:       false,
		AgentID:              agentID,
		AgentTranscriptPath:  "",
		AgentType:            agentType,
		LastAssistantMessage: lastAssistantMessage,
	}
	return hooksPort().FireEvent(defaultContext(ctx), input)
}

// FireTaskCreated 触发 TaskCreated 事件。
func FireTaskCreated(ctx context.Context, taskID, subject, description, teammateName string) HookEventResult {
	if !isHookServiceReady() {
		return noopResult()
	}
	input := TaskCreatedInput{
		HookInputBase:   getCommonFields(),
		HookEventName:   "TaskCreated",
		TaskID:          taskID,
		TaskSubject:     subject,
		TaskDescription: description,
		TeammateName:    teammateName,
	}
	return hooksPort().FireEvent(defaultContext(ctx), input)
}

// FireTaskCompleted 触发 TaskCompleted 事件。
func FireTaskCompleted(ctx context.Context, taskID, subject, description, teammateName string) HookEventResult {
	if !isHookServiceReady() {
		return noopResult()
	}
	input := TaskCompletedInput{
		HookInputBase:   getCommonFields(),
		HookEventName:   "TaskCompleted",
		TaskID:          taskID,
		TaskSubject:     subject,
		TaskDescription: description,
		TeammateName:    teammateName,
	}
	return hooksPort().FireEvent(defaultContext(ctx), input)
}

// FireTeammateIdle 触发 TeammateIdle 事件。
func FireTeammateIdle(ctx context.Context, teammateName, lastAssistantMessage string) HookEventResult {
	if !isHookServiceReady() {
		return noopResult()
	}
	input := TeammateIdleInput{
		HookInputBase:        getCommonFields(),
		HookEventName:        "TeammateIdle",
		TeammateName:         teammateName,
		LastAssistantMessage: lastAssistantMessage,
	}
	return hooksPort().FireEvent(defaultContext(ctx), input)
}

// ---------------------------------------------------------------------------
// 生命周期事件
// ---------------------------------------------------------------------------

// FireUserPromptSubmit 触发 UserPromptSubmit 事件，并把附带上下文压缩到更小预算。
func FireUserPromptSubmit(ctx context.Context, prompt string) HookEventResult {
	if !isHookServiceReady() {
		return noopResult()
	}
	input := UserPromptSubmitInput{
		HookInputBase: getCommonFields(),
		HookEventName: "UserPromptSubmit",
		Prompt:        prompt,
	}
	return withCappedContext(hooksPort().FireEvent(defaultContext(ctx), input), maxPromptHookContextChars)
}

type pendingSessionContext struct {
	note string
	at   time.Time
}

const (
	sessionContextLimit = 32
	sessionContextTTL   = 30 * time.Minute
)

var (
	sessionContextMu       sync.Mutex
	pendingSessionContexts = make(map[string]pendingSessionContext)
	sessionContextOrder    []string
)

func rememberSessionContext(key, note string) {
	sessionContextMu.Lock()
	defer sessionContextMu.Unlock()
	if _, exists := pendingSessionContexts[key]; !exists && len(pendingSessionContexts) >= sessionContextLimit {
		if len(sessionContextOrder) > 0 {
			oldest := sessionContextOrder[0]
			sessionContextOrder = sessionContextOrder[1:]
			delete(pendingSessionContexts, oldest)
		}
	}
	if _, exists := pendingSessionContexts[key]; !exists {
		sessionContextOrder = append(sessionContextOrder, key)
	}
	pendingSessionContexts[key] = pendingSessionContext{note: note, at: time.Now()}
}

func sessionContextKey() string {
	hooksPortMu.RLock()
	engineProvider := engineSessionID
	session := sessionInfoProvider
	hooksPortMu.RUnlock()
	if engineProvider != nil {
		if id := engineProvider(); id != "" {
			return id
		}
	}
	if session != nil {
		if id, _, ok := session(); ok {
			return id
		}
	}
	return ""
}

// TakeSessionStartContext 取走某会话暂存的 SessionStart 上下文；过期或不存在返回空串。
func TakeSessionStartContext(sessionID ...string) string {
	key := ""
	if len(sessionID) > 0 && sessionID[0] != "" {
		key = sessionID[0]
	} else {
		key = sessionContextKey()
	}
	sessionContextMu.Lock()
	held, ok := pendingSessionContexts[key]
	if ok {
		delete(pendingSessionContexts, key)
		for i, existing := range sessionContextOrder {
			if existing == key {
				sessionContextOrder = append(sessionContextOrder[:i], sessionContextOrder[i+1:]...)
				break
			}
		}
	}
	sessionContextMu.Unlock()
	if !ok {
		return ""
	}
	if time.Since(held.at) > sessionContextTTL {
		return ""
	}
	return held.note
}

// FireSessionStart 触发 SessionStart 事件；附带上下文按会话暂存，由首个提示取走。
func FireSessionStart(ctx context.Context, source SessionStartSource, model string) HookEventResult {
	if !isHookServiceReady() {
		return noopResult()
	}
	input := SessionStartInput{
		HookInputBase: getCommonFields(),
		HookEventName: "SessionStart",
		Source:        source,
		Model:         model,
	}
	result := hooksPort().FireEvent(defaultContext(ctx), input)
	if result.AdditionalContext != "" {
		key := input.SessionID
		if key == "" {
			key = sessionContextKey()
		}
		rememberSessionContext(key, CapHookContext(CompactSkillReminder(result.AdditionalContext)))
	}
	return result
}

// FireSessionEnd 触发 SessionEnd 事件。
func FireSessionEnd(ctx context.Context, reason SessionEndReason) HookEventResult {
	if !isHookServiceReady() {
		return noopResult()
	}
	input := SessionEndInput{
		HookInputBase: getCommonFields(),
		HookEventName: "SessionEnd",
		Reason:        reason,
	}
	return hooksPort().FireEvent(defaultContext(ctx), input)
}

// FireStop 触发 Stop 事件。
func FireStop(ctx context.Context, lastAssistantMessage string) HookEventResult {
	if !isHookServiceReady() {
		return noopResult()
	}
	input := StopInput{
		HookInputBase: getCommonFields(),
		HookEventName: "Stop",
		// 见 FireSubagentStop：Stop 事件不构成续跑。
		StopHookActive:       false,
		LastAssistantMessage: lastAssistantMessage,
	}
	return hooksPort().FireEvent(defaultContext(ctx), input)
}

// ---------------------------------------------------------------------------
// 通知 / 压缩 / 配置变化 / worktree 事件
// ---------------------------------------------------------------------------

// FireNotification 触发 Notification 事件。
func FireNotification(ctx context.Context, message, notificationType, title string) HookEventResult {
	if !isHookServiceReady() {
		return noopResult()
	}
	input := NotificationInput{
		HookInputBase:    getCommonFields(),
		HookEventName:    "Notification",
		Message:          message,
		Title:            title,
		NotificationType: notificationType,
	}
	return hooksPort().FireEvent(defaultContext(ctx), input)
}

// FirePreCompact 触发 PreCompact 事件。
func FirePreCompact(ctx context.Context, trigger string, customInstructions *string) HookEventResult {
	if !isHookServiceReady() {
		return noopResult()
	}
	input := PreCompactInput{
		HookInputBase:      getCommonFields(),
		HookEventName:      "PreCompact",
		Trigger:            trigger,
		CustomInstructions: customInstructions,
	}
	return hooksPort().FireEvent(defaultContext(ctx), input)
}

// FireConfigChange 触发 ConfigChange 事件。
func FireConfigChange(ctx context.Context, source, filePath string) HookEventResult {
	if !isHookServiceReady() {
		return noopResult()
	}
	input := ConfigChangeInput{
		HookInputBase: getCommonFields(),
		HookEventName: "ConfigChange",
		Source:        source,
		FilePath:      filePath,
	}
	return hooksPort().FireEvent(defaultContext(ctx), input)
}

// FireWorktreeCreate 触发 WorktreeCreate 事件。
func FireWorktreeCreate(ctx context.Context, name string) HookEventResult {
	if !isHookServiceReady() {
		return noopResult()
	}
	input := WorktreeCreateInput{
		HookInputBase: getCommonFields(),
		HookEventName: "WorktreeCreate",
		Name:          name,
	}
	return hooksPort().FireEvent(defaultContext(ctx), input)
}

// FireWorktreeRemove 触发 WorktreeRemove 事件。
func FireWorktreeRemove(ctx context.Context, worktreePath string) HookEventResult {
	if !isHookServiceReady() {
		return noopResult()
	}
	input := WorktreeRemoveInput{
		HookInputBase: getCommonFields(),
		HookEventName: "WorktreeRemove",
		WorktreePath:  worktreePath,
	}
	return hooksPort().FireEvent(defaultContext(ctx), input)
}
