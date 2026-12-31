// 异步（后台）子 agent 执行器：注册后台运行、串行化同一会话的启动链、
// 把完成事件发布到总线并注入父会话历史。
//
// 来源：core/subagent/asyncExecutor.ts
package subagent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/realm"
	subagentruntime "github.com/linanwanttodo/TNT/internal/core/subagent/runtime"
)

// SubagentRunStatus 是后台运行的状态。
type SubagentRunStatus string

const (
	RunStatusPending      SubagentRunStatus = "pending"
	RunStatusRunning      SubagentRunStatus = "running"
	RunStatusWaitingInput SubagentRunStatus = "waiting_input"
	RunStatusDone         SubagentRunStatus = "done"
	RunStatusFailed       SubagentRunStatus = "failed"
	RunStatusCancelled    SubagentRunStatus = "cancelled"
)

// SubagentRuntimeConfig 是随运行保存的运行配置。
type SubagentRuntimeConfig struct {
	MaxTurns       *int
	AllowedTools   []string
	PermissionMode *permissions.PermissionMode
	Skills         []string
	Isolation      *string
	Fork           *ForkRequest
	OutputSchema   json.RawMessage
	SchemaMode     SchemaMode
}

// SubagentRun 是一次子 agent 运行的实时句柄。
type SubagentRun struct {
	RunID              string
	SessionID          string
	ParentSessionID    string
	RealmID            RealmID
	AgentType          string
	Agent              *ModelServiceState
	ParentContext      *AgentRunContext
	MaxDelegationDepth *int
	Config             SubagentRuntimeConfig
	Status             SubagentRunStatus
	PendingMessages    []string
	Result             *SubAgentResult
	TeamRunID          string
	Context            context.Context
	Cancel             context.CancelFunc
}

// SessionSnapshot 是会话存储的最小镜像；真实实现由 hook 接到 session 包。
type SessionSnapshot struct {
	SessionID               string
	ParentSessionID         string
	SubagentType            string
	History                 []core.ChatHistoryItem
	PendingSubagentMessages []string
	DelegationDepth         int
	Usage                   *core.SessionUsage
}

// SubagentSessionPatch 是更新会话的部分字段。
type SubagentSessionPatch struct {
	History         []core.ChatHistoryItem
	ModelName       *string
	PendingMessages []string
	Notice          string
	// PendingMessagesSet 区分「未设置」与「设置为空切片」。
	PendingMessagesSet bool
}

var (
	sessionHookMu             sync.Mutex
	memorySessions            = map[string]*SessionSnapshot{}
	sessionSeq                int64
	SaveSubagentSessionHook   func(parentSessionID, subagentType string, history []core.ChatHistoryItem, delegationDepth int) *SessionSnapshot
	UpdateSubagentSessionHook func(sessionID string, patch SubagentSessionPatch) *SessionSnapshot
	LoadSessionHook           func(sessionID string) *SessionSnapshot
)

func cloneHistory(history []core.ChatHistoryItem) []core.ChatHistoryItem {
	if history == nil {
		return []core.ChatHistoryItem{}
	}
	copied := make([]core.ChatHistoryItem, 0, len(history))
	for _, item := range history {
		next := item
		next.ContextItems = append([]core.ContextItemWithID{}, item.ContextItems...)
		copied = append(copied, next)
	}
	return copied
}

// SaveSubagentSession 保存一个新的子会话（默认使用内存存储，由 session 包注入钩子替换）。
func SaveSubagentSession(parentSessionID, subagentType string, history []core.ChatHistoryItem, delegationDepth int) *SessionSnapshot {
	if SaveSubagentSessionHook != nil {
		return SaveSubagentSessionHook(parentSessionID, subagentType, history, delegationDepth)
	}
	sessionHookMu.Lock()
	defer sessionHookMu.Unlock()
	sessionSeq++
	id := fmt.Sprintf("subagent-session-%d", sessionSeq)
	snapshot := &SessionSnapshot{
		SessionID:       id,
		ParentSessionID: parentSessionID,
		SubagentType:    subagentType,
		History:         cloneHistory(history),
		DelegationDepth: delegationDepth,
	}
	memorySessions[id] = snapshot
	copied := *snapshot
	return &copied
}

