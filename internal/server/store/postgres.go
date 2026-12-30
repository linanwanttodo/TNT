// 文件说明：实现基于 PostgreSQL 的 Repository 后端，包含连接池配置、按版本迁移以及全部业务读写方法。
package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	// 注册 pgx 的 database/sql 驱动。
	_ "github.com/jackc/pgx/v5/stdlib"
)

// Postgres 封装 PostgreSQL 连接池。
type Postgres struct {
	db *sql.DB
}

// postgresMigrations 按版本保存 PostgreSQL 的建表与索引语句，与 SQLite 的迁移版本保持一致。
var postgresMigrations = []migration{
	{
		version: 1,
		statements: []string{
			// 保存元数据，例如会话序号和 Hub 事件序列号。
			`CREATE TABLE IF NOT EXISTS meta (
				key TEXT PRIMARY KEY,
				value TEXT NOT NULL DEFAULT ''
			)`,
			// 保存账号记录。
			`CREATE TABLE IF NOT EXISTS users (
				email TEXT PRIMARY KEY,
				name TEXT NOT NULL DEFAULT '',
				password_hash TEXT NOT NULL DEFAULT '',
				plan TEXT NOT NULL DEFAULT 'Free',
				disabled BOOLEAN NOT NULL DEFAULT FALSE,
				verified BOOLEAN NOT NULL DEFAULT FALSE,
				installation_ids TEXT NOT NULL DEFAULT '[]',
				created_at BIGINT NOT NULL DEFAULT 0
			)`,
			// 保存 Hub 会话元数据。
			`CREATE TABLE IF NOT EXISTS sessions (
				id TEXT PRIMARY KEY,
				title TEXT NOT NULL DEFAULT '',
				repo TEXT NOT NULL DEFAULT '',
				status TEXT NOT NULL DEFAULT '',
				agent TEXT NOT NULL DEFAULT '',
				model TEXT NOT NULL DEFAULT '',
				is_archived BOOLEAN NOT NULL DEFAULT FALSE,
				updated_at BIGINT NOT NULL DEFAULT 0,
				sort_order INTEGER NOT NULL DEFAULT 0
			)`,
			// 保存会话下的消息轮次。
			`CREATE TABLE IF NOT EXISTS turns (
				session_id TEXT NOT NULL,
				position INTEGER NOT NULL,
				id TEXT NOT NULL DEFAULT '',
				role TEXT NOT NULL DEFAULT '',
				text TEXT NOT NULL DEFAULT '',
				created_at BIGINT NOT NULL DEFAULT 0,
				PRIMARY KEY (session_id, position),
				FOREIGN KEY (session_id) REFERENCES sessions(id) ON DELETE CASCADE
			)`,
			// 通过 kind 字段同时保存配对设备和推送设备。
			`CREATE TABLE IF NOT EXISTS devices (
				id TEXT PRIMARY KEY,
				kind TEXT NOT NULL DEFAULT 'paired',
				display_name TEXT NOT NULL DEFAULT '',
				platform TEXT NOT NULL DEFAULT '',
				public_key TEXT NOT NULL DEFAULT '',
				paired_at BIGINT NOT NULL DEFAULT 0,
				last_seen BIGINT NOT NULL DEFAULT 0,
				revoked BOOLEAN NOT NULL DEFAULT FALSE,
				token TEXT NOT NULL DEFAULT '',
				last_active_at BIGINT NOT NULL DEFAULT 0
			)`,
			// 保存配对码及其状态。
			`CREATE TABLE IF NOT EXISTS pairing_codes (
				code TEXT PRIMARY KEY,
				status TEXT NOT NULL DEFAULT 'pending',
				created_at BIGINT NOT NULL DEFAULT 0,
				expires_at BIGINT NOT NULL DEFAULT 0,
				device_id TEXT NOT NULL DEFAULT ''
			)`,
			// 保存原始遥测批次负载，id 使用自增序列维持写入顺序。
			`CREATE TABLE IF NOT EXISTS telemetry_events (
				id BIGSERIAL PRIMARY KEY,
				installation_id TEXT NOT NULL DEFAULT '',
				payload TEXT NOT NULL,
				received_at BIGINT NOT NULL DEFAULT 0
			)`,
			// 保存定时任务定义。
			`CREATE TABLE IF NOT EXISTS automations (
				id TEXT PRIMARY KEY,
				name TEXT NOT NULL DEFAULT '',
				prompt TEXT NOT NULL DEFAULT '',
				repo TEXT NOT NULL DEFAULT '',
				cron TEXT NOT NULL DEFAULT '',
				enabled BOOLEAN NOT NULL DEFAULT FALSE,
				last_run BIGINT NOT NULL DEFAULT 0,
				next_run BIGINT NOT NULL DEFAULT 0,
				created_at BIGINT NOT NULL DEFAULT 0,
				updated_at BIGINT NOT NULL DEFAULT 0
			)`,
			// 保存定时任务执行历史。
			`CREATE TABLE IF NOT EXISTS automation_runs (
				id TEXT PRIMARY KEY,
				automation_id TEXT NOT NULL,
				position INTEGER NOT NULL DEFAULT 0,
				session_id TEXT NOT NULL DEFAULT '',
				trigger TEXT NOT NULL DEFAULT '',
				status TEXT NOT NULL DEFAULT '',
				error TEXT NOT NULL DEFAULT '',
				started_at BIGINT NOT NULL DEFAULT 0,
				finished_at BIGINT NOT NULL DEFAULT 0,
				FOREIGN KEY (automation_id) REFERENCES automations(id) ON DELETE CASCADE
			)`,
			// 保存用户反馈。
			`CREATE TABLE IF NOT EXISTS feedback (
				id BIGSERIAL PRIMARY KEY,
				received_at BIGINT NOT NULL DEFAULT 0,
				comment TEXT NOT NULL DEFAULT '',
				email TEXT NOT NULL DEFAULT '',
				name TEXT NOT NULL DEFAULT '',
				app_version TEXT NOT NULL DEFAULT '',
				os TEXT NOT NULL DEFAULT '',
				device TEXT NOT NULL DEFAULT ''
			)`,
			// 保存待发送和已发送的推送队列，seq 用于保持入队顺序。
			`CREATE TABLE IF NOT EXISTS push_queue (
				id TEXT PRIMARY KEY,
				device_id TEXT NOT NULL DEFAULT '',
				platform TEXT NOT NULL DEFAULT '',
				title TEXT NOT NULL DEFAULT '',
				body TEXT NOT NULL DEFAULT '',
				event TEXT NOT NULL DEFAULT '',
				chat_id TEXT NOT NULL DEFAULT '',
				status TEXT NOT NULL DEFAULT 'queued',
				created_at BIGINT NOT NULL DEFAULT 0,
				dispatched_at BIGINT NOT NULL DEFAULT 0,
				seq BIGSERIAL NOT NULL
			)`,
			// 为常见查询建立索引。
			`CREATE INDEX IF NOT EXISTS idx_turns_session ON turns(session_id, position)`,
			`CREATE INDEX IF NOT EXISTS idx_devices_kind ON devices(kind)`,
			`CREATE INDEX IF NOT EXISTS idx_runs_automation ON automation_runs(automation_id, position)`,
			`CREATE INDEX IF NOT EXISTS idx_push_status ON push_queue(status)`,
		},
	},
	{
		version: 2,
		statements: []string{
			// 保存 OAuth 设备授权流程的待确认与已确认授权码。
			`CREATE TABLE IF NOT EXISTS oauth_device_codes (
				device_code TEXT PRIMARY KEY,
				user_code TEXT NOT NULL DEFAULT '',
				status TEXT NOT NULL DEFAULT 'pending',
				email TEXT NOT NULL DEFAULT '',
				client_id TEXT NOT NULL DEFAULT '',
				created_at BIGINT NOT NULL DEFAULT 0,
				expires_at BIGINT NOT NULL DEFAULT 0,
				approved_at BIGINT NOT NULL DEFAULT 0,
				last_polled_at BIGINT NOT NULL DEFAULT 0
			)`,
			// 用户码在授权页面唯一，便于按用户码审批。
			`CREATE UNIQUE INDEX IF NOT EXISTS idx_oauth_device_user_code ON oauth_device_codes(user_code)`,
			`CREATE INDEX IF NOT EXISTS idx_oauth_device_expires ON oauth_device_codes(expires_at)`,
		},
	},
}

