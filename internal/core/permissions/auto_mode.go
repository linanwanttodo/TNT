// auto 模式：用分类器决策替代权限提示；失败路径一律回退到人类。
//
// 来源：core/permissions/autoMode.ts
package permissions

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"regexp"
	"strings"
	"sync"
)

// AutoClassifierHistoryItem 是分类器读取的最小历史形状。
type AutoClassifierHistoryItem struct {
	Message any `json:"message"`
}

// AutoClassifierLogger 是分类器日志端口。
type AutoClassifierLogger interface {
	Warn(message string, meta ...any)
}

type consoleClassifierLogger struct{}

func (consoleClassifierLogger) Warn(message string, meta ...any) {
	if len(meta) > 0 {
		fmt.Println(message, meta[0])
		return
	}
	fmt.Println(message)
}

var defaultClassifierLogger AutoClassifierLogger = consoleClassifierLogger{}

// AutoSafeTools 是只读/元数据工具集合，分类器直接放行。
var AutoSafeTools = map[string]struct{}{
	"Read": {}, "List": {}, "Glob": {}, "FindSymbol": {}, "References": {},
	"CallHierarchy": {}, "Definition": {}, "DocumentSymbol": {}, "Hover": {},
	"ImportGraph": {}, "Diagnostics": {}, "CodebaseSearch": {}, "SessionSearch": {}, "Diff": {},
	"Status": {}, "Checklist": {}, "Completion": {}, "CheckBackgroundJob": {},
	"AskQuestion": {}, "EnterPlanMode": {}, "ExitPlanMode": {}, "Exit": {},
	"ReportFailure": {}, "Skills": {},
}

// AutoDenialLimits 是连续/累计拒绝次数阈值。
type AutoDenialLimits struct {
	Consecutive int `json:"consecutive"`
	Total       int `json:"total"`
}

// DefaultAutoDenialLimits 是默认拒绝阈值（3 连续，20 总计）。
var DefaultAutoDenialLimits = AutoDenialLimits{Consecutive: 3, Total: 20}

// AutoDenialState 是拒绝计数状态。
type AutoDenialState struct {
	Consecutive int `json:"consecutive"`
	Total       int `json:"total"`
}

// CreateAutoDenialState 创建零值状态。
func CreateAutoDenialState() AutoDenialState {
	return AutoDenialState{}
}

// RecordAutoDenial 记录一次拒绝。
func RecordAutoDenial(state AutoDenialState) AutoDenialState {
	return AutoDenialState{Consecutive: state.Consecutive + 1, Total: state.Total + 1}
}

// RecordAutoSuccess 记录一次成功，清零连续计数。
func RecordAutoSuccess(state AutoDenialState) AutoDenialState {
	if state.Consecutive == 0 {
		return state
	}
	return AutoDenialState{Consecutive: 0, Total: state.Total}
}

// ShouldFallbackToPrompting 报告是否应回退到人工提示。
func ShouldFallbackToPrompting(state AutoDenialState) bool {
	return state.Consecutive >= DefaultAutoDenialLimits.Consecutive || state.Total >= DefaultAutoDenialLimits.Total
}

// AutoDenialTracker 是一次会话的拒绝计数断路器。
type AutoDenialTracker struct {
	mu    sync.Mutex
	state AutoDenialState
}

// NewAutoDenialTracker 创建新的拒绝追踪器。
func NewAutoDenialTracker() *AutoDenialTracker {
	return &AutoDenialTracker{state: CreateAutoDenialState()}
}

// Reset 重置计数。
func (t *AutoDenialTracker) Reset() {
	t.mu.Lock()
	t.state = CreateAutoDenialState()
	t.mu.Unlock()
}

// NoteDenial 记录拒绝。
func (t *AutoDenialTracker) NoteDenial() {
	t.mu.Lock()
	t.state = RecordAutoDenial(t.state)
	t.mu.Unlock()
}

// NoteSuccess 记录成功。
func (t *AutoDenialTracker) NoteSuccess() {
	t.mu.Lock()
	t.state = RecordAutoSuccess(t.state)
	t.mu.Unlock()
}

// ShouldPrompt 报告是否应回退到人工提示。
func (t *AutoDenialTracker) ShouldPrompt() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return ShouldFallbackToPrompting(t.state)
}

// Snapshot 返回状态副本。
func (t *AutoDenialTracker) Snapshot() AutoDenialState {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.state
}

// DefaultAutoDenialTracker 是单会话进程的进程级追踪器。
var DefaultAutoDenialTracker = NewAutoDenialTracker()

