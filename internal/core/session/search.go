// 本地会话全文检索：把每个会话的消息文本写进 SQLite FTS5 索引（trigram 分词），
// 按会话 transcript 的修改时间增量刷新，无索引时自动重建。
package session

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	_ "modernc.org/sqlite"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

const (
	sessionSearchDefaultLimit = 8
	sessionSearchMaxLimit     = 50
	// trigram 分词要求查询词至少 3 个字符，更短的词走 LIKE 兜底。
	sessionSearchMinTokenRunes = 3
)

// SessionSearchHit 是一条会话检索命中。
type SessionSearchHit struct {
	SessionID          string  `json:"sessionId"`
	Title              string  `json:"title"`
	WorkspaceDirectory string  `json:"workspaceDirectory,omitempty"`
	MessageID          string  `json:"messageId,omitempty"`
	Role               string  `json:"role,omitempty"`
	Timestamp          string  `json:"timestamp,omitempty"`
	Snippet            string  `json:"snippet"`
	Score              float64 `json:"score"`
}

const sessionSearchSchema = `
CREATE TABLE IF NOT EXISTS indexed_sessions (
  session_id TEXT PRIMARY KEY,
  title TEXT NOT NULL DEFAULT '',
  cwd TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL DEFAULT '',
  transcript_mtime INTEGER NOT NULL DEFAULT 0,
  transcript_size INTEGER NOT NULL DEFAULT 0
);
CREATE VIRTUAL TABLE IF NOT EXISTS session_fts USING fts5(
  session_id UNINDEXED,
  message_id UNINDEXED,
  role UNINDEXED,
  timestamp UNINDEXED,
  content,
  tokenize = 'trigram'
);
`

func openSessionSearchIndex() (*sql.DB, error) {
	path := GetSessionSearchIndexPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(sessionSearchSchema); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// sessionSearchText 取出一条历史消息里可检索的文本。
func sessionSearchText(item core.ChatHistoryItem) string {
	parts := []string{}
	if text := strings.TrimSpace(item.UserText); text != "" {
		parts = append(parts, text)
	}
	encoded, err := json.Marshal(item)
	if err == nil {
		var raw map[string]any
		if json.Unmarshal(encoded, &raw) == nil {
			if message, ok := raw["message"].(map[string]any); ok {
				if text := strings.TrimSpace(mapContentText(message["content"])); text != "" && (len(parts) == 0 || parts[0] != text) {
					parts = append(parts, text)
				}
			}
		}
	}
	if text := strings.TrimSpace(item.ConversationSummary); text != "" {
		parts = append(parts, text)
	}
	return strings.Join(parts, "\n")
}

type indexedSessionState struct {
	mtime int64
	size  int64
}

func (s *SessionSearchIndex) loadIndexedState() map[string]indexedSessionState {
	state := map[string]indexedSessionState{}
	rows, err := s.db.Query(`SELECT session_id, transcript_mtime, transcript_size FROM indexed_sessions`)
	if err != nil {
		return state
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var entry indexedSessionState
		if rows.Scan(&id, &entry.mtime, &entry.size) == nil {
			state[id] = entry
		}
	}
	return state
}

func (s *SessionSearchIndex) dropSession(sessionID string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM session_fts WHERE session_id = ?`, sessionID); err != nil {
		_ = tx.Rollback()
		return err
	}
	if _, err := tx.Exec(`DELETE FROM indexed_sessions WHERE session_id = ?`, sessionID); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func (s *SessionSearchIndex) indexSession(session core.Session, meta SessionMeta, mtime, size int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	rollback := func(err error) error {
		_ = tx.Rollback()
		return err
	}
	if _, err := tx.Exec(`DELETE FROM session_fts WHERE session_id = ?`, session.SessionID); err != nil {
		return rollback(err)
	}
	if _, err := tx.Exec(`INSERT OR REPLACE INTO indexed_sessions
		(session_id, title, cwd, updated_at, transcript_mtime, transcript_size)
		VALUES (?, ?, ?, ?, ?, ?)`,
		session.SessionID, session.Title, session.WorkspaceDirectory, meta.UpdatedAt, mtime, size); err != nil {
		return rollback(err)
	}
	for _, item := range session.History {
		text := sessionSearchText(item)
		if strings.TrimSpace(text) == "" {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO session_fts (session_id, message_id, role, timestamp, content)
			VALUES (?, ?, ?, ?, ?)`,
			session.SessionID, item.MessageID, item.Message.Role, item.MessageTimestamp, text); err != nil {
			return rollback(err)
		}
	}
	return tx.Commit()
}

