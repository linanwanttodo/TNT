// 会话结束后的自动记忆整合：把一次会话学到的内容写进按文件的记忆库，
// 不需要主模型参与写作。规则通道是确定性的；模型通道是可选的 `summarize`
// 角色小模型旁路。两条通道产生同样的候选形状，去重、替代与 journal 共用一条路径。
//
// 来源：extensions/cli/src/memory/sessionConsolidation.ts
package memory

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	corememory "github.com/linanwanttodo/TNT/internal/core/memory"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// DistillRequest 是小模型蒸馏的一次请求。
type DistillRequest struct {
	System string
	User   string
}

// DistillPort 是小模型蒸馏端口：给系统与用户提示，返回模型回答。
type DistillPort func(request DistillRequest) (string, error)

// ConsolidationDeps 是一次整合的输入。
type ConsolidationDeps struct {
	Cwd       string
	Home      string
	Messages  []corememory.SessionMessage
	SessionID string
	// Trigger 是 "background" 或 "manual"。
	Trigger string
	Distill DistillPort
	// Now 是当前时间；零值使用 time.Now()。
	Now time.Time
}

// ConsolidationSummary 是一次整合的结果摘要。
type ConsolidationSummary struct {
	Runs       []corememory.ConsolidationRun `json:"runs"`
	Added      int                           `json:"added"`
	Updated    int                           `json:"updated"`
	Superseded int                           `json:"superseded"`
	Skipped    int                           `json:"skipped"`
	ModelUsed  bool                          `json:"modelUsed"`
}

// contentText 把消息内容（字符串或内容片段数组）拼成纯文本。
func contentText(content any) string {
	if text, ok := content.(string); ok {
		return text
	}
	var parts []any
	switch value := content.(type) {
	case []any:
		parts = value
	case []string:
		for _, part := range value {
			parts = append(parts, part)
		}
	default:
		return ""
	}
	texts := make([]string, 0, len(parts))
	for _, part := range parts {
		if text := partText(part); text != "" {
			texts = append(texts, text)
		}
	}
	return strings.Join(texts, "\n")
}

func partText(part any) string {
	switch value := part.(type) {
	case string:
		return value
	case map[string]any:
		if raw, ok := value["text"]; ok && raw != nil {
			return fmt.Sprint(raw)
		}
		return ""
	case core.MessagePart:
		return value.Text
	default:
		return ""
	}
}

// SessionMessagesFromHistory 返回记忆抽取看到的会话内容。
// hidden 条目（仅模型可见的笔记）被跳过；用户消息取用户真正输入的内容，
// 而不是模型同时收到的 hook 笔记——会话笔记不是用户要求记住的东西。
func SessionMessagesFromHistory(history []core.ChatHistoryItem) []corememory.SessionMessage {
	messages := make([]corememory.SessionMessage, 0)
	for _, item := range history {
		if item.Hidden {
			continue
		}
		role := item.Message.Role
		if role != "user" && role != "assistant" {
			continue
		}
		text := ""
		if role == "user" && item.UserText != "" && strings.TrimSpace(item.UserText) != "" {
			text = item.UserText
		} else {
			text = contentText(item.Message.Content)
		}
		if strings.TrimSpace(text) == "" {
			continue
		}
		messages = append(messages, corememory.SessionMessage{Role: role, Text: text})
	}
	return messages
}

func scopeHeaders(home, cwd string) map[string][]corememory.MemoryHeader {
	byDir := make(map[string][]corememory.MemoryHeader)
	for _, location := range corememory.MemoryLocations(corememory.MemoryLocationOptions{Home: home, Cwd: cwd}) {
		headers := []corememory.MemoryHeader{}
		result := corememory.ScanMemoryDirs([]corememory.MemoryLocation{location}, corememory.ScanOptions{
			Today: corememory.TodayIso(time.Now()),
		})
		headers = append(headers, result.Headers...)
		byDir[location.Dir] = headers
	}
	return byDir
}