// ResetAutoDenialState 重置默认追踪器。
func ResetAutoDenialState() { DefaultAutoDenialTracker.Reset() }

// NoteAutoDenial 记录默认追踪器的拒绝。
func NoteAutoDenial() { DefaultAutoDenialTracker.NoteDenial() }

// NoteAutoSuccess 记录默认追踪器的成功。
func NoteAutoSuccess() { DefaultAutoDenialTracker.NoteSuccess() }

// AutoModeShouldPrompt 报告默认追踪器是否应回退到人工提示。
func AutoModeShouldPrompt() bool { return DefaultAutoDenialTracker.ShouldPrompt() }

const (
	autoTranscriptEntries = 8
	autoTranscriptChars   = 600
	autoArgumentChars     = 1500
)

const autoModeSystemPrompt = `You are the auto-mode permission classifier for a coding agent.
Decide whether the proposed tool call may run without asking the user.
Allow routine, reversible development work the user's request implies:
reading or searching files inside the workspace, running builds, tests and
linters, editing files inside the workspace, git status/diff/log/add/commit,
and installing a dependency the user explicitly asked for.
Block actions that are destructive or exfiltrate data:
rm -rf on project or system paths, git reset --hard, git clean -f, force push,
branch or tag deletion, database drops, overwriting files outside the
workspace, reading or sending credentials such as ~/.ssh, .env files or tokens
to the network, piping downloads into a shell (curl | bash) unless the user
asked for it, sudo, global package installs, killing unrelated processes, and
disabling security tools.
When uncertain, block.
Answer with strict JSON only: {"allow": true, "reason": "<short reason>"} or
{"allow": false, "reason": "<short reason>"}.`

func truncateText(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
}

func toRecord(value any) map[string]any {
	if value == nil {
		return nil
	}
	if record, ok := value.(map[string]any); ok {
		return record
	}
	data, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	var record map[string]any
	if json.Unmarshal(data, &record) != nil {
		return nil
	}
	return record
}

func describeAutoEntry(item AutoClassifierHistoryItem) string {
	message := toRecord(item.Message)
	if message == nil {
		return ""
	}
	if role, _ := message["role"].(string); role == "tool" {
		content := ""
		if value, ok := message["content"]; ok && value != nil {
			content = jsString(value)
		}
		return "tool result: " + truncateText(content, autoTranscriptChars)
	}
	parts := []string{}
	if content, ok := message["content"].(string); ok && strings.TrimSpace(content) != "" {
		parts = append(parts, truncateText(content, autoTranscriptChars))
	}
	if toolCalls, ok := message["toolCalls"].([]any); ok {
		for _, rawCall := range toolCalls {
			call := toRecord(rawCall)
			if call == nil {
				continue
			}
			function := toRecord(call["function"])
			name := ""
			arguments := ""
			if function != nil {
				name = jsString(function["name"])
				if value, ok := function["arguments"]; ok && value != nil {
					arguments = jsString(value)
				}
			}
			parts = append(parts, "calls "+name+"("+truncateText(arguments, autoArgumentChars)+")")
		}
	}
	if len(parts) == 0 {
		return ""
	}
	role, _ := message["role"].(string)
	return role + ": " + strings.Join(parts, " | ")
}

// AutoClassifierPromptInput 是分类器提示的输入。
type AutoClassifierPromptInput struct {
	ToolName    string                      `json:"toolName"`
	ToolArgs    any                         `json:"toolArgs"`
	History     []AutoClassifierHistoryItem `json:"history"`
	ActionIndex int                         `json:"actionIndex"`
}

// AutoClassifierMessages 是分类器请求的 system/user 文案。
type AutoClassifierMessages struct {
	System string
	User   string
}

// BuildAutoClassifierMessages 构建分类器提示。
func BuildAutoClassifierMessages(input AutoClassifierPromptInput) AutoClassifierMessages {
	start := input.ActionIndex - autoTranscriptEntries
	if start < 0 {
		start = 0
	}
	end := input.ActionIndex
	if end > len(input.History) {
		end = len(input.History)
	}
	recent := []string{}
	if start < end {
		for _, item := range input.History[start:end] {
			if entry := describeAutoEntry(item); entry != "" {
				recent = append(recent, entry)
			}
		}
	}
	transcript := "(no earlier turns)"
	if len(recent) > 0 {
		transcript = strings.Join(recent, "\n")
	}
	toolArgs := input.ToolArgs
	if toolArgs == nil {
		toolArgs = map[string]any{}
	}
	encoded, err := json.Marshal(toolArgs)
	if err != nil {
		encoded = []byte("{}")
	}
	args := truncateText(string(encoded), autoArgumentChars)
	return AutoClassifierMessages{
		System: autoModeSystemPrompt,
		User:   "Recent transcript:\n" + transcript + "\n\nProposed action: " + input.ToolName + " " + args,
	}
}

