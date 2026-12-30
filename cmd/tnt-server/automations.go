// 文件说明：注册自动化任务的 HTTP 路由，支持创建、查询、更新、删除、手动运行与运行记录查询。
package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/linanwanttodo/TNT/internal/server/automations"
	"github.com/linanwanttodo/TNT/internal/server/protocol"
)

// writeJSONStatus 以指定状态码返回 JSON 响应。
func writeJSONStatus(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// registerAutomationRoutes 将自动化任务接口挂载到路由上。
func registerAutomationRoutes(mux *http.ServeMux, svc *automations.Service, broadcast func(protocol.Event)) {
	// emit 在存在广播函数时发送一条自动化事件，否则静默跳过。
	emit := func(method string, payload map[string]any) {
		if broadcast == nil {
			return
		}
		broadcast(protocol.EventMessage(method, payload))
	}
	// /api/automations：GET 列出全部任务，POST 创建新任务。
	mux.HandleFunc("/api/automations", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		// GET 返回任务列表，空列表统一编码为数组。
		case http.MethodGet:
			list := svc.List()
			if list == nil {
				list = []automations.Automation{}
			}
			writeJSON(w, map[string]any{"automations": list})
		// POST 解析请求体并创建任务，校验失败返回 400。
		case http.MethodPost:
			var in automations.CreateInput
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				writeErr(w, http.StatusBadRequest, "invalid body")
				return
			}
			emit("automation/createRequested", map[string]any{"name": in.Name})
			a, err := svc.Create(in)
			if err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
			emit("automation/set", map[string]any{"automation": a})
			writeJSONStatus(w, http.StatusCreated, map[string]any{"automation": a})
		default:
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	})
	// /api/automations/{id}[/run|/runs]：按路径段分派单个任务操作。
	mux.HandleFunc("/api/automations/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/automations/"), "/")
		parts := strings.Split(rest, "/")
		if rest == "" || parts[0] == "" {
			writeErr(w, http.StatusNotFound, "not found")
			return
		}
		// 第一段为任务 ID，路径中没有后续段时按方法执行查询、更新或删除。
		id := parts[0]
		if len(parts) == 1 {
			switch r.Method {
			case http.MethodGet:
				a, ok := svc.Get(id)
				if !ok {
					writeErr(w, http.StatusNotFound, "automation not found")
					return
				}
				writeJSON(w, map[string]any{"automation": a})
			case http.MethodPatch, http.MethodPut:
				var in automations.UpdateInput
				if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
					writeErr(w, http.StatusBadRequest, "invalid body")
					return
				}
				a, err := svc.Update(id, in)
				if errors.Is(err, automations.ErrNotFound) {
					writeErr(w, http.StatusNotFound, "automation not found")
					return
				}
				if err != nil {
					writeErr(w, http.StatusBadRequest, err.Error())
					return
				}
				emit("automation/updateRequested", map[string]any{"id": id})
				emit("automation/set", map[string]any{"automation": a})
				writeJSON(w, map[string]any{"automation": a})
			case http.MethodDelete:
				if !svc.Delete(id) {
					writeErr(w, http.StatusNotFound, "automation not found")
					return
				}
				emit("automation/removed", map[string]any{"id": id})
				emit("automationRun/cancelRequested", map[string]any{"automationId": id})
				emit("automationRun/sessionRemoved", map[string]any{"automationId": id})
				writeJSON(w, map[string]any{"ok": true})
			default:
				writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
			}
			return
		}
		// 第二段支持 run（立即运行）与 runs（查询运行记录）两个子资源。
		if len(parts) == 2 {
			switch parts[1] {
			case "run":
				if r.Method != http.MethodPost {
					writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
					return
				}
				emit("automationRun/lifecycleChanged", map[string]any{"automationId": id, "status": "running"})
				run, err := svc.RunNow(id)
				if errors.Is(err, automations.ErrNotFound) {
					writeErr(w, http.StatusNotFound, "automation not found")
					return
				}
				if err != nil {
					emit("automationRun/lifecycleChanged", map[string]any{"automationId": id, "status": "failed", "error": err.Error()})
					writeJSONStatus(w, http.StatusInternalServerError, map[string]any{"run": run, "error": err.Error()})
					return
				}
				emit("automationRun/lifecycleChanged", map[string]any{"automationId": id, "status": run.Status, "run": run})
				if run.SessionID != "" {
					emit("automationRun/sessionSet", map[string]any{"automationId": id, "runId": run.ID, "sessionId": run.SessionID})
					emit("automationRun/primarySessionChanged", map[string]any{"automationId": id, "sessionId": run.SessionID})
				}
				writeJSON(w, map[string]any{"run": run})
				return
			case "runs":
				if r.Method != http.MethodGet {
					writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
					return
				}
				runs, ok := svc.Runs(id)
				if !ok {
					writeErr(w, http.StatusNotFound, "automation not found")
					return
				}
				if runs == nil {
					runs = []automations.Run{}
				}
				writeJSON(w, map[string]any{"runs": runs})
				return
			}
		}
		writeErr(w, http.StatusNotFound, "not found")
	})
}
