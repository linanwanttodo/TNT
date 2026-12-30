// 文件说明：注册版本控制（VCS）相关 HTTP 接口，包括状态、差异与 PR 列表。
package main

import (
	"net/http"

	"github.com/linanwanttodo/TNT/internal/server/vcs"
)

// registerVCSRoutes 将 VCS 路由挂载到 HTTP 多路复用器上。
func registerVCSRoutes(mux *http.ServeMux) {
	// /api/vcs/status：返回当前仓库的版本控制状态。
	mux.HandleFunc("/api/vcs/status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, vcs.Status())
	})
	// /api/vcs/diff：按可选 path 参数返回对应文件的差异。
	mux.HandleFunc("/api/vcs/diff", func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Query().Get("path")
		diff, _ := vcs.Diff(path)
		writeJSON(w, map[string]any{"path": path, "diff": diff})
	})
	mux.HandleFunc("/api/repos", handleRepos)
	mux.HandleFunc("/api/repos/connect", handleRepoConnect)
	mux.HandleFunc("/api/repos/", handleRepoByID)
	// /api/review/prs：返回评审用的 Pull Request 列表。
	mux.HandleFunc("/api/review/prs", handleReviewPRs)
	mux.HandleFunc("/api/review/checks", handleReviewChecks)
}