// UpdateSubagentSession 更新会话的转录或待处理消息。
func UpdateSubagentSession(sessionID string, patch SubagentSessionPatch) *SessionSnapshot {
	if UpdateSubagentSessionHook != nil {
		return UpdateSubagentSessionHook(sessionID, patch)
	}
	sessionHookMu.Lock()
	defer sessionHookMu.Unlock()
	session, ok := memorySessions[sessionID]
	if !ok {
		return nil
	}
	if patch.History != nil {
		session.History = cloneHistory(patch.History)
	}
	if patch.PendingMessagesSet {
		session.PendingSubagentMessages = append([]string{}, patch.PendingMessages...)
	}
	copied := *session
	return &copied
}

// LoadSessionByID 按 id 读取会话（默认内存存储）。
func LoadSessionByID(sessionID string) *SessionSnapshot {
	if LoadSessionHook != nil {
		return LoadSessionHook(sessionID)
	}
	sessionHookMu.Lock()
	defer sessionHookMu.Unlock()
	session, ok := memorySessions[sessionID]
	if !ok {
		return nil
	}
	copied := *session
	copied.History = cloneHistory(session.History)
	copied.PendingSubagentMessages = append([]string{}, session.PendingSubagentMessages...)
	return &copied
}

var (
	runRegistryMu sync.Mutex
	runRegistry   = map[string]*SubagentRun{}
	runSessionIdx = map[string]string{}
	runSeq        int64
)

// ForkRealm 在进程级 realm 树上从父 realm 分叉出一个子 realm。
func ForkRealm(parent RealmID) RealmID {
	id, err := realm.RealmTreeSingleton.Fork(parent)
	if err != nil {
		return parent
	}
	return id
}

func createSubagentRun(options struct {
	SessionID          string
	ParentSessionID    string
	RealmID            RealmID
	Agent              *ModelServiceState
	ParentContext      *AgentRunContext
	MaxDelegationDepth *int
	Config             SubagentRuntimeConfig
	TeamRunID          string
}) *SubagentRun {
	ctx, cancel := context.WithCancel(context.Background())
	seq := atomic.AddInt64(&runSeq, 1)
	runID := fmt.Sprintf("run-%d", seq)
	agentType := "agent"
	if options.Agent != nil && options.Agent.Model != nil && options.Agent.Model.Name != "" {
		agentType = options.Agent.Model.Name
	}
	run := &SubagentRun{
		RunID:              runID,
		SessionID:          options.SessionID,
		ParentSessionID:    options.ParentSessionID,
		RealmID:            options.RealmID,
		AgentType:          agentType,
		Agent:              options.Agent,
		ParentContext:      options.ParentContext,
		MaxDelegationDepth: options.MaxDelegationDepth,
		Config:             options.Config,
		Status:             RunStatusPending,
		PendingMessages:    []string{},
		Context:            ctx,
		Cancel:             cancel,
	}
	runRegistryMu.Lock()
	runRegistry[runID] = run
	runSessionIdx[options.SessionID] = runID
	runRegistryMu.Unlock()
	return run
}

func updateSubagentRun(runID string, update func(run *SubagentRun)) {
	runRegistryMu.Lock()
	defer runRegistryMu.Unlock()
	if run, ok := runRegistry[runID]; ok {
		update(run)
	}
}

// GetSubagentRun 按 run id 返回运行句柄。
func GetSubagentRun(runID string) *SubagentRun {
	runRegistryMu.Lock()
	defer runRegistryMu.Unlock()
	return runRegistry[runID]
}

// FindSubagentRunBySessionID 按子会话 id 查找运行句柄。
func FindSubagentRunBySessionID(sessionID string) *SubagentRun {
	runRegistryMu.Lock()
	defer runRegistryMu.Unlock()
	if runID, ok := runSessionIdx[sessionID]; ok {
		return runRegistry[runID]
	}
	return nil
}

// ListSubagentRuns 返回全部运行句柄快照。
func ListSubagentRuns() []*SubagentRun {
	runRegistryMu.Lock()
	defer runRegistryMu.Unlock()
	out := make([]*SubagentRun, 0, len(runRegistry))
	for _, run := range runRegistry {
		out = append(out, run)
	}
	return out
}

func clearSubagentRuns() {
	runRegistryMu.Lock()
	defer runRegistryMu.Unlock()
	runRegistry = map[string]*SubagentRun{}
	runSessionIdx = map[string]string{}
}

// PublishAgentEvent 是 agent 事件总线钩子；真实总线由宿主注入。
var PublishAgentEvent = func(event map[string]any) {}

var (
	executionChainsMu sync.Mutex
	executionChains   = map[string]chan struct{}{}
)

