// 文件用途：fork 子代理继承父上下文（系统提示前缀、最近历史、只读默认）的测试。
package subagent

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

type testSubagentHarness struct {
	mu       sync.Mutex
	sessions map[string]*SessionSnapshot
	seq      int
}

// installTestExecutorHarness 隔离子代理会话存储与事件总线，测试结束恢复全局钩子。
func installTestExecutorHarness(t *testing.T) *testSubagentHarness {
	t.Helper()
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	h := &testSubagentHarness{sessions: map[string]*SessionSnapshot{}}
	prevSave := SaveSubagentSessionHook
	prevUpdate := UpdateSubagentSessionHook
	prevLoad := LoadSessionHook
	prevTurn := RunAgentTurnHook
	prevPublish := PublishAgentEvent
	prevMember := GetCurrentTeamRunMemberHook
	prevTeam := GetSessionActiveTeamHook
	prevTeams := LoadTeamsHook
	GetCurrentTeamRunMemberHook = nil
	GetSessionActiveTeamHook = nil
	LoadTeamsHook = nil
	SaveSubagentSessionHook = func(parentSessionID, subagentType string, history []core.ChatHistoryItem, delegationDepth int) *SessionSnapshot {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.seq++
		id := fmt.Sprintf("child-%d", h.seq)
		session := &SessionSnapshot{
			SessionID:       id,
			ParentSessionID: parentSessionID,
			SubagentType:    subagentType,
			History:         append([]core.ChatHistoryItem{}, history...),
			DelegationDepth: delegationDepth,
		}
		h.sessions[id] = session
		copied := *session
		return &copied
	}
	UpdateSubagentSessionHook = func(sessionID string, patch SubagentSessionPatch) *SessionSnapshot {
		h.mu.Lock()
		defer h.mu.Unlock()
		session, ok := h.sessions[sessionID]
		if !ok {
			return nil
		}
		if patch.History != nil {
			session.History = append([]core.ChatHistoryItem{}, patch.History...)
		}
		copied := *session
		return &copied
	}
	LoadSessionHook = func(sessionID string) *SessionSnapshot {
		h.mu.Lock()
		defer h.mu.Unlock()
		session, ok := h.sessions[sessionID]
		if !ok {
			return nil
		}
		copied := *session
		return &copied
	}
	PublishAgentEvent = func(map[string]any) {}
	t.Cleanup(func() {
		SaveSubagentSessionHook = prevSave
		UpdateSubagentSessionHook = prevUpdate
		LoadSessionHook = prevLoad
		RunAgentTurnHook = prevTurn
		PublishAgentEvent = prevPublish
		GetCurrentTeamRunMemberHook = prevMember
		GetSessionActiveTeamHook = prevTeam
		LoadTeamsHook = prevTeams
		ResetSubagentLimiter(8)
		ResetPowerPolicyRuntime()
		ResetVerificationNudge()
	})
	return h
}

func testAllowAll() permissions.ToolPermissions {
	return permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{{Tool: "*", Permission: permissions.PermissionAllow}}}
}

func testParentContext(systemMessage string) *AgentRunContext {
	return &AgentRunContext{
		ID:              "parent",
		DelegationDepth: 0,
		SystemMessage:   systemMessage,
		Permissions:     testAllowAll(),
		Mode:            permissions.PermissionModeDefault,
		AbortSignal:     context.Background(),
		Advertise: permissions.AdvertiseBasis{
			Permissions: testAllowAll(),
			IsHeadless:  false,
			Mode:        permissions.PermissionModeDefault,
		},
	}
}

func testAgentState(name string) *ModelServiceState {
	return &ModelServiceState{
		Model: &SubAgentModel{
			Name:        name,
			ChatOptions: &ChatOptions{BaseSystemMessage: "sub persona"},
		},
	}
}

func assistantMessage(content string) core.ChatHistoryItem {
	return core.ChatHistoryItem{Message: core.ChatMessage{Role: "assistant", Content: content}}
}

func historyText(history []core.ChatHistoryItem) []string {
	texts := make([]string, 0, len(history))
	for _, item := range history {
		text, _ := item.Message.Content.(string)
		texts = append(texts, text)
	}
	return texts
}

