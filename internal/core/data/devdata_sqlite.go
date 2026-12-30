// 本地 dev-data SQLite 表：仅记录 tokens generated 统计。
//
// 来源：core/data/devdataSqlite.ts
package data

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// DevDataSqliteDb 是本地 token 统计数据库的懒加载入口。
type DevDataSqliteDb struct{}

var (
	devDataSQLiteMu sync.Mutex
	devDataSQLiteDB *sql.DB
)

// sqliteDriverName 在已链接的 database/sql 驱动中寻找 sqlite 驱动。
// shortcut: go.mod 尚未引入纯 Go sqlite 驱动（建议 modernc.org/sqlite）；未链接时返回错误而不是 panic。
func sqliteDriverName() string {
	drivers := sql.Drivers()
	for _, candidate := range []string{"sqlite3", "sqlite", "libsql"} {
		for _, driver := range drivers {
			if driver == candidate {
				return candidate
			}
		}
	}
	return ""
}

func createDevDataTables(db *sql.DB) error {
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS tokens_generated (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            model TEXT NOT NULL,
            provider TEXT NOT NULL,
            tokens_generated INTEGER NOT NULL,
            tokens_prompt INTEGER NOT NULL DEFAULT 0,
            timestamp DATETIME DEFAULT CURRENT_TIMESTAMP
        )`); err != nil {
		return err
	}
	rows, err := db.Query("PRAGMA table_info(tokens_generated);")
	if err != nil {
		return err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return err
	}
	cols := append([]string{}, columns...)
	exists := false
	for rows.Next() {
		values := make([]any, len(cols))
		pointers := make([]any, len(cols))
		for i := range values {
			pointers[i] = &values[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			continue
		}
		for i, name := range cols {
			if name == "name" {
				if text, ok := values[i].(string); ok && text == "tokens_prompt" {
					exists = true
				}
			}
			// 有些驱动不返回列名，按固定 schema 位置兜底检查。
			if i == 1 {
				if text, ok := values[i].(string); ok && text == "tokens_prompt" {
					exists = true
				}
			}
		}
	}
	if !exists {
		if _, err := db.Exec("ALTER TABLE tokens_generated ADD COLUMN tokens_prompt INTEGER NOT NULL DEFAULT 0;"); err != nil {
			return err
		}
	}
	return nil
}

func getDevDataSqliteDB() (*sql.DB, error) {
	path := util.GetDevDataSqlitePath()
	devDataSQLiteMu.Lock()
	defer devDataSQLiteMu.Unlock()
	if devDataSQLiteDB != nil {
		if _, err := os.Stat(path); err == nil {
			return devDataSQLiteDB, nil
		}
	}
	driver := sqliteDriverName()
	if driver == "" {
		return nil, errors.New("no sqlite driver linked; add modernc.org/sqlite and blank-import it")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open(driver, path)
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec("PRAGMA busy_timeout = 3000;"); err != nil {
		_ = db.Close()
		return nil, err
	}
	// WAL + NORMAL：token 统计是尽力而为，避免每次插入都 fsync。
	if _, err := db.Exec("PRAGMA journal_mode = WAL;"); err != nil {
		_ = db.Close()
		return nil, err
	}
	if _, err := db.Exec("PRAGMA synchronous = NORMAL;"); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := createDevDataTables(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	devDataSQLiteDB = db
	return db, nil
}

// LogTokensGenerated 记录一次 token 用量。
func (DevDataSqliteDb) LogTokensGenerated(model, provider string, promptTokens, generatedTokens int) error {
	db, err := getDevDataSqliteDB()
	if err != nil {
		return err
	}
	_, err = db.Exec(
		"INSERT INTO tokens_generated (model, provider, tokens_prompt, tokens_generated) VALUES (?, ?, ?, ?)",
		model, provider, promptTokens, generatedTokens,
	)
	return err
}

func queryTokenRows(query string) ([]map[string]any, error) {
	db, err := getDevDataSqliteDB()
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	results := []map[string]any{}
	for rows.Next() {
		values := make([]any, len(columns))
		pointers := make([]any, len(columns))
		for i := range values {
			pointers[i] = &values[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			return nil, err
		}
		row := map[string]any{}
		for i, column := range columns {
			row[column] = values[i]
		}
		results = append(results, row)
	}
	return results, rows.Err()
}

// GetTokensPerDay 按天聚合 token 用量。
func (DevDataSqliteDb) GetTokensPerDay() ([]map[string]any, error) {
	return queryTokenRows(`SELECT date(timestamp) as day, sum(tokens_prompt) as promptTokens, sum(tokens_generated) as generatedTokens
        FROM tokens_generated
        GROUP BY date(timestamp)`)
}

// GetTokensPerModel 按模型聚合 token 用量。
func (DevDataSqliteDb) GetTokensPerModel() ([]map[string]any, error) {
	return queryTokenRows(`SELECT model, sum(tokens_prompt) as promptTokens, sum(tokens_generated) as generatedTokens
        FROM tokens_generated
        GROUP BY model`)
}
