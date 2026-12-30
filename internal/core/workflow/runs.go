// 进程内 workflow 运行登记表，以及磁盘上的账本历史。Workflow 工具 await
// 自己的运行；`/workflow <name>` 在后台起一个，让 `/workflows` 能观察、
// `/workflow stop <runId>` 能取消。已结束的运行仍留在列表里（最近
// MAX_REMEMBERED_RUNS 个）直到进程退出；`<globalDir>/workflows/runs/` 下的
// JSONL 账本才是持久记录。
//
// 来源：core/workflow/runs.ts
package workflow

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// WorkflowToolCallStatus 是记录在案的工具调用状态。
type WorkflowToolCallStatus struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

// WorkflowAgentRecord 是时间线里一个 agent 的明细。
type WorkflowAgentRecord struct {
	ID        string `json:"id"`
	Label     string `json:"label,omitempty"`
	Phase     string `json:"phase,omitempty"`
	AgentType string `json:"agentType,omitempty"`
	// Model 在宿主上报后是解析后的模型；之前是脚本的请求。
	Model      string `json:"model,omitempty"`
	Status     string `json:"status"`
	StartedAt  int64  `json:"startedAt"`
	FinishedAt int64  `json:"finishedAt,omitempty"`
	// LastActivityAt 是最新 agent 事件时间；idle 由它推导。
	LastActivityAt int64 `json:"lastActivityAt"`
	// ToolCalls 是宿主上报的工具调用（count = size）。
	ToolCalls map[string]WorkflowToolCallStatus `json:"toolCalls"`
	// Tokens 是落定后的 prompt + completion token 数。
	Tokens  int     `json:"tokens,omitempty"`
	CostUsd float64 `json:"costUsd,omitempty"`
	Error   string  `json:"error,omitempty"`
}

// WorkflowRunRecord 是一个被记住的运行。
type WorkflowRunRecord struct {
	RunID          string
	Name           string
	Status         string
	StartedAt      int64
	FinishedAt     int64
	Phases         []string
	CurrentPhase   string
	AgentsStarted  int
	AgentsFinished int
	AgentsFailed   int
	TokensUsed     int
	// Agents 是按开始顺序的逐 agent 明细，来自事件流。
	Agents    []*WorkflowAgentRecord
	LastEvent string
	Result    *WorkflowRunResult
	// Done 在运行落定（结果或宿主错误）后关闭。
	Done  <-chan struct{}
	abort func()
}

// StartWorkflowRunOptions 是 startWorkflowRun 的入参。
type StartWorkflowRunOptions struct {
	Script string
	Args   any
	// Name 是展示名；覆盖 meta.name。
	Name   string
	Limits *WorkflowLimits
	// Signal 是调用方取消（工具调用的 signal），桥接进运行。
	Signal <-chan struct{}
	// Dispatch 是宿主端口；界面注入 hostWorkflowDispatch(...)。
	Dispatch WorkflowDispatch
	// RunsDir 是账本目录；默认 `<globalDir>/workflows/runs`。
	RunsDir string
	// SkipPrune 是测试缝：跳过后台保留期清扫。
	SkipPrune bool
}

const maxRememberedRuns = 20

var (
	runsMu      sync.Mutex
	records     = map[string]*WorkflowRunRecord{}
	listeners   = map[int]func(){}
	listenerSeq = 0
	runsVersion = 0
)

func notifyWorkflowRunsChanged() {
	runsMu.Lock()
	runsVersion++
	current := make([]func(), 0, len(listeners))
	for _, listener := range listeners {
		current = append(current, listener)
	}
	runsMu.Unlock()
	for _, listener := range current {
		func() {
			defer func() { _ = recover() }()
			listener()
		}()
	}
}

// SubscribeWorkflowRuns 订阅运行变更；返回取消订阅函数。
func SubscribeWorkflowRuns(listener func()) func() {
	runsMu.Lock()
	listenerSeq++
	id := listenerSeq
	listeners[id] = listener
	runsMu.Unlock()
	return func() {
		runsMu.Lock()
		delete(listeners, id)
		runsMu.Unlock()
	}
}

