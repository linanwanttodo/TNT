// 文件说明：测试 GET /api/search 接口，验证种子会话的标题与轮次搜索及参数校验。
package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/server/hub"
)

// newSearchTestMux 创建带种子会话 Hub 与搜索路由的测试复用器。
func newSearchTestMux(t *testing.T) *http.ServeMux {
	t.Helper()
	setTestDataDir(t, t.TempDir())
	t.Setenv("BAREZEN_ACP_CMD", "")
	h := hub.New()
	t.Cleanup(h.Close)
	prev := activeHub()
	setActiveHub(h)
	t.Cleanup(func() { setActiveHub(prev) })
	mux := http.NewServeMux()
	registerSearchRoutes(mux)
	return mux
}

// TestSearchAPI 验证搜索接口按标题与轮次文本返回会话及命中片段。
func TestSearchAPI(t *testing.T) {
	mux := newSearchTestMux(t)

	// 标题搜索应返回对应会话及片段。
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/search?q="+url.QueryEscape("payment"), nil)
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Query string `json:"query"`
		Items []struct {
			ID      string `json:"id"`
			Title   string `json:"title"`
			Snippet string `json:"snippet"`
			Matches int    `json:"matches"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Query != "payment" || len(body.Items) != 1 || body.Items[0].ID != "s-3" {
		t.Fatalf("body = %+v", body)
	}
	if !strings.Contains(body.Items[0].Snippet, "payment") || body.Items[0].Matches < 1 {
		t.Fatalf("hit = %+v", body.Items[0])
	}

	// 中文标题搜索应命中会话。
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/search?q="+url.QueryEscape("课程设计"), nil)
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("chinese status = %d", rec.Code)
	}
	body.Items = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode chinese: %v", err)
	}
	if len(body.Items) != 1 || body.Items[0].ID != "s-1" {
		t.Fatalf("chinese body = %+v", body)
	}

	// 空查询返回空列表，limit 参数可截断结果。
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/search?q=", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Fatalf("empty query status = %d, body = %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/search?q=ready&limit=1", nil))
	body.Items = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode limited: %v", err)
	}
	if len(body.Items) != 1 {
		t.Fatalf("limited items = %d, want 1", len(body.Items))
	}

	// 非 GET 请求返回 405。
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/search?q=payment", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("post status = %d, want 405", rec.Code)
	}
}
