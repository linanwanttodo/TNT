// 文件说明：处理用户反馈提交，并将反馈以 JSONL 形式追加到数据目录。
package main

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	tntstore "github.com/linanwanttodo/TNT/internal/server/store"
)

// feedbackMu 用于串行化反馈文件的追加写入，避免并发写入交错。
var feedbackMu sync.Mutex

// handleFeedback 接收一条简短的自由格式反馈，并追加写入 data/feedback.jsonl。
func handleFeedback(w http.ResponseWriter, r *http.Request) {
	// 仅允许 POST 请求。
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	// 解析请求体中的反馈内容及可选的用户环境信息。
	var payload struct {
		Comment    string `json:"comment"`
		Email      string `json:"email"`
		Name       string `json:"name"`
		AppVersion string `json:"appVersion"`
		OS         string `json:"os"`
		Device     string `json:"device"`
	}
	if !readJSONBody(w, r, &payload, maxJSONBodyBytes, false) {
		return
	}
	// 反馈内容不能为空白。
	comment := strings.TrimSpace(payload.Comment)
	if comment == "" {
		writeErr(w, http.StatusBadRequest, "comment required")
		return
	}
	// 组装待写入的反馈记录，统一去掉各文本字段首尾空白。
	entry := map[string]any{
		"receivedAt": time.Now().Unix(),
		"comment":    comment,
		"email":      strings.TrimSpace(payload.Email),
		"name":       strings.TrimSpace(payload.Name),
		"appVersion": strings.TrimSpace(payload.AppVersion),
		"os":         strings.TrimSpace(payload.OS),
		"device":     strings.TrimSpace(payload.Device),
	}
	// 加锁后确保数据目录存在，并以追加模式打开 JSONL 文件写入一行记录。
	feedbackMu.Lock()
	defer feedbackMu.Unlock()
	if err := ensureDataDir(); err != nil {
		writeErr(w, http.StatusInternalServerError, "storage unavailable")
		return
	}
	// 写入 SQLite 反馈表。
	if db := appDB(); db != nil {
		receivedAt, _ := entry["receivedAt"].(int64)
		_ = db.InsertFeedback(tntstore.FeedbackEntry{
			ReceivedAt: receivedAt,
			Comment:    entry["comment"].(string),
			Email:      entry["email"].(string),
			Name:       entry["name"].(string),
			AppVersion: entry["appVersion"].(string),
			OS:         entry["os"].(string),
			Device:     entry["device"].(string),
		})
	}
	// 追加写入旧版 JSONL 文件供兼容读取。
	f, err := os.OpenFile(dataPath("feedback.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "storage unavailable")
		return
	}
	b, _ := json.Marshal(entry)
	_, err = f.Write(append(b, '\n'))
	_ = f.Close()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "storage failed")
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}
