// 文件说明：测试自动化任务路由的创建、列表、更新、手动运行、运行记录与删除流程。
package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/linanwanttodo/TNT/internal/server/automations"
)

// stubDispatcher 是测试用的会话调度器桩，始终返回固定会话 ID。
type stubDispatcher struct{}

// CreateSessionAndPrompt 模拟创建会话并发送提示词，返回固定会话 ID。
func (stubDispatcher) CreateSessionAndPrompt(repo, prompt string) (string, error) {
	return "s-route", nil
}

// TestAutomationRoutes 串联验证自动化路由的完整 CRUD 与运行流程。
func TestAutomationRoutes(t *testing.T) {
	svc := automations.NewServiceWithDataDir(t.TempDir(), stubDispatcher{})
	t.Cleanup(svc.Close)
	mux := http.NewServeMux()
	registerAutomationRoutes(mux, svc, nil)

	// 构造请求辅助函数，自动设置 JSON 内容类型并返回响应记录器。
	do := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// 创建任务并校验返回状态码及生成的任务字段。
	rec := do(http.MethodPost, "/api/automations", `{"name":"Daily","prompt":"Say hi","cron":"@every 5m"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", rec.Code, rec.Body.String())
	}
	var created struct {
		Automation automations.Automation `json:"automation"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create: %v", err)
	}
	id := created.Automation.ID
	if id == "" || !created.Automation.Enabled {
		t.Fatalf("created = %+v", created.Automation)
	}

	// 查询任务列表，应包含刚创建的任务。
	rec = do(http.MethodGet, "/api/automations", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d", rec.Code)
	}
	var list struct {
		Automations []automations.Automation `json:"automations"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list.Automations) != 1 || list.Automations[0].ID != id {
		t.Fatalf("list = %+v", list)
	}

	// 更新任务为禁用并修改 cron 表达式，验证字段已生效。
	rec = do(http.MethodPatch, "/api/automations/"+id, `{"enabled":false,"cron":"*/5 * * * *"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch status = %d body=%s", rec.Code, rec.Body.String())
	}
	var patched struct {
		Automation automations.Automation `json:"automation"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &patched)
	if patched.Automation.Enabled || patched.Automation.Cron != "*/5 * * * *" {
		t.Fatalf("patched = %+v", patched.Automation)
	}

	// 立即运行一次任务并检查运行结果中状态与会话 ID。
	rec = do(http.MethodPost, "/api/automations/"+id+"/run", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("run status = %d body=%s", rec.Code, rec.Body.String())
	}
	var runResp struct {
		Run automations.Run `json:"run"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &runResp)
	if runResp.Run.Status != "ok" || runResp.Run.SessionID != "s-route" {
		t.Fatalf("run = %+v", runResp.Run)
	}

	// 查询运行记录，应恰好包含一条记录。
	rec = do(http.MethodGet, "/api/automations/"+id+"/runs", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("runs status = %d", rec.Code)
	}
	var runsResp struct {
		Runs []automations.Run `json:"runs"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &runsResp)
	if len(runsResp.Runs) != 1 {
		t.Fatalf("runs = %+v", runsResp.Runs)
	}

	// 非法 cron 表达式应返回 400；删除后再次查询应返回 404。
	rec = do(http.MethodPost, "/api/automations", `{"prompt":"x","cron":"nope"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid cron status = %d", rec.Code)
	}
	rec = do(http.MethodDelete, "/api/automations/"+id, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("delete status = %d", rec.Code)
	}
	rec = do(http.MethodGet, "/api/automations/"+id, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("get deleted status = %d", rec.Code)
	}
}
