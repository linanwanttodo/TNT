// 文件说明：测试反馈提交接口的写入、校验与请求方法限制。
package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestFeedbackHandler 验证合法反馈会被写入 JSONL，空白反馈与非法方法会被拒绝。
func TestFeedbackHandler(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dir)

	// 提交带首尾空白的反馈，接口应成功并去除空白后存储。
	body := `{"comment":"  Love the new viewer  ","email":"a@b.c","name":"Ada","appVersion":"1.0","os":"Android 16"}`
	rec := testRequest(t, http.HandlerFunc(handleFeedback), http.MethodPost, "/api/feedback", body, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if ok, _ := resp["ok"].(bool); !ok {
		t.Fatalf("response ok = %v", resp["ok"])
	}

	// 读取落盘的 JSONL 文件，确认只有一条记录且字段被正确裁剪。
	raw, err := os.ReadFile(filepath.Join(dir, "feedback.jsonl"))
	if err != nil {
		t.Fatalf("read feedback log: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 1 {
		t.Fatalf("feedback log lines = %d, want 1", len(lines))
	}
	var stored map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &stored); err != nil {
		t.Fatalf("decode stored entry: %v", err)
	}
	if stored["comment"] != "Love the new viewer" {
		t.Fatalf("comment = %#v", stored["comment"])
	}
	if stored["email"] != "a@b.c" {
		t.Fatalf("email = %#v", stored["email"])
	}

	// 验证 GET 方法返回 405，空白评论返回 400。
	if rec := testRequest(t, http.HandlerFunc(handleFeedback), http.MethodGet, "/api/feedback", "", ""); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d, want 405", rec.Code)
	}
	if rec := testRequest(t, http.HandlerFunc(handleFeedback), http.MethodPost, "/api/feedback", `{"comment":"   "}`, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty comment status = %d, want 400", rec.Code)
	}
}