// SessionSearchIndex 是本地会话全文检索索引句柄。
type SessionSearchIndex struct {
	db *sql.DB
	// Force 为真时忽略已记录的 mtime/大小，重写全部会话。
	Force bool
}

// OpenSessionSearchIndex 打开（并在首次使用时初始化）本地会话检索索引。
func OpenSessionSearchIndex() (*SessionSearchIndex, error) {
	db, err := openSessionSearchIndex()
	if err != nil {
		return nil, err
	}
	return &SessionSearchIndex{db: db}, nil
}

// Close 关闭索引句柄。
func (s *SessionSearchIndex) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// Refresh 按 transcript 的修改时间与大小增量刷新索引，返回重建的会话数。
func (s *SessionSearchIndex) Refresh() (int, error) {
	if s.Force {
		if _, err := s.db.Exec(`DELETE FROM session_fts`); err != nil {
			return 0, err
		}
		if _, err := s.db.Exec(`DELETE FROM indexed_sessions`); err != nil {
			return 0, err
		}
	}
	indexed := s.loadIndexedState()
	seen := map[string]bool{}
	rebuilt := 0
	metas := SessionStoreSingleton.List(SessionStoreListOptions{
		IncludeArchived:  true,
		IncludeSubagents: true,
		IncludeEmpty:     true,
	})
	for _, meta := range metas {
		info, err := os.Stat(GetTranscriptPath(meta.SessionID))
		if err != nil {
			if _, ok := indexed[meta.SessionID]; ok {
				if dropErr := s.dropSession(meta.SessionID); dropErr == nil {
					delete(indexed, meta.SessionID)
				}
			}
			continue
		}
		seen[meta.SessionID] = true
		mtime := info.ModTime().UnixNano()
		size := info.Size()
		if entry, ok := indexed[meta.SessionID]; ok && entry.mtime == mtime && entry.size == size {
			continue
		}
		loaded := SessionStoreSingleton.Load(meta.SessionID)
		if loaded == nil {
			continue
		}
		if err := s.indexSession(loaded.Session, loaded.Meta, mtime, size); err != nil {
			return rebuilt, err
		}
		rebuilt++
	}
	for sessionID := range indexed {
		if !seen[sessionID] {
			if err := s.dropSession(sessionID); err != nil {
				return rebuilt, err
			}
		}
	}
	return rebuilt, nil
}

func buildSessionFTSQuery(query string) (string, bool) {
	fields := strings.Fields(query)
	if len(fields) == 0 {
		return "", false
	}
	quoted := make([]string, 0, len(fields))
	for _, field := range fields {
		if utf8.RuneCountInString(field) < sessionSearchMinTokenRunes {
			return "", false
		}
		escaped := strings.ReplaceAll(field, `"`, `""`)
		quoted = append(quoted, `"`+escaped+`"`)
	}
	return strings.Join(quoted, " AND "), true
}

func escapeSQLiteLike(value string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(value)
}

func clampSessionSearchLimit(limit int) int {
	if limit <= 0 {
		return sessionSearchDefaultLimit
	}
	if limit > sessionSearchMaxLimit {
		return sessionSearchMaxLimit
	}
	return limit
}

