// 文件用途：LSP 客户端测试：languageId 映射、initialize 握手、启动失败与握手期间
// 退出的拒绝、dispose/killNow 生命周期、诊断回调、请求应答、未知方法错误与超时。
// 来源：extensions/cli/src/lsp/client.test.ts
package lsp

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	corelsp "github.com/linanwanttodo/TNT/internal/core/lsp"
)

func fakeServerPath(t *testing.T) string {
	t.Helper()
	absolute, err := filepath.Abs(filepath.Join("testdata", "fake-lsp-server.mjs"))
	if err != nil {
		t.Fatalf("resolve fake server: %v", err)
	}
	return absolute
}

func serverConfig(t *testing.T, extraArgs ...string) corelsp.LspServerConfig {
	t.Helper()
	args := append([]string{fakeServerPath(t)}, extraArgs...)
	return corelsp.LspServerConfig{Command: nodeExecutable(t), Args: args}
}

func startTestClient(t *testing.T, options corelsp.LspClientOptions, extraArgs ...string) *corelsp.LspClient {
	t.Helper()
	if options.RootPath == "" {
		options.RootPath = t.TempDir()
	}
	client, err := corelsp.Start(context.Background(), serverConfig(t, extraArgs...), options)
	if err != nil {
		t.Fatalf("start client: %v", err)
	}
	t.Cleanup(func() {
		_ = client.Dispose()
	})
	return client
}

