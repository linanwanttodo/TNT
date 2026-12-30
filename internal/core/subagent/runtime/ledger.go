// 委派运行的持久化半边。
//
// 活运行持有 AbortController、模型客户端与父上下文——进程一退出全都没了。
// 恢复的会话或任务视图需要的是记录：谁跑的、为哪个父、什么状态、怎么结束的。
// 每次变化都更新这个文件；再次打开它的进程会把仍处于 pending / running /
// waiting_input 的运行落定为 failed，因为已经没有执行器在完成它们。
//
// 来源：core/subagent/runtime/ledger.ts
package runtime

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// RealmID 对应 core/realm 的 RealmId。
type RealmID int

// SubagentRunStatus 是一次委派运行的状态。
type SubagentRunStatus string

const (
	RunStatusPending      SubagentRunStatus = "pending"
	RunStatusRunning      SubagentRunStatus = "running"
	RunStatusWaitingInput SubagentRunStatus = "waiting_input"
	RunStatusDone         SubagentRunStatus = "done"
	RunStatusFailed       SubagentRunStatus = "failed"
	RunStatusCancelled    SubagentRunStatus = "cancelled"
)

// SubagentRunResult 是运行结果。
type SubagentRunResult struct {
	Success  bool   `json:"success"`
	Response string `json:"response"`
	Error    string `json:"error,omitempty"`
}

// SubagentRunLedgerEntry 是账本里的一条运行记录。
type SubagentRunLedgerEntry struct {
	RunID           string             `json:"runId"`
	SessionID       string             `json:"sessionId"`
	ParentSessionID string             `json:"parentSessionId"`
	RealmID         RealmID            `json:"realmId"`
	AgentType       string             `json:"agentType"`
	CreatedAt       int64              `json:"createdAt"`
	UpdatedAt       int64              `json:"updatedAt"`
	Status          SubagentRunStatus  `json:"status"`
	PendingMessages []string           `json:"pendingMessages"`
	TeamRunID       string             `json:"teamRunId,omitempty"`
	Result          *SubagentRunResult `json:"result,omitempty"`
}

var (
	ledgerMu      sync.Mutex
	ledgerEntries []*SubagentRunLedgerEntry
	ledgerLoaded  bool
)

// SubagentLedgerPath 返回账本文件路径。
func SubagentLedgerPath() string {
	return filepath.Join(util.GlobalDir(""), "subagent-runs.json")
}

func persistLocked() {
	if !ledgerLoaded {
		return
	}
	entries := make([]SubagentRunLedgerEntry, 0, len(ledgerEntries))
	for _, entry := range ledgerEntries {
		entries = append(entries, *entry)
	}
	data, err := json.MarshalIndent(entries, "", "  ")
	if err == nil {
		file := SubagentLedgerPath()
		if mkErr := os.MkdirAll(filepath.Dir(file), 0o755); mkErr == nil {
			err = util.WriteFileAtomically(file, string(data))
		} else {
			err = mkErr
		}
	}
	if err != nil {
		// 活运行继续；丢的是记录，之后最多丢一次 resume，不是工作本身。
		util.SessionLog.Warn("Could not write the subagent run ledger", map[string]any{"error": err.Error()})
	}
}

func loadLocked() []*SubagentRunLedgerEntry {
	if ledgerLoaded {
		return ledgerEntries
	}
	ledgerLoaded = true
	ledgerEntries = []*SubagentRunLedgerEntry{}
	file := SubagentLedgerPath()
	if content, err := os.ReadFile(file); err == nil {
		var raw []map[string]any
		if json.Unmarshal(content, &raw) == nil {
			for _, item := range raw {
				if _, ok := item["runId"].(string); !ok {
					continue
				}
				data, err := json.Marshal(item)
				if err != nil {
					continue
				}
				var entry SubagentRunLedgerEntry
				if json.Unmarshal(data, &entry) == nil {
					ledgerEntries = append(ledgerEntries, &entry)
				}
			}
		}
	}
	changed := false
	for _, entry := range ledgerEntries {
		if entry.Status == RunStatusPending || entry.Status == RunStatusRunning || entry.Status == RunStatusWaitingInput {
			entry.Status = RunStatusFailed
			entry.UpdatedAt = nowMs()
			entry.Result = &SubagentRunResult{
				Success:  false,
				Response: "",
				Error:    "The process exited before this delegated run settled.",
			}
			changed = true
		}
	}
	if changed {
		persistLocked()
	}
	return ledgerEntries
}

// UpsertSubagentLedgerEntry 插入或替换一条运行记录。
func UpsertSubagentLedgerEntry(entry SubagentRunLedgerEntry) {
	ledgerMu.Lock()
	defer ledgerMu.Unlock()
	all := loadLocked()
	for index, candidate := range all {
		if candidate.RunID == entry.RunID {
			all[index] = &entry
			persistLocked()
			return
		}
	}
	all = append(all, &entry)
	ledgerEntries = all
	persistLocked()
}

// SubagentLedgerUpdate 是一次对账本条目的局部更新（nil 表示不改）。
type SubagentLedgerUpdate struct {
	Status          *SubagentRunStatus
	PendingMessages []string
	TeamRunID       *string
	Result          *SubagentRunResult
}

// UpdateSubagentLedgerEntry 更新指定运行；不存在时静默返回。
func UpdateSubagentLedgerEntry(runID string, updates SubagentLedgerUpdate) {
	ledgerMu.Lock()
	defer ledgerMu.Unlock()
	all := loadLocked()
	for _, entry := range all {
		if entry.RunID != runID {
			continue
		}
		if updates.Status != nil {
			entry.Status = *updates.Status
		}
		if updates.PendingMessages != nil {
			entry.PendingMessages = updates.PendingMessages
		}
		if updates.TeamRunID != nil {
			entry.TeamRunID = *updates.TeamRunID
		}
		if updates.Result != nil {
			entry.Result = updates.Result
		}
		entry.UpdatedAt = nowMs()
		persistLocked()
		return
	}
}

// ListSubagentLedger 列出账本条目（可按父会话过滤），按 updatedAt 倒序。
func ListSubagentLedger(parentSessionID string) []SubagentRunLedgerEntry {
	ledgerMu.Lock()
	defer ledgerMu.Unlock()
	all := loadLocked()
	result := make([]SubagentRunLedgerEntry, 0, len(all))
	for _, entry := range all {
		if parentSessionID == "" || entry.ParentSessionID == parentSessionID {
			result = append(result, *entry)
		}
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].UpdatedAt > result[j].UpdatedAt })
	return result
}

// PruneSubagentLedger 限制账本大小，避免长期状态目录无限增长。
func PruneSubagentLedger(keep int) {
	if keep <= 0 {
		keep = 500
	}
	ledgerMu.Lock()
	defer ledgerMu.Unlock()
	all := loadLocked()
	if len(all) <= keep {
		return
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].UpdatedAt > all[j].UpdatedAt })
	ledgerEntries = all[:keep]
	persistLocked()
}

// ResetSubagentLedgerForTests 清空进程内账本缓存（测试缝）。
func ResetSubagentLedgerForTests() {
	ledgerMu.Lock()
	ledgerEntries = nil
	ledgerLoaded = false
	ledgerMu.Unlock()
}
