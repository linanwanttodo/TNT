// 文件说明：基于 SQLite LIKE 的会话全文搜索，匹配会话标题与轮次文本并生成命中片段。
package store

import (
	"database/sql"
	"strings"
)

// SearchHit 表示一条会话搜索结果，包含会话摘要、命中片段与命中次数。
type SearchHit struct {
	SessionID  string
	Title      string
	Repo       string
	Status     string
	Agent      string
	Model      string
	IsArchived bool
	UpdatedAt  int64
	Snippet    string
	Matches    int
	TitleMatch bool
	TurnID     string
	TurnRole   string
}

// escapeLike 转义 LIKE 通配符，使查询词按字面量匹配。
func escapeLike(s string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(s)
}

// buildSnippet 截取匹配词周围的文本片段，过长时添加省略号并压缩空白。
func buildSnippet(text, query string) string {
	lowerText := strings.ToLower(text)
	lowerQuery := strings.ToLower(query)
	idx := strings.Index(lowerText, lowerQuery)
	runes := []rune(text)
	if idx < 0 {
		// 找不到匹配位置时退化为截取开头部分。
		if len(runes) > 120 {
			return string(runes[:120]) + "…"
		}
		return text
	}
	// 将字节下标换算为字符下标，避免中文等多字节字符被截断。
	runeIdx := len([]rune(text[:idx]))
	queryLen := len([]rune(query))
	start := runeIdx - 30
	if start < 0 {
		start = 0
	}
	end := runeIdx + queryLen + 60
	if end > len(runes) {
		end = len(runes)
	}
	snippet := strings.Join(strings.Fields(string(runes[start:end])), " ")
	if start > 0 {
		snippet = "…" + snippet
	}
	if end < len(runes) {
		snippet += "…"
	}
	return snippet
}

// SearchSessions 在 SQLite 中按会话标题与轮次文本执行 LIKE 搜索，返回按更新时间倒序排列的命中会话。
func (d *DB) SearchSessions(query string) ([]SearchHit, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return []SearchHit{}, nil
	}
	pattern := "%" + escapeLike(q) + "%"
	// 左连接匹配的轮次，同时保留仅标题命中的会话。
	rows, err := d.db.Query(`SELECT s.id, s.title, s.repo, s.status, s.agent, s.model, s.is_archived, s.updated_at,
			t.id, t.role, t.text
		FROM sessions s
		LEFT JOIN turns t ON t.session_id = s.id AND t.text LIKE ? ESCAPE '\'
		WHERE s.title LIKE ? ESCAPE '\' OR t.text IS NOT NULL
		ORDER BY s.updated_at DESC, s.sort_order ASC, t.position ASC`, pattern, pattern)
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
		var archived int
		var turnID, turnRole, turnText sql.NullString
		if err := rows.Scan(&hit.SessionID, &hit.Title, &hit.Repo, &hit.Status, &hit.Agent, &hit.Model, &archived, &hit.UpdatedAt,
			&turnID, &turnRole, &turnText); err != nil {
			return nil, err
		}
		hit.IsArchived = archived != 0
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
