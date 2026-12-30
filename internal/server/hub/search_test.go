// 文件说明：测试 Hub 的 searchSessions 方法，覆盖种子会话与新建会话的标题及轮次搜索。
package hub

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/server/protocol"
)

// searchItems 从 searchSessions 响应中提取结果条目（经 JSON 序列化后的通用结构）。
func searchItems(t *testing.T, resp protocol.Response) []map[string]any {
	t.Helper()
	if resp.Error != nil {
		t.Fatalf("searchSessions error: %+v", resp.Error)
	}
	result, ok := resp.Result.(map[string]any)
	if !ok {
		t.Fatalf("result is not an object: %#v", resp.Result)
	}
	raw, ok := result["items"].([]any)
	if !ok {
		t.Fatalf("items is not an array: %#v", result["items"])
	}
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("item is not an object: %#v", item)
		}
		out = append(out, m)
	}
	return out
}

// TestSearchSessionsSeed 验证默认种子会话可按标题与轮次内容搜索。
func TestSearchSessionsSeed(t *testing.T) {
	h := newTestHub(t)

	// 标题匹配：seed 中的 "Fix payment flow bug" 应被命中。
	items := searchItems(t, call(t, h, protocol.MethodSearchSessions, map[string]any{"query": "payment"}))
	if len(items) != 1 || items[0]["id"] != "s-3" {
		t.Fatalf("payment results = %+v", items)
	}
	if snippet, _ := items[0]["snippet"].(string); !strings.Contains(snippet, "payment") {
		t.Fatalf("payment snippet = %q", snippet)
	}

	// 中文标题匹配。
	items = searchItems(t, call(t, h, protocol.MethodSearchSessions, map[string]any{"q": "版本标签"}))
	if len(items) != 1 || items[0]["id"] != "s-1" {
		t.Fatalf("chinese results = %+v", items)
	}

	// 轮次文本匹配：所有种子会话的助手轮次都包含 "ready"。
	items = searchItems(t, call(t, h, protocol.MethodSearchSessions, map[string]any{"q": "ready"}))
	if len(items) != 4 {
		t.Fatalf("turn results = %d, want 4", len(items))
	}
	for _, item := range items {
		snippet, _ := item["snippet"].(string)
		matches, _ := item["matches"].(float64)
		if matches < 1 || snippet == "" {
			t.Fatalf("turn result missing snippet or matches: %+v", item)
		}
	}

	// 空查询返回空列表。
	items = searchItems(t, call(t, h, protocol.MethodSearchSessions, map[string]any{"q": "  "}))
	if len(items) != 0 {
		t.Fatalf("empty query results = %+v", items)
	}
}

// TestSearchSessionsCreatedSession 验证搜索能命中新建会话的标题与轮次，并统计命中次数。
func TestSearchSessionsCreatedSession(t *testing.T) {
	h := newTestHub(t)
	s := h.createSessionRecord("排查 zetaWidget 渲染异常", "demo", "", "", "")
	// 直接向会话追加轮次并持久化，模拟会话内容更新。
	h.mu.Lock()
	s.Turns = append(s.Turns,
		Turn{ID: "u1", Role: "user", Text: "zetaWidget 在列表页不显示", CreatedAt: 1},
		Turn{ID: "u2", Role: "assistant", Text: "已修复 zetaWidget 样式", CreatedAt: 2},
	)
	h.saveLocked()
	h.mu.Unlock()

	items := searchItems(t, call(t, h, protocol.MethodSearchSessions, map[string]any{"q": "zetawidget"}))
	if len(items) != 1 {
		t.Fatalf("created session search results = %+v", items)
	}
	if items[0]["id"] != s.ID {
		t.Fatalf("matched id = %v, want %s", items[0]["id"], s.ID)
	}
	if matches, _ := items[0]["matches"].(float64); matches != 3 {
		t.Fatalf("matches = %v, want 3", matches)
	}
	if snippet, _ := items[0]["snippet"].(string); !strings.Contains(snippet, "zetaWidget") {
		t.Fatalf("snippet = %q", snippet)
	}
}
