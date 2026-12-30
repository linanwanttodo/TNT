// 文件说明：在首次打开数据库时从旧版 JSON/JSONL 文件导入历史账号、会话、设备、遥测、自动化、推送与反馈数据。
package store

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// legacyUser 对应旧版 users.json 中的账号结构。
type legacyUser struct {
	Email           string   `json:"email"`
	Name            string   `json:"name"`
	PasswordHash    string   `json:"passwordHash,omitempty"`
	Plan            string   `json:"plan"`
	Disabled        bool     `json:"disabled"`
	Verified        bool     `json:"verified"`
	InstallationIDs []string `json:"installationIds,omitempty"`
	CreatedAt       int64    `json:"createdAt"`
}

// legacyTurn 对应旧版 sessions.json 中的轮次结构。
type legacyTurn struct {
	ID        string `json:"id"`
	Role      string `json:"role"`
	Text      string `json:"text"`
	CreatedAt int64  `json:"createdAt"`
}

// legacySession 对应旧版 sessions.json 中的会话结构。
type legacySession struct {
	ID         string       `json:"id"`
	Title      string       `json:"title"`
	Repo       string       `json:"repo"`
	Status     string       `json:"status"`
	Agent      string       `json:"agent"`
	Model      string       `json:"model"`
	IsArchived bool         `json:"isArchived,omitempty"`
	UpdatedAt  int64        `json:"updatedAt"`
	Turns      []legacyTurn `json:"turns"`
}

// legacySessionsState 对应旧版 sessions.json 的整体结构。
type legacySessionsState struct {
	Sessions  map[string]*legacySession `json:"sessions"`
	Order     []string                  `json:"order"`
	NextID    int                       `json:"nextId"`
	ServerSeq int64                     `json:"serverSeq"`
}

// legacyDevice 对应旧版 pairing.json 中的配对设备结构。
type legacyDevice struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Platform    string `json:"platform"`
	PublicKey   string `json:"publicKey,omitempty"`
	PairedAt    int64  `json:"pairedAt"`
	LastSeen    int64  `json:"lastSeen"`
	Revoked     bool   `json:"revoked"`
}

// legacyPairingStore 对应旧版 pairing.json 的整体结构。
type legacyPairingStore struct {
	Devices []*legacyDevice `json:"devices"`
}

// legacyPushDevice 对应旧版 push-devices.json 中的推送设备结构。
type legacyPushDevice struct {
	DeviceID     string `json:"deviceId,omitempty"`
	DisplayName  string `json:"displayName,omitempty"`
	Platform     string `json:"platform"`
	Token        string `json:"token,omitempty"`
	LastSeen     int64  `json:"lastSeen"`
	LastActiveAt int64  `json:"lastActiveAt,omitempty"`
}

// legacyPushRecord 对应旧版 push-queue.jsonl 中的推送记录结构。
type legacyPushRecord struct {
	ID           string `json:"id"`
	DeviceID     string `json:"deviceId,omitempty"`
	Platform     string `json:"platform,omitempty"`
	Title        string `json:"title"`
	Body         string `json:"body"`
	Event        string `json:"event,omitempty"`
	ChatID       string `json:"chatId,omitempty"`
	Status       string `json:"status"`
	CreatedAt    int64  `json:"createdAt"`
	DispatchedAt int64  `json:"dispatchedAt,omitempty"`
}

