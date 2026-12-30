// 向量存储：用 SQLite 表保存分块向量（float64 小端 blob），检索时在 Go 侧算余弦相似度。
// 没有原生 LanceDB 绑定时，LanceDbIndex 通过这个实现保持同样的连接/表接口。
package indexing

import (
	"context"
	"database/sql"
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"strings"
)

type sqliteVectorStore struct {
	ctx context.Context
	db  *sql.DB
}

func newSQLiteVectorStore(ctx context.Context, db *sql.DB) *sqliteVectorStore {
	return &sqliteVectorStore{ctx: ctx, db: db}
}

func (s *sqliteVectorStore) ensureSchema() error {
	_, err := execInCtx(s.ctx, s.db, `CREATE TABLE IF NOT EXISTS lance_vectors (
        table_name TEXT NOT NULL,
        uuid TEXT NOT NULL,
        path TEXT NOT NULL,
        cachekey TEXT NOT NULL,
        startLine INTEGER NOT NULL,
        endLine INTEGER NOT NULL,
        contents TEXT NOT NULL,
        vector BLOB NOT NULL,
        PRIMARY KEY (table_name, uuid)
    )`)
	return err
}

func (s *sqliteVectorStore) TableNames() ([]string, error) {
	if err := s.ensureSchema(); err != nil {
		return nil, err
	}
	rows, err := queryInCtx(s.ctx, s.db, "SELECT DISTINCT table_name FROM lance_vectors ORDER BY table_name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

func (s *sqliteVectorStore) OpenTable(name string) (LanceDBTable, error) {
	if err := s.ensureSchema(); err != nil {
		return nil, err
	}
	var one int
	err := queryRowInCtx(s.ctx, s.db, "SELECT 1 FROM lance_vectors WHERE table_name = ? LIMIT 1", name).Scan(&one)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("table not found: %s", name)
	}
	if err != nil {
		return nil, err
	}
	return &sqliteVectorTable{store: s, name: name}, nil
}

func (s *sqliteVectorStore) CreateTable(name string, rows []map[string]any) (LanceDBTable, error) {
	if err := s.ensureSchema(); err != nil {
		return nil, err
	}
	if _, err := execInCtx(s.ctx, s.db, "DELETE FROM lance_vectors WHERE table_name = ?", name); err != nil {
		return nil, err
	}
	table := &sqliteVectorTable{store: s, name: name}
	if err := table.Add(rows); err != nil {
		return nil, err
	}
	return table, nil
}

type sqliteVectorTable struct {
	store *sqliteVectorStore
	name  string
}

func vectorToFloats(value any) []float64 {
	switch vec := value.(type) {
	case []float64:
		return vec
	case []float32:
		out := make([]float64, len(vec))
		for i, v := range vec {
			out[i] = float64(v)
		}
		return out
	case []any:
		out := make([]float64, 0, len(vec))
		for _, item := range vec {
			if f, ok := item.(float64); ok {
				out = append(out, f)
			}
		}
		return out
	}
	return nil
}

func rowInt(value any) int {
	switch v := value.(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	}
	return 0
}

func rowString(value any) string {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return text
	}
	return fmt.Sprint(value)
}

func encodeVectorBlob(vector []float64) []byte {
	buf := make([]byte, 8*len(vector))
	for i, v := range vector {
		binary.LittleEndian.PutUint64(buf[i*8:], math.Float64bits(v))
	}
	return buf
}

func decodeVectorBlob(blob []byte) []float64 {
	if len(blob)%8 != 0 {
		return nil
	}
	vector := make([]float64, len(blob)/8)
	for i := range vector {
		vector[i] = math.Float64frombits(binary.LittleEndian.Uint64(blob[i*8:]))
	}
	return vector
}

// cosineSimilarity 返回两个向量的余弦相似度；维度不同或零向量返回 0。
func cosineSimilarity(a, b []float64) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, normA, normB float64
	for i := range a {
		dot += a[i] * b[i]
		normA += a[i] * a[i]
		normB += b[i] * b[i]
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	return dot / (math.Sqrt(normA) * math.Sqrt(normB))
}

func (t *sqliteVectorTable) Add(rows []map[string]any) error {
	for _, row := range rows {
		_, err := execInCtx(t.store.ctx, t.store.db,
			`INSERT INTO lance_vectors (table_name, uuid, path, cachekey, startLine, endLine, contents, vector)
             VALUES (?, ?, ?, ?, ?, ?, ?, ?)
             ON CONFLICT(table_name, uuid) DO UPDATE SET
               path = excluded.path,
               cachekey = excluded.cachekey,
               startLine = excluded.startLine,
               endLine = excluded.endLine,
               contents = excluded.contents,
               vector = excluded.vector`,
			t.name, rowString(row["uuid"]), rowString(row["path"]), rowString(row["cachekey"]),
			rowInt(row["startLine"]), rowInt(row["endLine"]), rowString(row["contents"]),
			encodeVectorBlob(vectorToFloats(row["vector"])),
		)
		if err != nil {
			return err
		}
	}
	return nil
}

func parseDeleteFilter(filter string) (cachekey, path string, ok bool) {
	const prefix = "cachekey = '"
	const middle = "' AND path = '"
	if !strings.HasPrefix(filter, prefix) || !strings.HasSuffix(filter, "'") {
		return "", "", false
	}
	rest := filter[len(prefix) : len(filter)-1]
	at := strings.Index(rest, middle)
	if at < 0 {
		return "", "", false
	}
	return strings.ReplaceAll(rest[:at], "''", "'"), strings.ReplaceAll(rest[at+len(middle):], "''", "'"), true
}

func (t *sqliteVectorTable) Delete(filter string) error {
	cachekey, path, ok := parseDeleteFilter(filter)
	if !ok {
		return fmt.Errorf("unsupported delete filter: %s", filter)
	}
	_, err := execInCtx(t.store.ctx, t.store.db,
		"DELETE FROM lance_vectors WHERE table_name = ? AND cachekey = ? AND path = ?",
		t.name, cachekey, path,
	)
	return err
}

func (t *sqliteVectorTable) Search(vector []float64, n int, directory string) ([]map[string]any, error) {
	rows, err := queryInCtx(t.store.ctx, t.store.db,
		"SELECT uuid, path, cachekey, startLine, endLine, contents, vector FROM lance_vectors WHERE table_name = ?",
		t.name,
	)
	if err != nil {
		return nil, err
	}
	results := []map[string]any{}
	for rows.Next() {
		var uuid, path, cachekey, contents string
		var startLine, endLine int
		var blob []byte
		if err := rows.Scan(&uuid, &path, &cachekey, &startLine, &endLine, &contents, &blob); err != nil {
			rows.Close()
			return nil, err
		}
		if directory != "" && !strings.HasPrefix(path, directory) {
			continue
		}
		distance := 1 - cosineSimilarity(vector, decodeVectorBlob(blob))
		results = append(results, map[string]any{
			"uuid":      uuid,
			"path":      path,
			"cachekey":  cachekey,
			"startLine": startLine,
			"endLine":   endLine,
			"contents":  contents,
			"_distance": distance,
		})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(results, func(i, j int) bool {
		return results[i]["_distance"].(float64) < results[j]["_distance"].(float64)
	})
	// 带目录过滤时先取前 300 个候选，与按目录近邻检索的上限一致。
	if directory != "" && len(results) > 300 {
		results = results[:300]
	}
	if n > 0 && len(results) > n {
		results = results[:n]
	}
	return results, nil
}
