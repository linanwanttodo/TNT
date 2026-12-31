// 文件说明：测试自动化服务的立即运行、调度触发、禁用状态与增删改查流程。
package automations

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/server/hub"
)

// fakeDispatcher 是记录调用参数的调度器桩，可配置返回的会话 ID 与错误。
type fakeDispatcher struct {
	calls []struct{ repo, prompt string }
	id    string
	err   error
}

// CreateSessionAndPrompt 记录调用并返回预设结果或默认会话 ID。
func (f *fakeDispatcher) CreateSessionAndPrompt(repo, prompt string) (string, error) {
	f.calls = append(f.calls, struct{ repo, prompt string }{repo, prompt})
	if f.err != nil {
		return "", f.err
	}
	if f.id != "" {
		return f.id, nil
	}
	return "s-test", nil
}

// TestImmediateRunAgainstTestHub 使用真实 Hub 验证立即运行任务、持久化和运行记录。
func TestImmediateRunAgainstTestHub(t *testing.T) {
	// 准备临时数据目录与空 ACP 命令环境。
	dir := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dir)
	t.Setenv("BAREZEN_ACP_CMD", "")
	h := hub.New()
	t.Cleanup(h.Close)

	svc := NewServiceWithDataDir(dir, h)
	t.Cleanup(svc.Close)
	// 创建任务并确认已启用且已排期。
	a, err := svc.Create(CreateInput{Name: "Morning digest", Prompt: "Summarize open PRs", Repo: "demo", Cron: "@every 10m"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if !a.Enabled || a.NextRun == 0 {
		t.Fatalf("created automation not scheduled: %+v", a)
	}
	list := svc.List()
	if len(list) != 1 || list[0].ID != a.ID {
		t.Fatalf("list = %+v", list)
	}

	// 立即运行任务，校验运行状态、会话 ID 与元数据。
	run, err := svc.RunNow(a.ID)
	if err != nil {
		t.Fatalf("run now: %v", err)
	}
	if run.Status != "ok" || run.SessionID == "" {
		t.Fatalf("unexpected run: %+v", run)
	}
	if run.AutomationID != a.ID || run.Trigger != "manual" {
		t.Fatalf("run metadata wrong: %+v", run)
	}

	// 确认任务的上次运行时间已更新，下次运行时间晚于上次。
	updated, ok := svc.Get(a.ID)
	if !ok {
		t.Fatalf("automation disappeared")
	}
	if updated.LastRun != run.StartedAt {
		t.Fatalf("lastRun = %d, want %d", updated.LastRun, run.StartedAt)
	}
	if updated.NextRun <= updated.LastRun {
		t.Fatalf("nextRun %d not after lastRun %d", updated.NextRun, updated.LastRun)
	}

	// 查询运行记录，应只有一条且 ID 一致。
	runs, ok := svc.Runs(a.ID)
	if !ok || len(runs) != 1 || runs[0].ID != run.ID {
		t.Fatalf("runs = %+v, ok=%v", runs, ok)
	}

	// Hub 应已按照自动化提示词创建会话并写入用户回合。
	waitFor(t, func() bool {
		b, err := os.ReadFile(filepath.Join(dir, "sessions.json"))
		if err != nil {
			return false
		}
		var state struct {
			Sessions map[string]*hub.Session `json:"sessions"`
		}
		if err := json.Unmarshal(b, &state); err != nil {
			return false
		}
		s := state.Sessions[run.SessionID]
		if s == nil || s.Repo != "demo" {
			return false
		}
		for _, turn := range s.Turns {
			if turn.Role == "user" && turn.Text == "Summarize open PRs" {
				return true
			}
		}
		return false
	}, "session with prompt persisted by hub")

	// 重新加载服务，验证任务与运行记录已正确持久化。
	reloaded := NewServiceWithDataDir(dir, h)
	t.Cleanup(reloaded.Close)
	got, ok := reloaded.Get(a.ID)
	if !ok || got.Prompt != "Summarize open PRs" || got.Cron != "@every 10m" {
		t.Fatalf("reloaded = %+v, ok=%v", got, ok)
	}
	if runs, _ := reloaded.Runs(a.ID); len(runs) != 1 {
		t.Fatalf("reloaded runs = %+v", runs)
	}
}

// TestSchedulerTickDispatchesDueAutomation 验证调度器仅在到期后触发一次任务并推进下次运行时间。
func TestSchedulerTickDispatchesDueAutomation(t *testing.T) {
	dir := t.TempDir()
	fake := &fakeDispatcher{id: "s-scheduled"}
	svc := NewServiceWithDataDir(dir, fake)
	t.Cleanup(svc.Close)
	// 固定当前时间以便精确断言调度时刻。
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }

	a, err := svc.Create(CreateInput{Name: "Hourly", Prompt: "ping", Cron: "@every 1h"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if a.NextRun != now.Add(time.Hour).UnixMilli() {
		t.Fatalf("nextRun = %d, want %d", a.NextRun, now.Add(time.Hour).UnixMilli())
	}

	// 尚未到期时不应触发调度。
	svc.tick(now)
	if len(fake.calls) != 0 {
		t.Fatalf("dispatched too early: %+v", fake.calls)
	}

	// 到达计划时间后应触发一次调度，并记录 schedule 来源。
	now = now.Add(time.Hour)
	svc.tick(now)
	if len(fake.calls) != 1 || fake.calls[0].prompt != "ping" || fake.calls[0].repo != "demo" {
		t.Fatalf("calls = %+v", fake.calls)
	}
	runs, _ := svc.Runs(a.ID)
	if len(runs) != 1 || runs[0].Trigger != "schedule" || runs[0].Status != "ok" {
		t.Fatalf("runs = %+v", runs)
	}
	updated, _ := svc.Get(a.ID)
	if updated.LastRun != now.UnixMilli() {
		t.Fatalf("lastRun = %d, want %d", updated.LastRun, now.UnixMilli())
	}
	if updated.NextRun != now.Add(time.Hour).UnixMilli() {
		t.Fatalf("nextRun = %d, want %d", updated.NextRun, now.Add(time.Hour).UnixMilli())
	}

	// 仅过去半小时，尚未到下次运行时间，不应再次触发。
	now = now.Add(30 * time.Minute)
	svc.tick(now)
	if len(fake.calls) != 1 {
		t.Fatalf("dispatched before nextRun: %+v", fake.calls)
	}
}

// TestDisabledAutomationDoesNotRun 验证禁用的任务不会被调度，重新启用后会恢复排期。
func TestDisabledAutomationDoesNotRun(t *testing.T) {
	dir := t.TempDir()
	fake := &fakeDispatcher{}
	svc := NewServiceWithDataDir(dir, fake)
	t.Cleanup(svc.Close)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }

	// 创建禁用状态的任务，确认没有下次运行时间且不会被调度。
	disabled := false
	a, err := svc.Create(CreateInput{Name: "Off", Prompt: "p", Cron: "@every 1m", Enabled: &disabled})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if a.NextRun != 0 {
		t.Fatalf("disabled automation has nextRun %d", a.NextRun)
	}
	now = now.Add(time.Hour)
	svc.tick(now)
	if len(fake.calls) != 0 {
		t.Fatalf("disabled automation dispatched: %+v", fake.calls)
	}

	// 重新启用任务后应重新计算下次运行时间。
	enabled := true
	a, err = svc.Update(a.ID, UpdateInput{Enabled: &enabled})
	if err != nil {
		t.Fatalf("enable: %v", err)
	}
	if !a.Enabled || a.NextRun == 0 {
		t.Fatalf("enabled automation not scheduled: %+v", a)
	}
}

// TestUpdateAndDelete 验证任务更新、非法 cron 拒绝以及删除后的查询行为。
func TestUpdateAndDelete(t *testing.T) {
	dir := t.TempDir()
	svc := NewServiceWithDataDir(dir, &fakeDispatcher{})
	t.Cleanup(svc.Close)
	a, err := svc.Create(CreateInput{Prompt: "first", Cron: "@every 5m"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	// 更新名称与 cron 表达式并确认结果生效。
	name := "Renamed"
	cron := "*/15 * * * *"
	updated, err := svc.Update(a.ID, UpdateInput{Name: &name, Cron: &cron})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Name != "Renamed" || updated.Cron != cron || updated.NextRun == 0 {
		t.Fatalf("updated = %+v", updated)
	}
	// 非法 cron 应返回错误；删除后查询应不存在，更新应返回 ErrNotFound。
	if _, err := svc.Update(a.ID, UpdateInput{Cron: strPtr("bad")}); err == nil {
		t.Fatalf("expected invalid cron error")
	}
	if !svc.Delete(a.ID) {
		t.Fatalf("delete returned false")
	}
	if _, ok := svc.Get(a.ID); ok {
		t.Fatalf("automation still present after delete")
	}
	if _, err := svc.Update(a.ID, UpdateInput{Name: &name}); err != ErrNotFound {
		t.Fatalf("update after delete err = %v, want ErrNotFound", err)
	}
}

// strPtr 返回字符串指针，便于构造更新参数。
func strPtr(s string) *string { return &s }

// waitFor 轮询等待条件成立，超时则使测试失败。
func waitFor(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", msg)
}
