// 文件说明：验证配置 BAREZEN_S3_* 后附件通过 S3 兼容对象存储上传与下载。
package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/linanwanttodo/TNT/internal/server/protocol"
)

// fakeS3 是测试用的内存 S3 服务，仅实现 path-style 的 PUT/GET Object。
type fakeS3 struct {
	mu      sync.Mutex
	objects map[string][]byte
	auths   []string
}

// ServeHTTP 校验 Signature V4 请求头并读写内存对象。
func (f *fakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "AWS4-HMAC-SHA256 Credential=test-key/") ||
		!strings.Contains(auth, "SignedHeaders=") || !strings.Contains(auth, "Signature=") {
		http.Error(w, "invalid signature", http.StatusForbidden)
		return
	}
	if r.Header.Get("X-Amz-Date") == "" || r.Header.Get("X-Amz-Content-Sha256") == "" {
		http.Error(w, "missing signing headers", http.StatusBadRequest)
		return
	}
	const prefix = "/test-bucket/"
	if !strings.HasPrefix(r.URL.Path, prefix) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	key := strings.TrimPrefix(r.URL.Path, prefix)
	switch r.Method {
	case http.MethodPut:
		data, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "read body", http.StatusInternalServerError)
			return
		}
		f.mu.Lock()
		f.objects[key] = data
		f.auths = append(f.auths, auth)
		f.mu.Unlock()
		w.WriteHeader(http.StatusOK)
	case http.MethodGet:
		f.mu.Lock()
		data, ok := f.objects[key]
		f.auths = append(f.auths, auth)
		f.mu.Unlock()
		if !ok {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Last-Modified", "Wed, 01 Jan 2025 00:00:00 GMT")
		_, _ = w.Write(data)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// TestAttachmentS3Storage 验证 S3 模式不会写入本地附件文件，且下载接口读取对象存储内容。
func TestAttachmentS3Storage(t *testing.T) {
	fake := &fakeS3{objects: map[string][]byte{}}
	s3Srv := httptest.NewServer(fake)
	t.Cleanup(s3Srv.Close)

	t.Setenv("BAREZEN_S3_ENDPOINT", s3Srv.URL)
	t.Setenv("BAREZEN_S3_BUCKET", "test-bucket")
	t.Setenv("BAREZEN_S3_KEY", "test-key")
	t.Setenv("BAREZEN_S3_SECRET", "test-secret")

	_, srv, client, dir := newAttachmentTestServer(t)
	sessionID := createTestSession(t, client, 1)
	chatID := protocol.ChannelChat + sessionID
	payload := []byte("s3 attachment content")
	b64 := base64.StdEncoding.EncodeToString(payload)

	dispatch := client.call(2, protocol.MethodDispatchAction, map[string]any{
		"channel": chatID,
		"action": map[string]any{
			"type": "sendMessage",
			"text": "s3 attachment",
			"attachments": []any{map[string]any{
				"name":       "s3.txt",
				"mime":       "text/plain",
				"dataBase64": b64,
			}},
		},
	})
	if dispatch.Error != nil {
		t.Fatalf("dispatchAction error: %+v", dispatch.Error)
	}

	sum := sha256.Sum256(payload)
	shaHex := hex.EncodeToString(sum[:])
	key := "attachments/" + sessionID + "/" + shaHex + ".txt"

	fake.mu.Lock()
	stored, ok := fake.objects[key]
	authCount := len(fake.auths)
	fake.mu.Unlock()
	if !ok || string(stored) != string(payload) {
		t.Fatalf("s3 object %s = %q, ok=%v", key, stored, ok)
	}
	if authCount < 1 {
		t.Fatalf("expected signed S3 requests")
	}
	if _, err := os.Stat(filepath.Join(dir, "attachments")); !os.IsNotExist(err) {
		t.Fatalf("local attachments dir should not exist in S3 mode: err=%v", err)
	}

	resp, err := srv.Client().Get(srv.URL + "/api/attachments/" + shaHex)
	if err != nil {
		t.Fatalf("GET attachment: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET attachment status = %d", resp.StatusCode)
	}
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	if string(got) != string(payload) {
		t.Fatalf("downloaded content = %q, want %q", got, payload)
	}
}
