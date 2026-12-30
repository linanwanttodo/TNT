// 委派运行的进程内登记表：创建、查询、更新，并在超过上限时丢弃最旧已
// 落定的运行；每次变更同步写运行账本（ledger.go）。
//
// 跨批次模块（realm / services / permissions / runContext）在 Go 侧尚未全部
// 落盘，这里用最小本地类型表达运行时真正读取的字段。
//
// 来源：core/subagent/runtime/spawner.ts
package runtime

import (
	"sort"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
)

// ModelConfigState 是 ModelServiceState 里运行时用到的模型视图（只读名称）。
type ModelConfigState struct {
	Name  string
	Model string
}

// ModelServiceState 是会话模型状态的运行时最小视图。
type ModelServiceState struct {
	Model     *ModelConfigState
	Assistant any
}

// AgentRunContext 是父运行上下文的运行时最小视图（对应 subagent/runContext）。
type AgentRunContext struct {
	ID              string
	ParentContext   *AgentRunContext
	DelegationDepth int
}

// AbortController 是 Go 侧的取消控制器：Abort 关闭信号通道，重复调用安全。
type AbortController struct {
	mu      sync.Mutex
	channel chan struct{}
	aborted bool
}

// NewAbortController 创建一个未中止的控制器。
func NewAbortController() *AbortController {
	return &AbortController{channel: make(chan struct{})}
}

// Abort 中止并关闭信号通道。
func (a *AbortController) Abort() {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.aborted {
		a.aborted = true
		close(a.channel)
	}
}

// Aborted 报告是否已中止。
func (a *AbortController) Aborted() bool {
	if a == nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.aborted
}

// Signal 返回中止信号通道。
func (a *AbortController) Signal() <-chan struct{} {
	if a == nil {
		return nil
	}
	return a.channel
}

// SubagentRuntimeConfig 是一次委派运行的工具/权限配置。
type SubagentRuntimeConfig struct {
	MaxTurns       int
	AllowedTools   []string
	PermissionMode permissions.PermissionMode
	Skills         []string
	Isolation      string
}

// SubagentRun 是一次活的委派运行。
type SubagentRun struct {
	RunID                 string
	SessionID             string
	ParentSessionID       string
	RealmID               RealmID
	AgentType             string
	Agent                 ModelServiceState
	ParentContext         *AgentRunContext
	MaxDelegationDepth    int
	Config                *SubagentRuntimeConfig
	ParentAbortController *AbortController
	AbortController       *AbortController
	CreatedAt             int64
	UpdatedAt             int64
	Status                SubagentRunStatus
	PendingMessages       []string
	TeamRunID             string
	Result                *SubagentRunResult
}

// MaxSettledSubagentRuns 是保留的已落定运行上限：落定的运行仍可被
// TaskOutput 与转向查询读到。
const MaxSettledSubagentRuns = 50

func isSettled(status SubagentRunStatus) bool {
	return status == RunStatusDone || status == RunStatusFailed || status == RunStatusCancelled
}

var (
	runsMu   sync.Mutex
	runs     = map[string]*SubagentRun{}
	sequence = 0
)

// pruneSettledRunsLocked 在已落定运行超过上限时丢弃最旧的，避免反复委派的
// 长会话一直扣着每个已结束子代的结果与父上下文。
func pruneSettledRunsLocked() {
	settled := []*SubagentRun{}
	for _, run := range runs {
		if isSettled(run.Status) {
			settled = append(settled, run)
		}
	}
	if len(settled) <= MaxSettledSubagentRuns {
		return
	}
	sort.SliceStable(settled, func(i, j int) bool {
		if settled[i].UpdatedAt != settled[j].UpdatedAt {
			return settled[i].UpdatedAt < settled[j].UpdatedAt
		}
		return settled[i].RunID < settled[j].RunID
	})
	excess := len(settled) - MaxSettledSubagentRuns
	for _, run := range settled[:excess] {
		delete(runs, run.RunID)
	}
}

// CreateSubagentRunInput 是 createSubagentRun 的入参。
type CreateSubagentRunInput struct {
	SessionID             string
	ParentSessionID       string
	RealmID               RealmID
	Agent                 ModelServiceState
	ParentContext         *AgentRunContext
	MaxDelegationDepth    int
	Config                *SubagentRuntimeConfig
	AbortController       *AbortController
	ParentAbortController *AbortController
	TeamRunID             string
}