// AsyncSubAgentOptions 是派发后台子 agent 的选项。
type AsyncSubAgentOptions struct {
	SubagentRuntimeConfig
	Agent              *ModelServiceState
	Prompt             string
	ParentSessionID    string
	ParentContext      *AgentRunContext
	MaxDelegationDepth *int
	AsTeamMember       bool
	MemberTimeoutMs    *int64
	OnOutputUpdate     func(output string)
	TeamRunID          string
}

// AsyncSubAgentDispatchResult 是派发结果。
type AsyncSubAgentDispatchResult struct {
	RunID     string            `json:"runId"`
	SessionID string            `json:"sessionId"`
	RealmID   RealmID           `json:"realmId"`
	Status    SubagentRunStatus `json:"status"`
}

// ResumeSubagentOptions 是恢复子 agent 运行的选项。
type ResumeSubagentOptions struct {
	SubagentRuntimeConfig
	Agent              *ModelServiceState
	ParentSessionID    string
	ParentContext      *AgentRunContext
	MaxDelegationDepth *int
	MemberTimeoutMs    *int64
	TeamRunID          string
	RequesterSessionID string
}

func registerRun(run *SubagentRun) {
	RegisterBackgroundSubagentRun(run.RunID, run.ParentSessionID, func() bool {
		return StopSubagentRun(run.RunID, run.ParentSessionID)
	})
}

// enqueue 串行执行同一会话的启动链：前一个完成后才轮到下一个。
func enqueue(sessionID string, task func()) {
	executionChainsMu.Lock()
	previous := executionChains[sessionID]
	done := make(chan struct{})
	executionChains[sessionID] = done
	executionChainsMu.Unlock()
	go func() {
		if previous != nil {
			<-previous
		}
		defer func() {
			close(done)
			executionChainsMu.Lock()
			if executionChains[sessionID] == done {
				delete(executionChains, sessionID)
			}
			executionChainsMu.Unlock()
		}()
		task()
	}()
}

func publishCompletion(run *SubagentRun, result SubAgentResult) {
	summary := "Subagent failed."
	if result.Success {
		summary = utf16Slice(result.Response, 1000)
	} else if result.Error != "" {
		summary = result.Error
	}
	outcome := "failed"
	if run.Status == RunStatusCancelled {
		outcome = "cancelled"
	} else if result.Success {
		outcome = "finished"
	}
	PublishAgentEvent(map[string]any{
		"type":      "notice",
		"sessionId": run.ParentSessionID,
		"turnId":    run.RunID,
		"seq":       2,
		"timestamp": nowMillis(),
		"message":   fmt.Sprintf("Subagent %s (%s) %s.\n%s\nUse TaskOutput for the full report.", run.AgentType, run.SessionID, outcome, summary),
	})
	InjectSubagentCompletion(context.Background(), run, result)
}

func publishSteer(run *SubagentRun, message string) {
	PublishAgentEvent(map[string]any{
		"type":           "subagent.steered",
		"sessionId":      run.ParentSessionID,
		"turnId":         run.RunID,
		"seq":            1,
		"timestamp":      nowMillis(),
		"agentName":      run.AgentType,
		"childSessionId": run.SessionID,
		"content":        message,
	})
}

func nowMillis() int64 { return time.Now().UnixMilli() }

func userMessage(content string) core.ChatHistoryItem {
	return core.ChatHistoryItem{
		Message:      core.ChatMessage{Role: "user", Content: content},
		ContextItems: []core.ContextItemWithID{},
	}
}

func loadedHistory(sessionID string) []core.ChatHistoryItem {
	session := LoadSessionByID(sessionID)
	if session == nil {
		return []core.ChatHistoryItem{}
	}
	return cloneHistory(session.History)
}

func persistHistory(sessionID string, history []core.ChatHistoryItem, modelName *string) {
	UpdateSubagentSession(sessionID, SubagentSessionPatch{History: history, ModelName: modelName})
}

func consumePendingMessages(sessionID string, history []core.ChatHistoryItem) ([]core.ChatHistoryItem, int) {
	session := LoadSessionByID(sessionID)
	if session == nil || len(session.PendingSubagentMessages) == 0 {
		return history, 0
	}
	pending := session.PendingSubagentMessages
	nextHistory := append(append([]core.ChatHistoryItem{}, history...), make([]core.ChatHistoryItem, 0, len(pending))...)
	for _, message := range pending {
		nextHistory = append(nextHistory, userMessage(message))
	}
	UpdateSubagentSession(sessionID, SubagentSessionPatch{
		History:            nextHistory,
		PendingMessages:    []string{},
		PendingMessagesSet: true,
	})
	return nextHistory, len(pending)
}

