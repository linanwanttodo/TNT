package test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRecorderRoundTripReplaysRecordedResponse(t *testing.T) {
	dir := t.TempDir()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"ok\":true}\n\n")
	}))
	defer origin.Close()

	recording := NewRecorder(dir, true)
	client := &http.Client{Transport: recording}
	resp, err := client.Post(origin.URL+"/chat/completions", "application/json", strings.NewReader(`{"model":"m"}`))
	if err != nil {
		t.Fatalf("录制请求失败: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "data: {\"ok\":true}\n\n" {
		t.Fatalf("录制响应体 = %q", body)
	}

	origin.Close()
	replay := NewRecorder(dir, false)
	replay.Next = roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("回放不应访问真实网络")
		return nil, nil
	})
	client = &http.Client{Transport: replay}
	resp, err = client.Post(origin.URL+"/chat/completions", "application/json", strings.NewReader(`{"model":"m"}`))
	if err != nil {
		t.Fatalf("回放请求失败: %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("回放状态码 = %d", resp.StatusCode)
	}
	if resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("回放 Content-Type = %q", resp.Header.Get("Content-Type"))
	}
	if string(body) != "data: {\"ok\":true}\n\n" {
		t.Fatalf("回放响应体 = %q", body)
	}
	if replay.Hits() != 1 {
		t.Fatalf("命中次数 = %d，期望 1", replay.Hits())
	}
}

func TestRecorderReplayMissFails(t *testing.T) {
	recorder := NewRecorder(t.TempDir(), false)
	client := &http.Client{Transport: recorder}
	if _, err := client.Get("http://example.invalid/none"); err == nil {
		t.Fatal("回放未命中时应当返回错误")
	}
}

func TestRecorderHandlerReplaysRecordedResponse(t *testing.T) {
	dir := t.TempDir()
	origin := httptest.NewServer(NewRecorder(dir, true).Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, "data: chunk\n\n")
	})))
	defer origin.Close()

	resp, err := http.Post(origin.URL+"/v1/messages", "application/json", strings.NewReader(`{"stream":true}`))
	if err != nil {
		t.Fatalf("录制请求失败: %v", err)
	}
	if _, err := io.ReadAll(resp.Body); err != nil {
		t.Fatalf("读取录制响应失败: %v", err)
	}
	resp.Body.Close()
	origin.Close()

	replay := NewRecorder(dir, false)
	server := httptest.NewServer(replay.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("回放不应调用真实 handler")
	})))
	defer server.Close()
	resp, err = http.Post(server.URL+"/v1/messages", "application/json", strings.NewReader(`{"stream":true}`))
	if err != nil {
		t.Fatalf("回放请求失败: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("回放状态码 = %d，期望 201", resp.StatusCode)
	}
	if resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("回放 Content-Type = %q", resp.Header.Get("Content-Type"))
	}
	if string(body) != "data: chunk\n\n" {
		t.Fatalf("回放响应体 = %q", body)
	}
	if replay.Hits() != 1 {
		t.Fatalf("命中次数 = %d，期望 1", replay.Hits())
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