// Search 在本地会话索引上检索，返回最相关的命中。
func (s *SessionSearchIndex) Search(query string, limit int) ([]SessionSearchHit, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return []SessionSearchHit{}, nil
	}
	limit = clampSessionSearchLimit(limit)
	hits := []SessionSearchHit{}
	if ftsQuery, ok := buildSessionFTSQuery(query); ok {
		rows, err := s.db.Query(`SELECT session_fts.session_id, indexed_sessions.title, indexed_sessions.cwd,
			session_fts.message_id, session_fts.role, session_fts.timestamp,
			snippet(session_fts, 4, '', '', '...', 24), bm25(session_fts)
			FROM session_fts JOIN indexed_sessions ON indexed_sessions.session_id = session_fts.session_id
			WHERE session_fts MATCH ?
			ORDER BY bm25(session_fts) LIMIT ?`, ftsQuery, limit)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var hit SessionSearchHit
			var rank float64
			if err := rows.Scan(&hit.SessionID, &hit.Title, &hit.WorkspaceDirectory,
				&hit.MessageID, &hit.Role, &hit.Timestamp, &hit.Snippet, &rank); err != nil {
				return nil, err
			}
			hit.Score = -rank
			hits = append(hits, hit)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return hits, nil
	}
	rows, err := s.db.Query(`SELECT session_fts.session_id, indexed_sessions.title, indexed_sessions.cwd,
		session_fts.message_id, session_fts.role, session_fts.timestamp, session_fts.content
		FROM session_fts JOIN indexed_sessions ON indexed_sessions.session_id = session_fts.session_id
		WHERE session_fts.content LIKE ? ESCAPE '\'
		ORDER BY indexed_sessions.updated_at DESC LIMIT ?`, "%"+escapeSQLiteLike(query)+"%", limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var hit SessionSearchHit
		var content string
		if err := rows.Scan(&hit.SessionID, &hit.Title, &hit.WorkspaceDirectory,
			&hit.MessageID, &hit.Role, &hit.Timestamp, &content); err != nil {
			return nil, err
		}
		hit.Snippet = buildSearchSnippet(content, query, 200)
		hits = append(hits, hit)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return hits, nil
}

// buildSearchSnippet 截取关键词附近的文本片段。
func buildSearchSnippet(content, query string, width int) string {
	runes := []rune(content)
	if len(runes) <= width {
		return content
	}
	lowered := strings.ToLower(content)
	runedQuery := strings.ToLower(query)
	byteIndex := strings.Index(lowered, runedQuery)
	center := 0
	if byteIndex > 0 {
		center = utf8.RuneCountInString(content[:byteIndex])
	}
	start := center - width/3
	if start < 0 {
		start = 0
	}
	end := start + width
	if end > len(runes) {
		end = len(runes)
		start = end - width
		if start < 0 {
			start = 0
		}
	}
	snippet := string(runes[start:end])
	if start > 0 {
		snippet = "..." + snippet
	}
	if end < len(runes) {
		snippet += "..."
	}
	return snippet
}

// BuildSessionSearchIndex 强制重建本地会话全文索引。
func BuildSessionSearchIndex() error {
	index, err := OpenSessionSearchIndex()
	if err != nil {
		return err
	}
	defer index.Close()
	index.Force = true
	_, err = index.Refresh()
	return err
}

// SearchSessions 刷新索引后检索本地会话，返回命中与命中的会话 id（去重排序）。
func SearchSessions(query string, limit int) ([]SessionSearchHit, error) {
	index, err := OpenSessionSearchIndex()
	if err != nil {
		return nil, err
	}
	defer index.Close()
	if _, err := index.Refresh(); err != nil {
		return nil, err
	}
	return index.Search(query, limit)
}

// FormatSessionSearchHits 把命中渲染成给模型/终端阅读的文本。
func FormatSessionSearchHits(query string, hits []SessionSearchHit) string {
	if len(hits) == 0 {
		return i18n.T("sessionCore.searchNoMatch", map[string]any{"query": fmt.Sprintf("%q", query)})
	}
	var builder strings.Builder
	fmt.Fprintf(&builder, "%s\n", i18n.T("sessionCore.searchMatches", map[string]any{"count": len(hits), "query": fmt.Sprintf("%q", query)}))
	for _, hit := range hits {
		title := strings.TrimSpace(hit.Title)
		if title == "" {
			title = hit.SessionID
		}
		header := fmt.Sprintf("- [%s] %s", hit.SessionID, title)
		details := []string{}
		if hit.Role != "" {
			details = append(details, hit.Role)
		}
		if hit.Timestamp != "" {
			details = append(details, hit.Timestamp)
		}
		if hit.WorkspaceDirectory != "" {
			details = append(details, hit.WorkspaceDirectory)
		}
		if len(details) > 0 {
			header += " (" + strings.Join(details, ", ") + ")"
		}
		builder.WriteString(header)
		builder.WriteString("\n  ")
		builder.WriteString(strings.TrimSpace(hit.Snippet))
		builder.WriteString("\n")
	}
	return strings.TrimRight(builder.String(), "\n")
}