func persistPendingMessage(sessionID, message string) {
	session := LoadSessionByID(sessionID)
	if session == nil {
		return
	}
	pending := append(append([]string{}, session.PendingSubagentMessages...), message)
	UpdateSubagentSession(sessionID, SubagentSessionPatch{
		History:            session.History,
		PendingMessages:    pending,
		PendingMessagesSet: true,
	})
}

func isCancelledRun(run *SubagentRun) bool {
	runRegistryMu.Lock()
	defer runRegistryMu.Unlock()
	return run.Status == RunStatusCancelled
}

func runStatus(run *SubagentRun) SubagentRunStatus {
	runRegistryMu.Lock()
	defer runRegistryMu.Unlock()
	return run.Status
}

func startRun(run *SubagentRun, history []core.ChatHistoryItem, memberTimeoutMs *int64, onOutputUpdate func(string)) {
	if isCancelledRun(run) {
		UnregisterBackgroundSubagentRun(run.RunID)
		return
	}
	history, _ = consumePendingMessages(run.SessionID, history)
	runRegistryMu.Lock()
	run.PendingMessages = nil
	run.Status = RunStatusRunning
	runRegistryMu.Unlock()

	var lastPersist int64
	latestHistory := history
	historyDirty := false
	persistLatest := func() {
		if !historyDirty {
			return
		}
		historyDirty = false
		var modelName *string
		if run.Agent != nil && run.Agent.Model != nil {
			if run.Agent.Model.Model != "" {
				value := run.Agent.Model.Model
				modelName = &value
			} else if run.Agent.Model.Name != "" {
				value := run.Agent.Model.Name
				modelName = &value
			}
		}
		persistHistory(run.SessionID, latestHistory, modelName)
	}

	prompt := run.AgentType
	if len(history) > 0 {
		if text, ok := history[len(history)-1].Message.Content.(string); ok {
			prompt = text
		}
	}
	options := SubAgentExecutionOptions{
		Agent:              run.Agent,
		Prompt:             prompt,
		ParentSessionID:    run.ParentSessionID,
		AbortContext:       run.Context,
		ParentContext:      run.ParentContext,
		MaxDelegationDepth: run.MaxDelegationDepth,
		MemberTimeoutMs:    memberTimeoutMs,
		ChildSessionID:     &run.SessionID,
		InitialHistory:     history,
		Runtime:            run,
		RealmID:            &run.RealmID,
		MaxTurns:           run.Config.MaxTurns,
		AllowedTools:       run.Config.AllowedTools,
		PermissionMode:     run.Config.PermissionMode,
		Skills:             run.Config.Skills,
		Isolation:          run.Config.Isolation,
		Fork:               run.Config.Fork,
		OutputSchema:       run.Config.OutputSchema,
		SchemaMode:         run.Config.SchemaMode,
		OnOutputUpdate:     onOutputUpdate,
		OnHistoryUpdate: func(nextHistory []core.ChatHistoryItem) {
			latestHistory = nextHistory
			historyDirty = true
			now := nowMillis()
			if now-lastPersist < 250 {
				return
			}
			lastPersist = now
			persistLatest()
		},
	}
	result := ExecuteSubAgent(context.Background(), options)
	persistLatest()
	status := runStatus(run)
	if status == RunStatusWaitingInput {
		return
	}
	if isCancelledRun(run) {
		UnregisterBackgroundSubagentRun(run.RunID)
		return
	}
	runRegistryMu.Lock()
	pending := run.PendingMessages
	run.PendingMessages = nil
	runRegistryMu.Unlock()
	if len(pending) > 0 {
		admittedHistory, consumed := consumePendingMessages(run.SessionID, loadedHistory(run.SessionID))
		nextHistory := admittedHistory
		if consumed == 0 {
			for _, message := range pending {
				nextHistory = append(nextHistory, userMessage(message))
			}
		}
		startRun(run, nextHistory, memberTimeoutMs, onOutputUpdate)
		return
	}
	var runResult SubAgentResult
	if result != nil {
		runResult = *result
	}
	nextStatus := RunStatusFailed
	if runResult.Success {
		nextStatus = RunStatusDone
	}
	updateSubagentRun(run.RunID, func(r *SubagentRun) {
		r.Status = nextStatus
		r.Result = &runResult
	})
	UnregisterBackgroundSubagentRun(run.RunID)
	publishCompletion(run, runResult)
}