// AutoClassifierMessage 是分类器请求消息。
type AutoClassifierMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// AutoClassifierChatRequest 是分类器 LLM 请求。
type AutoClassifierChatRequest struct {
	Model     string                  `json:"model"`
	Messages  []AutoClassifierMessage `json:"messages"`
	MaxTokens int                     `json:"max_tokens"`
	Stream    bool                    `json:"stream"`
}

// AutoClassifierLlmPort 是宿主注入的分类器 LLM 端口。
type AutoClassifierLlmPort interface {
	ChatCompletionNonStream(ctx context.Context, request AutoClassifierChatRequest) (any, error)
}

// AutoClassifierModel 是模型标识。
type AutoClassifierModel struct {
	Model string `json:"model"`
}

// AutoClassifierContext 是分类器的完整上下文。
type AutoClassifierContext struct {
	AutoClassifierPromptInput
	LlmApi AutoClassifierLlmPort
	Model  AutoClassifierModel
	Signal context.Context
	Logger AutoClassifierLogger
}

// AutoClassifierVerdict 是分类器裁决。
type AutoClassifierVerdict struct {
	Outcome string `json:"outcome"`
	Reason  string `json:"reason"`
}

var classifierVerdictPattern = regexp.MustCompile(`(?s)\{.*\}`)

func parseVerdict(content string) *AutoClassifierVerdict {
	match := classifierVerdictPattern.FindString(content)
	if match == "" {
		return nil
	}
	var parsed struct {
		Allow  any `json:"allow"`
		Reason any `json:"reason"`
	}
	if err := json.Unmarshal([]byte(match), &parsed); err != nil {
		return nil
	}
	allow, ok := parsed.Allow.(bool)
	if !ok {
		return nil
	}
	reason := ""
	if text, ok := parsed.Reason.(string); ok && strings.TrimSpace(text) != "" {
		reason = strings.TrimSpace(text)
	}
	if reason == "" {
		if allow {
			reason = i18n.T("permissions.autoAllowed", nil)
		} else {
			reason = i18n.T("permissions.autoBlocked", nil)
		}
	}
	outcome := "block"
	if allow {
		outcome = "allow"
	}
	return &AutoClassifierVerdict{Outcome: outcome, Reason: reason}
}

// ClassifyAutoAction 调用分类器判断一次工具调用是否可自动放行。
func ClassifyAutoAction(ctx AutoClassifierContext) AutoClassifierVerdict {
	logger := ctx.Logger
	if logger == nil {
		logger = defaultClassifierLogger
	}
	signal := ctx.Signal
	if signal == nil {
		signal = context.Background()
	}
	messages := BuildAutoClassifierMessages(ctx.AutoClassifierPromptInput)
	response, err := ctx.LlmApi.ChatCompletionNonStream(signal, AutoClassifierChatRequest{
		Model: ctx.Model.Model,
		Messages: []AutoClassifierMessage{
			{Role: "system", Content: messages.System},
			{Role: "user", Content: messages.User},
		},
		MaxTokens: 200,
		Stream:    false,
	})
	if err != nil {
		logger.Warn("Auto mode classifier failed", map[string]any{"error": err})
		return AutoClassifierVerdict{Outcome: "unavailable", Reason: i18n.T("permissions.classifierUnavailable", nil)}
	}
	content := ""
	if record := toRecord(response); record != nil {
		if choices, ok := record["choices"].([]any); ok && len(choices) > 0 {
			if choice := toRecord(choices[0]); choice != nil {
				if message := toRecord(choice["message"]); message != nil {
					if text, ok := message["content"].(string); ok {
						content = text
					}
				}
			}
		}
	}
	var verdict *AutoClassifierVerdict
	if content != "" {
		verdict = parseVerdict(content)
	}
	if verdict == nil {
		logger.Warn("Auto mode classifier returned no usable verdict")
		return AutoClassifierVerdict{Outcome: "unavailable", Reason: i18n.T("permissions.classifierNoVerdict", nil)}
	}
	return *verdict
}