// OpenPostgres 打开 PostgreSQL 连接池、校验连通性并执行 schema 迁移。
func OpenPostgres(dsn string) (*Postgres, error) {
	sqlDB, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	// 配置连接池上限与生命周期，避免长时间闲置连接被服务端主动断开。
	sqlDB.SetMaxOpenConns(envInt("BAREZEN_DB_MAX_OPEN_CONNS", 25))
	sqlDB.SetMaxIdleConns(envInt("BAREZEN_DB_MAX_IDLE_CONNS", 10))
	sqlDB.SetConnMaxLifetime(30 * time.Minute)
	sqlDB.SetConnMaxIdleTime(5 * time.Minute)
	// 启动时先确认数据库可达，尽早暴露配置错误。
	if err := sqlDB.Ping(); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	pg := &Postgres{db: sqlDB}
	if err := pg.migrate(); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	return pg, nil
}

// envInt 读取整数环境变量，缺失或非法时回退到默认值。
func envInt(name string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}

// Close 关闭底层 PostgreSQL 连接池。
func (p *Postgres) Close() error {
	if p == nil || p.db == nil {
		return nil
	}
	return p.db.Close()
}

// migrate 借助 schema_migrations 表记录已应用的版本，并在事务内使用咨询锁避免并发迁移冲突。
func (p *Postgres) migrate() error {
	tx, err := p.db.Begin()
	if err != nil {
		return err
	}
	// 失败时回滚整个迁移事务。
	defer func() { _ = tx.Rollback() }()
	// 事务级咨询锁保证多个实例同时启动时只有一个执行迁移。
	if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(724103318)`); err != nil {
		return err
	}
	// 创建迁移版本记录表。
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		applied_at BIGINT NOT NULL DEFAULT 0
	)`); err != nil {
		return err
	}
	for _, m := range postgresMigrations {
		var applied bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version = $1)`, m.version).Scan(&applied); err != nil {
			return err
		}
		// 已应用的版本直接跳过。
		if applied {
			continue
		}
		for _, stmt := range m.statements {
			if _, err := tx.Exec(stmt); err != nil {
				return fmt.Errorf("store: postgres migration %d: %w", m.version, err)
			}
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations(version, applied_at) VALUES($1, $2)`, m.version, time.Now().UnixMilli()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// getMeta 在事务或连接上读取 meta 表中的键值。
func (p *Postgres) getMeta(tx *sql.Tx, key string) (string, bool, error) {
	var row *sql.Row
	if tx != nil {
		row = tx.QueryRow(`SELECT value FROM meta WHERE key = $1`, key)
	} else {
		row = p.db.QueryRow(`SELECT value FROM meta WHERE key = $1`, key)
	}
	var value string
	err := row.Scan(&value)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return value, true, nil
}

