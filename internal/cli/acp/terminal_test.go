// ACP 终端运行器测试：创建/等待/读取/释放、超时转后台任务、dispose 取消。
//
// 来源：extensions/cli/src/acp/terminal.test.ts
package acp

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
)

type fakeTerminalClient struct {
	mu        sync.Mutex
	responses map[string]func() (any, error)
	calls     []string
}

func newFakeTerminalClient(responses map[string]any) *fakeTerminalClient {
	handlers := map[string]func() (any, error){}
	for method, response := range responses {
		switch value := response.(type) {
		case func() (any, error):
			handlers[method] = value
		case func() any:
			handlers[method] = func() (any, error) { return value(), nil }
		default:
			handlers[method] = func() (any, error) { return value, nil }
		}
	}
	return &fakeTerminalClient{responses: handlers}
}

func blockingResponse() (any, error) {
	select {} // 永不返回，模拟挂起的 wait_for_exit
}

func (f *fakeTerminalClient) Request(ctx context.Context, method string, params any) (any, error) {
	f.mu.Lock()
	f.calls = append(f.calls, method)
	handler := f.responses[method]
	f.mu.Unlock()
	if handler == nil {
		return nil, errors.New("unexpected " + method)
	}
	return handler()
}

func (f *fakeTerminalClient) Notify(ctx context.Context, method string, params any) error {
	return nil
}

func (f *fakeTerminalClient) methods() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func containsMethod(methods []string, method string) bool {
	for _, candidate := range methods {
		if candidate == method {
			return true
		}
	}
	return false
}

func TestACPTerminalRunner(t *testing.T) {
	t.Run("creates, waits, reads and releases one terminal", func(t *testing.T) {
		client := newFakeTerminalClient(map[string]any{
			"terminal/create":        map[string]any{"terminalId": "terminal-1"},
			"terminal/wait_for_exit": map[string]any{"exitCode": 0, "signal": nil},
			"terminal/output":        map[string]any{"output": "hello\n", "truncated": false},
			"terminal/release":       map[string]any{},
		})
		runner := CreateAcpTerminalRunner(client, "session-1")
		result, err := runner.Run(TerminalRunOptions{
			Shell: "/bin/bash", Args: []string{"-lc", "echo hello"}, Cwd: "/tmp", TimeoutMs: 5000,
		}, context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if result.Output != "hello\n" || result.ExitCode == nil || *result.ExitCode != 0 || result.Signal != nil || result.TimedOut {
			t.Fatalf("unexpected result: %+v", result)
		}
		if got := client.methods(); !reflect.DeepEqual(got, []string{"terminal/create", "terminal/wait_for_exit", "terminal/output", "terminal/release"}) {
			t.Fatalf("methods = %v", got)
		}
	})

	t.Run("keeps a timed-out terminal alive as a pollable background job", func(t *testing.T) {
		var mu sync.Mutex
		outputs := []map[string]any{
			{"output": "partial\n", "truncated": false},
			{"output": "partial\nmore\n", "truncated": false, "exitStatus": map[string]any{"exitCode": 0, "signal": nil}},
		}
		client := newFakeTerminalClient(map[string]any{
			"terminal/create":        map[string]any{"terminalId": "terminal-2"},
			"terminal/wait_for_exit": blockingResponse,
			"terminal/output": func() any {
				mu.Lock()
				defer mu.Unlock()
				next := outputs[0]
				outputs = outputs[1:]
				return next
			},
			"terminal/kill":    map[string]any{},
			"terminal/release": map[string]any{},
		})
		jobs := NewACPBackgroundJobService()
		runner := CreateAcpTerminalRunner(client, "session-1", AcpTerminalRunnerOptions{Jobs: jobs})

		result, err := runner.Run(TerminalRunOptions{
			Shell: "/bin/bash", Args: []string{"-lc", "npm run dev"}, Cwd: "/tmp", TimeoutMs: 10,
		}, context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if result.Output != "partial\n" || !result.TimedOut || result.BackgroundJobID == "" {
			t.Fatalf("unexpected result: %+v", result)
		}
		methods := client.methods()
		if containsMethod(methods, "terminal/kill") || containsMethod(methods, "terminal/release") {
			t.Fatalf("timed-out job must stay alive, methods = %v", methods)
		}

		job, err := jobs.RefreshJob(result.BackgroundJobID)
		if err != nil {
			t.Fatal(err)
		}
		if job == nil || job.Status != "completed" || job.Output != "partial\nmore\n" || job.ExitCode == nil || *job.ExitCode != 0 {
			t.Fatalf("job = %+v", job)
		}
		if !containsMethod(client.methods(), "terminal/release") {
			t.Fatalf("release should have been called, methods = %v", client.methods())
		}
	})

	t.Run("cancels and releases background terminals on dispose", func(t *testing.T) {
		client := newFakeTerminalClient(map[string]any{
			"terminal/create":        map[string]any{"terminalId": "terminal-3"},
			"terminal/wait_for_exit": blockingResponse,
			"terminal/output":        map[string]any{"output": "waiting\n", "truncated": false},
			"terminal/kill":          map[string]any{},
			"terminal/release":       map[string]any{},
		})
		jobs := NewACPBackgroundJobService()
		runner := CreateAcpTerminalRunner(client, "session-1", AcpTerminalRunnerOptions{Jobs: jobs})

		result, err := runner.Run(TerminalRunOptions{
			Shell: "/bin/bash", Args: []string{"-lc", "read answer"}, Cwd: "/tmp", TimeoutMs: 10,
		}, context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if err := runner.Dispose(); err != nil {
			t.Fatal(err)
		}
		methods := client.methods()
		if !containsMethod(methods, "terminal/kill") || !containsMethod(methods, "terminal/release") {
			t.Fatalf("dispose should kill and release, methods = %v", methods)
		}
		job := jobs.GetJob(result.BackgroundJobID)
		if job == nil || job.Status != "cancelled" {
			t.Fatalf("job = %+v", job)
		}
	})
}
