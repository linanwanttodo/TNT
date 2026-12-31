// 文件说明：自动化任务的存储层封装，基于 SQLite 持久化任务与执行历史并完成结构转换。
package automations

import (
	"crypto/rand"
	"encoding/hex"
	"log"
	"os"
	"sync"

	tntstore "github.com/linanwanttodo/TNT/internal/server/store"
)

// maxRunsPerAutomation 限制每个任务保留的运行记录数量。
const maxRunsPerAutomation = 100

// Automation 表示一条定时执行的智能体提示词任务。
type Automation struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Prompt    string `json:"prompt"`
	Repo      string `json:"repo"`
	Cron      string `json:"cron"`
	Enabled   bool   `json:"enabled"`
	LastRun   int64  `json:"lastRun,omitempty"`
	NextRun   int64  `json:"nextRun,omitempty"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
}

// Run 表示自动化任务的一次执行记录。
type Run struct {
	ID           string `json:"id"`
	AutomationID string `json:"automationId"`
	SessionID    string `json:"sessionId,omitempty"`
	Trigger      string `json:"trigger,omitempty"`
	Status       string `json:"status"`
	Error        string `json:"error,omitempty"`
	StartedAt    int64  `json:"startedAt"`
	FinishedAt   int64  `json:"finishedAt,omitempty"`
}

// store 通过 SQLite 持久化定时任务与执行历史。
type store struct {
	mu sync.Mutex
	db tntstore.Repository
}

// newStore 打开数据目录对应的 SQLite 存储。
func newStore(dir string) *store {
	st := &store{}
	// 打开失败时保持空存储，由上层返回空列表。
	db, err := tntstore.Open(dir)
	if err != nil {
		log.Printf("automations: open store: %v", err)
		return st
	}
	st.db = db
	return st
}

// close 关闭底层 SQLite 连接，避免 Windows 上临时目录清理时文件被占用。
func (s *store) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		_ = s.db.Close()
	}
}

// toStoreAutomation 将业务层的任务转换为存储层结构。
func toStoreAutomation(a Automation) tntstore.Automation {
	return tntstore.Automation{
		ID: a.ID, Name: a.Name, Prompt: a.Prompt, Repo: a.Repo, Cron: a.Cron, Enabled: a.Enabled,
		LastRun: a.LastRun, NextRun: a.NextRun, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
	}
}

// fromStoreAutomation 将存储层任务还原为业务层结构。
func fromStoreAutomation(a tntstore.Automation) Automation {
	return Automation{
		ID: a.ID, Name: a.Name, Prompt: a.Prompt, Repo: a.Repo, Cron: a.Cron, Enabled: a.Enabled,
		LastRun: a.LastRun, NextRun: a.NextRun, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
	}
}

// fromStoreRun 将存储层执行记录还原为业务层结构。
func fromStoreRun(r tntstore.AutomationRun) Run {
	return Run{
		ID: r.ID, AutomationID: r.AutomationID, SessionID: r.SessionID, Trigger: r.Trigger,
		Status: r.Status, Error: r.Error, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt,
	}
}

// all 返回按创建时间排序的全部定时任务。
func (st *store) all() []Automation {
	st.mu.Lock()
	defer st.mu.Unlock()
	// 存储不可用时返回空列表。
	if st.db == nil {
		return []Automation{}
	}
	list, err := st.db.ListAutomations()
	if err != nil {
		log.Printf("automations: list: %v", err)
		return []Automation{}
	}
	out := make([]Automation, 0, len(list))
	for _, a := range list {
		out = append(out, fromStoreAutomation(a))
	}
	return out
}

// get 按 ID 查询单个定时任务。
func (st *store) get(id string) (Automation, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	// 存储不可用时视为不存在。
	if st.db == nil {
		return Automation{}, false
	}
	a, ok, err := st.db.GetAutomation(id)
	if err != nil {
		log.Printf("automations: get: %v", err)
		return Automation{}, false
	}
	if !ok {
		return Automation{}, false
	}
	return fromStoreAutomation(a), true
}

// add 写入一条新的定时任务。
func (st *store) add(a Automation) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	// 写入数据库并返回持久化错误。
	if st.db == nil {
		return os.ErrNotExist
	}
	return st.db.SaveAutomation(toStoreAutomation(a))
}

// put 更新已存在的定时任务，不存在时返回 os.ErrNotExist。
func (st *store) put(a Automation) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	// 存储不可用时按不存在处理。
	if st.db == nil {
		return os.ErrNotExist
	}
	ok, err := st.db.UpdateAutomation(toStoreAutomation(a))
	if err != nil {
		return err
	}
	if !ok {
		return os.ErrNotExist
	}
	return nil
}

// remove 删除定时任务及其执行历史。
func (st *store) remove(id string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	// 删除成功时返回 true。
	if st.db == nil {
		return false
	}
	ok, err := st.db.DeleteAutomation(id)
	if err != nil {
		log.Printf("automations: delete: %v", err)
		return false
	}
	return ok
}

// due 返回在指定时间点已经到期的任务。
func (st *store) due(nowMs int64) []Automation {
	st.mu.Lock()
	defer st.mu.Unlock()
	// 存储不可用时没有到期任务。
	if st.db == nil {
		return nil
	}
	list, err := st.db.DueAutomations(nowMs)
	if err != nil {
		log.Printf("automations: due: %v", err)
		return nil
	}
	out := make([]Automation, 0, len(list))
	for _, a := range list {
		out = append(out, fromStoreAutomation(a))
	}
	return out
}

// recordRun 记录一次执行并更新任务的上次与下次执行时间。
func (st *store) recordRun(automationID string, run Run, nextRun int64) (Automation, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	// 存储不可用时返回失败。
	if st.db == nil {
		return Automation{}, false
	}
	stored := tntstore.AutomationRun{
		ID: run.ID, AutomationID: automationID, SessionID: run.SessionID, Trigger: run.Trigger,
		Status: run.Status, Error: run.Error, StartedAt: run.StartedAt, FinishedAt: run.FinishedAt,
	}
	updated, ok, err := st.db.RecordAutomationRun(automationID, stored, nextRun, maxRunsPerAutomation)
	if err != nil {
		log.Printf("automations: record run: %v", err)
		return Automation{}, false
	}
	if !ok {
		return Automation{}, false
	}
	return fromStoreAutomation(updated), true
}

// runsFor 返回指定任务的历史执行记录。
func (st *store) runsFor(id string) []Run {
	st.mu.Lock()
	defer st.mu.Unlock()
	// 存储不可用时返回空切片。
	if st.db == nil {
		return []Run{}
	}
	list, err := st.db.ListAutomationRuns(id)
	if err != nil {
		log.Printf("automations: runs: %v", err)
		return []Run{}
	}
	out := make([]Run, 0, len(list))
	for _, r := range list {
		out = append(out, fromStoreRun(r))
	}
	return out
}

// newID 生成带前缀的随机任务或执行记录 ID。
func newID(prefix string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return prefix + "-" + hex.EncodeToString(b)
}