// ConsolidateSession 对一组消息做一次整合。
// 纯逻辑在 core/memory/consolidate；这里负责把候选、作用域、可选的模型调用和写入串起来。
func ConsolidateSession(deps ConsolidationDeps) (ConsolidationSummary, error) {
	now := deps.Now
	if now.IsZero() {
		now = time.Now()
	}
	stateFile := corememory.ConsolidationStateFile(deps.Home)
	locations := corememory.MemoryLocations(corememory.MemoryLocationOptions{Home: deps.Home, Cwd: deps.Cwd})
	project, projectOK := corememory.FindLocation(locations, corememory.MemoryScopeProject, "")
	global, globalOK := corememory.FindLocation(locations, corememory.MemoryScopeGlobal, "")

	candidates := corememory.ExtractRuleCandidates(deps.Messages)
	modelUsed := false
	headersByDir := scopeHeaders(deps.Home, deps.Cwd)

	if deps.Distill != nil {
		// 按作用域顺序展开，保持与 TS Map 插入顺序一致（项目在前、全局在后）。
		headers := make([]corememory.MemoryHeader, 0)
		for _, location := range locations {
			headers = append(headers, headersByDir[location.Dir]...)
		}
		transcript := corememory.TranscriptDigest(deps.Messages, corememory.TranscriptDigestOptions{})
		hasSubstance := false
		for _, message := range deps.Messages {
			if message.Role == "user" && utf8.RuneCountInString(strings.TrimSpace(message.Text)) >= 20 {
				hasSubstance = true
				break
			}
		}
		if transcript != "" && hasSubstance {
			system, user := corememory.BuildDistillPrompt(corememory.DistillPromptInput{
				Transcript: transcript,
				Existing:   headers,
			})
			answer, err := deps.Distill(DistillRequest{System: system, User: user})
			if err != nil {
				util.SessionLog.Debug("Memory distillation failed", map[string]any{"error": err})
			} else {
				corememory.RecordModelCall(stateFile, corememory.TodayIso(now))
				modelUsed = true
				parsed := corememory.ParseDistilledMemories(answer)
				candidates = append(parsed, candidates...)
			}
		}
	}

	type candidateGroup struct {
		location   corememory.MemoryLocation
		available  bool
		candidates []corememory.MemoryCandidate
	}
	source := "rules"
	if modelUsed {
		source = "model"
	}
	userCandidates := make([]corememory.MemoryCandidate, 0)
	otherCandidates := make([]corememory.MemoryCandidate, 0)
	for _, candidate := range candidates {
		if candidate.Type == corememory.MemoryTypeUser {
			userCandidates = append(userCandidates, candidate)
		} else {
			otherCandidates = append(otherCandidates, candidate)
		}
	}
	groups := []candidateGroup{
		{location: global, available: globalOK, candidates: userCandidates},
		{location: project, available: projectOK, candidates: otherCandidates},
	}

	runs := make([]corememory.ConsolidationRun, 0)
	skipped := 0
	for _, group := range groups {
		if !group.available || len(group.candidates) == 0 {
			continue
		}
		existing := headersByDir[group.location.Dir]
		plan := corememory.PlanConsolidation(group.candidates, existing)
		skipped += len(plan.Skipped)
		run := corememory.ApplyConsolidationPlan(plan, group.location, corememory.ApplyOptions{
			StateFile: stateFile,
			Now:       now,
			Trigger:   deps.Trigger,
			Source:    source,
			SessionID: deps.SessionID,
		})
		if run != nil {
			runs = append(runs, *run)
		}
	}

	added, updated, superseded := 0, 0, 0
	for _, run := range runs {
		for _, write := range run.Writes {
			switch write.Action {
			case corememory.PlannedActionAdd:
				added++
			case corememory.PlannedActionUpdate:
				updated++
			case corememory.PlannedActionSupersede:
				superseded++
			}
		}
	}
	return ConsolidationSummary{
		Runs:       runs,
		Added:      added,
		Updated:    updated,
		Superseded: superseded,
		Skipped:    skipped,
		ModelUsed:  modelUsed,
	}, nil
}

// RoleModel 是角色模型路由的返回：模型配置与对应的 LLM API。
type RoleModel struct {
	Model  *utils.ModelConfig
	LlmAPI apis.BaseLlmApi
}

// ResolveRoleModel 按角色查找模型（对应 core/services/modelRouting.ts）。
// shortcut: core/services/modelRouting.go（子批次 16.2）落盘前回退到请求给定的模型。
var ResolveRoleModel = func(role string, fallback RoleModel, getModelState func() *engine.ModelState) RoleModel {
	return fallback
}

