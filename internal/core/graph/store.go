// SQLite 持久化：独立于 indexing 的索引库（默认 code-graph.sqlite），支持整图往返与文件指纹读写。
package graph

import (
	"database/sql"
	"os"
	"path/filepath"

	// 纯 Go SQLite 驱动（go.mod 已间接依赖，tools/sqlite.go 同款）。
	_ "modernc.org/sqlite"
)

// Store 包装代码图 SQLite 数据库。
type Store struct {
	db *sql.DB
}

const graphSchema = `
CREATE TABLE IF NOT EXISTS graph_nodes (
  id TEXT PRIMARY KEY,
  kind TEXT NOT NULL,
  name TEXT NOT NULL,
  path TEXT NOT NULL,
  start_line INTEGER NOT NULL DEFAULT 0,
  end_line INTEGER NOT NULL DEFAULT 0,
  language TEXT NOT NULL DEFAULT '',
  size INTEGER NOT NULL DEFAULT 0,
  symbol_kind TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS graph_edges (
  source TEXT NOT NULL,
  target TEXT NOT NULL,
  kind TEXT NOT NULL,
  weight REAL NOT NULL DEFAULT 0,
  PRIMARY KEY (source, target, kind)
);
CREATE TABLE IF NOT EXISTS graph_meta (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS graph_file_meta (
  path TEXT PRIMARY KEY,
  mod_time INTEGER NOT NULL,
  size INTEGER NOT NULL
);
`

// OpenStore 打开/初始化代码图数据库。
func OpenStore(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(graphSchema); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

// Close 关闭数据库。
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// LoadGraph 读取整张图；空库返回空图。
func (s *Store) LoadGraph() (*Graph, error) {
	graph := NewGraph("")
	rows, err := s.db.Query(`SELECT id, kind, name, path, start_line, end_line, language, size, symbol_kind FROM graph_nodes`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		node := &Node{}
		var kind string
		if err := rows.Scan(&node.ID, &kind, &node.Name, &node.Path,
			&node.StartLine, &node.EndLine, &node.Language, &node.Size, &node.SymbolKind); err != nil {
			rows.Close()
			return nil, err
		}
		node.Kind = NodeKind(kind)
		graph.Nodes = append(graph.Nodes, node)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	edgeRows, err := s.db.Query(`SELECT source, target, kind, weight FROM graph_edges`)
	if err != nil {
		return nil, err
	}
	for edgeRows.Next() {
		edge := Edge{}
		var kind string
		if err := edgeRows.Scan(&edge.Source, &edge.Target, &kind, &edge.Weight); err != nil {
			edgeRows.Close()
			return nil, err
		}
		edge.Kind = EdgeKind(kind)
		graph.Edges = append(graph.Edges, edge)
	}
	if err := edgeRows.Err(); err != nil {
		edgeRows.Close()
		return nil, err
	}
	edgeRows.Close()

	var root string
	_ = s.db.QueryRow(`SELECT value FROM graph_meta WHERE key = 'root'`).Scan(&root)
	graph.Root = root
	graph.BuildIndexes()
	return graph, nil
}

// SaveGraph 整图覆盖写入（事务内先清后插，避免半写状态）。
func (s *Store) SaveGraph(graph *Graph) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`DELETE FROM graph_nodes`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM graph_edges`); err != nil {
		return err
	}
	nodeStmt, err := tx.Prepare(`INSERT OR REPLACE INTO graph_nodes
    (id, kind, name, path, start_line, end_line, language, size, symbol_kind)
    VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	for _, node := range graph.Nodes {
		if _, err := nodeStmt.Exec(node.ID, string(node.Kind), node.Name, node.Path,
			node.StartLine, node.EndLine, node.Language, node.Size, node.SymbolKind); err != nil {
			nodeStmt.Close()
			return err
		}
	}
	nodeStmt.Close()
	edgeStmt, err := tx.Prepare(`INSERT OR REPLACE INTO graph_edges (source, target, kind, weight) VALUES (?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	for _, edge := range graph.Edges {
		if _, err := edgeStmt.Exec(edge.Source, edge.Target, string(edge.Kind), edge.Weight); err != nil {
			edgeStmt.Close()
			return err
		}
	}
	edgeStmt.Close()
	if _, err := tx.Exec(`INSERT OR REPLACE INTO graph_meta (key, value) VALUES ('root', ?)`, graph.Root); err != nil {
		return err
	}
	return tx.Commit()
}

// LoadFingerprints 读取文件指纹表。
func (s *Store) LoadFingerprints() (map[string]FileFingerprint, error) {
	out := map[string]FileFingerprint{}
	rows, err := s.db.Query(`SELECT path, mod_time, size FROM graph_file_meta`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var path string
		var fp FileFingerprint
		if err := rows.Scan(&path, &fp.ModTime, &fp.Size); err != nil {
			return out, err
		}
		out[path] = fp
	}
	return out, rows.Err()
}

// SaveFingerprints 覆盖写入文件指纹表。
func (s *Store) SaveFingerprints(fingerprints map[string]FileFingerprint) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`DELETE FROM graph_file_meta`); err != nil {
		return err
	}
	stmt, err := tx.Prepare(`INSERT INTO graph_file_meta (path, mod_time, size) VALUES (?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for path, fp := range fingerprints {
		if _, err := stmt.Exec(path, fp.ModTime, fp.Size); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SaveToSQLite 便捷函数：把图写到指定 SQLite 文件。
func SaveToSQLite(path string, graph *Graph) error {
	store, err := OpenStore(path)
	if err != nil {
		return err
	}
	defer store.Close()
	return store.SaveGraph(graph)
}

// LoadFromSQLite 便捷函数：从指定 SQLite 文件读取图。
func LoadFromSQLite(path string) (*Graph, error) {
	store, err := OpenStore(path)
	if err != nil {
		return nil, err
	}
	defer store.Close()
	return store.LoadGraph()
}
