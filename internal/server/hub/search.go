// 文件说明：提供会话搜索能力，优先查询 SQLite 中的标题与轮次文本，数据库不可用时回退到内存扫描。
package hub

import (
	"sort"
	"strings"
)

// SearchResult 是会话搜索结果的对外结构，可被 WebSocket 与 HTTP 接口直接序列化。
type SearchResult struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Repo       string `json:"repo"`
	Status     string `json:"status"`
	Agent      string `json:"agent"`
	Model      string `json:"model"`
	IsArchived bool   `json:"isArchived,omitempty"`
	UpdatedAt  int64  `json:"updatedAt"`
	Snippet    string `json:"snippet"`
	Matches    int    `json:"matches"`
}

// SearchSessions 按查询词搜索会话标题与轮次文本，返回带命中片段的会话列表。
func (h *Hub) SearchSessions(query string) []SearchResult {
	q := strings.TrimSpace(query)
	if q == "" {
		return []SearchResult{}
	}
	// 优先使用 SQLite 搜索，确保标题与轮次匹配逻辑一致。
	if h.db != nil {
		hits, err := h.db.SearchSessions(q)
		if err == nil {
			out := make([]SearchResult, 0, len(hits))
			for _, hit := range hits {
				out = append(out, SearchResult{
					ID: hit.SessionID, Title: hit.Title, Repo: hit.Repo, Status: hit.Status,
					Agent: hit.Agent, Model: hit.Model, IsArchived: hit.IsArchived,
					UpdatedAt: hit.UpdatedAt, Snippet: hit.Snippet, Matches: hit.Matches,
				})
			}
			return out
		}
		Logf("hub: search sessions in store: %v", err)
	}
	// 存储不可用时退回内存扫描，保证搜索接口仍可用。
	return h.searchSessionsInMemory(q)
}

// searchSessionsInMemory 在内存会话集合中执行不区分大小写的子串匹配。
func (h *Hub) searchSessionsInMemory(q string) []SearchResult {
	lowerQuery := strings.ToLower(q)
	h.mu.Lock()
	defer h.mu.Unlock()
	out := []SearchResult{}
	for _, id := range h.order {
		s := h.sessions[id]
		if s == nil {
			continue
		}
		res := SearchResult{
			ID: s.ID, Title: s.Title, Repo: s.Repo, Status: s.Status, Agent: s.Agent, Model: s.Model,
			IsArchived: s.IsArchived, UpdatedAt: s.UpdatedAt,
		}
		// 标题命中计一次，并使用标题作为初始片段。
		if strings.Contains(strings.ToLower(s.Title), lowerQuery) {
			res.Matches = 1
			res.Snippet = snippetFromText(s.Title, q)
		}
		// 轮次命中时累加计数，优先展示第一个命中轮次的片段。
		turnSnippet := ""
		for _, t := range s.Turns {
			if strings.Contains(strings.ToLower(t.Text), lowerQuery) {
				res.Matches++
				if turnSnippet == "" {
					turnSnippet = snippetFromText(t.Text, q)
				}
			}
		}
		if turnSnippet != "" {
			res.Snippet = turnSnippet
		}
		if res.Matches > 0 {
			out = append(out, res)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].UpdatedAt > out[j].UpdatedAt })
	return out
}

// snippetFromText 在文本中截取包含查询词的片段，作为内存回退模式的命中摘要。
func snippetFromText(text, query string) string {
	lowerText := strings.ToLower(text)
	idx := strings.Index(lowerText, strings.ToLower(query))
	runes := []rune(text)
	if idx < 0 {
		if len(runes) > 120 {
			return string(runes[:120]) + "…"
		}
		return text
	}
	runeIdx := len([]rune(text[:idx]))
	start := runeIdx - 30
	if start < 0 {
		start = 0
	}
	end := runeIdx + len([]rune(query)) + 60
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