func modelNameOf(model *utils.ModelConfig) string {
	if model == nil {
		return ""
	}
	if model.Name != "" {
		return model.Name
	}
	return model.Model
}

// smallModelPort 返回小模型通道；不该跑时返回 nil：
// 开关关闭、没有 `summarize` 角色指向不同模型、或当天的调用额度已用完。
// 返回 nil 是常见情况，不消耗任何请求。
func smallModelPort(ctx context.Context) DistillPort {
	if !utils.IsMemoryModelEnabled() {
		return nil
	}
	services, ok := engine.TryEngineServices(ctx)
	if !ok || services == nil || services.Model == nil {
		return nil
	}
	current := services.Model.GetState()
	if current.LlmAPI == nil || current.Model == nil {
		return nil
	}
	routed := ResolveRoleModel(
		"summarize",
		RoleModel{Model: current.Model, LlmAPI: current.LlmAPI},
		func() *engine.ModelState {
			inner, ok := engine.TryEngineServices(ctx)
			if !ok || inner == nil || inner.Model == nil {
				return nil
			}
			state := inner.Model.GetState()
			return &state
		},
	)
	if routed.Model == nil || routed.LlmAPI == nil {
		return nil
	}
	if modelNameOf(routed.Model) == modelNameOf(current.Model) {
		return nil
	}
	stateFile := corememory.ConsolidationStateFile(util.Env.ContinueHome())
	if corememory.ModelCallsOn(stateFile, corememory.TodayIso(time.Now())) >= utils.MemoryModelDailyLimit() {
		return nil
	}
	llmAPI := routed.LlmAPI
	model := routed.Model
	return func(request DistillRequest) (string, error) {
		callCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		maxTokens := 600
		response, err := llmAPI.ChatCompletionNonStream(callCtx, apis.ChatCompletionCreateParams{
			Model: model.Model,
			Messages: []apis.ChatCompletionMessageParam{
				{Role: "system", Content: request.System},
				{Role: "user", Content: request.User},
			},
			MaxTokens: &maxTokens,
			Stream:    false,
			// TS 调用显式带 stream:false（sessionConsolidation.ts），omitempty 会丢字段。
			Extra: map[string]any{"stream": false},
		})
		if err != nil {
			return "", err
		}
		if response == nil || len(response.Choices) == 0 {
			return "", nil
		}
		content := response.Choices[0].Message.Content
		if content == nil {
			return "", nil
		}
		return *content, nil
	}
}

type sessionCursor struct {
	length int
	head   string
}

var (
	consolidationMu sync.Mutex
	inFlight        bool
	cursors         = make(map[string]sessionCursor)
	modelSessions   = make(map[string]struct{})
)

func historyHead(history []core.ChatHistoryItem) string {
	if len(history) == 0 {
		return ""
	}
	first := history[0]
	text := ""
	switch content := first.Message.Content.(type) {
	case string:
		text = content
	case []any:
		parts := make([]string, 0, len(content))
		for _, part := range content {
			switch value := part.(type) {
			case map[string]any:
				if raw, ok := value["text"]; ok && raw != nil {
					parts = append(parts, fmt.Sprint(raw))
				} else {
					parts = append(parts, "")
				}
			case core.MessagePart:
				parts = append(parts, value.Text)
			default:
				parts = append(parts, "")
			}
		}
		text = strings.Join(parts, "\n")
	}
	runes := []rune(text)
	if len(runes) > 200 {
		runes = runes[:200]
	}
	return first.Message.Role + ":" + string(runes)
}