// GetWorkflowRunsVersion 返回当前变更版本号。
func GetWorkflowRunsVersion() int {
	runsMu.Lock()
	defer runsMu.Unlock()
	return runsVersion
}

func describeEvent(event WorkflowEvent) string {
	switch event.Type {
	case EventPhase:
		return "phase: " + event.Title
	case EventLog:
		return "log: " + event.Message
	case EventAgentStarted:
		label := event.Label
		if label == "" {
			label = event.AgentType
		}
		if label == "" {
			label = event.ID
		}
		return "agent started: " + label
	case EventAgentProgress:
		if event.ToolCall != nil {
			return "agent tool: " + event.ToolCall.Name + " " + event.ToolCall.Status
		}
		return "agent progress"
	case EventAgentFinished:
		return "agent finished: " + event.ID
	case EventAgentFailed:
		return "agent failed: " + event.Error
	case EventRunStarted:
		return "run started"
	case EventRunFinished:
		return "run " + event.Status
	default:
		return event.Type
	}
}

// StartWorkflowRun 启动一个后台 workflow 运行并登记它。
func StartWorkflowRun(options StartWorkflowRunOptions) *WorkflowRunRecord {
	runID := "wf-" + strings.ReplaceAll(randomUUID(), "-", "")[:8]
	meta := ParseWorkflowMeta(options.Script)
	name := options.Name
	if name == "" && meta != nil {
		name = meta.Name
	}
	if name == "" {
		name = "workflow"
	}
	abortCh := make(chan struct{})
	var abortOnce sync.Once
	abort := func() { abortOnce.Do(func() { close(abortCh) }) }
	if options.Signal != nil {
		if isClosedChannel(options.Signal) {
			abort()
		} else {
			go func() {
				<-options.Signal
				abort()
			}()
		}
	}

	done := make(chan struct{})
	record := &WorkflowRunRecord{
		RunID:     runID,
		Name:      name,
		Status:    "running",
		StartedAt: nowMs(),
		Phases:    []string{},
		Done:      done,
		abort:     abort,
	}
	// 记录事件流，同时发出变更通知。
	onEvent := func(event WorkflowEvent) {
		runsMu.Lock()
		record.LastEvent = describeEvent(event)
		switch event.Type {
		case EventPhase:
			record.CurrentPhase = event.Title
			found := false
			for _, existing := range record.Phases {
				if existing == event.Title {
					found = true
					break
				}
			}
			if !found {
				record.Phases = append(record.Phases, event.Title)
			}
		case EventAgentStarted:
			record.AgentsStarted++
			phase := event.Phase
			if phase == "" {
				phase = record.CurrentPhase
			}
			record.Agents = append(record.Agents, &WorkflowAgentRecord{
				ID:             event.ID,
				Label:          event.Label,
				Phase:          phase,
				AgentType:      event.AgentType,
				Model:          event.Model,
				Status:         "running",
				StartedAt:      event.Timestamp,
				LastActivityAt: event.Timestamp,
				ToolCalls:      map[string]WorkflowToolCallStatus{},
			})
		case EventAgentProgress:
			if agent := findAgentRecord(record, event.ID); agent != nil && agent.Status == "running" {
				if event.Timestamp > agent.LastActivityAt {
					agent.LastActivityAt = event.Timestamp
				}
				if event.Model != "" {
					agent.Model = event.Model
				}
				if event.ToolCall != nil {
					agent.ToolCalls[event.ToolCall.ID] = WorkflowToolCallStatus{
						Name:   event.ToolCall.Name,
						Status: event.ToolCall.Status,
					}
				}
			}
		case EventAgentFinished, EventAgentFailed:
			record.AgentsFinished++
			if event.Type == EventAgentFailed {
				record.AgentsFailed++
			}
			// 失败的 agent 也花了 token；两者一样记账。
			tokens := 0
			if event.Usage != nil {
				tokens = event.Usage.PromptTokens + event.Usage.CompletionTokens
			}
			record.TokensUsed += tokens
			if agent := findAgentRecord(record, event.ID); agent != nil {
				if event.Type == EventAgentFinished {
					agent.Status = "completed"
				} else {
					agent.Status = "failed"
				}
				agent.FinishedAt = event.Timestamp
				if event.Timestamp > agent.LastActivityAt {
					agent.LastActivityAt = event.Timestamp
				}
				if event.Model != "" {
					agent.Model = event.Model
				}
				for _, call := range event.ToolCalls {
					agent.ToolCalls[call.ID] = WorkflowToolCallStatus{Name: call.Name, Status: call.Status}
				}
				if event.Usage != nil {
					agent.Tokens = tokens
					agent.CostUsd = event.Usage.CostUsd
				}
				if event.Type == EventAgentFailed {
					agent.Error = event.Error
				}
			}
		}
		runsMu.Unlock()
		notifyWorkflowRunsChanged()
	}

	runsDir := options.RunsDir
	if runsDir == "" {
		runsDir = WorkflowRunsDir()
	}
	ledger := CreateJSONLLedger(filepath.Join(runsDir, runID+".jsonl"))

	runsMu.Lock()
	records[runID] = record
	runsMu.Unlock()

	runMeta := &WorkflowMeta{Name: name}
	if meta != nil {
		copied := *meta
		copied.Name = name
		runMeta = &copied
	}

	go func() {
		defer close(done)
		result, err := RunWorkflow(RunWorkflowOptions{
			Script:   options.Script,
			Args:     options.Args,
			Meta:     runMeta,
			Limits:   options.Limits,
			Signal:   abortCh,
			Dispatch: options.Dispatch,
			Ledger:   ledger,
			RunID:    runID,
			OnEvent:  onEvent,
		})
		runsMu.Lock()
		if err != nil {
			// runWorkflow 把脚本失败放进结果；这里的错误是宿主 bug，
			// 仍记录下来让 /workflows 能看到。
			record.Status = "failed"
			record.FinishedAt = nowMs()
		} else {
			record.Status = string(result.Status)
			record.FinishedAt = nowMs()
			record.Result = &result
		}
		runsMu.Unlock()
		notifyWorkflowRunsChanged()
		if !options.SkipPrune {
			MaybePruneSubagentSessions(PruneTriggerDeps{})
		}
	}()

	// 清理最旧的已完成运行。
	runsMu.Lock()
	finished := []*WorkflowRunRecord{}
	for _, candidate := range records {
		if candidate.Status != "running" {
			finished = append(finished, candidate)
		}
	}
	sort.Slice(finished, func(i, j int) bool { return finished[i].StartedAt < finished[j].StartedAt })
	excess := len(finished) - maxRememberedRuns
	for i := 0; i < excess; i++ {
		delete(records, finished[i].RunID)
	}
	runsMu.Unlock()
	notifyWorkflowRunsChanged()
	return record
}