func TestForkSystemMessageSharesParentPrefix(t *testing.T) {
	parent := "You are TNT.\nFollow the repository rules."
	child := ForkSystemMessage(parent, "Read-only explorer.")
	if !strings.HasPrefix(child, parent) {
		t.Fatalf("子提示没有保留父前缀:\n%s", child)
	}
	if !strings.Contains(child, "Read-only explorer.") || !strings.Contains(child, ForkInstructionNotice) {
		t.Fatalf("子提示缺少 persona 或 fork 说明:\n%s", child)
	}
}

func TestBuildForkContextKeepsAllHistoryWithinBudget(t *testing.T) {
	parentHistory := []core.ChatHistoryItem{
		userMessage("open the parser"),
		assistantMessage("opened it"),
		userMessage("why does it fail"),
		assistantMessage("the guard is missing"),
	}
	forked := BuildForkContext(parentHistory, "fix the guard", ForkContextOptions{
		ParentSystemMessage: "parent prompt",
		Persona:             "implementer",
	})
	if forked.Truncated || forked.DroppedItems != 0 {
		t.Fatalf("不应截断: truncated=%v dropped=%d", forked.Truncated, forked.DroppedItems)
	}
	if len(forked.History) != len(parentHistory)+1 {
		t.Fatalf("history len = %d, want %d", len(forked.History), len(parentHistory)+1)
	}
	for i, item := range parentHistory {
		got, _ := forked.History[i].Message.Content.(string)
		want, _ := item.Message.Content.(string)
		if got != want {
			t.Fatalf("history[%d] = %q, want %q", i, got, want)
		}
	}
	last := forked.History[len(forked.History)-1]
	text, _ := last.Message.Content.(string)
	if last.Message.Role != "user" || !strings.Contains(text, "fix the guard") || !strings.HasPrefix(text, ForkInstructionPrefix) {
		t.Fatalf("最后一条应是指令消息: role=%s content=%q", last.Message.Role, text)
	}
	if !strings.HasPrefix(forked.SystemMessage, "parent prompt") {
		t.Fatalf("system message = %q", forked.SystemMessage)
	}
}

func TestBuildForkContextTruncatesToBudgetAndTurns(t *testing.T) {
	parentHistory := []core.ChatHistoryItem{}
	for i := 0; i < 8; i++ {
		parentHistory = append(parentHistory,
			userMessage(fmt.Sprintf("turn %d: %s", i, strings.Repeat("context words ", 30))),
			assistantMessage(fmt.Sprintf("answer %d: %s", i, strings.Repeat("details here ", 30))),
		)
	}
	total := utils.CountChatHistoryTokens(parentHistory, utils.ModelConfig{})
	budget := total / 3
	forked := BuildForkContext(parentHistory, "continue", ForkContextOptions{
		ParentSystemMessage: "prompt",
		MaxContextTokens:    budget,
	})
	if !forked.Truncated || forked.DroppedItems == 0 {
		t.Fatalf("应按预算截断: truncated=%v dropped=%d", forked.Truncated, forked.DroppedItems)
	}
	if forked.History[0].Message.Role != "user" {
		text, _ := forked.History[0].Message.Content.(string)
		t.Fatalf("保留历史必须从用户轮起点开始: role=%s content=%.40q", forked.History[0].Message.Role, text)
	}
	kept := forked.History[:len(forked.History)-1]
	if tokens := utils.CountChatHistoryTokens(kept, utils.ModelConfig{}); tokens > budget {
		t.Fatalf("保留历史 tokens = %d, budget = %d", tokens, budget)
	}
	if len(forked.History) >= len(parentHistory)+1 {
		t.Fatal("截断后不应保留全部父历史")
	}

	turnLimited := BuildForkContext(parentHistory, "continue", ForkContextOptions{
		ParentSystemMessage: "prompt",
		RecentTurns:         3,
		MaxContextTokens:    total,
	})
	userTurns := 0
	for _, item := range turnLimited.History[:len(turnLimited.History)-1] {
		if item.Message.Role == "user" {
			userTurns++
		}
	}
	if userTurns != 3 {
		t.Fatalf("保留用户轮数 = %d, want 3", userTurns)
	}
}