// CreateSubagentRun 创建一个 pending 运行并记入账本。
func CreateSubagentRun(input CreateSubagentRunInput) *SubagentRun {
	runsMu.Lock()
	defer runsMu.Unlock()
	sequence++
	now := nowMs()
	agentType := "agent"
	if input.Agent.Model != nil && input.Agent.Model.Name != "" {
		agentType = input.Agent.Model.Name
	}
	abortController := input.AbortController
	if abortController == nil {
		abortController = NewAbortController()
	}
	parentAbortController := input.ParentAbortController
	if parentAbortController == nil {
		parentAbortController = NewAbortController()
	}
	run := &SubagentRun{
		RunID:                 "run-" + itoa(sequence) + "-" + input.SessionID,
		SessionID:             input.SessionID,
		ParentSessionID:       input.ParentSessionID,
		RealmID:               input.RealmID,
		AgentType:             agentType,
		Agent:                 input.Agent,
		ParentContext:         input.ParentContext,
		MaxDelegationDepth:    input.MaxDelegationDepth,
		Config:                input.Config,
		ParentAbortController: parentAbortController,
		AbortController:       abortController,
		CreatedAt:             now,
		UpdatedAt:             now,
		Status:                RunStatusPending,
		PendingMessages:       []string{},
		TeamRunID:             input.TeamRunID,
	}
	runs[run.RunID] = run
	UpsertSubagentLedgerEntry(SubagentRunLedgerEntry{
		RunID:           run.RunID,
		SessionID:       run.SessionID,
		ParentSessionID: run.ParentSessionID,
		RealmID:         run.RealmID,
		AgentType:       run.AgentType,
		CreatedAt:       run.CreatedAt,
		UpdatedAt:       run.UpdatedAt,
		Status:          run.Status,
		PendingMessages: []string{},
		TeamRunID:       run.TeamRunID,
	})
	PruneSubagentLedger(500)
	pruneSettledRunsLocked()
	return run
}

// GetSubagentRun 按 id 查运行。
func GetSubagentRun(runID string) *SubagentRun {
	runsMu.Lock()
	defer runsMu.Unlock()
	return runs[runID]
}

// FindSubagentRunBySessionID 按子会话 id 找运行。
func FindSubagentRunBySessionID(sessionID string) *SubagentRun {
	runsMu.Lock()
	defer runsMu.Unlock()
	for _, run := range runs {
		if run.SessionID == sessionID {
			return run
		}
	}
	return nil
}

// ListSubagentRuns 列出运行（可按父会话过滤）。
func ListSubagentRuns(parentSessionID string) []*SubagentRun {
	runsMu.Lock()
	defer runsMu.Unlock()
	result := []*SubagentRun{}
	for _, run := range runs {
		if parentSessionID == "" || run.ParentSessionID == parentSessionID {
			result = append(result, run)
		}
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].CreatedAt < result[j].CreatedAt })
	return result
}

// SubagentRunUpdate 是 updateSubagentRun 的局部更新（nil 表示不改）。
type SubagentRunUpdate struct {
	Status          *SubagentRunStatus
	PendingMessages []string
	TeamRunID       *string
	Result          *SubagentRunResult
	AbortController *AbortController
}

// UpdateSubagentRun 更新运行并同步账本；运行落定后触发已落定运行的裁剪。
func UpdateSubagentRun(runID string, updates SubagentRunUpdate) *SubagentRun {
	runsMu.Lock()
	defer runsMu.Unlock()
	run, exists := runs[runID]
	if !exists {
		return nil
	}
	if updates.Status != nil {
		run.Status = *updates.Status
	}
	if updates.PendingMessages != nil {
		run.PendingMessages = updates.PendingMessages
	}
	if updates.TeamRunID != nil {
		run.TeamRunID = *updates.TeamRunID
	}
	if updates.Result != nil {
		run.Result = updates.Result
	}
	if updates.AbortController != nil {
		run.AbortController = updates.AbortController
	}
	run.UpdatedAt = nowMs()
	ledgerUpdate := SubagentLedgerUpdate{
		Status:          &run.Status,
		PendingMessages: run.PendingMessages,
	}
	if run.TeamRunID != "" {
		teamRunID := run.TeamRunID
		ledgerUpdate.TeamRunID = &teamRunID
	}
	if run.Result != nil {
		ledgerUpdate.Result = run.Result
	}
	UpdateSubagentLedgerEntry(run.RunID, ledgerUpdate)
	if isSettled(run.Status) {
		// 已落定的运行保留父上下文与排队消息直到被裁剪：子代落定时排队的
		// 消息仍会在下次 resume 投递，父上下文让恢复运行仍守住委派深度。
		pruneSettledRunsLocked()
	}
	return run
}

// ClearSubagentRuns 清空登记表（测试缝）。
func ClearSubagentRuns() {
	runsMu.Lock()
	runs = map[string]*SubagentRun{}
	sequence = 0
	runsMu.Unlock()
}

func nowMs() int64 { return time.Now().UnixMilli() }

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	negative := value < 0
	if negative {
		value = -value
	}
	digits := []byte{}
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	if negative {
		return "-" + string(digits)
	}
	return string(digits)
}
