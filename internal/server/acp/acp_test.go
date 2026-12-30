// 文件说明：ACP 客户端测试，覆盖会话更新转换、权限处理、文件系统能力、终端能力、取消与初始化失败。
package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestMain 在设置环境变量时将测试进程自身作为假 ACP 智能体运行，否则执行常规测试。
func TestMain(m *testing.M) {
	if os.Getenv("ACP_FAKE_AGENT") == "1" {
		runFakeAgent()
		return
	}
	os.Exit(m.Run())
}

// fakeAgentCommand 构造以测试二进制自身作为假智能体的启动命令及环境变量。
func fakeAgentCommand(t *testing.T, env map[string]string) string {
	t.Helper()
	var parts []string
	parts = append(parts, "ACP_FAKE_AGENT=1")
	for k, v := range env {
		parts = append(parts, fmt.Sprintf("%s=%q", k, v))
	}
	parts = append(parts, fmt.Sprintf("%q -test.run=^$", os.Args[0]))
	return strings.Join(parts, " ")
}

// updateRecorder 是并发安全的事件记录器，用于收集更新事件供断言。
type updateRecorder struct {
	mu      sync.Mutex
	updates []Update
}

// add 追加一条更新事件。
func (r *updateRecorder) add(u Update) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.updates = append(r.updates, u)
}

// snapshot 返回当前已记录事件的副本。
func (r *updateRecorder) snapshot() []Update {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Update, len(r.updates))
	copy(out, r.updates)
	return out
}

