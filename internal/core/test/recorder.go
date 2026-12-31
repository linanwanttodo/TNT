// Package test 的 HTTP 录制/回放夹具：把请求应答按指纹落盘，回放时命中缓存，不依赖网络。
// 录制开关：环境变量 TNT_HTTP_RECORD=1，或构造时显式传 record=true。
package test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
)

// RecordedResponse 是一次 HTTP 应答的落盘形态。
type RecordedResponse struct {
	Status int                 `json:"status"`
	Header map[string][]string `json:"header"`
	Body   []byte              `json:"body"`
}

// Recorder 按请求指纹读写应答文件；同一个 Recorder 既可包 RoundTripper 也可包 Handler。
type Recorder struct {
	Dir    string
	Next   http.RoundTripper
	Record bool

	mu   sync.Mutex
	hits int
}

// NewRecorder 创建录制器；record 为 true 时发真实请求并写文件，否则只从 Dir 回放。
func NewRecorder(dir string, record bool) *Recorder {
	return &Recorder{Dir: dir, Record: record}
}

// NewRecorderFromEnv 按 TNT_HTTP_RECORD 决定录制还是回放。
func NewRecorderFromEnv(dir string) *Recorder {
	return NewRecorder(dir, os.Getenv("TNT_HTTP_RECORD") == "1")
}

// Hits 返回回放命中缓存的次数。
func (r *Recorder) Hits() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.hits
}

// Fingerprint 返回请求的稳定指纹（方法 + URL + 请求体），用于对应答文件命名。
func Fingerprint(req *http.Request, body []byte) string {
	sum := sha256.Sum256(append([]byte(req.Method+"\n"+req.URL.String()+"\n"), body...))
	return hex.EncodeToString(sum[:])
}

func (r *Recorder) path(key string) string {
	return filepath.Join(r.Dir, key+".json")
}

func (r *Recorder) load(key string) (*RecordedResponse, bool) {
	raw, err := os.ReadFile(r.path(key))
	if err != nil {
		return nil, false
	}
	var resp RecordedResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, false
	}
	r.mu.Lock()
	r.hits++
	r.mu.Unlock()
	return &resp, true
}

func (r *Recorder) save(key string, resp *RecordedResponse) error {
	if err := os.MkdirAll(r.Dir, 0o755); err != nil {
		return err
	}
	raw, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	return os.WriteFile(r.path(key), raw, 0o644)
}

// RoundTrip 实现 http.RoundTripper：回放时直接读缓存，录制时转发到 Next 并落盘。
func (r *Recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	var reqBody []byte
	if req.Body != nil {
		raw, err := io.ReadAll(req.Body)
		req.Body.Close()
		if err != nil {
			return nil, err
		}
		reqBody = raw
		req.Body = io.NopCloser(bytes.NewReader(raw))
	}
	key := Fingerprint(req, reqBody)
	if !r.Record {
		recorded, ok := r.load(key)
		if !ok {
			return nil, fmt.Errorf("recorder: 回放未命中缓存 %s %s（%s）", req.Method, req.URL, key)
		}
		return recorded.toResponse(req), nil
	}
	next := r.Next
	if next == nil {
		next = http.DefaultTransport
	}
	resp, err := next.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		return nil, err
	}
	recorded := &RecordedResponse{Status: resp.StatusCode, Header: resp.Header.Clone(), Body: body}
	if err := r.save(key, recorded); err != nil {
		return nil, err
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return resp, nil
}

// Handler 包装 http.Handler 形式的 mock 服务器，录制服务端应答或从缓存回放。
func (r *Recorder) Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var reqBody []byte
		if req.Body != nil {
			raw, _ := io.ReadAll(req.Body)
			reqBody = raw
			req.Body = io.NopCloser(bytes.NewReader(raw))
		}
		key := Fingerprint(req, reqBody)
		if !r.Record {
			recorded, ok := r.load(key)
			if !ok {
				http.Error(w, fmt.Sprintf("recorder: 回放未命中缓存 %s %s", req.Method, req.URL), http.StatusInternalServerError)
				return
			}
			recorded.writeTo(w)
			return
		}
		rec := &responseCapture{header: http.Header{}, status: http.StatusOK}
		next.ServeHTTP(rec, req)
		recorded := &RecordedResponse{Status: rec.status, Header: rec.header, Body: rec.body.Bytes()}
		_ = r.save(key, recorded)
		recorded.writeTo(w)
	})
}

func (rec *RecordedResponse) toResponse(req *http.Request) *http.Response {
	return &http.Response{
		StatusCode:    rec.Status,
		Status:        fmt.Sprintf("%d %s", rec.Status, http.StatusText(rec.Status)),
		Header:        http.Header(rec.Header).Clone(),
		Body:          io.NopCloser(bytes.NewReader(rec.Body)),
		ContentLength: int64(len(rec.Body)),
		Request:       req,
	}
}

func (rec *RecordedResponse) writeTo(w http.ResponseWriter) {
	for name, values := range rec.Header {
		if name == "Content-Length" {
			continue
		}
		for _, value := range values {
			w.Header().Add(name, value)
		}
	}
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(rec.Body)))
	w.WriteHeader(rec.Status)
	_, _ = w.Write(rec.Body)
}

// responseCapture 收集 handler 写出的状态、头与响应体。
type responseCapture struct {
	header  http.Header
	status  int
	body    bytes.Buffer
	written bool
}

func (c *responseCapture) Header() http.Header { return c.header }

func (c *responseCapture) WriteHeader(status int) {
	if c.written {
		return
	}
	c.written = true
	c.status = status
}

func (c *responseCapture) Write(p []byte) (int, error) {
	c.written = true
	return c.body.Write(p)
}
