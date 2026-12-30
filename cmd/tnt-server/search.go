// 文件说明：提供会话搜索 HTTP 接口，按查询词返回带命中片段的会话列表。
package main

import (
	"net/http"
	"strconv"
	"strings"
)

// registerSearchRoutes 注册会话搜索路由。
func registerSearchRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/search", handleSearch)
}

// handleSearch 处理 GET /api/search?q=，在标题与轮次文本中搜索并返回会话命中片段。
func handleSearch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	// 搜索接口遵循与其他接口一致的鉴权策略：未强制鉴权时允许匿名访问。
	if _, ok := authorizeWS(r); !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeJSON(w, map[string]any{"query": "", "items": []any{}})
		return
	}
	h := activeHub()
	if h == nil {
		writeErr(w, http.StatusServiceUnavailable, "server not ready")
		return
	}
	items := h.SearchSessions(q)
	// 支持可选的 limit 参数限制返回条数，默认不截断。
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if limit, err := strconv.Atoi(raw); err == nil && limit > 0 && limit < len(items) {
			items = items[:limit]
		}
	}
	writeJSON(w, map[string]any{"query": q, "items": items})
}