// legacyAutomation 对应旧版 automations.json 中的定时任务结构。
type legacyAutomation struct {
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

// legacyRun 对应旧版 automation-runs.json 中的执行记录结构。
type legacyRun struct {
	ID           string `json:"id"`
	AutomationID string `json:"automationId"`
	SessionID    string `json:"sessionId,omitempty"`
	Trigger      string `json:"trigger,omitempty"`
	Status       string `json:"status"`
	Error        string `json:"error,omitempty"`
	StartedAt    int64  `json:"startedAt"`
	FinishedAt   int64  `json:"finishedAt,omitempty"`
}

// legacyFeedback 对应旧版 feedback.jsonl 中的反馈结构。
type legacyFeedback struct {
	ReceivedAt int64  `json:"receivedAt"`
	Comment    string `json:"comment"`
	Email      string `json:"email"`
	Name       string `json:"name"`
	AppVersion string `json:"appVersion"`
	OS         string `json:"os"`
	Device     string `json:"device"`
}

// importLegacy 在首次打开数据库时导入数据目录中的旧 JSON 文件。
func (d *DB) importLegacy() error {
	// 已导入过则直接返回，避免重复写入。
	if value, ok, err := d.getMeta(nil, "legacy_imported"); err != nil {
		return err
	} else if ok && value == "1" {
		return nil
	}
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	// 任一步骤失败时回滚整批旧数据导入。
	defer func() { _ = tx.Rollback() }()
	// 依次导入各类旧数据文件。
	if err := d.importUsers(tx); err != nil {
		return err
	}
	if err := d.importSessions(tx); err != nil {
		return err
	}
	if err := d.importDevices(tx); err != nil {
		return err
	}
	if err := d.importTelemetry(tx); err != nil {
		return err
	}
	if err := d.importAutomations(tx); err != nil {
		return err
	}
	if err := d.importPush(tx); err != nil {
		return err
	}
	if err := d.importFeedback(tx); err != nil {
		return err
	}
	// 写入导入标记，后续启动不再重复导入。
	if err := d.setMeta(tx, "legacy_imported", "1"); err != nil {
		return err
	}
	return tx.Commit()
}

// importUsers 从 users.json 导入账号。
func (d *DB) importUsers(tx *sql.Tx) error {
	// 读取旧文件，不存在则跳过。
	b, err := os.ReadFile(filepath.Join(d.dir, "users.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var list []*legacyUser
	if err := json.Unmarshal(b, &list); err != nil {
		return nil
	}
	for _, u := range list {
		// 跳过空邮箱记录并规范化字段。
		if u == nil || strings.TrimSpace(u.Email) == "" {
			continue
		}
		email := strings.ToLower(strings.TrimSpace(u.Email))
		plan := u.Plan
		if plan == "" {
			plan = "Free"
		}
		ids := u.InstallationIDs
		if ids == nil {
			ids = []string{}
		}
		rawIDs, _ := json.Marshal(ids)
		// 写入账号表。
		if _, err := tx.Exec(`INSERT OR REPLACE INTO users(email, name, password_hash, plan, disabled, verified, installation_ids, created_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
			email, u.Name, u.PasswordHash, plan, boolInt(u.Disabled), boolInt(u.Verified), string(rawIDs), u.CreatedAt); err != nil {
			return err
		}
	}
	return nil
}

// importSessions 从 sessions.json 导入会话和轮次。
func (d *DB) importSessions(tx *sql.Tx) error {
	// 读取旧文件，不存在则跳过。
	b, err := os.ReadFile(filepath.Join(d.dir, "sessions.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var st legacySessionsState
	if err := json.Unmarshal(b, &st); err != nil {
		return nil
	}
	// 计算每个会话的排序位置，保证 Hub 侧顺序与旧文件一致。
	order := make([]string, 0, len(st.Sessions))
	seen := map[string]bool{}
	for _, id := range st.Order {
		if st.Sessions[id] != nil && !seen[id] {
			order = append(order, id)
			seen[id] = true
		}
	}
	for id := range st.Sessions {
		if !seen[id] {
			order = append(order, id)
			seen[id] = true
		}
	}
	for idx, id := range order {
		s := st.Sessions[id]
		if s == nil {
			continue
		}
		// 写入会话记录。
		if _, err := tx.Exec(`INSERT OR REPLACE INTO sessions(id, title, repo, status, agent, model, is_archived, updated_at, sort_order)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			s.ID, s.Title, s.Repo, s.Status, s.Agent, s.Model, boolInt(s.IsArchived), s.UpdatedAt, idx); err != nil {
			return err
		}
		// 逐条写入该会话的轮次。
		for pos, t := range s.Turns {
			if _, err := tx.Exec(`INSERT OR REPLACE INTO turns(session_id, position, id, role, text, created_at)
				VALUES(?, ?, ?, ?, ?, ?)`, s.ID, pos, t.ID, t.Role, t.Text, t.CreatedAt); err != nil {
				return err
			}
		}
	}
	// 恢复 Hub 的会话编号与服务器序列号。
	if err := d.setMeta(tx, "hub_next_id", intString(st.NextID)); err != nil {
		return err
	}
	if err := d.setMeta(tx, "hub_server_seq", int64String(st.ServerSeq)); err != nil {
		return err
	}
	return nil
}

// importDevices 从 pairing.json 和 push-devices.json 导入设备。
func (d *DB) importDevices(tx *sql.Tx) error {
	// 导入配对设备。
	if b, err := os.ReadFile(filepath.Join(d.dir, "pairing.json")); err == nil {
		var st legacyPairingStore
		if json.Unmarshal(b, &st) == nil {
			for _, dev := range st.Devices {
				if dev == nil || strings.TrimSpace(dev.ID) == "" {
					continue
				}
				if _, err := tx.Exec(`INSERT OR REPLACE INTO devices(id, kind, display_name, platform, public_key, paired_at, last_seen, revoked)
					VALUES(?, 'paired', ?, ?, ?, ?, ?, ?)`,
					dev.ID, dev.DisplayName, dev.Platform, dev.PublicKey, dev.PairedAt, dev.LastSeen, boolInt(dev.Revoked)); err != nil {
					return err
				}
			}
		}
	}
	// 导入推送设备。
	if b, err := os.ReadFile(filepath.Join(d.dir, "push-devices.json")); err == nil {
		var list []legacyPushDevice
		if json.Unmarshal(b, &list) == nil {
			for _, dev := range list {
				// 跳过没有标识的推送设备。
				if dev.DeviceID == "" && dev.Token == "" {
					continue
				}
				id := dev.DeviceID
				if id == "" {
					id = "dev-" + dev.Token
				}
				lastSeen := dev.LastSeen
				if lastSeen == 0 {
					lastSeen = dev.LastActiveAt
				}
				lastActive := dev.LastActiveAt
				if lastActive == 0 {
					lastActive = lastSeen
				}
				if _, err := tx.Exec(`INSERT OR REPLACE INTO devices(id, kind, display_name, platform, last_seen, token, last_active_at)
					VALUES(?, 'push', ?, ?, ?, ?, ?)`,
					id, dev.DisplayName, dev.Platform, lastSeen, dev.Token, lastActive); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// importTelemetry 从 telemetry.jsonl 导入遥测批次。
func (d *DB) importTelemetry(tx *sql.Tx) error {
	// 逐行读取旧日志，不存在则跳过。
	f, err := os.Open(filepath.Join(d.dir, "telemetry.jsonl"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		// 仅解析安装标识，原始负载保持原样。
		var meta struct {
			InstallationID string `json:"installationId"`
		}
		_ = json.Unmarshal([]byte(line), &meta)
		if _, err := tx.Exec(`INSERT INTO telemetry_events(installation_id, payload, received_at) VALUES(?, ?, 0)`,
			meta.InstallationID, line); err != nil {
			return err
		}
	}
	return sc.Err()
}

// importAutomations 从 automations.json 和 automation-runs.json 导入定时任务。
func (d *DB) importAutomations(tx *sql.Tx) error {
	// 导入任务定义。
	if b, err := os.ReadFile(filepath.Join(d.dir, "automations.json")); err == nil {
		var list []legacyAutomation
		if json.Unmarshal(b, &list) == nil {
			for _, a := range list {
				if _, err := tx.Exec(`INSERT OR REPLACE INTO automations(id, name, prompt, repo, cron, enabled, last_run, next_run, created_at, updated_at)
					VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
					a.ID, a.Name, a.Prompt, a.Repo, a.Cron, boolInt(a.Enabled), a.LastRun, a.NextRun, a.CreatedAt, a.UpdatedAt); err != nil {
					return err
				}
			}
		}
	}
	// 导入执行历史。
	if b, err := os.ReadFile(filepath.Join(d.dir, "automation-runs.json")); err == nil {
		var runs map[string][]legacyRun
		if json.Unmarshal(b, &runs) == nil {
			for automationID, list := range runs {
				for pos, r := range list {
					if _, err := tx.Exec(`INSERT OR REPLACE INTO automation_runs(id, automation_id, position, session_id, trigger, status, error, started_at, finished_at)
						VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`,
						r.ID, automationID, pos, r.SessionID, r.Trigger, r.Status, r.Error, r.StartedAt, r.FinishedAt); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

// importPush 从 push-queue.jsonl 导入推送队列。
func (d *DB) importPush(tx *sql.Tx) error {
	// 逐行读取旧队列文件，不存在则跳过。
	f, err := os.Open(filepath.Join(d.dir, "push-queue.jsonl"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var rec legacyPushRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			continue
		}
		status := rec.Status
		if status == "" {
			status = "queued"
		}
		if _, err := tx.Exec(`INSERT OR REPLACE INTO push_queue(id, device_id, platform, title, body, event, chat_id, status, created_at, dispatched_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			rec.ID, rec.DeviceID, rec.Platform, rec.Title, rec.Body, rec.Event, rec.ChatID, status, rec.CreatedAt, rec.DispatchedAt); err != nil {
			return err
		}
	}
	return sc.Err()
}

// importFeedback 从 feedback.jsonl 导入反馈记录。
func (d *DB) importFeedback(tx *sql.Tx) error {
	// 逐行读取旧反馈文件，不存在则跳过。
	f, err := os.Open(filepath.Join(d.dir, "feedback.jsonl"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var entry legacyFeedback
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO feedback(received_at, comment, email, name, app_version, os, device)
			VALUES(?, ?, ?, ?, ?, ?, ?)`,
			entry.ReceivedAt, entry.Comment, entry.Email, entry.Name, entry.AppVersion, entry.OS, entry.Device); err != nil {
			return err
		}
	}
	return sc.Err()
}

// boolInt 将布尔值转换为 SQLite 使用的 0/1 整数。
func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
