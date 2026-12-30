// 文件说明：测试 PostgreSQL 后端实现的读写往返、搜索、迁移与连接池配置，未设置 DSN 时自动跳过。
package store

import (
	"os"
	"strings"
	"testing"
)

// openTestPostgres 根据 BAREZEN_DATABASE_URL 打开测试用 PostgreSQL，未配置时跳过当前测试。
func openTestPostgres(t *testing.T) *Postgres {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv(databaseURLEnv))
	if dsn == "" {
		t.Skip("跳过 PostgreSQL 测试：未设置 BAREZEN_DATABASE_URL")
	}
	db, err := OpenPostgres(dsn)
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// resetPostgres 清空所有业务表，保证每个测试从干净状态开始。
func resetPostgres(t *testing.T, db *Postgres) {
	t.Helper()
	_, err := db.db.Exec(`TRUNCATE TABLE users, sessions, turns, devices, pairing_codes,
		telemetry_events, automations, automation_runs, feedback, push_queue, oauth_device_codes, meta RESTART IDENTITY CASCADE`)
	if err != nil {
		t.Fatalf("truncate tables: %v", err)
	}
}

// TestPostgresRepositoryRoundTrip 覆盖 PostgreSQL 后端各仓库方法的核心读写与状态转换。
func TestPostgresRepositoryRoundTrip(t *testing.T) {
	db := openTestPostgres(t)
	resetPostgres(t, db)

	// 连接池应已按默认上限配置。
	if got := db.db.Stats().MaxOpenConnections; got != 25 {
		t.Fatalf("max open conns = %d, want 25", got)
	}

	// 账号整体保存与读取。
	if err := db.SaveUsers([]User{
		{Email: "b@example.com", Name: "B", Plan: "Free", Verified: true, InstallationIDs: []string{"i-2"}, CreatedAt: 2},
		{Email: "a@example.com", Name: "A", PasswordHash: "h", Plan: "Pro", Disabled: true, InstallationIDs: []string{"i-1"}, CreatedAt: 1},
	}); err != nil {
		t.Fatalf("save users: %v", err)
	}
	users, err := db.ListUsers()
	if err != nil {
		t.Fatalf("list users: %v", err)
	}
	if len(users) != 2 || users[0].Email != "a@example.com" || !users[0].Disabled || users[1].Email != "b@example.com" || !users[1].Verified {
		t.Fatalf("users = %+v", users)
	}
	if len(users[0].InstallationIDs) != 1 || users[0].InstallationIDs[0] != "i-1" {
		t.Fatalf("installation ids = %+v", users[0].InstallationIDs)
	}

	// 会话、轮次与 Hub 元数据整体保存与读取。
	state := SessionState{
		Sessions: map[string]*Session{
			"s-1": {ID: "s-1", Title: "Fix payment flow", Repo: "demo", UpdatedAt: 100, Turns: []Turn{
				{ID: "t1", Role: "user", Text: "payment flow fails", CreatedAt: 90},
				{ID: "t2", Role: "assistant", Text: "fixed", CreatedAt: 95},
			}},
			"s-2": {ID: "s-2", Title: "课程设计", Repo: "demo", IsArchived: true, UpdatedAt: 200, Turns: []Turn{
				{ID: "t3", Role: "user", Text: "请检查 payment 重试", CreatedAt: 190},
			}},
		},
		Order: []string{"s-1", "s-2"}, NextID: 2, ServerSeq: 42,
	}
	if err := db.SaveSessions(state); err != nil {
		t.Fatalf("save sessions: %v", err)
	}
	loaded, err := db.LoadSessions()
	if err != nil {
		t.Fatalf("load sessions: %v", err)
	}
	if loaded.NextID != 2 || loaded.ServerSeq != 42 || len(loaded.Order) != 2 || loaded.Order[0] != "s-1" || loaded.Order[1] != "s-2" {
		t.Fatalf("loaded = %+v", loaded)
	}
	if s := loaded.Sessions["s-2"]; s == nil || !s.IsArchived || len(s.Turns) != 1 {
		t.Fatalf("s-2 = %+v", s)
	}
	hits, err := db.SearchSessions("payment")
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(hits) != 2 || hits[0].SessionID != "s-2" || hits[1].SessionID != "s-1" || hits[1].Matches != 2 || !hits[1].TitleMatch {
		t.Fatalf("hits = %+v", hits)
	}
	if hits, err := db.SearchSessions("课程设计"); err != nil || len(hits) != 1 || hits[0].SessionID != "s-2" {
		t.Fatalf("chinese hits = %+v, err=%v", hits, err)
	}

	// 配对设备、推送设备与配对码。
	if err := db.SavePairedDevices([]PairedDevice{{ID: "dev-1", DisplayName: "Phone", Platform: "android", PublicKey: "pk", PairedAt: 1, LastSeen: 2}}); err != nil {
		t.Fatalf("save paired devices: %v", err)
	}
	paired, err := db.ListPairedDevices()
	if err != nil || len(paired) != 1 || paired[0].ID != "dev-1" {
		t.Fatalf("paired = %+v, err=%v", paired, err)
	}
	if err := db.SavePushDevices([]PushDevice{{DeviceID: "push-1", DisplayName: "Phone", Platform: "android", Token: "tok", LastSeen: 5, LastActiveAt: 6}}); err != nil {
		t.Fatalf("save push devices: %v", err)
	}
	pushDevices, err := db.ListPushDevices()
	if err != nil || len(pushDevices) != 1 || pushDevices[0].DeviceID != "push-1" || pushDevices[0].Token != "tok" {
		t.Fatalf("push devices = %+v, err=%v", pushDevices, err)
	}
	if err := db.SavePairingCode(PairingCode{Code: "P1", Status: "pending", CreatedAt: 1, ExpiresAt: 2}); err != nil {
		t.Fatalf("save pairing code: %v", err)
	}
	if codes, err := db.ListPairingCodes(); err != nil || len(codes) != 1 || codes[0].Code != "P1" {
		t.Fatalf("pairing codes = %+v, err=%v", codes, err)
	}
	if err := db.DeletePairingCode("P1"); err != nil {
		t.Fatalf("delete pairing code: %v", err)
	}

	// OAuth 设备授权码生命周期。
	if err := db.SaveDeviceCode(DeviceCode{DeviceCode: "dc-1", UserCode: "UC-1", Status: "pending", CreatedAt: 1, ExpiresAt: 100}); err != nil {
		t.Fatalf("save device code: %v", err)
	}
	if dc, err := db.GetDeviceCode("dc-1"); err != nil || dc == nil || dc.UserCode != "UC-1" {
		t.Fatalf("get device code = %+v, err=%v", dc, err)
	}
	if dc, err := db.GetDeviceCodeByUserCode("UC-1"); err != nil || dc == nil || dc.DeviceCode != "dc-1" {
		t.Fatalf("get device code by user code = %+v, err=%v", dc, err)
	}
	if dc, err := db.GetDeviceCode("missing"); err != nil || dc != nil {
		t.Fatalf("missing device code = %+v, err=%v", dc, err)
	}
	if err := db.TouchDeviceCodePoll("dc-1", 10); err != nil {
		t.Fatalf("touch poll: %v", err)
	}
	if ok, err := db.ApproveDeviceCode("UC-1", "u@example.com", 20); err != nil || !ok {
		t.Fatalf("approve = %v, err=%v", ok, err)
	}
	if ok, err := db.ApproveDeviceCode("UC-1", "u@example.com", 21); err != nil || ok {
		t.Fatalf("second approve = %v, err=%v", ok, err)
	}
	if ok, err := db.ConsumeDeviceCode("dc-1", 30); err != nil || !ok {
		t.Fatalf("consume = %v, err=%v", ok, err)
	}
	if ok, err := db.ConsumeDeviceCode("dc-1", 31); err != nil || ok {
		t.Fatalf("second consume = %v, err=%v", ok, err)
	}
	if err := db.SaveDeviceCode(DeviceCode{DeviceCode: "dc-2", UserCode: "UC-2", Status: "pending", ExpiresAt: 5}); err != nil {
		t.Fatalf("save expired device code: %v", err)
	}
	if err := db.DeleteExpiredDeviceCodes(6); err != nil {
		t.Fatalf("delete expired: %v", err)
	}
	if dc, err := db.GetDeviceCode("dc-2"); err != nil || dc != nil {
		t.Fatalf("expired code = %+v, err=%v", dc, err)
	}

	// 推送队列入队顺序与整体替换。
	if err := db.EnqueuePush(PushRecord{ID: "p-1", Title: "一", CreatedAt: 1}); err != nil {
		t.Fatalf("enqueue push 1: %v", err)
	}
	if err := db.EnqueuePush(PushRecord{ID: "p-2", Title: "二", CreatedAt: 2}); err != nil {
		t.Fatalf("enqueue push 2: %v", err)
	}
	queue, err := db.ListPushQueue()
	if err != nil || len(queue) != 2 || queue[0].ID != "p-1" || queue[1].ID != "p-2" || queue[0].Status != "queued" {
		t.Fatalf("queue = %+v, err=%v", queue, err)
	}
	if err := db.SavePushQueue([]PushRecord{{ID: "p-3", Title: "三", Status: "dispatched", CreatedAt: 3}}); err != nil {
		t.Fatalf("save queue: %v", err)
	}
	queue, err = db.ListPushQueue()
	if err != nil || len(queue) != 1 || queue[0].ID != "p-3" {
		t.Fatalf("queue after save = %+v, err=%v", queue, err)
	}

	// 遥测与反馈。
	if err := db.InsertTelemetry("inst-1", `{"a":1}`, 1); err != nil {
		t.Fatalf("insert telemetry 1: %v", err)
	}
	if err := db.InsertTelemetry("inst-1", `{"a":2}`, 2); err != nil {
		t.Fatalf("insert telemetry 2: %v", err)
	}
	payloads, err := db.ListTelemetryPayloads()
	if err != nil || len(payloads) != 2 || payloads[0] != `{"a":1}` || payloads[1] != `{"a":2}` {
		t.Fatalf("payloads = %+v, err=%v", payloads, err)
	}
	if n, err := db.CountTelemetry(); err != nil || n != 2 {
		t.Fatalf("telemetry count = %d, err=%v", n, err)
	}
	if err := db.InsertFeedback(FeedbackEntry{ReceivedAt: 7, Comment: "nice", Email: "a@b.c"}); err != nil {
		t.Fatalf("insert feedback: %v", err)
	}

	// 定时任务创建、更新、到期筛选、执行历史与级联删除。
	if err := db.SaveAutomation(Automation{ID: "auto-1", Name: "daily", Prompt: "p", Repo: "demo", Cron: "@every 1m", Enabled: true, NextRun: 50, CreatedAt: 1}); err != nil {
		t.Fatalf("save automation: %v", err)
	}
	if due, err := db.DueAutomations(100); err != nil || len(due) != 1 || due[0].ID != "auto-1" {
		t.Fatalf("due automations = %+v, err=%v", due, err)
	}
	if due, err := db.DueAutomations(10); err != nil || len(due) != 0 {
		t.Fatalf("early due automations = %+v, err=%v", due, err)
	}
	updated, ok, err := db.RecordAutomationRun("auto-1", AutomationRun{ID: "run-1", AutomationID: "auto-1", Status: "ok", StartedAt: 50}, 60, 2)
	if err != nil || !ok || updated.LastRun != 50 || updated.NextRun != 60 {
		t.Fatalf("record run = %+v, ok=%v err=%v", updated, ok, err)
	}
	if _, ok, err := db.RecordAutomationRun("auto-1", AutomationRun{ID: "run-2", Status: "ok", StartedAt: 55}, 70, 1); err != nil || !ok {
		t.Fatalf("record run 2: ok=%v err=%v", ok, err)
	}
	runs, err := db.ListAutomationRuns("auto-1")
	if err != nil || len(runs) != 1 || runs[0].ID != "run-2" {
		t.Fatalf("runs after prune = %+v, err=%v", runs, err)
	}
	if ok, err := db.UpdateAutomation(Automation{ID: "auto-1", Name: "renamed", Enabled: false}); err != nil || !ok {
		t.Fatalf("update automation = %v, err=%v", ok, err)
	}
	if ok, err := db.UpdateAutomation(Automation{ID: "missing"}); err != nil || ok {
		t.Fatalf("update missing = %v, err=%v", ok, err)
	}
	if ok, err := db.DeleteAutomation("auto-1"); err != nil || !ok {
		t.Fatalf("delete automation = %v, err=%v", ok, err)
	}
	if runs, err := db.ListAutomationRuns("auto-1"); err != nil || len(runs) != 0 {
		t.Fatalf("runs after delete = %+v, err=%v", runs, err)
	}

	// 关闭后重新打开，验证迁移幂等且数据持久化。
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	reopened := openTestPostgres(t)
	if users, err := reopened.ListUsers(); err != nil || len(users) != 2 {
		t.Fatalf("users after reopen = %+v, err=%v", users, err)
	}
	var versions int
	if err := reopened.db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&versions); err != nil || versions != len(postgresMigrations) {
		t.Fatalf("migration versions = %d, err=%v", versions, err)
	}
}

// TestOpenUsesPostgresWhenEnvSet 验证设置 BAREZEN_DATABASE_URL 时 Open 自动选择 PostgreSQL。
func TestOpenUsesPostgresWhenEnvSet(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv(databaseURLEnv))
	if dsn == "" {
		t.Skip("跳过 PostgreSQL 测试：未设置 BAREZEN_DATABASE_URL")
	}
	repo, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("open via env: %v", err)
	}
	defer repo.Close()
	if _, ok := repo.(*Postgres); !ok {
		t.Fatalf("repo type = %T, want *Postgres", repo)
	}
}