func findAgentRecord(record *WorkflowRunRecord, id string) *WorkflowAgentRecord {
	for index := len(record.Agents) - 1; index >= 0; index-- {
		if record.Agents[index].ID == id {
			return record.Agents[index]
		}
	}
	return nil
}

func snapshotRecord(record *WorkflowRunRecord) *WorkflowRunRecord {
	if record == nil {
		return nil
	}
	copied := *record
	copied.Phases = append([]string(nil), record.Phases...)
	if record.Result != nil {
		result := *record.Result
		result.Phases = append([]string(nil), record.Result.Phases...)
		result.Logs = append([]string(nil), record.Result.Logs...)
		copied.Result = &result
	}
	copied.Agents = make([]*WorkflowAgentRecord, 0, len(record.Agents))
	for _, agent := range record.Agents {
		agentCopy := *agent
		agentCopy.ToolCalls = map[string]WorkflowToolCallStatus{}
		for key, value := range agent.ToolCalls {
			agentCopy.ToolCalls[key] = value
		}
		copied.Agents = append(copied.Agents, &agentCopy)
	}
	return &copied
}

// ListWorkflowRuns 按开始时间倒序列出记住的运行。
func ListWorkflowRuns() []*WorkflowRunRecord {
	runsMu.Lock()
	defer runsMu.Unlock()
	list := make([]*WorkflowRunRecord, 0, len(records))
	for _, record := range records {
		list = append(list, snapshotRecord(record))
	}
	sort.Slice(list, func(i, j int) bool { return list[i].StartedAt > list[j].StartedAt })
	return list
}

