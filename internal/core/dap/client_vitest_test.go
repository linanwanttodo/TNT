// DAP 客户端测试（翻译自 core/dap/client.vitest.ts）。
//
// 来源：core/dap/client.vitest.ts
package dap

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fakeAdapterFixture(t *testing.T) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("testdata", "fakeAdapter.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func spawnTestClient(t *testing.T, args ...string) *DapClient {
	t.Helper()
	nodePath, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node 不可用，跳过需要 fakeAdapter.mjs 的 DAP 测试")
	}
	fixture := fakeAdapterFixture(t)
	cwd, _ := os.Getwd()
	client, err := SpawnDapClient(DapSpawnOptions{
		Name:    "fake",
		Command: nodePath,
		Args:    append([]string{fixture}, args...),
		Cwd:     cwd,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Dispose() })
	return client
}

func TestDapClientInitializeAndUnsupportedRequest(t *testing.T) {
	client := spawnTestClient(t)
	capabilities, err := client.Initialize(context.Background(), map[string]any{
		"clientID": "tnt", "adapterID": "fake", "linesStartAt1": true,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if capabilities.SupportsConfigurationDoneRequest == nil || !*capabilities.SupportsConfigurationDoneRequest {
		t.Fatalf("capabilities = %#v", capabilities)
	}
	_, err = client.SendRequest("noSuchCommand", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "Unsupported request: noSuchCommand") {
		t.Fatalf("err = %v", err)
	}
}

func TestDapClientEventsAndWaiters(t *testing.T) {
	client := spawnTestClient(t)
	if _, err := client.Initialize(context.Background(), map[string]any{}, nil); err != nil {
		t.Fatal(err)
	}
	launchCh := client.SendRequestAsync("launch", map[string]any{
		"program": "/x.py", "stopOnEntry": true,
	}, nil)
	type waitOutcome struct {
		body json.RawMessage
		err  error
	}
	stoppedCh := make(chan waitOutcome, 1)
	go func() {
		body, err := client.WaitForEvent("stopped", func(raw json.RawMessage) bool {
			var parsed struct {
				Reason string `json:"reason"`
			}
			_ = json.Unmarshal(raw, &parsed)
			return parsed.Reason == "entry"
		}, &DapRequestOptions{TimeoutMs: 2_000})
		stoppedCh <- waitOutcome{body: body, err: err}
	}()
	if _, err := client.SendRequest("configurationDone", nil, nil); err != nil {
		t.Fatal(err)
	}
	if result := <-launchCh; result.Err != nil {
		t.Fatal(result.Err)
	}
	outcome := <-stoppedCh
	if outcome.err != nil {
		t.Fatal(outcome.err)
	}
	var parsed struct {
		Reason string `json:"reason"`
	}
	_ = json.Unmarshal(outcome.body, &parsed)
	if parsed.Reason != "entry" {
		t.Fatalf("reason = %q", parsed.Reason)
	}
}

func TestDapClientFailsPendingWhenAdapterDies(t *testing.T) {
	client := spawnTestClient(t, "--crash-on-start")
	_, _ = client.Initialize(context.Background(), map[string]any{}, nil)
	_, err := client.SendRequest("launch", map[string]any{"program": "/x.py"}, &DapRequestOptions{TimeoutMs: 5_000})
	if err == nil || (!strings.Contains(err.Error(), "closed") && !strings.Contains(err.Error(), "exited")) {
		t.Fatalf("err = %v", err)
	}
	connErr := client.ConnectionError()
	if connErr == nil || !strings.Contains(connErr.Error(), "fake") {
		t.Fatalf("connectionError = %v", connErr)
	}
}

func TestDapClientTimesOutUnansweredRequest(t *testing.T) {
	client := spawnTestClient(t, "--silent")
	_, err := client.SendRequest("initialize", map[string]any{}, &DapRequestOptions{TimeoutMs: 100})
	if err == nil || !strings.Contains(err.Error(), "timed out after 100ms") {
		t.Fatalf("err = %v", err)
	}
}

func TestDapClientAnswersUnsupportedReverseRequest(t *testing.T) {
	client := spawnTestClient(t)
	type waitOutcome struct {
		body json.RawMessage
		err  error
	}
	answerCh := make(chan waitOutcome, 1)
	go func() {
		body, err := client.WaitForEvent("reverse-response", nil, &DapRequestOptions{TimeoutMs: 2_000})
		answerCh <- waitOutcome{body: body, err: err}
	}()
	if _, err := client.Initialize(context.Background(), map[string]any{}, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case outcome := <-answerCh:
		if outcome.err != nil {
			t.Fatal(outcome.err)
		}
		var answered struct {
			Success bool   `json:"success"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(outcome.body, &answered); err != nil {
			t.Fatal(err)
		}
		if answered.Success {
			t.Fatal("expected failure response")
		}
		if !strings.Contains(answered.Message, "Unsupported DAP request") {
			t.Fatalf("message = %q", answered.Message)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for reverse-response")
	}
}
