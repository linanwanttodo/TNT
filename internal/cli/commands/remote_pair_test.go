package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/linanwanttodo/TNT/internal/core/auth"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// fakePairingServer 模拟 /link-pair/v0 接口：首个状态查询返回 pending，之后返回 paired，
// 并暴露一条待接受的连接请求。
type fakePairingServer struct {
	mu            sync.Mutex
	statusCalls   int
	acceptedAs    string
	acceptedReqID string
	accepted      chan struct{}
}

func (f *fakePairingServer) handler(t *testing.T) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/link-pair/v0/pairing", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":             "K7M2QX",
				"expiresInSeconds": 300,
				"qrPayload":        "tnt://pair?code=K7M2QX&host=127.0.0.1:8787",
			})
			return
		}
		f.mu.Lock()
		f.statusCalls++
		calls := f.statusCalls
		f.mu.Unlock()
		status := "pending"
		if calls > 1 {
			status = "paired"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": "K7M2QX", "status": status, "deviceId": "dev-1"})
	})
	mux.HandleFunc("/link-pair/v0/devices", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"devices": []map[string]any{
			{"id": "dev-1", "displayName": "Pixel 9", "platform": "android"},
		}})
	})
	mux.HandleFunc("/link-pair/v0/connect-requests", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("deviceId") != "dev-1" || r.URL.Query().Get("status") != "pending" {
			_ = json.NewEncoder(w).Encode(map[string]any{"requests": []any{}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"requests": []map[string]any{
			{"requestId": "req-1", "deviceId": "dev-1", "status": "pending"},
		}})
	})
	mux.HandleFunc("/link-pair/v0/connect-requests/", func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/accept") || r.Method != http.MethodPost {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var body struct {
			SessionID string `json:"sessionId"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.acceptedAs = body.SessionID
		f.acceptedReqID = strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/link-pair/v0/connect-requests/"), "/accept")
		f.mu.Unlock()
		select {
		case <-f.accepted:
		default:
			close(f.accepted)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"requestId": "req-1", "sessionId": body.SessionID, "status": "accepted",
			"relaySession": map[string]any{"sid": "sid-1", "relayUrl": "ws://127.0.0.1:8787/ws"},
		})
	})
	return mux
}

func TestPairRemoteRequiresLogin(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	var out, errOut bytes.Buffer
	code := PairRemote(RemotePairOptions{Stdout: &out, Stderr: &errOut})
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(errOut.String(), "signed-in account") {
		t.Fatalf("stderr should explain sign-in requirement, got %q", errOut.String())
	}
}

func TestRemoteCommandPairFlagDelegates(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	if code := RunRemoteCommand([]string{"--pair"}); code != 1 {
		t.Fatalf("exit code = %d, want 1 without login", code)
	}
}

func TestRunRemotePairBindsDeviceAndAcceptsRequest(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	previous := pairingPollInterval
	pairingPollInterval = 5 * time.Millisecond
	t.Cleanup(func() { pairingPollInterval = previous })

	fake := &fakePairingServer{accepted: make(chan struct{})}
	server := httptest.NewServer(fake.handler(t))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out := &syncBuffer{}
	var errOut bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- runRemotePair(ctx, newPairClient(server.URL), "s-pinned", out, &errOut) }()

	select {
	case <-fake.accepted:
	case <-time.After(3 * time.Second):
		t.Fatal("connect request was never accepted")
	}
	waitForOutput(t, out, "Phone connected to session s-pinned")
	cancel()
	if code := <-done; code != 130 {
		t.Fatalf("exit code = %d, want 130 after cancel", code)
	}
	fake.mu.Lock()
	sessionID, requestID := fake.acceptedAs, fake.acceptedReqID
	fake.mu.Unlock()
	if sessionID != "s-pinned" || requestID != "req-1" {
		t.Fatalf("accepted request %q with session %q, want req-1/s-pinned", requestID, sessionID)
	}
	text := out.String()
	for _, want := range []string{"Pairing code: K7M2QX", "Paired device: Pixel 9", "dev-1", "Controlling session: s-pinned", "Phone connected to session s-pinned", "relay sid-1"} {
		if !strings.Contains(text, want) {
			t.Fatalf("output missing %q:\n%s", want, text)
		}
	}
}

// 配对码过期后应自动换新码并继续等待绑定。
func TestRemotePairRefreshesExpiredCode(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	previous := pairingPollInterval
	pairingPollInterval = 5 * time.Millisecond
	t.Cleanup(func() { pairingPollInterval = previous })

	var mu sync.Mutex
	created := 0
	statusCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/link-pair/v0/pairing" && r.Method == http.MethodPost:
			mu.Lock()
			created++
			code := "AAAAAA"
			if created > 1 {
				code = "BBBBBB"
			}
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": code, "expiresInSeconds": 300, "qrPayload": "tnt://pair?code=" + code + "&host=127.0.0.1:8787",
			})
		case r.URL.Path == "/link-pair/v0/pairing":
			mu.Lock()
			statusCalls++
			calls := statusCalls
			mu.Unlock()
			code := r.URL.Query().Get("code")
			status := "expired"
			if code == "BBBBBB" {
				if calls > 2 {
					status = "paired"
				} else {
					status = "pending"
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "status": status, "deviceId": "dev-2"})
		case r.URL.Path == "/link-pair/v0/devices":
			_ = json.NewEncoder(w).Encode(map[string]any{"devices": []map[string]any{
				{"id": "dev-2", "displayName": "Pixel Two", "platform": "android"},
			}})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"requests": []any{}})
		}
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out := &syncBuffer{}
	var errOut bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- runRemotePair(ctx, newPairClient(server.URL), "", out, &errOut) }()

	waitForOutput(t, out, "Pairing code: BBBBBB")
	waitForOutput(t, out, "Paired device: Pixel Two")
	cancel()
	if code := <-done; code != 130 {
		t.Fatalf("exit code = %d, want 130 after cancel", code)
	}
	text := out.String()
	for _, want := range []string{"Pairing code: AAAAAA", "Pairing code expired — generated a new one."} {
		if !strings.Contains(text, want) {
			t.Fatalf("output missing %q:\n%s", want, text)
		}
	}
}

func TestRenderQR(t *testing.T) {
	text, err := renderQR("tnt://pair?code=K7M2QX&host=127.0.0.1:8787")
	if err != nil {
		t.Fatalf("renderQR: %v", err)
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) < 8 {
		t.Fatalf("QR too small: %d lines", len(lines))
	}
	width := -1
	for _, line := range lines {
		plain := stripANSI(line)
		if width == -1 {
			width = utf8.RuneCountInString(plain)
		}
		if utf8.RuneCountInString(plain) != width {
			t.Fatalf("QR rows must have equal width, got %d want %d", utf8.RuneCountInString(plain), width)
		}
	}
	if !strings.Contains(stripANSI(text), "█") {
		t.Fatal("QR should contain block characters")
	}
	// 黑模块固定为黑字白底，深色终端也能扫描。
	if !strings.HasPrefix(lines[0], "\x1b[30;47m") || !strings.HasSuffix(lines[0], "\x1b[0m") {
		t.Fatalf("QR rows should set black-on-white colors, got %q", lines[0])
	}
}

// syncBuffer 让测试可以安全地边写边读命令输出。
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func waitForOutput(t *testing.T, buf *syncBuffer, want string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(buf.String(), want) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("output missing %q:\n%s", want, buf.String())
}

func stripANSI(text string) string {
	var out strings.Builder
	for i := 0; i < len(text); i++ {
		if text[i] == 0x1b && i+1 < len(text) && text[i+1] == '[' {
			end := strings.IndexByte(text[i:], 'm')
			if end < 0 {
				break
			}
			i += end
			continue
		}
		out.WriteByte(text[i])
	}
	return out.String()
}

func TestResolvePairingServer(t *testing.T) {
	previous := coreutil.Env.APIBase
	coreutil.Env.APIBase = ""
	t.Cleanup(func() { coreutil.Env.APIBase = previous })
	if got, err := resolvePairingServer(""); err != nil || got != defaultPairingServer {
		t.Fatalf("default server = %q, %v; want %q", got, err, defaultPairingServer)
	}
	if got, err := resolvePairingServer("http://127.0.0.1:8787/"); err != nil || got != "http://127.0.0.1:8787" {
		t.Fatalf("override server = %q, %v", got, err)
	}
	coreutil.Env.APIBase = "https://relay.example.test"
	if got, err := resolvePairingServer(""); err != nil || got != "https://relay.example.test" {
		t.Fatalf("env server = %q, %v", got, err)
	}
	if _, err := resolvePairingServer("not-a-url"); err == nil {
		t.Fatal("invalid server URL should be rejected")
	}
}

func TestSignedInAccountFromLoginSession(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	if _, ok := signedInAccount(); ok {
		t.Fatal("fresh home dir should not be signed in")
	}
	if err := auth.SaveOpenCodeLogin(auth.OpenCodeLoginSession{AccessToken: "tok", Email: "lin@example.test", Server: "https://console.example.test"}, ""); err != nil {
		t.Fatalf("save login: %v", err)
	}
	account, ok := signedInAccount()
	if !ok || account != "lin@example.test" {
		t.Fatalf("signedInAccount = %q, %v; want lin@example.test, true", account, ok)
	}
}