func TestLanguageIdPathMapping(t *testing.T) {
	cases := []struct {
		path string
		want string
	}{
		{"a/b/c.ts", "typescript"},
		{"c.tsx", "typescriptreact"},
		{"c.JSON", "json"},
		{"notes.md", "markdown"},
		{"weird.zzz", "plaintext"},
	}
	for _, tc := range cases {
		if got := corelsp.LanguageIdForPath(tc.path); got != tc.want {
			t.Errorf("LanguageIdForPath(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
}

func TestCompletesInitializeHandshake(t *testing.T) {
	client := startTestClient(t, corelsp.LspClientOptions{RootPath: t.TempDir()})
	if client == nil {
		t.Fatal("expected a client instance")
	}
}

func TestRefusesWhenCommandCannotBeSpawned(t *testing.T) {
	errorCh := make(chan string, 1)
	_, err := corelsp.Start(
		context.Background(),
		corelsp.LspServerConfig{Command: "definitely-not-a-real-lsp-binary"},
		corelsp.LspClientOptions{
			RootPath:  t.TempDir(),
			TimeoutMs: 500,
			OnServerError: func(message string) {
				select {
				case errorCh <- message:
				default:
				}
			},
		},
	)
	if err == nil || !strings.Contains(err.Error(), "definitely-not-a-real-lsp-binary") {
		t.Fatalf("expected spawn error naming the command, got %v", err)
	}
	select {
	case <-errorCh:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("expected onServerError to be called")
	}
}

func TestRefusesWhenServerDiesDuringHandshake(t *testing.T) {
	_, err := corelsp.Start(
		context.Background(),
		serverConfig(t, "--die-on-start"),
		corelsp.LspClientOptions{RootPath: t.TempDir(), TimeoutMs: 2000},
	)
	if err == nil || (!strings.Contains(err.Error(), "exited") && !strings.Contains(err.Error(), "did not answer")) {
		t.Fatalf("expected exited/did not answer error, got %v", err)
	}
}

func TestStopsChildProcessOnDispose(t *testing.T) {
	client := startTestClient(t, corelsp.LspClientOptions{RootPath: t.TempDir()})
	if err := client.Dispose(); err != nil {
		t.Fatalf("dispose: %v", err)
	}
	if _, err := client.Request("textDocument/hover", map[string]any{}); err == nil || !strings.Contains(err.Error(), "closed") {
		t.Fatalf("expected closed error, got %v", err)
	}
}

func TestWaitsForChildThatKillNowLetGo(t *testing.T) {
	client := startTestClient(t, corelsp.LspClientOptions{RootPath: t.TempDir()})
	client.KillNow()
	done := make(chan error, 1)
	go func() { done <- client.Dispose() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("dispose after killNow: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("dispose after killNow did not wait for the child")
	}
}

func TestReportsServerErrorToListener(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "server.pid")
	errorCh := make(chan string, 1)
	startTestClient(t, corelsp.LspClientOptions{
		RootPath: dir,
		OnServerError: func(message string) {
			select {
			case errorCh <- message:
			default:
			}
		},
	}, "--pid-file", pidFile)

	pidText := waitForFile(t, pidFile, 2*time.Second)
	pid, err := strconv.Atoi(strings.TrimSpace(pidText))
	if err != nil {
		t.Fatalf("parse pid %q: %v", pidText, err)
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		t.Fatalf("find process: %v", err)
	}
	if err := process.Kill(); err != nil {
		t.Fatalf("kill fake server: %v", err)
	}
	// 杀掉服务器是编码代理最可能遇到的场景：客户端应把错误报给监听者。
	select {
	case <-errorCh:
	case <-time.After(2 * time.Second):
		t.Fatal("expected onServerError after killing the server")
	}
}

func waitForFile(t *testing.T, path string, timeout time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		if err == nil && len(data) > 0 {
			return string(data)
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", path)
	return ""
}

func TestCollectsPublishedDiagnostics(t *testing.T) {
	type published struct {
		uri      string
		messages []string
	}
	received := make(chan published, 4)
	dir := t.TempDir()
	content := "const BAD = 1\n"
	file := filepath.Join(dir, "sample.ts")
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatalf("write sample: %v", err)
	}
	client := startTestClient(t, corelsp.LspClientOptions{RootPath: dir, OnDiagnostics: func(uri string, diagnostics []corelsp.LspDiagnostic) {
		messages := make([]string, 0, len(diagnostics))
		for _, diagnostic := range diagnostics {
			messages = append(messages, diagnostic.Message)
		}
		received <- published{uri: uri, messages: messages}
	}})
	client.OpenDocument(file, content)

	var got published
	select {
	case got = <-received:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for diagnostics")
	}
	if !strings.Contains(got.uri, "sample.ts") {
		t.Errorf("uri = %s", got.uri)
	}
	if len(got.messages) == 0 || !strings.Contains(got.messages[0], "fake diagnostic") {
		t.Errorf("messages = %v", got.messages)
	}
}

func TestReturnsResultOfAnswerableRequest(t *testing.T) {
	client := startTestClient(t, corelsp.LspClientOptions{RootPath: t.TempDir()})
	result, err := client.Request("textDocument/hover", map[string]any{
		"position": map[string]any{"line": float64(4), "character": float64(2)},
	})
	if err != nil {
		t.Fatalf("hover: %v", err)
	}
	hoverMap, ok := result.(map[string]any)
	if !ok || hoverMap["contents"] != "hover at 4:2" {
		t.Fatalf("result = %#v", result)
	}
}

func TestRejectsWithServerErrorForUnknownMethod(t *testing.T) {
	client := startTestClient(t, corelsp.LspClientOptions{RootPath: t.TempDir()})
	if _, err := client.Request("workspace/nope", map[string]any{}); err == nil || !strings.Contains(err.Error(), "Unknown method workspace/nope") {
		t.Fatalf("expected unknown method error, got %v", err)
	}
}

func TestRejectsRatherThanHangingOnSilentServer(t *testing.T) {
	// 一个预算覆盖两个请求：initialize 也走同一 request，2000ms 足够启动子进程。
	client := startTestClient(t, corelsp.LspClientOptions{RootPath: t.TempDir(), TimeoutMs: 2000})
	result, err := client.Request("textDocument/hover", map[string]any{
		"position": map[string]any{"line": float64(4), "character": float64(2)},
	})
	if err != nil || result == nil {
		t.Fatalf("hover should resolve: %v", err)
	}
	if _, err := client.Request("test/slow", map[string]any{}); err == nil || !strings.Contains(err.Error(), "did not answer test/slow") {
		t.Fatalf("expected timeout error, got %v", err)
	}
}