// GetWorkflowRun 按 id 取运行快照。
func GetWorkflowRun(runID string) *WorkflowRunRecord {
	runsMu.Lock()
	defer runsMu.Unlock()
	return snapshotRecord(records[runID])
}

// StopWorkflowRun 取消一个在跑运行；未知或已落定返回 false。
func StopWorkflowRun(runID string) bool {
	runsMu.Lock()
	record, exists := records[runID]
	if !exists || record.Status != "running" {
		runsMu.Unlock()
		return false
	}
	abort := record.abort
	runsMu.Unlock()
	if abort != nil {
		abort()
	}
	return true
}

// ClearWorkflowRunsForTest 遗忘所有记住的运行（测试缝）。
func ClearWorkflowRunsForTest() {
	runsMu.Lock()
	records = map[string]*WorkflowRunRecord{}
	runsMu.Unlock()
	notifyWorkflowRunsChanged()
}

// WorkflowHistoryEntry 是账本里一次运行的摘要。
type WorkflowHistoryEntry struct {
	RunID          string  `json:"runId"`
	Name           string  `json:"name,omitempty"`
	Status         string  `json:"status"`
	AgentsStarted  int     `json:"agentsStarted"`
	AgentsFinished int     `json:"agentsFinished"`
	Tokens         int     `json:"tokens"`
	CostUsd        float64 `json:"costUsd"`
	StartedAt      int64   `json:"startedAt,omitempty"`
	FinishedAt     int64   `json:"finishedAt,omitempty"`
}

// ReadWorkflowHistory 从账本目录读最近的运行，最新在前。
func ReadWorkflowHistory(runsDir string, limit int) []WorkflowHistoryEntry {
	if runsDir == "" {
		runsDir = WorkflowRunsDir()
	}
	if limit <= 0 {
		limit = 10
	}
	entries, err := os.ReadDir(runsDir)
	if err != nil {
		return []WorkflowHistoryEntry{}
	}
	type fileEntry struct {
		path  string
		mtime int64
	}
	files := []fileEntry{}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".jsonl") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		files = append(files, fileEntry{
			path:  filepath.Join(runsDir, entry.Name()),
			mtime: info.ModTime().UnixNano(),
		})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mtime > files[j].mtime })
	if len(files) > limit {
		files = files[:limit]
	}
	history := make([]WorkflowHistoryEntry, 0, len(files))
	for _, file := range files {
		events := ReadWorkflowLedger(file.path)
		var started *WorkflowEvent
		for index := range events {
			if events[index].Type == EventRunStarted {
				started = &events[index]
				break
			}
		}
		var finished *WorkflowEvent
		for index := len(events) - 1; index >= 0; index-- {
			if events[index].Type == EventRunFinished {
				finished = &events[index]
				break
			}
		}
		costUsd := 0.0
		tokens := 0
		agentsFinished := 0
		agentsStarted := 0
		for _, event := range events {
			if event.Type == EventAgentStarted {
				agentsStarted++
			}
			if event.Type == EventAgentFinished || event.Type == EventAgentFailed {
				agentsFinished++
				if event.Usage != nil {
					costUsd += event.Usage.CostUsd
					tokens += event.Usage.PromptTokens + event.Usage.CompletionTokens
				}
			}
		}
		entry := WorkflowHistoryEntry{
			RunID:          strings.TrimSuffix(filepath.Base(file.path), ".jsonl"),
			Status:         "interrupted",
			AgentsStarted:  agentsStarted,
			AgentsFinished: agentsFinished,
			Tokens:         tokens,
			CostUsd:        costUsd,
		}
		if started != nil {
			if started.RunID != "" {
				entry.RunID = started.RunID
			}
			if started.Meta != nil {
				entry.Name = started.Meta.Name
			}
			entry.StartedAt = started.Timestamp
		}
		if finished != nil {
			entry.Status = finished.Status
			entry.FinishedAt = finished.Timestamp
		}
		history = append(history, entry)
	}
	return history
}