func TestBuildForkContextPrependsSummaryWhenTruncated(t *testing.T) {
	parentHistory := []core.ChatHistoryItem{}
	for i := 0; i < 6; i++ {
		parentHistory = append(parentHistory,
			userMessage(fmt.Sprintf("turn %d %s", i, strings.Repeat("words ", 40))),
			assistantMessage(fmt.Sprintf("reply %d %s", i, strings.Repeat("words ", 40))),
		)
	}
	forked := BuildForkContext(parentHistory, "finish it", ForkContextOptions{
		MaxContextTokens: utils.CountChatHistoryTokens(parentHistory, utils.ModelConfig{}) / 4,
		Summary:          "the parser guard was already located",
	})
	if !forked.Truncated {
		t.Fatal("超过预算应触发截断")
	}
	first, _ := forked.History[0].Message.Content.(string)
	if !strings.Contains(first, "the parser guard was already located") {
		t.Fatalf("截断后应插入摘要: %q", first)
	}
}

func TestForkRestrictionDefaultsToReadOnly(t *testing.T) {
	if got := ForkRestriction(nil, false); got == nil || *got != RestrictionReadonly {
		t.Fatalf("默认应是只读: %v", got)
	}
	if got := ForkRestriction(nil, true); got != nil {
		t.Fatalf("显式允许写入时不应限制: %v", *got)
	}
	noWrites := RestrictionNoWrites
	if got := ForkRestriction(&noWrites, true); got == nil || *got != RestrictionNoWrites {
		t.Fatalf("调用方限制应沿用: %v", got)
	}
}

func TestExecuteSubAgentForkInheritsSystemPromptAndHistory(t *testing.T) {
	installTestExecutorHarness(t)
	parentHistory := []core.ChatHistoryItem{
		userMessage("the parser drops empty input"),
		assistantMessage("I found the guard in parser.go"),
	}
	var capturedSystem string
	var capturedHistory []core.ChatHistoryItem
	var capturedPermissions permissions.ToolPermissions
	RunAgentTurnHook = func(ctx context.Context, request AgentTurnRequest) error {
		capturedSystem = request.Overrides.SystemMessage
		capturedPermissions = request.Overrides.Permissions
		capturedHistory = request.ChatHistory.GetHistory()
		request.ChatHistory.AddAssistantMessage(`{"ok": true}`, nil, nil, "")
		return nil
	}
	result := ExecuteSubAgent(context.Background(), SubAgentExecutionOptions{
		Agent:           testAgentState("implementer"),
		Prompt:          "add the empty-input guard",
		ParentSessionID: "parent",
		ParentContext:   testParentContext("parent system prompt"),
		AbortContext:    context.Background(),
		Fork: &ForkRequest{
			ParentHistory: parentHistory,
			RecentTurns:   4,
		},
	})
	if result == nil || !result.Success {
		t.Fatalf("result = %+v", result)
	}
	if !strings.HasPrefix(capturedSystem, "parent system prompt") {
		t.Fatalf("fork 子代理应复用父系统提示前缀: %q", capturedSystem)
	}
	texts := historyText(capturedHistory)
	if len(texts) < len(parentHistory)+1 {
		t.Fatalf("继承历史不足: %v", texts)
	}
	if texts[0] != "the parser drops empty input" {
		t.Fatalf("第一条继承历史 = %q", texts[0])
	}
	last := texts[len(texts)-1]
	if !strings.Contains(last, "add the empty-input guard") {
		t.Fatalf("最后一条应是 fork 指令: %q", last)
	}
	if !toolExcluded(capturedPermissions, "Edit") || !toolExcluded(capturedPermissions, "Bash") {
		t.Fatalf("fork 默认只读，应排除写工具与 Bash: %+v", capturedPermissions)
	}
}

func toolExcluded(perms permissions.ToolPermissions, tool string) bool {
	for _, policy := range perms.Policies {
		if policy.Tool == tool && policy.Permission == permissions.PermissionExclude {
			return true
		}
	}
	return false
}