// setMeta 在事务或连接上写入或更新 meta 表中的键值。
func (p *Postgres) setMeta(tx *sql.Tx, key, value string) error {
	const stmt = `INSERT INTO meta(key, value) VALUES($1, $2) ON CONFLICT(key) DO UPDATE SET value = excluded.value`
	if tx != nil {
		_, err := tx.Exec(stmt, key, value)
		return err
	}
	_, err := p.db.Exec(stmt, key, value)
	return err
}

// ListUsers 返回按邮箱排序的全部账号。
func (p *Postgres) ListUsers() ([]User, error) {
	rows, err := p.db.Query(`SELECT email, name, password_hash, plan, disabled, verified, installation_ids, created_at FROM users ORDER BY email ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		// 逐行扫描并还原安装标识列表。
		var u User
		var rawIDs string
		if err := rows.Scan(&u.Email, &u.Name, &u.PasswordHash, &u.Plan, &u.Disabled, &u.Verified, &rawIDs, &u.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(rawIDs), &u.InstallationIDs)
		out = append(out, u)
	}
	return out, rows.Err()
}

// SaveUsers 用给定列表整体替换 users 表内容。
func (p *Postgres) SaveUsers(list []User) error {
	tx, err := p.db.Begin()
	if err != nil {
		return err
	}
	// 失败时回滚事务。
	defer func() { _ = tx.Rollback() }()
	// 清空旧记录后重新写入完整列表。
	if _, err := tx.Exec(`DELETE FROM users`); err != nil {
		return err
	}
	for _, u := range list {
		// 序列化安装标识列表。
		ids := u.InstallationIDs
		if ids == nil {
			ids = []string{}
		}
		rawIDs, err := json.Marshal(ids)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO users(email, name, password_hash, plan, disabled, verified, installation_ids, created_at)
			VALUES($1, $2, $3, $4, $5, $6, $7, $8)
			ON CONFLICT(email) DO UPDATE SET name = excluded.name, password_hash = excluded.password_hash,
				plan = excluded.plan, disabled = excluded.disabled, verified = excluded.verified,
				installation_ids = excluded.installation_ids, created_at = excluded.created_at`,
			u.Email, u.Name, u.PasswordHash, u.Plan, u.Disabled, u.Verified, string(rawIDs), u.CreatedAt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// LoadSessions 读取全部会话、轮次以及 Hub 元数据。
func (p *Postgres) LoadSessions() (SessionState, error) {
	// 初始化返回结构，避免调用方处理 nil map。
	st := SessionState{Sessions: map[string]*Session{}, Order: []string{}}
	// 按 sort_order 读取会话，保持既有顺序。
	rows, err := p.db.Query(`SELECT id, title, repo, status, agent, model, is_archived, updated_at FROM sessions ORDER BY sort_order ASC`)
	if err != nil {
		return st, err
	}
	for rows.Next() {
		// 扫描单条会话记录。
		var s Session
		if err := rows.Scan(&s.ID, &s.Title, &s.Repo, &s.Status, &s.Agent, &s.Model, &s.IsArchived, &s.UpdatedAt); err != nil {
			rows.Close()
			return st, err
		}
		s.Turns = []Turn{}
		st.Sessions[s.ID] = &s
		st.Order = append(st.Order, s.ID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return st, err
	}
	rows.Close()
	// 读取全部轮次并按会话与位置归组。
	turnRows, err := p.db.Query(`SELECT session_id, id, role, text, created_at FROM turns ORDER BY session_id ASC, position ASC`)
	if err != nil {
		return st, err
	}
	defer turnRows.Close()
	for turnRows.Next() {
		// 扫描单条轮次并追加到所属会话。
		var sid string
		var t Turn
		if err := turnRows.Scan(&sid, &t.ID, &t.Role, &t.Text, &t.CreatedAt); err != nil {
			return st, err
		}
		if s := st.Sessions[sid]; s != nil {
			s.Turns = append(s.Turns, t)
		}
	}
	if err := turnRows.Err(); err != nil {
		return st, err
	}
	// 恢复 Hub 的会话编号。
	if value, ok, err := p.getMeta(nil, "hub_next_id"); err == nil && ok {
		if n, err := strconv.Atoi(value); err == nil {
			st.NextID = n
		}
	}
	// 恢复 Hub 的服务器事件序列号。
	if value, ok, err := p.getMeta(nil, "hub_server_seq"); err == nil && ok {
		if n, err := strconv.ParseInt(value, 10, 64); err == nil {
			st.ServerSeq = n
		}
	}
	return st, nil
}

// SaveSessions 在单个事务中整体保存会话、轮次与 Hub 元数据。
func (p *Postgres) SaveSessions(st SessionState) error {
	tx, err := p.db.Begin()
	if err != nil {
		return err
	}
	// 失败时回滚整个保存过程。
	defer func() { _ = tx.Rollback() }()
	// 清空旧数据并依靠外键级联删除轮次。
	if _, err := tx.Exec(`DELETE FROM sessions`); err != nil {
		return err
	}
	// 计算会话写入顺序，确保 order 之外的会话也能落盘。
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
		// 写入会话主体。
		if _, err := tx.Exec(`INSERT INTO sessions(id, title, repo, status, agent, model, is_archived, updated_at, sort_order)
			VALUES($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			s.ID, s.Title, s.Repo, s.Status, s.Agent, s.Model, s.IsArchived, s.UpdatedAt, idx); err != nil {
			return err
		}
		// 按顺序写入该会话的每条轮次。
		for pos, t := range s.Turns {
			if _, err := tx.Exec(`INSERT INTO turns(session_id, position, id, role, text, created_at)
				VALUES($1, $2, $3, $4, $5, $6)`, s.ID, pos, t.ID, t.Role, t.Text, t.CreatedAt); err != nil {
				return err
			}
		}
	}
	// 持久化 Hub 元数据。
	if err := p.setMeta(tx, "hub_next_id", strconv.Itoa(st.NextID)); err != nil {
		return err
	}
	if err := p.setMeta(tx, "hub_server_seq", strconv.FormatInt(st.ServerSeq, 10)); err != nil {
		return err
	}
	return tx.Commit()
}

// ListPairedDevices 返回全部已配对设备。
func (p *Postgres) ListPairedDevices() ([]PairedDevice, error) {
	rows, err := p.db.Query(`SELECT id, display_name, platform, public_key, paired_at, last_seen, revoked FROM devices WHERE kind = 'paired' ORDER BY paired_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PairedDevice{}
	for rows.Next() {
		// 逐行还原配对设备字段。
		var dev PairedDevice
		if err := rows.Scan(&dev.ID, &dev.DisplayName, &dev.Platform, &dev.PublicKey, &dev.PairedAt, &dev.LastSeen, &dev.Revoked); err != nil {
			return nil, err
		}
		out = append(out, dev)
	}
	return out, rows.Err()
}

// SavePairedDevices 用给定列表整体替换配对设备记录。
func (p *Postgres) SavePairedDevices(list []PairedDevice) error {
	tx, err := p.db.Begin()
	if err != nil {
		return err
	}
	// 失败时回滚事务。
	defer func() { _ = tx.Rollback() }()
	// 删除旧的配对设备并重新写入。
	if _, err := tx.Exec(`DELETE FROM devices WHERE kind = 'paired'`); err != nil {
		return err
	}
	for _, dev := range list {
		// 写入单条配对设备记录，冲突时覆盖并清空推送设备专属字段。
		if _, err := tx.Exec(`INSERT INTO devices(id, kind, display_name, platform, public_key, paired_at, last_seen, revoked)
			VALUES($1, 'paired', $2, $3, $4, $5, $6, $7)
			ON CONFLICT(id) DO UPDATE SET kind = 'paired', display_name = excluded.display_name,
				platform = excluded.platform, public_key = excluded.public_key, paired_at = excluded.paired_at,
				last_seen = excluded.last_seen, revoked = excluded.revoked,
				token = '', last_active_at = 0`,
			dev.ID, dev.DisplayName, dev.Platform, dev.PublicKey, dev.PairedAt, dev.LastSeen, dev.Revoked); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListPushDevices 返回全部推送设备。
func (p *Postgres) ListPushDevices() ([]PushDevice, error) {
	rows, err := p.db.Query(`SELECT id, display_name, platform, token, last_seen, last_active_at FROM devices WHERE kind = 'push' ORDER BY last_seen DESC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PushDevice{}
	for rows.Next() {
		// 逐行还原推送设备字段。
		var dev PushDevice
		if err := rows.Scan(&dev.DeviceID, &dev.DisplayName, &dev.Platform, &dev.Token, &dev.LastSeen, &dev.LastActiveAt); err != nil {
			return nil, err
		}
		out = append(out, dev)
	}
	return out, rows.Err()
}

// SavePushDevices 用给定列表整体替换推送设备记录。
func (p *Postgres) SavePushDevices(list []PushDevice) error {
	tx, err := p.db.Begin()
	if err != nil {
		return err
	}
	// 失败时回滚事务。
	defer func() { _ = tx.Rollback() }()
	// 删除旧的推送设备并重新写入。
	if _, err := tx.Exec(`DELETE FROM devices WHERE kind = 'push'`); err != nil {
		return err
	}
	for _, dev := range list {
		// 写入单条推送设备记录，冲突时覆盖并清空配对设备专属字段。
		if _, err := tx.Exec(`INSERT INTO devices(id, kind, display_name, platform, last_seen, token, last_active_at)
			VALUES($1, 'push', $2, $3, $4, $5, $6)
			ON CONFLICT(id) DO UPDATE SET kind = 'push', display_name = excluded.display_name,
				platform = excluded.platform, last_seen = excluded.last_seen, token = excluded.token,
				last_active_at = excluded.last_active_at, public_key = '', paired_at = 0, revoked = FALSE`,
			dev.DeviceID, dev.DisplayName, dev.Platform, dev.LastSeen, dev.Token, dev.LastActiveAt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListPairingCodes 返回全部持久化的配对码。
func (p *Postgres) ListPairingCodes() ([]PairingCode, error) {
	rows, err := p.db.Query(`SELECT code, status, created_at, expires_at, device_id FROM pairing_codes ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PairingCode{}
	for rows.Next() {
		// 还原单条配对码记录。
		var pc PairingCode
		if err := rows.Scan(&pc.Code, &pc.Status, &pc.CreatedAt, &pc.ExpiresAt, &pc.DeviceID); err != nil {
			return nil, err
		}
		out = append(out, pc)
	}
	return out, rows.Err()
}

// SavePairingCode 写入或更新一条配对码。
func (p *Postgres) SavePairingCode(pc PairingCode) error {
	_, err := p.db.Exec(`INSERT INTO pairing_codes(code, status, created_at, expires_at, device_id)
		VALUES($1, $2, $3, $4, $5)
		ON CONFLICT(code) DO UPDATE SET status = excluded.status, created_at = excluded.created_at,
			expires_at = excluded.expires_at, device_id = excluded.device_id`,
		pc.Code, pc.Status, pc.CreatedAt, pc.ExpiresAt, pc.DeviceID)
	return err
}

// DeletePairingCode 删除指定配对码。
func (p *Postgres) DeletePairingCode(code string) error {
	_, err := p.db.Exec(`DELETE FROM pairing_codes WHERE code = $1`, code)
	return err
}

// SaveDeviceCode 写入或更新一条设备授权码记录。
func (p *Postgres) SaveDeviceCode(dc DeviceCode) error {
	_, err := p.db.Exec(`INSERT INTO oauth_device_codes(
			device_code, user_code, status, email, client_id, created_at, expires_at, approved_at, last_polled_at)
		VALUES($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT(device_code) DO UPDATE SET
			user_code = excluded.user_code,
			status = excluded.status,
			email = excluded.email,
			client_id = excluded.client_id,
			created_at = excluded.created_at,
			expires_at = excluded.expires_at,
			approved_at = excluded.approved_at,
			last_polled_at = excluded.last_polled_at`,
		dc.DeviceCode, dc.UserCode, dc.Status, dc.Email, dc.ClientID,
		dc.CreatedAt, dc.ExpiresAt, dc.ApprovedAt, dc.LastPolledAt)
	return err
}

// GetDeviceCode 按设备码查询记录，不存在时返回 nil, nil。
func (p *Postgres) GetDeviceCode(deviceCode string) (*DeviceCode, error) {
	row := p.db.QueryRow(`SELECT device_code, user_code, status, email, client_id,
		created_at, expires_at, approved_at, last_polled_at
		FROM oauth_device_codes WHERE device_code = $1`, deviceCode)
	dc, err := scanDeviceCode(row.Scan)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return dc, nil
}

// GetDeviceCodeByUserCode 按用户输入码查询记录，不存在时返回 nil, nil。
func (p *Postgres) GetDeviceCodeByUserCode(userCode string) (*DeviceCode, error) {
	row := p.db.QueryRow(`SELECT device_code, user_code, status, email, client_id,
		created_at, expires_at, approved_at, last_polled_at
		FROM oauth_device_codes WHERE user_code = $1`, userCode)
	dc, err := scanDeviceCode(row.Scan)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return dc, nil
}

// ApproveDeviceCode 在记录仍待确认且未过期时将其标记为已批准，返回是否更新成功。
func (p *Postgres) ApproveDeviceCode(userCode, email string, now int64) (bool, error) {
	res, err := p.db.Exec(`UPDATE oauth_device_codes SET status = 'approved', email = $1, approved_at = $2
		WHERE user_code = $3 AND status = 'pending' AND expires_at > $4`, email, now, userCode, now)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// ConsumeDeviceCode 将已批准的授权码原子标记为已兑换，返回是否兑换成功。
func (p *Postgres) ConsumeDeviceCode(deviceCode string, now int64) (bool, error) {
	res, err := p.db.Exec(`UPDATE oauth_device_codes SET status = 'consumed'
		WHERE device_code = $1 AND status = 'approved' AND expires_at > $2`, deviceCode, now)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// TouchDeviceCodePoll 记录设备码最近一次轮询时间，用于判断轮询是否过快。
func (p *Postgres) TouchDeviceCodePoll(deviceCode string, now int64) error {
	_, err := p.db.Exec(`UPDATE oauth_device_codes SET last_polled_at = $1 WHERE device_code = $2`, now, deviceCode)
	return err
}

// DeleteDeviceCode 删除指定设备码记录。
func (p *Postgres) DeleteDeviceCode(deviceCode string) error {
	_, err := p.db.Exec(`DELETE FROM oauth_device_codes WHERE device_code = $1`, deviceCode)
	return err
}

// DeleteExpiredDeviceCodes 清理所有已过期的设备授权码。
func (p *Postgres) DeleteExpiredDeviceCodes(now int64) error {
	_, err := p.db.Exec(`DELETE FROM oauth_device_codes WHERE expires_at <= $1`, now)
	return err
}

// EnqueuePush 追加写入一条推送队列记录。
func (p *Postgres) EnqueuePush(rec PushRecord) error {
	// 若状态为空则默认为排队中。
	status := rec.Status
	if status == "" {
		status = "queued"
	}
	_, err := p.db.Exec(`INSERT INTO push_queue(id, device_id, platform, title, body, event, chat_id, status, created_at, dispatched_at)
		VALUES($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		ON CONFLICT(id) DO UPDATE SET device_id = excluded.device_id, platform = excluded.platform,
			title = excluded.title, body = excluded.body, event = excluded.event, chat_id = excluded.chat_id,
			status = excluded.status, created_at = excluded.created_at, dispatched_at = excluded.dispatched_at`,
		rec.ID, rec.DeviceID, rec.Platform, rec.Title, rec.Body, rec.Event, rec.ChatID, status, rec.CreatedAt, rec.DispatchedAt)
	return err
}

// ListPushQueue 按入队顺序返回全部推送记录。
func (p *Postgres) ListPushQueue() ([]PushRecord, error) {
	// 使用自增 seq 保持追加顺序。
	rows, err := p.db.Query(`SELECT id, device_id, platform, title, body, event, chat_id, status, created_at, dispatched_at
		FROM push_queue ORDER BY seq ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PushRecord{}
	for rows.Next() {
		// 扫描单条推送记录。
		var rec PushRecord
		if err := rows.Scan(&rec.ID, &rec.DeviceID, &rec.Platform, &rec.Title, &rec.Body, &rec.Event, &rec.ChatID, &rec.Status, &rec.CreatedAt, &rec.DispatchedAt); err != nil {
			return nil, err
		}
		if rec.Status == "" {
			rec.Status = "queued"
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// SavePushQueue 用给定列表整体替换推送队列表内容。
func (p *Postgres) SavePushQueue(list []PushRecord) error {
	tx, err := p.db.Begin()
	if err != nil {
		return err
	}
	// 失败时回滚事务。
	defer func() { _ = tx.Rollback() }()
	// 清空旧队列并按顺序重新写入。
	if _, err := tx.Exec(`DELETE FROM push_queue`); err != nil {
		return err
	}
	for _, rec := range list {
		// 写入单条推送记录，seq 由序列自动生成以保持列表顺序。
		if _, err := tx.Exec(`INSERT INTO push_queue(id, device_id, platform, title, body, event, chat_id, status, created_at, dispatched_at)
			VALUES($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
			rec.ID, rec.DeviceID, rec.Platform, rec.Title, rec.Body, rec.Event, rec.ChatID, rec.Status, rec.CreatedAt, rec.DispatchedAt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// InsertTelemetry 写入一条清洗后的遥测批次负载。
func (p *Postgres) InsertTelemetry(installationID, payload string, receivedAt int64) error {
	_, err := p.db.Exec(`INSERT INTO telemetry_events(installation_id, payload, received_at) VALUES($1, $2, $3)`,
		installationID, payload, receivedAt)
	return err
}

// ListTelemetryPayloads 按写入顺序返回全部遥测负载文本。
func (p *Postgres) ListTelemetryPayloads() ([]string, error) {
	rows, err := p.db.Query(`SELECT payload FROM telemetry_events ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		// 读取单条负载字符串。
		var payload string
		if err := rows.Scan(&payload); err != nil {
			return nil, err
		}
		out = append(out, payload)
	}
	return out, rows.Err()
}

// CountTelemetry 返回已入库的遥测批次数量。
func (p *Postgres) CountTelemetry() (int64, error) {
	var n int64
	err := p.db.QueryRow(`SELECT COUNT(*) FROM telemetry_events`).Scan(&n)
	return n, err
}

// InsertFeedback 写入一条用户反馈。
func (p *Postgres) InsertFeedback(entry FeedbackEntry) error {
	_, err := p.db.Exec(`INSERT INTO feedback(received_at, comment, email, name, app_version, os, device)
		VALUES($1, $2, $3, $4, $5, $6, $7)`,
		entry.ReceivedAt, entry.Comment, entry.Email, entry.Name, entry.AppVersion, entry.OS, entry.Device)
	return err
}

// ListAutomations 返回按创建时间排序的全部定时任务。
func (p *Postgres) ListAutomations() ([]Automation, error) {
	rows, err := p.db.Query(`SELECT id, name, prompt, repo, cron, enabled, last_run, next_run, created_at, updated_at FROM automations ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Automation{}
	for rows.Next() {
		// 扫描单条任务记录。
		var a Automation
		if err := rows.Scan(&a.ID, &a.Name, &a.Prompt, &a.Repo, &a.Cron, &a.Enabled, &a.LastRun, &a.NextRun, &a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// GetAutomation 按 ID 查询单个定时任务。
func (p *Postgres) GetAutomation(id string) (Automation, bool, error) {
	var a Automation
	err := p.db.QueryRow(`SELECT id, name, prompt, repo, cron, enabled, last_run, next_run, created_at, updated_at FROM automations WHERE id = $1`, id).
		Scan(&a.ID, &a.Name, &a.Prompt, &a.Repo, &a.Cron, &a.Enabled, &a.LastRun, &a.NextRun, &a.CreatedAt, &a.UpdatedAt)
	if err == sql.ErrNoRows {
		return Automation{}, false, nil
	}
	if err != nil {
		return Automation{}, false, err
	}
	return a, true, nil
}

// SaveAutomation 写入或更新一条定时任务。
func (p *Postgres) SaveAutomation(a Automation) error {
	_, err := p.db.Exec(`INSERT INTO automations(id, name, prompt, repo, cron, enabled, last_run, next_run, created_at, updated_at)
		VALUES($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name, prompt = excluded.prompt, repo = excluded.repo,
			cron = excluded.cron, enabled = excluded.enabled, last_run = excluded.last_run,
			next_run = excluded.next_run, created_at = excluded.created_at, updated_at = excluded.updated_at`,
		a.ID, a.Name, a.Prompt, a.Repo, a.Cron, a.Enabled, a.LastRun, a.NextRun, a.CreatedAt, a.UpdatedAt)
	return err
}

// UpdateAutomation 更新已存在的定时任务，不存在时返回 false。
func (p *Postgres) UpdateAutomation(a Automation) (bool, error) {
	res, err := p.db.Exec(`UPDATE automations SET name = $1, prompt = $2, repo = $3, cron = $4, enabled = $5,
		last_run = $6, next_run = $7, created_at = $8, updated_at = $9 WHERE id = $10`,
		a.Name, a.Prompt, a.Repo, a.Cron, a.Enabled, a.LastRun, a.NextRun, a.CreatedAt, a.UpdatedAt, a.ID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// DeleteAutomation 删除任务及其执行历史，返回是否存在记录。
func (p *Postgres) DeleteAutomation(id string) (bool, error) {
	// 依赖外键级联删除对应的执行记录。
	res, err := p.db.Exec(`DELETE FROM automations WHERE id = $1`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// DueAutomations 返回已到期且启用的定时任务。
func (p *Postgres) DueAutomations(nowMs int64) ([]Automation, error) {
	rows, err := p.db.Query(`SELECT id, name, prompt, repo, cron, enabled, last_run, next_run, created_at, updated_at
		FROM automations WHERE enabled = TRUE AND next_run > 0 AND next_run <= $1 ORDER BY next_run ASC`, nowMs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Automation{}
	for rows.Next() {
		// 扫描单条到期任务。
		var a Automation
		if err := rows.Scan(&a.ID, &a.Name, &a.Prompt, &a.Repo, &a.Cron, &a.Enabled, &a.LastRun, &a.NextRun, &a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ListAutomationRuns 返回指定任务的历史执行记录，按发生顺序排列。
func (p *Postgres) ListAutomationRuns(automationID string) ([]AutomationRun, error) {
	rows, err := p.db.Query(`SELECT id, automation_id, session_id, trigger, status, error, started_at, finished_at
		FROM automation_runs WHERE automation_id = $1 ORDER BY position ASC`, automationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AutomationRun{}
	for rows.Next() {
		// 扫描单条执行记录。
		var r AutomationRun
		if err := rows.Scan(&r.ID, &r.AutomationID, &r.SessionID, &r.Trigger, &r.Status, &r.Error, &r.StartedAt, &r.FinishedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RecordAutomationRun 追加执行记录、裁剪历史并更新任务的上次与下次执行时间。
func (p *Postgres) RecordAutomationRun(automationID string, run AutomationRun, nextRun int64, keep int) (Automation, bool, error) {
	tx, err := p.db.Begin()
	if err != nil {
		return Automation{}, false, err
	}
	// 失败时回滚事务。
	defer func() { _ = tx.Rollback() }()
	// 计算新记录的位置编号。
	var maxPos int64
	if err := tx.QueryRow(`SELECT COALESCE(MAX(position), 0) FROM automation_runs WHERE automation_id = $1`, automationID).Scan(&maxPos); err != nil {
		return Automation{}, false, err
	}
	pos := int(maxPos) + 1
	// 写入新的执行记录。
	if _, err := tx.Exec(`INSERT INTO automation_runs(id, automation_id, position, session_id, trigger, status, error, started_at, finished_at)
		VALUES($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		run.ID, automationID, pos, run.SessionID, run.Trigger, run.Status, run.Error, run.StartedAt, run.FinishedAt); err != nil {
		return Automation{}, false, err
	}
	// 超出保留上限时删除最旧的记录。
	if keep > 0 {
		if _, err := tx.Exec(`DELETE FROM automation_runs WHERE automation_id = $1 AND position <= $2`,
			automationID, pos-keep); err != nil {
			return Automation{}, false, err
		}
	}
	// 更新任务的上次执行时间与下次执行时间。
	if _, err := tx.Exec(`UPDATE automations SET last_run = $1, next_run = $2 WHERE id = $3`,
		run.StartedAt, nextRun, automationID); err != nil {
		return Automation{}, false, err
	}
	// 读取更新后的任务用于返回。
	var a Automation
	err = tx.QueryRow(`SELECT id, name, prompt, repo, cron, enabled, last_run, next_run, created_at, updated_at FROM automations WHERE id = $1`, automationID).
		Scan(&a.ID, &a.Name, &a.Prompt, &a.Repo, &a.Cron, &a.Enabled, &a.LastRun, &a.NextRun, &a.CreatedAt, &a.UpdatedAt)
	if err == sql.ErrNoRows {
		if err := tx.Commit(); err != nil {
			return Automation{}, false, err
		}
		return Automation{}, false, nil
	}
	if err != nil {
		return Automation{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return Automation{}, false, err
	}
	return a, true, nil
}

// SearchSessions 在 PostgreSQL 中按会话标题与轮次文本执行 ILIKE 搜索，返回按更新时间倒序排列的命中会话。
func (p *Postgres) SearchSessions(query string) ([]SearchHit, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return []SearchHit{}, nil
	}
	pattern := "%" + escapeLike(q) + "%"
	// 左连接匹配的轮次，同时保留仅标题命中的会话；ILIKE 与 SQLite LIKE 一样忽略大小写。
	rows, err := p.db.Query(`SELECT s.id, s.title, s.repo, s.status, s.agent, s.model, s.is_archived, s.updated_at,
			t.id, t.role, t.text
		FROM sessions s
		LEFT JOIN turns t ON t.session_id = s.id AND t.text ILIKE $1 ESCAPE '\'
		WHERE s.title ILIKE $1 ESCAPE '\' OR t.text IS NOT NULL
		ORDER BY s.updated_at DESC, s.sort_order ASC, t.position ASC`, pattern)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	lowerQuery := strings.ToLower(q)
	hits := []SearchHit{}
	index := map[string]int{}
	for rows.Next() {
		// 扫描会话列与可能为空的轮次列。
		var hit SearchHit
		var turnID, turnRole, turnText sql.NullString
		if err := rows.Scan(&hit.SessionID, &hit.Title, &hit.Repo, &hit.Status, &hit.Agent, &hit.Model, &hit.IsArchived, &hit.UpdatedAt,
			&turnID, &turnRole, &turnText); err != nil {
			return nil, err
		}
		pos, ok := index[hit.SessionID]
		if !ok {
			// 首次出现该会话时初始化命中摘要并记录标题是否命中。
			hit.TitleMatch = strings.Contains(strings.ToLower(hit.Title), lowerQuery)
			if hit.TitleMatch {
				hit.Matches = 1
				hit.Snippet = buildSnippet(hit.Title, q)
			}
			hits = append(hits, hit)
			pos = len(hits) - 1
			index[hit.SessionID] = pos
		}
		// 轮次文本命中时累加计数；优先用轮次内容覆盖片段以提供更多上下文。
		if turnText.Valid && strings.Contains(strings.ToLower(turnText.String), lowerQuery) {
			hits[pos].Matches++
			if hits[pos].TurnID == "" {
				hits[pos].Snippet = buildSnippet(turnText.String, q)
				hits[pos].TurnID = turnID.String
				hits[pos].TurnRole = turnRole.String
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return hits, nil
}