// TestPromptTranslatesSessionUpdates 验证提示词过程中的增量、推理、工具调用、权限与文件读取事件均被正确转换。
func TestPromptTranslatesSessionUpdates(t *testing.T) {
	// 准备待读取文件并以自动批准模式启动假智能体。
	dir := t.TempDir()
	readPath := filepath.Join(dir, "input.txt")
	if err := os.WriteFile(readPath, []byte("file-body"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := &updateRecorder{}
	client, err := Start(Options{
		Command:     fakeAgentCommand(t, map[string]string{"ACP_FAKE_FILE": readPath}),
		Dir:         dir,
		AutoApprove: true,
		OnUpdate:    rec.add,
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := client.Initialize(ctx); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	sessionID, _, err := client.NewSession(ctx, dir)
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	if sessionID != "fake-session" {
		t.Fatalf("session id = %q", sessionID)
	}
	reason, err := client.Prompt(ctx, sessionID, "hi")
	if err != nil {
		t.Fatalf("prompt: %v", err)
	}
	if reason != "end_turn" {
		t.Fatalf("stop reason = %q", reason)
	}

	// 遍历记录到的事件，按类型校验内容并汇总增量文本。
	var deltas []string
	var reasoning string
	var sawStart, sawComplete, sawPermission bool
	for _, u := range rec.snapshot() {
		switch u.Kind {
		case "delta":
			deltas = append(deltas, u.Text)
		case "reasoning":
			reasoning += u.Text
		case "toolCallStart":
			sawStart = true
			if u.ToolCallID != "tc-1" || u.Title != "Run tests" || u.ToolName != "execute" || u.Status != "in_progress" {
				t.Fatalf("unexpected toolCallStart: %+v", u)
			}
		case "toolCallComplete":
			sawComplete = true
			if u.ToolCallID != "tc-1" || u.Status != "completed" || u.Content == nil {
				t.Fatalf("unexpected toolCallComplete: %+v", u)
			}
		case "toolPermission":
			sawPermission = true
			if u.ToolCallID != "tc-1" || u.Title != "Run tests" || !u.AutoApproved || u.OptionID != "allow-1" {
				t.Fatalf("unexpected permission update: %+v", u)
			}
		}
	}
	if reasoning != "planning" {
		t.Fatalf("reasoning = %q", reasoning)
	}
	joined := strings.Join(deltas, "|")
	for _, want := range []string{"Hel", "lo", "perm=allow-1", "file=file-body"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing delta %q in %q", want, joined)
		}
	}
	if !sawStart || !sawComplete || !sawPermission {
		t.Fatalf("missing updates: start=%v complete=%v permission=%v", sawStart, sawComplete, sawPermission)
	}
}

// TestPermissionDeniedWhenAutoApproveOff 验证关闭自动批准时选择拒绝选项并通知智能体。
func TestPermissionDeniedWhenAutoApproveOff(t *testing.T) {
	rec := &updateRecorder{}
	client, err := Start(Options{
		Command:     fakeAgentCommand(t, nil),
		Dir:         t.TempDir(),
		AutoApprove: false,
		OnUpdate:    rec.add,
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer client.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := client.Initialize(ctx); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	if _, _, err := client.NewSession(ctx, client.opts.Dir); err != nil {
		t.Fatalf("new session: %v", err)
	}
	if _, err := client.Prompt(ctx, "fake-session", "hi"); err != nil {
		t.Fatalf("prompt: %v", err)
	}
	// 检查权限事件或增量回显中是否体现拒绝结果。
	var denied bool
	for _, u := range rec.snapshot() {
		if u.Kind == "toolPermission" {
			denied = true
			if u.AutoApproved || u.OptionID != "deny-1" {
				t.Fatalf("expected deny option, got %+v", u)
			}
		}
		if u.Kind == "delta" && strings.Contains(u.Text, "perm=deny-1") {
			denied = true
		}
	}
	if !denied {
		t.Fatalf("permission denial not observed: %+v", rec.snapshot())
	}
}

// TestChooseOptionNoRejectReturnsCancelled 验证没有拒绝选项时返回未选中，有拒绝选项时优先选择拒绝。
func TestChooseOptionNoRejectReturnsCancelled(t *testing.T) {
	options := []permissionOption{{OptionID: "allow-1", Kind: "allow_once"}}
	if _, ok := chooseOption(options, false); ok {
		t.Fatalf("expected no option for deny without reject choices")
	}
	options = append(options, permissionOption{OptionID: "rej", Kind: "reject_always"})
	if id, ok := chooseOption(options, false); !ok || id != "rej" {
		t.Fatalf("expected reject_always, got %q %v", id, ok)
	}
}

// TestFSCapabilitiesAndTerminal 验证文件写入与终端创建、等待、输出、释放的完整流程。
func TestFSCapabilitiesAndTerminal(t *testing.T) {
	dir := t.TempDir()
	writePath := filepath.Join(dir, "written.txt")
	rec := &updateRecorder{}
	client, err := Start(Options{
		Command: fakeAgentCommand(t, map[string]string{
			"ACP_FAKE_WRITE":    writePath,
			"ACP_FAKE_TERMINAL": "1",
		}),
		Dir:         dir,
		AutoApprove: true,
		OnUpdate:    rec.add,
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer client.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := client.Initialize(ctx); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	if _, _, err := client.NewSession(ctx, dir); err != nil {
		t.Fatalf("new session: %v", err)
	}
	if _, err := client.Prompt(ctx, "fake-session", "hi"); err != nil {
		t.Fatalf("prompt: %v", err)
	}
	data, err := os.ReadFile(writePath)
	if err != nil || string(data) != "written" {
		t.Fatalf("fs write: data=%q err=%v", string(data), err)
	}
	// 确认终端输出已通过增量事件回传。
	var sawTerminal bool
	for _, u := range rec.snapshot() {
		if u.Kind == "delta" && strings.Contains(u.Text, "terminal=hello-term") {
			sawTerminal = true
		}
	}
	if !sawTerminal {
		t.Fatalf("terminal output not returned: %+v", rec.snapshot())
	}
}

// TestPromptCancelSendsCancelNotification 验证取消提示词会发送 cancel 通知并令 Prompt 返回上下文错误。
func TestPromptCancelSendsCancelNotification(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "cancelled")
	client, err := Start(Options{
		Command: fakeAgentCommand(t, map[string]string{
			"ACP_FAKE_MODE":   "hang",
			"ACP_FAKE_MARKER": marker,
		}),
		Dir: dir,
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer client.Close()
	if _, err := client.Initialize(context.Background()); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	if _, _, err := client.NewSession(context.Background(), dir); err != nil {
		t.Fatalf("new session: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	// 在后台协程中执行挂起的提示词，取消上下文后检查返回值与标记文件。
	done := make(chan error, 1)
	go func() {
		_, err := client.Prompt(ctx, "fake-session", "hang")
		done <- err
	}()
	time.Sleep(150 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatalf("expected context error from prompt")
		}
	case <-time.After(4 * time.Second):
		t.Fatalf("prompt did not return after cancel")
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("session/cancel notification not received by agent")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestInitializeFailureReportsStderr 验证智能体提前退出时初始化错误包含标准错误内容。
func TestInitializeFailureReportsStderr(t *testing.T) {
	client, err := Start(Options{Command: "echo boom >&2; exit 1", Dir: t.TempDir()})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer client.Close()
	_, err = client.Initialize(context.Background())
	if err == nil {
		t.Fatalf("expected initialize error")
	}
	if !strings.Contains(err.Error(), "boom") && !strings.Contains(err.Error(), "exited") {
		t.Fatalf("unexpected error: %v", err)
	}
}

// runFakeAgent 是测试使用的极简 ACP 智能体子进程实现。
func runFakeAgent() {
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), maxLineBytes)
	enc := json.NewEncoder(os.Stdout)
	var writeMu sync.Mutex
	write := func(v any) {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = enc.Encode(v)
	}
	// 并发读取标准输入并解析为 JSON-RPC 消息。
	in := make(chan rpcMessage, 32)
	go func() {
		for scanner.Scan() {
			var msg rpcMessage
			if json.Unmarshal(scanner.Bytes(), &msg) == nil {
				in <- msg
			}
		}
		close(in)
	}()

	mode := os.Getenv("ACP_FAKE_MODE")
	var promptID json.RawMessage

	// 按方法处理初始化、会话创建/加载、提示词与取消等请求。
	for msg := range in {
		if msg.Method == "" {
			continue
		}
		switch msg.Method {
		case "initialize":
			write(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{
				"protocolVersion":   1,
				"agentCapabilities": map[string]any{},
			}})
		case "session/new":
			write(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"sessionId": "fake-session"}})
		case "session/load":
			write(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{}})
		case "session/prompt":
			if mode == "hang" {
				promptID = msg.ID
				continue
			}
			handleFakePrompt(msg.ID, write, in)
		case "session/cancel":
			if marker := os.Getenv("ACP_FAKE_MARKER"); marker != "" {
				_ = os.WriteFile(marker, []byte("cancelled"), 0o644)
			}
			if len(promptID) > 0 {
				write(map[string]any{"jsonrpc": "2.0", "id": promptID, "result": map[string]any{"stopReason": "cancelled"}})
				promptID = nil
			}
		default:
			if len(msg.ID) > 0 {
				write(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "error": map[string]any{"code": -32601, "message": "method not found"}})
			}
		}
	}
}

// handleFakePrompt 模拟一次完整回合：发送思考与文本增量、工具调用、权限请求、文件与终端操作，最后返回 end_turn。
func handleFakePrompt(promptID json.RawMessage, write func(any), in chan rpcMessage) {
	// 构造会话更新通知，以及向客户端发起带 ID 请求并等待响应的辅助函数。
	notify := func(update map[string]any) {
		write(map[string]any{
			"jsonrpc": "2.0",
			"method":  "session/update",
			"params":  map[string]any{"sessionId": "fake-session", "update": update},
		})
	}
	call := func(id string, method string, params map[string]any) rpcMessage {
		write(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
		for {
			msg, ok := <-in
			if !ok {
				return rpcMessage{}
			}
			if msg.Method != "" {
				continue
			}
			var got string
			if json.Unmarshal(msg.ID, &got) == nil && got == id {
				return msg
			}
		}
	}
	chunk := func(text string) map[string]any {
		return map[string]any{
			"sessionUpdate": "agent_message_chunk",
			"content":       map[string]any{"type": "text", "text": text},
		}
	}

	notify(map[string]any{
		"sessionUpdate": "agent_thought_chunk",
		"content":       map[string]any{"type": "text", "text": "planning"},
	})
	notify(chunk("Hel"))
	notify(chunk("lo"))
	notify(map[string]any{
		"sessionUpdate": "tool_call",
		"toolCallId":    "tc-1",
		"title":         "Run tests",
		"kind":          "execute",
		"status":        "in_progress",
	})

	perm := call("perm-1", "session/request_permission", map[string]any{
		"sessionId": "fake-session",
		"toolCall": map[string]any{
			"toolCallId": "tc-1",
			"title":      "Run tests",
			"kind":       "execute",
			"status":     "pending",
		},
		"options": []any{
			map[string]any{"optionId": "allow-1", "name": "Allow once", "kind": "allow_once"},
			map[string]any{"optionId": "deny-1", "name": "Deny once", "kind": "reject_once"},
		},
	})
	var permResult struct {
		Outcome struct {
			Outcome  string `json:"outcome"`
			OptionID string `json:"optionId"`
		} `json:"outcome"`
	}
	_ = json.Unmarshal(perm.Result, &permResult)
	permValue := permResult.Outcome.Outcome
	if permResult.Outcome.OptionID != "" {
		permValue = permResult.Outcome.OptionID
	}
	notify(chunk("perm=" + permValue))

	if readPath := os.Getenv("ACP_FAKE_FILE"); readPath != "" {
		resp := call("fs-1", "fs/read_text_file", map[string]any{
			"sessionId": "fake-session",
			"path":      readPath,
		})
		var res struct {
			Content string `json:"content"`
		}
		_ = json.Unmarshal(resp.Result, &res)
		notify(chunk("file=" + res.Content))
	}

	if writePath := os.Getenv("ACP_FAKE_WRITE"); writePath != "" {
		call("write-1", "fs/write_text_file", map[string]any{
			"sessionId": "fake-session",
			"path":      writePath,
			"content":   "written",
		})
	}

	if os.Getenv("ACP_FAKE_TERMINAL") == "1" {
		created := call("term-1", "terminal/create", map[string]any{
			"sessionId": "fake-session",
			"command":   "sh",
			"args":      []any{"-c", "printf hello-term"},
		})
		var cres struct {
			TerminalID string `json:"terminalId"`
		}
		_ = json.Unmarshal(created.Result, &cres)
		call("term-wait", "terminal/wait_for_exit", map[string]any{"terminalId": cres.TerminalID})
		out := call("term-out", "terminal/output", map[string]any{"terminalId": cres.TerminalID})
		var ores struct {
			Output string `json:"output"`
		}
		_ = json.Unmarshal(out.Result, &ores)
		call("term-rel", "terminal/release", map[string]any{"terminalId": cres.TerminalID})
		notify(chunk("terminal=" + ores.Output))
	}

	notify(map[string]any{
		"sessionUpdate": "tool_call_update",
		"toolCallId":    "tc-1",
		"status":        "completed",
		"content": []any{
			map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": "ok"}},
		},
	})
	write(map[string]any{
		"jsonrpc": "2.0",
		"id":      promptID,
		"result":  map[string]any{"stopReason": "end_turn"},
	})
}
