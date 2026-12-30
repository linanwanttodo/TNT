// 文件说明：管理 SQLite 数据库连接、按版本执行 schema 迁移并提供元数据键值读写辅助方法。
package store

import (
	"database/sql"
	"fmt"
	"log"
	"os"
	"path/filepath"

	// 引入纯 Go 的 SQLite 驱动，避免依赖 cgo。
	_ "modernc.org/sqlite"
)

// DB 封装单个数据目录下的 SQLite 连接。
type DB struct {
	db  *sql.DB
	dir string
}

// migration 描述一次 schema 升级及其 SQL 语句。
type migration struct {
	version    int
	statements []string
}

// migrations 按版本顺序保存所有建表与索引语句。
var migrations = []migration{
	{
		version: 1,
		statements: []string{
			// 保存元数据，例如会话序号和旧数据导入标记。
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
				disabled INTEGER NOT NULL DEFAULT 0,
				verified INTEGER NOT NULL DEFAULT 0,
				installation_ids TEXT NOT NULL DEFAULT '[]',
				created_at INTEGER NOT NULL DEFAULT 0
			)`,
			// 保存 Hub 会话元数据。
			`CREATE TABLE IF NOT EXISTS sessions (
				id TEXT PRIMARY KEY,
				title TEXT NOT NULL DEFAULT '',
				repo TEXT NOT NULL DEFAULT '',
				status TEXT NOT NULL DEFAULT '',
				agent TEXT NOT NULL DEFAULT '',
				model TEXT NOT NULL DEFAULT '',
				is_archived INTEGER NOT NULL DEFAULT 0,
				updated_at INTEGER NOT NULL DEFAULT 0,
				sort_order INTEGER NOT NULL DEFAULT 0
			)`,
			// 保存会话下的消息轮次。
			`CREATE TABLE IF NOT EXISTS turns (
				session_id TEXT NOT NULL,
				position INTEGER NOT NULL,
				id TEXT NOT NULL DEFAULT '',
				role TEXT NOT NULL DEFAULT '',
				text TEXT NOT NULL DEFAULT '',
				created_at INTEGER NOT NULL DEFAULT 0,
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
				paired_at INTEGER NOT NULL DEFAULT 0,
				last_seen INTEGER NOT NULL DEFAULT 0,
				revoked INTEGER NOT NULL DEFAULT 0,
				token TEXT NOT NULL DEFAULT '',
				last_active_at INTEGER NOT NULL DEFAULT 0
			)`,
			// 保存配对码及其状态。
			`CREATE TABLE IF NOT EXISTS pairing_codes (
				code TEXT PRIMARY KEY,
				status TEXT NOT NULL DEFAULT 'pending',
				created_at INTEGER NOT NULL DEFAULT 0,
				expires_at INTEGER NOT NULL DEFAULT 0,
				device_id TEXT NOT NULL DEFAULT ''
			)`,
			// 保存原始遥测批次负载。
			`CREATE TABLE IF NOT EXISTS telemetry_events (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				installation_id TEXT NOT NULL DEFAULT '',
				payload TEXT NOT NULL,
				received_at INTEGER NOT NULL DEFAULT 0
			)`,
			// 保存定时任务定义。
			`CREATE TABLE IF NOT EXISTS automations (
				id TEXT PRIMARY KEY,
				name TEXT NOT NULL DEFAULT '',
				prompt TEXT NOT NULL DEFAULT '',
				repo TEXT NOT NULL DEFAULT '',
				cron TEXT NOT NULL DEFAULT '',
				enabled INTEGER NOT NULL DEFAULT 0,
				last_run INTEGER NOT NULL DEFAULT 0,
				next_run INTEGER NOT NULL DEFAULT 0,
				created_at INTEGER NOT NULL DEFAULT 0,
				updated_at INTEGER NOT NULL DEFAULT 0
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
				started_at INTEGER NOT NULL DEFAULT 0,
				finished_at INTEGER NOT NULL DEFAULT 0,
				FOREIGN KEY (automation_id) REFERENCES automations(id) ON DELETE CASCADE
			)`,
			// 保存用户反馈。
			`CREATE TABLE IF NOT EXISTS feedback (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				received_at INTEGER NOT NULL DEFAULT 0,
				comment TEXT NOT NULL DEFAULT '',
				email TEXT NOT NULL DEFAULT '',
				name TEXT NOT NULL DEFAULT '',
				app_version TEXT NOT NULL DEFAULT '',
				os TEXT NOT NULL DEFAULT '',
				device TEXT NOT NULL DEFAULT ''
			)`,
			// 保存待发送和已发送的推送队列。
			`CREATE TABLE IF NOT EXISTS push_queue (
				id TEXT PRIMARY KEY,
				device_id TEXT NOT NULL DEFAULT '',
				platform TEXT NOT NULL DEFAULT '',
				title TEXT NOT NULL DEFAULT '',
				body TEXT NOT NULL DEFAULT '',
				event TEXT NOT NULL DEFAULT '',
				chat_id TEXT NOT NULL DEFAULT '',
				status TEXT NOT NULL DEFAULT 'queued',
				created_at INTEGER NOT NULL DEFAULT 0,
				dispatched_at INTEGER NOT NULL DEFAULT 0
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
				created_at INTEGER NOT NULL DEFAULT 0,
				expires_at INTEGER NOT NULL DEFAULT 0,
				approved_at INTEGER NOT NULL DEFAULT 0,
				last_polled_at INTEGER NOT NULL DEFAULT 0
			)`,
			// 用户码在授权页面唯一，便于按用户码审批。
			`CREATE UNIQUE INDEX IF NOT EXISTS idx_oauth_device_user_code ON oauth_device_codes(user_code)`,
			`CREATE INDEX IF NOT EXISTS idx_oauth_device_expires ON oauth_device_codes(expires_at)`,
		},
	},
	{
		version: 3,
		statements: []string{
			// 记录每条推送最近一次投递结果：目标设备数、成功数、失败数与错误信息。
			`ALTER TABLE push_queue ADD COLUMN devices INTEGER NOT NULL DEFAULT 0`,
			`ALTER TABLE push_queue ADD COLUMN sent INTEGER NOT NULL DEFAULT 0`,
			`ALTER TABLE push_queue ADD COLUMN failed INTEGER NOT NULL DEFAULT 0`,
			`ALTER TABLE push_queue ADD COLUMN last_error TEXT NOT NULL DEFAULT ''`,
		},
	},
}

// openSQLite 打开指定数据目录下的 SQLite 数据库，执行迁移并导入旧 JSON 数据。
func openSQLite(dir string) (*DB, error) {
	// 确保数据目录存在，便于首次创建数据库文件。
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	// 使用 WAL 与忙等待参数，减少多连接并发写入冲突。
	path := filepath.Join(dir, "barezen.db")
	dsn := "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// 单连接串行化写入，避免 SQLite 锁竞争。
	sqlDB.SetMaxOpenConns(1)
	if err := sqlDB.Ping(); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	// 显式开启外键约束。
	if _, err := sqlDB.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	db := &DB{db: sqlDB, dir: dir}
	// 按版本升级 schema。
	if err := db.migrate(); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	// 首次打开时导入旧 JSON 文件，保证历史数据不丢失。
	if err := db.importLegacy(); err != nil {
		log.Printf("store: legacy import from %s: %v", dir, err)
	}
	return db, nil
}

// Close 关闭底层数据库连接。
func (d *DB) Close() error {
	if d == nil || d.db == nil {
		return nil
	}
	return d.db.Close()
}

// migrate 读取 PRAGMA user_version 并顺序执行尚未应用的迁移。
func (d *DB) migrate() error {
	// 查询当前 schema 版本。
	var current int
	if err := d.db.QueryRow(`PRAGMA user_version`).Scan(&current); err != nil {
		return err
	}
	for _, m := range migrations {
		// 已应用的迁移直接跳过。
		if m.version <= current {
			continue
		}
		tx, err := d.db.Begin()
		if err != nil {
			return err
		}
		// 逐条执行该版本的建表语句。
		for _, stmt := range m.statements {
			if _, err := tx.Exec(stmt); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("store: migration %d: %w", m.version, err)
			}
		}
		// 记录最新的 schema 版本号。
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, m.version)); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		current = m.version
	}
	return nil
}

// getMeta 读取 meta 表中的键值。
func (d *DB) getMeta(tx *sql.Tx, key string) (string, bool, error) {
	// 优先在事务中查询，未传入事务时使用数据库连接。
	var row *sql.Row
	if tx != nil {
		row = tx.QueryRow(`SELECT value FROM meta WHERE key = ?`, key)
	} else {
		row = d.db.QueryRow(`SELECT value FROM meta WHERE key = ?`, key)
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

// setMeta 写入或更新 meta 表中的键值。
func (d *DB) setMeta(tx *sql.Tx, key, value string) error {
	// 在事务中或独立连接上执行 upsert。
	const stmt = `INSERT INTO meta(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`
	if tx != nil {
		_, err := tx.Exec(stmt, key, value)
		return err
	}
	_, err := d.db.Exec(stmt, key, value)
	return err
}
