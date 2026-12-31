// 文件说明：测试会话导出与导入 HTTP 接口，覆盖正常导出、导入恢复与异常请求校验。
package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/server/hub"
)

// newExportTestMux 创建带种子会话的 Hub 与会话导出路由的测试复用器。
func newExportTestMux(t *testing.T) (*http.ServeMux, *hub.Hub) {
	t.Helper()
	setTestDataDir(t, t.TempDir())
	t.Setenv("BAREZEN_ACP_CMD", "")
	h := hub.New()
	t.Cleanup(h.Close)
	prev := activeHub()
	setActiveHub(h)
	t.Cleanup(func() { setActiveHub(prev) })
	mux := http.NewServeMux()
	registerSessionExportRoutes(mux)
	return mux, h
}

// TestSessionExportAPI 验证导出接口返回会话、轮次与附件元数据，并拒绝非法路径与请求方法。
func TestSessionExportAPI(t *testing.T) {
	mux, _ := newExportTestMux(t)

	rec := testRequest(t, mux, http.MethodGet, "/api/sessions/s-1/export", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("export status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var bundle hub.SessionExport
	if err := json.Unmarshal(rec.Body.Bytes(), &bundle); err != nil {
		t.Fatalf("decode bundle: %v", err)
	}
	if bundle.Version != hub.SessionBundleVersion {
		t.Fatalf("version = %d", bundle.Version)
	}
	if bundle.Session.ID != "s-1" || bundle.Session.Title == "" {
		t.Fatalf("session = %+v", bundle.Session)
	}
	if len(bundle.Turns) != 2 {
		t.Fatalf("turns = %d, want 2", len(bundle.Turns))
	}

	// 不存在的会话返回 404。
	if rec := testRequest(t, mux, http.MethodGet, "/api/sessions/missing/export", "", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("missing status = %d, want 404", rec.Code)
	}
	// 非导出路径与错误方法均被拒绝。
	if rec := testRequest(t, mux, http.MethodGet, "/api/sessions/s-1", "", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("bad path status = %d, want 404", rec.Code)
	}
	if rec := testRequest(t, mux, http.MethodPost, "/api/sessions/s-1/export", "", ""); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("post export status = %d, want 405", rec.Code)
	}
}

// TestSessionImportAPIRoundTrip 验证导入接口能创建新会话并完整保留轮次与附件元数据。
func TestSessionImportAPIRoundTrip(t *testing.T) {
	mux, h := newExportTestMux(t)

	input := `{
		"version": 1,
		"session": {
			"id": "s-1",
			"title": "导入的排查会话",
			"repo": "demo",
			"status": "idle",
			"agent": "claude-code",
			"model": "claude-opus-5-5",
			"updatedAt": 1700000000000
		},
		"turns": [
			{"id": "t1", "role": "user", "text": "请看这张截图", "createdAt": 1700000000000,
				"attachments": [{"id": "abc", "name": "shot.png", "mime": "image/png"}]},
			{"id": "t2", "role": "assistant", "text": "已收到截图", "createdAt": 1700000001000}
		],
		"attachments": [
			{"id": "abc", "name": "shot.png", "mime": "image/png", "size": 12, "sha256": "abc", "url": "/api/attachments/abc", "createdAt": 1700000000000}
		]
	}`
	rec := testRequest(t, mux, http.MethodPost, "/api/sessions/import", input, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("import status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Session hub.SessionSummary `json:"session"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode import response: %v", err)
	}
	if created.Session.ID == "" || created.Session.ID == "s-1" {
		t.Fatalf("imported session id = %q, want new id", created.Session.ID)
	}
	if created.Session.Title != "导入的排查会话" {
		t.Fatalf("imported title = %q", created.Session.Title)
	}

	// 重新导出导入后的会话，确认轮次与附件元数据完整。
	rec = testRequest(t, mux, http.MethodGet, "/api/sessions/"+created.Session.ID+"/export", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("re-export status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var bundle hub.SessionExport
	if err := json.Unmarshal(rec.Body.Bytes(), &bundle); err != nil {
		t.Fatalf("decode re-export: %v", err)
	}
	if len(bundle.Turns) != 2 || bundle.Turns[0].Text != "请看这张截图" || bundle.Turns[1].Role != "assistant" {
		t.Fatalf("turns = %+v", bundle.Turns)
	}
	if len(bundle.Attachments) != 1 || bundle.Attachments[0].ID != "abc" {
		t.Fatalf("attachments = %+v", bundle.Attachments)
	}
	if bundle.Turns[0].Attachments[0].Size != 12 || bundle.Turns[0].Attachments[0].Sha256 != "abc" {
		t.Fatalf("merged attachment = %+v", bundle.Turns[0].Attachments[0])
	}
	if _, ok := h.ExportSession(created.Session.ID); !ok {
		t.Fatalf("imported session not stored in hub")
	}
}

// TestSessionImportAPIRejectsInvalid 验证导入接口拒绝非法请求方法、版本与轮次角色。
func TestSessionImportAPIRejectsInvalid(t *testing.T) {
	mux, _ := newExportTestMux(t)

	if rec := testRequest(t, mux, http.MethodGet, "/api/sessions/import", "", ""); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("get import status = %d, want 405", rec.Code)
	}
	if rec := testRequest(t, mux, http.MethodPost, "/api/sessions/import", "{bad", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad json status = %d, want 400", rec.Code)
	}
	future := `{"version": 99, "session": {"title": "x"}, "turns": []}`
	if rec := testRequest(t, mux, http.MethodPost, "/api/sessions/import", future, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("future version status = %d, want 400", rec.Code)
	}
	badRole := `{"version": 1, "session": {"title": "x"}, "turns": [{"role": "root", "text": "x"}]}`
	rec := testRequest(t, mux, http.MethodPost, "/api/sessions/import", badRole, "")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid turn role") {
		t.Fatalf("bad role status = %d, body = %s", rec.Code, rec.Body.String())
	}
}