func resumedRuntimeConfig(options ResumeSubagentOptions, existing *SubagentRun) SubagentRuntimeConfig {
	var config SubagentRuntimeConfig
	if existing != nil {
		config = existing.Config
	}
	if options.MaxTurns != nil {
		config.MaxTurns = options.MaxTurns
	}
	if options.AllowedTools != nil {
		config.AllowedTools = options.AllowedTools
	}
	if options.PermissionMode != nil {
		config.PermissionMode = options.PermissionMode
	}
	if options.Skills != nil {
		config.Skills = options.Skills
	}
	if options.Isolation != nil {
		config.Isolation = options.Isolation
	}
	return config
}

// DispatchSubAgent 派发一个后台子 agent 运行，立即返回运行 id。
func DispatchSubAgent(ctx context.Context, options AsyncSubAgentOptions) AsyncSubAgentDispatchResult {
	ambient := CurrentDispatchScope(ctx)
	parent := options.ParentContext
	if parent == nil && ambient != nil {
		parent = ambient.Context
	}
	parentDepth := 0
	if parent != nil {
		parentDepth = parent.DelegationDepth
	}
	maxDepth := 3
	if options.MaxDelegationDepth != nil {
		maxDepth = *options.MaxDelegationDepth
	} else if ambient != nil {
		maxDepth = ambient.MaxDelegationDepth
	}
	childDepth := parentDepth + 1
	if childDepth > maxDepth {
		childDepth = maxDepth
	}
	history := []core.ChatHistoryItem{userMessage(options.Prompt)}
	subagentType := "agent"
	if options.Agent != nil && options.Agent.Model != nil && options.Agent.Model.Name != "" {
		subagentType = options.Agent.Model.Name
	}
	child := SaveSubagentSession(options.ParentSessionID, subagentType, history, childDepth)
	parentRealm := RootRealm
	if parent != nil && parent.RealmID != nil {
		parentRealm = *parent.RealmID
	}
	realmID := ForkRealm(parentRealm)
	run := createSubagentRun(struct {
		SessionID          string
		ParentSessionID    string
		RealmID            RealmID
		Agent              *ModelServiceState
		ParentContext      *AgentRunContext
		MaxDelegationDepth *int
		Config             SubagentRuntimeConfig
		TeamRunID          string
	}{
		SessionID:          child.SessionID,
		ParentSessionID:    options.ParentSessionID,
		RealmID:            realmID,
		Agent:              options.Agent,
		ParentContext:      parent,
		MaxDelegationDepth: options.MaxDelegationDepth,
		Config:             options.SubagentRuntimeConfig,
		TeamRunID:          options.TeamRunID,
	})
	registerRun(run)
	updateSubagentRun(run.RunID, func(r *SubagentRun) { r.Status = RunStatusRunning })
	go enqueue(run.SessionID, func() {
		startRun(run, history, options.MemberTimeoutMs, options.OnOutputUpdate)
	})
	return AsyncSubAgentDispatchResult{RunID: run.RunID, SessionID: run.SessionID, RealmID: realmID, Status: RunStatusRunning}
}

