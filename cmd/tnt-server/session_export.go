// 文件说明：提供会话导出与导入 HTTP 接口，支持将单个会话打包为 JSON 并在其他位置恢复。
package main

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/linanwanttodo/TNT/internal/server/hub"
)

// maxSessionBundleBytes 是会话导入包允许的最大请求体大小。
const maxSessionBundleBytes = 8 << 20

// registerSessionExportRoutes 注册会话导出与导入路由。
func registerSessionExportRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/sessions/import", handleSessionImport)
	mux.HandleFunc("/api/sessions/", handleSessionExport)
}

// sessionIDFromExportPath 从 /api/sessions/{id}/export 路径中提取会话 ID。
func sessionIDFromExportPath(path string) (string, bool) {
	rest := strings.TrimPrefix(path, "/api/sessions/")
	if !strings.HasSuffix(rest, "/export") {
		return "", false
	}
	id := strings.TrimSuffix(rest, "/export")
	if id == "" || strings.Contains(id, "/") {
		return "", false
	}
	return id, true
}

// handleSessionExport 处理 GET /api/sessions/{id}/export，返回会话、轮次与附件元数据组成的 JSON 包。
func handleSessionExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	// 与其余接口保持一致的可选鉴权策略。
	if _, ok := authorizeWS(r); !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	id, ok := sessionIDFromExportPath(r.URL.Path)
	if !ok {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	h := activeHub()
	if h == nil {
		writeErr(w, http.StatusServiceUnavailable, "server not ready")
		return
	}
	bundle, ok := h.ExportSession(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "session not found")
		return
	}
	writeJSON(w, bundle)
}

// handleSessionImport 处理 POST /api/sessions/import，根据导出包创建一个新会话。
func handleSessionImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if _, ok := authorizeWS(r); !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	h := activeHub()
	if h == nil {
		writeErr(w, http.StatusServiceUnavailable, "server not ready")
		return
	}
	var bundle hub.SessionExport
	if !readJSONBody(w, r, &bundle, maxSessionBundleBytes, false) {
		return
	}
	s, err := h.ImportSession(bundle)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"session": hub.SessionSummary{
			ID: s.ID, ParentChatID: s.ParentChatID, Title: s.Title, Repo: s.Repo, Status: s.Status,
			Agent: s.Agent, Model: s.Model, IsArchived: s.IsArchived, UpdatedAt: s.UpdatedAt,
		},
	})
}
