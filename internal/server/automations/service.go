// 文件说明：实现自动化任务的业务服务：持久化 CRUD、定时调度、手动执行与运行记录管理。
package automations

import (
	"errors"
	"os"
	"strings"
	"sync"
	"time"
)

// ErrNotFound 在自动化任务 ID 不存在时返回。
var ErrNotFound = errors.New("automation not found")

// Dispatcher 为给定提示词启动一个新的智能体会话，*hub.Hub 实现了该接口。
type Dispatcher interface {
	CreateSessionAndPrompt(repo, prompt string) (string, error)
}

// CreateInput 是创建自动化任务的请求负载。
type CreateInput struct {
	Name    string `json:"name"`
	Prompt  string `json:"prompt"`
	Repo    string `json:"repo"`
	Cron    string `json:"cron"`
	Enabled *bool  `json:"enabled"`
}

// UpdateInput 是部分更新参数，值为 nil 的字段保持不变。
type UpdateInput struct {
	Name    *string `json:"name"`
	Prompt  *string `json:"prompt"`
	Repo    *string `json:"repo"`
	Cron    *string `json:"cron"`
	Enabled *bool   `json:"enabled"`
}

// Service 负责持久化自动化任务、按计划执行任务并提供增删改查能力。
type Service struct {
	store    *store
	dispatch Dispatcher
	now      func() time.Time
	interval time.Duration

	startOnce sync.Once
	stopOnce  sync.Once
	stopCh    chan struct{}
	doneCh    chan struct{}
}

// dataDir 返回数据目录，优先读取 BAREZEN_DATA_DIR，缺省为 data。
func dataDir() string {
	if v := strings.TrimSpace(os.Getenv("BAREZEN_DATA_DIR")); v != "" {
		return v
	}
	return "data"
}

// NewService 使用 BAREZEN_DATA_DIR 作为持久化目录构建服务。
func NewService(dispatcher Dispatcher) *Service {
	return NewServiceWithDataDir(dataDir(), dispatcher)
}

// NewServiceWithDataDir 使用指定数据目录构建服务。
func NewServiceWithDataDir(dir string, dispatcher Dispatcher) *Service {
	return &Service{
		store:    newStore(dir),
		dispatch: dispatcher,
		now:      time.Now,
		interval: time.Second,
		stopCh:   make(chan struct{}),
		doneCh:   make(chan struct{}),
	}
}

// Start 启动后台调度协程，按固定间隔检查并触发到期任务。
func (s *Service) Start() {
	s.startOnce.Do(func() {
		go func() {
			defer close(s.doneCh)
			ticker := time.NewTicker(s.interval)
			defer ticker.Stop()
			for {
				select {
				case <-s.stopCh:
					return
				// 每次定时触发时检查到期任务并执行。
				case <-ticker.C:
					s.tick(s.now())
				}
			}
		}()
	})
}

// Stop 停止后台调度协程，重复调用安全。
func (s *Service) Stop() {
	s.stopOnce.Do(func() { close(s.stopCh) })
}

// Close 停止后台调度并关闭底层 SQLite 连接。
func (s *Service) Close() {
	s.Stop()
	s.store.close()
}

// tick 查询当前时刻已到期的任务并依次执行，触发来源标记为 schedule。
func (s *Service) tick(now time.Time) {
	for _, a := range s.store.due(now.UnixMilli()) {
		_, _ = s.run(a, "schedule")
	}
}

// List 按创建时间顺序返回全部自动化任务。
func (s *Service) List() []Automation {
	return s.store.all()
}

// Get 返回指定 ID 的自动化任务，不存在时第二个返回值 为 false。
func (s *Service) Get(id string) (Automation, bool) {
	return s.store.get(id)
}

// Create 校验并持久化新自动化任务：检查提示词与 cron 表达式，补全默认值并计算下次运行时间。
func (s *Service) Create(in CreateInput) (Automation, error) {
	// 提示词为必填项。
	prompt := strings.TrimSpace(in.Prompt)
	if prompt == "" {
		return Automation{}, errors.New("prompt is required")
	}
	// 解析 cron 表达式并计算首次运行时间，无法匹配则拒绝创建。
	cronExpr := strings.TrimSpace(in.Cron)
	sched, err := ParseCron(cronExpr)
	if err != nil {
		return Automation{}, err
	}
	now := s.now()
	next := sched.Next(now)
	if next.IsZero() {
		return Automation{}, errors.New("cron expression never matches")
	}
	// 名称为空时截取提示词前 48 个字符，仓库缺省为 demo，默认启用。
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = truncateRunes(prompt, 48)
	}
	repo := strings.TrimSpace(in.Repo)
	if repo == "" {
		repo = "demo"
	}
	// 未显式指定启用状态时默认为启用。
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	nowMs := now.UnixMilli()
	// 组装任务记录并写入存储，启用状态下同时写入下次运行时间。
	a := Automation{
		ID:        newID("auto"),
		Name:      name,
		Prompt:    prompt,
		Repo:      repo,
		Cron:      cronExpr,
		Enabled:   enabled,
		CreatedAt: nowMs,
		UpdatedAt: nowMs,
	}
	if enabled {
		a.NextRun = next.UnixMilli()
	}
	if err := s.store.add(a); err != nil {
		return Automation{}, err
	}
	return a, nil
}