// ResumeSubagentRun 恢复一个已有子会话（或给运行中的子 agent 追加消息）。
func ResumeSubagentRun(ctx context.Context, sessionID, message string, options ResumeSubagentOptions) *AsyncSubAgentDispatchResult {
	content := strings.TrimSpace(message)
	if content == "" {
		return nil
	}
	existing := FindSubagentRunBySessionID(sessionID)
	target := LoadSessionByID(sessionID)
	var requester *SessionSnapshot
	if options.RequesterSessionID != "" {
		requester = LoadSessionByID(options.RequesterSessionID)
	}
	targetIdentity := snapshotIdentity(target)
	requesterIdentity := snapshotIdentity(requester)
	if !subagentruntime.CanControlSubagentSession(targetIdentity, options.ParentSessionID, options.RequesterSessionID, requesterIdentity) {
		return nil
	}
	history := loadedHistory(sessionID)
	persistPendingMessage(sessionID, content)

	if existing != nil && (runStatus(existing) == RunStatusRunning || runStatus(existing) == RunStatusWaitingInput) {
		runRegistryMu.Lock()
		existing.PendingMessages = append(existing.PendingMessages, content)
		status := existing.Status
		runRegistryMu.Unlock()
		if status == RunStatusWaitingInput {
			updateSubagentRun(existing.RunID, func(r *SubagentRun) {
				r.Status = RunStatusPending
				ctx, cancel := context.WithCancel(context.Background())
				r.Context = ctx
				r.Cancel = cancel
			})
			go enqueue(sessionID, func() {
				registerRun(existing)
				startRun(existing, history, options.MemberTimeoutMs, nil)
			})
		}
		publishSteer(existing, content)
		return &AsyncSubAgentDispatchResult{RunID: existing.RunID, SessionID: sessionID, RealmID: existing.RealmID, Status: status}
	}

	ambient := CurrentDispatchScope(ctx)
	parent := options.ParentContext
	if parent == nil && ambient != nil {
		parent = ambient.Context
	}
	parentRealm := RootRealm
	if parent != nil && parent.RealmID != nil {
		parentRealm = *parent.RealmID
	}
	realmID := ForkRealm(parentRealm)
	if existing != nil {
		realmID = existing.RealmID
	}
	parentSessionID := ""
	if target != nil {
		parentSessionID = target.ParentSessionID
	}
	teamRunID := options.TeamRunID
	if teamRunID == "" && existing != nil {
		teamRunID = existing.TeamRunID
	}
	run := createSubagentRun(struct {
		SessionID          string
		ParentSessionID    string
		RealmID            RealmID
		Agent              *ModelServiceState
		ParentContext      *AgentRunContext
		MaxDelegationDepth *int
		Config             SubagentRuntimeConfig
		TeamRunID          string
	}{
		SessionID:          sessionID,
		ParentSessionID:    parentSessionID,
		RealmID:            realmID,
		Agent:              options.Agent,
		ParentContext:      parent,
		MaxDelegationDepth: options.MaxDelegationDepth,
		Config:             resumedRuntimeConfig(options, existing),
		TeamRunID:          teamRunID,
	})
	registerRun(run)
	publishSteer(run, content)
	go enqueue(sessionID, func() {
		startRun(run, history, options.MemberTimeoutMs, nil)
	})
	return &AsyncSubAgentDispatchResult{RunID: run.RunID, SessionID: sessionID, RealmID: run.RealmID, Status: RunStatusRunning}
}

func snapshotIdentity(snapshot *SessionSnapshot) *subagentruntime.SubagentSessionIdentity {
	if snapshot == nil {
		return nil
	}
	return &subagentruntime.SubagentSessionIdentity{ParentSessionID: snapshot.ParentSessionID, SubagentType: snapshot.SubagentType}
}

// StopSubagentRun 停止一个运行中的子 agent；返回是否确实停止了。
func StopSubagentRun(runID string, parentSessionID ...string) bool {
	run := GetSubagentRun(runID)
	if run == nil {
		return false
	}
	if len(parentSessionID) > 0 && parentSessionID[0] != "" && run.ParentSessionID != parentSessionID[0] {
		return false
	}
	status := runStatus(run)
	if status == RunStatusDone || status == RunStatusFailed || status == RunStatusCancelled {
		return false
	}
	errorText := "Subagent cancelled by user."
	result := SubAgentResult{Success: false, Response: "", Error: errorText}
	updateSubagentRun(run.RunID, func(r *SubagentRun) {
		r.Status = RunStatusCancelled
		r.Result = &result
	})
	UnregisterBackgroundSubagentRun(run.RunID)
	if run.Cancel != nil {
		run.Cancel()
	}
	PublishAgentEvent(map[string]any{
		"type":           "subagent.finished",
		"sessionId":      run.ParentSessionID,
		"turnId":         run.RunID,
		"seq":            3,
		"timestamp":      nowMillis(),
		"agentName":      run.AgentType,
		"childSessionId": run.SessionID,
		"content":        errorText,
		"success":        false,
		"cancelled":      true,
	})
	publishCompletion(run, result)
	return true
}

// ClearAsyncSubagentRuns 是测试缝：清空运行表、启动链、后台注册表与完成注入记录。
func ClearAsyncSubagentRuns() {
	clearSubagentRuns()
	executionChainsMu.Lock()
	executionChains = map[string]chan struct{}{}
	executionChainsMu.Unlock()
	ClearBackgroundSubagentRegistry()
	ClearInjectedSubagentCompletions()
}