// ConsolidateMemoryAfterTurn 在回合结束时调用。
// 没有事可做时很便宜：规则通道只对新用户消息跑几个正则，模型通道在构造任何请求前就已判定。
// 永不向调用方抛出错误。
func ConsolidateMemoryAfterTurn(ctx context.Context) *ConsolidationSummary {
	consolidationMu.Lock()
	if inFlight {
		consolidationMu.Unlock()
		return nil
	}
	consolidationMu.Unlock()
	if !utils.IsMemoryEnabled() || !utils.IsMemoryAutoEnabled() {
		return nil
	}
	services, ok := engine.TryEngineServices(ctx)
	if !ok || services == nil || services.ChatHistory == nil {
		return nil
	}
	if !services.ChatHistory.IsReady() {
		return nil
	}
	sessionID := strings.TrimSpace(services.ChatHistory.GetSessionID())
	history := services.ChatHistory.GetHistory()
	head := historyHead(history)
	// 没有会话 id 时游标按对话本身定位，这样在一个进程里切换会话
	// 不会跳过新对话的开场消息。
	cursorKey := "history:" + head
	if sessionID != "" {
		cursorKey = "id:" + sessionID
	}
	consolidationMu.Lock()
	previous, hasPrevious := cursors[cursorKey]
	inFlight = true
	consolidationMu.Unlock()
	start := 0
	if hasPrevious && previous.head == head && previous.length <= len(history) {
		start = previous.length
	}
	messages := SessionMessagesFromHistory(history[start:])
	hasUser := false
	for _, message := range messages {
		if message.Role == "user" {
			hasUser = true
			break
		}
	}
	if !hasUser {
		consolidationMu.Lock()
		cursors[cursorKey] = sessionCursor{length: len(history), head: head}
		inFlight = false
		consolidationMu.Unlock()
		return nil
	}

	defer func() {
		consolidationMu.Lock()
		inFlight = false
		consolidationMu.Unlock()
	}()

	modelKey := cursorKey
	if sessionID != "" {
		modelKey = sessionID
	}
	consolidationMu.Lock()
	_, usedModelBefore := modelSessions[modelKey]
	consolidationMu.Unlock()
	var distill DistillPort
	if !usedModelBefore {
		distill = smallModelPort(ctx)
	}
	cwd, _ := os.Getwd()
	summary, err := ConsolidateSession(ConsolidationDeps{
		Cwd:       cwd,
		Home:      util.Env.ContinueHome(),
		Messages:  messages,
		SessionID: sessionID,
		Trigger:   "background",
		Distill:   distill,
	})
	if err != nil {
		util.SessionLog.Debug("Memory consolidation failed", map[string]any{"error": err})
		return nil
	}
	consolidationMu.Lock()
	if summary.ModelUsed {
		modelSessions[modelKey] = struct{}{}
	}
	cursors[cursorKey] = sessionCursor{length: len(history), head: head}
	consolidationMu.Unlock()
	return &summary
}

// ConsolidateMemoryNowOptions 是 ConsolidateMemoryNow 的选项。
type ConsolidateMemoryNowOptions struct {
	Cwd     string
	History []core.ChatHistoryItem
	// SessionID 为空时回退到宿主持有的会话 id。
	SessionID string
}

// ConsolidateMemoryNow 是手动 `/memory consolidate` 路径：立即跑同一套整合。
func ConsolidateMemoryNow(ctx context.Context, options *ConsolidateMemoryNowOptions) *ConsolidationSummary {
	var history []core.ChatHistoryItem
	var sessionID string
	if options != nil {
		history = options.History
		sessionID = options.SessionID
	}
	if services, ok := engine.TryEngineServices(ctx); ok && services != nil && services.ChatHistory != nil {
		if history == nil {
			history = services.ChatHistory.GetHistory()
		}
		if sessionID == "" {
			sessionID = services.ChatHistory.GetSessionID()
		}
	}
	if history == nil {
		return nil
	}
	messages := SessionMessagesFromHistory(history)
	distill := smallModelPort(ctx)
	cwd := ""
	if options != nil {
		cwd = options.Cwd
	}
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	summary, err := ConsolidateSession(ConsolidationDeps{
		Cwd:       cwd,
		Home:      util.Env.ContinueHome(),
		Messages:  messages,
		SessionID: sessionID,
		Trigger:   "manual",
		Distill:   distill,
	})
	if err != nil {
		util.SessionLog.Debug("Memory consolidation failed", map[string]any{"error": err})
		return nil
	}
	return &summary
}

// ResetConsolidationState 清空进行中标记、游标与模型会话记录（测试用）。
func ResetConsolidationState() {
	consolidationMu.Lock()
	inFlight = false
	cursors = make(map[string]sessionCursor)
	modelSessions = make(map[string]struct{})
	consolidationMu.Unlock()
}
