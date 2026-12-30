// 文件说明：测试 SQLite 存储的旧数据导入、会话与自动化数据往返读写。
package store

import (
	"os"
	"path/filepath"
	"testing"
)

// TestLegacyImportOnFirstOpen 验证首次打开数据库时会导入旧 JSON 文件且只导入一次。
func TestLegacyImportOnFirstOpen(t *testing.T) {
	dir := t.TempDir()
	// 写入旧版 users.json。
	usersJSON := `[{"email":"legacy@example.com","name":"Legacy","passwordHash":"hash","plan":"Pro","verified":true,"createdAt":100}]`
	if err := os.WriteFile(filepath.Join(dir, "users.json"), []byte(usersJSON), 0o600); err != nil {
		t.Fatalf("write users.json: %v", err)
	}
	// 写入旧版 sessions.json。
	sessionsJSON := `{"sessions":{"s-1":{"id":"s-1","title":"Old","repo":"demo","status":"idle","agent":"a","model":"m","updatedAt":5,"turns":[{"id":"t1","role":"user","text":"hi","createdAt":4}]}},"order":["s-1"],"nextId":1,"serverSeq":9}`
	if err := os.WriteFile(filepath.Join(dir, "sessions.json"), []byte(sessionsJSON), 0o600); err != nil {
		t.Fatalf("write sessions.json: %v", err)
	}
	// 写入旧版 pairing.json。
	pairingJSON := `{"devices":[{"id":"dev-1","displayName":"Phone","platform":"android","pairedAt":1,"lastSeen":2}]}`
	if err := os.WriteFile(filepath.Join(dir, "pairing.json"), []byte(pairingJSON), 0o600); err != nil {
		t.Fatalf("write pairing.json: %v", err)
	}
	// 写入旧版 telemetry.jsonl。
	if err := os.WriteFile(filepath.Join(dir, "telemetry.jsonl"), []byte(`{"installationId":"inst-1","entries":[]}`+"\n"), 0o600); err != nil {
		t.Fatalf("write telemetry.jsonl: %v", err)
	}
	// 写入旧版 automations.json 与执行记录。
	if err := os.WriteFile(filepath.Join(dir, "automations.json"), []byte(`[{"id":"auto-1","name":"Daily","prompt":"p","repo":"demo","cron":"@every 5m","enabled":true,"createdAt":1}]`), 0o600); err != nil {
		t.Fatalf("write automations.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "automation-runs.json"), []byte(`{"auto-1":[{"id":"run-1","automationId":"auto-1","status":"ok","startedAt":10}]}`), 0o600); err != nil {
		t.Fatalf("write automation-runs.json: %v", err)
	}
	// 写入旧版推送队列和反馈日志。
	if err := os.WriteFile(filepath.Join(dir, "push-queue.jsonl"), []byte(`{"id":"push-1","title":"t","body":"b","status":"queued","createdAt":3}`+"\n"), 0o600); err != nil {
		t.Fatalf("write push-queue.jsonl: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "feedback.jsonl"), []byte(`{"receivedAt":7,"comment":"nice","email":"a@b.c"}`+"\n"), 0o600); err != nil {
		t.Fatalf("write feedback.jsonl: %v", err)
	}

	// 首次打开应完成迁移和导入。
	db, err := openSQLite(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	// 校验账号导入。
	users, err := db.ListUsers()
	if err != nil || len(users) != 1 || users[0].Email != "legacy@example.com" || users[0].Plan != "Pro" {
		t.Fatalf("users = %+v, err=%v", users, err)
	}
	// 校验会话、轮次与元数据导入。
	state, err := db.LoadSessions()
	if err != nil {
		t.Fatalf("load sessions: %v", err)
	}
	if state.NextID != 1 || state.ServerSeq != 9 || len(state.Sessions["s-1"].Turns) != 1 || state.Order[0] != "s-1" {
		t.Fatalf("state = %+v", state)
	}
	// 校验配对设备导入。
	devices, err := db.ListPairedDevices()
	if err != nil || len(devices) != 1 || devices[0].ID != "dev-1" {
		t.Fatalf("devices = %+v, err=%v", devices, err)
	}
	// 校验遥测、自动化、推送与反馈导入。
	if n, err := db.CountTelemetry(); err != nil || n != 1 {
		t.Fatalf("telemetry count = %d, err=%v", n, err)
	}
	if list, err := db.ListAutomations(); err != nil || len(list) != 1 || list[0].ID != "auto-1" {
		t.Fatalf("automations = %+v, err=%v", list, err)
	}
	if runs, err := db.ListAutomationRuns("auto-1"); err != nil || len(runs) != 1 || runs[0].ID != "run-1" {
		t.Fatalf("runs = %+v, err=%v", runs, err)
	}
	if queue, err := db.ListPushQueue(); err != nil || len(queue) != 1 || queue[0].ID != "push-1" {
		t.Fatalf("push queue = %+v, err=%v", queue, err)
	}

	// 修改旧文件后再次打开，不应重复导入或覆盖数据库内容。
	if err := os.WriteFile(filepath.Join(dir, "telemetry.jsonl"), []byte(`{"installationId":"inst-2"}`+"\n"), 0o600); err != nil {
		t.Fatalf("rewrite telemetry.jsonl: %v", err)
	}
	reopened, err := openSQLite(dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer reopened.Close()
	if _, ok, err := reopened.GetAutomation("auto-1"); err != nil || !ok {
		t.Fatalf("automation missing after reopen: ok=%v err=%v", ok, err)
	}
	if n, err := reopened.CountTelemetry(); err != nil || n != 1 {
		t.Fatalf("telemetry count after reopen = %d, err=%v", n, err)
	}
}

// TestSessionAndAutomationRoundTrip 验证核心仓库的写入后重新读取。
func TestSessionAndAutomationRoundTrip(t *testing.T) {
	dir := t.TempDir()
	db, err := openSQLite(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	// 写入一组会话并重新读取。
	state := SessionState{
		Sessions: map[string]*Session{
			"s-1": {ID: "s-1", Title: "Task", Repo: "demo", Status: "idle", Turns: []Turn{{ID: "t1", Role: "user", Text: "hello", CreatedAt: 1}}},
		},
		Order: []string{"s-1"}, NextID: 1, ServerSeq: 42,
	}
	if err := db.SaveSessions(state); err != nil {
		t.Fatalf("save sessions: %v", err)
	}
	loaded, err := db.LoadSessions()
	if err != nil {
		t.Fatalf("load sessions: %v", err)
	}
	if loaded.NextID != 1 || loaded.ServerSeq != 42 || loaded.Sessions["s-1"] == nil || len(loaded.Sessions["s-1"].Turns) != 1 {
		t.Fatalf("loaded = %+v", loaded)
	}
	// 写入自动化并记录执行历史。
	if err := db.SaveAutomation(Automation{ID: "auto-1", Name: "n", Prompt: "p", Repo: "demo", Cron: "@every 1m", Enabled: true, CreatedAt: 1}); err != nil {
		t.Fatalf("save automation: %v", err)
	}
	if _, ok, err := db.RecordAutomationRun("auto-1", AutomationRun{ID: "run-1", AutomationID: "auto-1", Status: "ok", StartedAt: 5}, 99, 2); err != nil || !ok {
		t.Fatalf("record run: ok=%v err=%v", ok, err)
	}
	runs, err := db.ListAutomationRuns("auto-1")
	if err != nil || len(runs) != 1 || runs[0].ID != "run-1" {
		t.Fatalf("runs = %+v, err=%v", runs, err)
	}
	if a, ok, err := db.GetAutomation("auto-1"); err != nil || !ok || a.LastRun != 5 || a.NextRun != 99 {
		t.Fatalf("automation = %+v, ok=%v err=%v", a, ok, err)
	}
	// 关闭后重新打开确认数据持久化。
	_ = db.Close()
	again, err := openSQLite(dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer again.Close()
	if a, ok, err := again.GetAutomation("auto-1"); err != nil || !ok || a.NextRun != 99 {
		t.Fatalf("persisted automation = %+v, ok=%v err=%v", a, ok, err)
	}
}
