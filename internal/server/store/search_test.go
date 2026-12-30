// 文件说明：测试 SQLite 会话搜索对标题、轮次文本、中文查询及通配符转义的处理。
package store

import (
	"strings"
	"testing"
)

// TestSearchSessions 验证标题命中、轮次命中、命中统计与片段生成。
func TestSearchSessions(t *testing.T) {
	db, err := openSQLite(t.TempDir())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	// 预置包含中英文标题与轮次文本的会话数据。
	state := SessionState{
		Sessions: map[string]*Session{
			"s-1": {ID: "s-1", Title: "Java EE 课程设计提交历史", Repo: "demo", UpdatedAt: 100, Turns: []Turn{
				{ID: "t1", Role: "user", Text: "请帮我修复 payment flow 的并发问题", CreatedAt: 90},
				{ID: "t2", Role: "assistant", Text: "payment flow 已经修复完成", CreatedAt: 95},
			}},
			"s-2": {ID: "s-2", Title: "Fix payment flow bug", Repo: "demo", UpdatedAt: 200, Turns: []Turn{
				{ID: "t3", Role: "user", Text: "检查支付流程", CreatedAt: 190},
			}},
			"s-3": {ID: "s-3", Title: "Build inbox filter chips", Repo: "mobile", UpdatedAt: 300, Turns: []Turn{
				{ID: "t4", Role: "user", Text: "100% coverage required", CreatedAt: 290},
			}},
		},
		Order: []string{"s-1", "s-2", "s-3"},
	}
	if err := db.SaveSessions(state); err != nil {
		t.Fatalf("save sessions: %v", err)
	}

	// 英文查询应同时命中标题与轮次，并按更新时间倒序返回。
	hits, err := db.SearchSessions("payment")
	if err != nil {
		t.Fatalf("search payment: %v", err)
	}
	if len(hits) != 2 {
		t.Fatalf("payment hits = %d, want 2: %+v", len(hits), hits)
	}
	if hits[0].SessionID != "s-2" || hits[1].SessionID != "s-1" {
		t.Fatalf("hit order = %s, %s", hits[0].SessionID, hits[1].SessionID)
	}
	if !hits[0].TitleMatch || hits[0].Matches != 1 || hits[0].Snippet == "" {
		t.Fatalf("s-2 hit = %+v", hits[0])
	}
	if hits[1].Matches != 2 {
		t.Fatalf("s-1 matches = %d, want 2", hits[1].Matches)
	}
	if !strings.Contains(hits[1].Snippet, "payment flow") {
		t.Fatalf("s-1 snippet = %q", hits[1].Snippet)
	}

	// 中文查询应命中中文标题。
	hits, err = db.SearchSessions("课程设计")
	if err != nil {
		t.Fatalf("search chinese: %v", err)
	}
	if len(hits) != 1 || hits[0].SessionID != "s-1" || !hits[0].TitleMatch {
		t.Fatalf("chinese hits = %+v", hits)
	}

	// LIKE 通配符按字面量处理，百分号只匹配真正包含百分号的轮次。
	hits, err = db.SearchSessions("100%")
	if err != nil {
		t.Fatalf("search percent: %v", err)
	}
	if len(hits) != 1 || hits[0].SessionID != "s-3" {
		t.Fatalf("percent hits = %+v", hits)
	}
	hits, err = db.SearchSessions("%")
	if err != nil {
		t.Fatalf("search wildcard: %v", err)
	}
	if len(hits) != 1 || hits[0].SessionID != "s-3" {
		t.Fatalf("wildcard hits = %+v", hits)
	}

	// 空查询返回空结果。
	hits, err = db.SearchSessions("   ")
	if err != nil || len(hits) != 0 {
		t.Fatalf("empty query hits = %+v, err=%v", hits, err)
	}
}