// Update 应用部分更新，并在 cron 或启用状态变化时重新计算下次运行时间。
func (s *Service) Update(id string, in UpdateInput) (Automation, error) {
	// 任务不存在时返回 ErrNotFound。
	cur, ok := s.store.get(id)
	if !ok {
		return Automation{}, ErrNotFound
	}
	// 逐字段处理更新：名称与提示词不允许为空白。
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" {
			return Automation{}, errors.New("name cannot be empty")
		}
		cur.Name = name
	}
	if in.Prompt != nil {
		prompt := strings.TrimSpace(*in.Prompt)
		if prompt == "" {
			return Automation{}, errors.New("prompt cannot be empty")
		}
		cur.Prompt = prompt
	}
	if in.Repo != nil {
		repo := strings.TrimSpace(*in.Repo)
		if repo != "" {
			cur.Repo = repo
		}
	}
	// 记录是否需要重新调度；cron 或启用状态变更时会触发。
	reschedule := false
	if in.Cron != nil {
		cur.Cron = strings.TrimSpace(*in.Cron)
		reschedule = true
	}
	if in.Enabled != nil {
		cur.Enabled = *in.Enabled
		reschedule = true
	}
	// 重新解析 cron：启用时计算下次运行时间，禁用时清空。
	if reschedule {
		sched, err := ParseCron(cur.Cron)
		if err != nil {
			return Automation{}, err
		}
		if cur.Enabled {
			next := sched.Next(s.now())
			if next.IsZero() {
				return Automation{}, errors.New("cron expression never matches")
			}
			cur.NextRun = next.UnixMilli()
		} else {
			cur.NextRun = 0
		}
	}
	// 更新时间戳并写回存储，存储报不存在时映射为 ErrNotFound。
	cur.UpdatedAt = s.now().UnixMilli()
	if err := s.store.put(cur); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Automation{}, ErrNotFound
		}
		return Automation{}, err
	}
	return cur, nil
}

// Delete 删除自动化任务及其运行历史。
func (s *Service) Delete(id string) bool {
	return s.store.remove(id)
}

// RunNow 立即执行一次自动化任务并记录本次运行。
func (s *Service) RunNow(id string) (Run, error) {
	a, ok := s.store.get(id)
	if !ok {
		return Run{}, ErrNotFound
	}
	return s.run(a, "manual")
}

// Runs 返回指定任务的运行历史，按时间从旧到新排列。
func (s *Service) Runs(id string) ([]Run, bool) {
	if _, ok := s.store.get(id); !ok {
		return nil, false
	}
	return s.store.runsFor(id), true
}

// run 执行一次任务：调度智能体会话、记录状态与错误，并更新下次运行时间。
func (s *Service) run(a Automation, trigger string) (Run, error) {
	start := s.now()
	run := Run{
		ID:           newID("run"),
		AutomationID: a.ID,
		Trigger:      trigger,
		StartedAt:    start.UnixMilli(),
	}
	// 调用调度器创建会话并发送提示词，未配置调度器时记录错误。
	var err error
	if s.dispatch == nil {
		err = errors.New("dispatcher not configured")
	} else {
		var sessionID string
		sessionID, err = s.dispatch.CreateSessionAndPrompt(a.Repo, a.Prompt)
		if err == nil {
			run.SessionID = sessionID
		}
	}
	// 根据执行结果设置成功或错误状态。
	run.FinishedAt = s.now().UnixMilli()
	if err != nil {
		run.Status = "error"
		run.Error = err.Error()
	} else {
		run.Status = "ok"
	}
	// 任务处于启用状态时计算下一次运行时间。
	var next int64
	if a.Enabled {
		if sched, perr := ParseCron(a.Cron); perr == nil {
			if t := sched.Next(start); !t.IsZero() {
				next = t.UnixMilli()
			}
		}
	}
	// 保存运行记录并更新任务的上次/下次运行时间。
	s.store.recordRun(a.ID, run, next)
	return run, err
}

// truncateRunes 按字符数截断字符串，超出时追加省略号。
func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
