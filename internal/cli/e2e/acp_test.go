// ACP agent 端到端测试：真实 CLI 以 --acp 起进程，测试充当 ACP 客户端（NDJSON JSON-RPC）。
// 来源：extensions/cli/e2e/acp.test.ts
package e2e

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

type acpUpdate struct {
	SessionID string
	Update    map[string]any
}

type acpWireMessage struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// acpTestClient 是测试侧的最小 ACP 客户端：发请求、收通知、应答 agent 的回调请求。
type acpTestClient struct {
	t        *testing.T
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	writeMu  sync.Mutex
	mu       sync.Mutex
	nextID   int
	pending  map[int]chan acpWireMessage
	done     chan struct{}
	updates  []acpUpdate
	fsReads  []map[string]any
	fsWrites []map[string]any
	termCrea []map[string]any
	termRel  []map[string]any
	permReqs int
	bgPolls  int
	termMode string

	stderrMu  sync.Mutex
	stderrBuf bytes.Buffer

	initResult map[string]any
	sessionID  string
}

type acpHarnessOptions struct {
	clientCapabilities    map[string]any
	mcpServers            []any
	additionalDirectories []string
	terminal              string
}

func (c *acpTestClient) writeJSON(value any) {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	raw, err := json.Marshal(value)
	if err != nil {
		return
	}
	_, _ = c.stdin.Write(append(raw, '\n'))
}

func (c *acpTestClient) respond(id json.RawMessage, result any) {
	c.writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"id":      json.RawMessage(id),
		"result":  result,
	})
}

func (c *acpTestClient) respondError(id json.RawMessage, code int, message string) {
	c.writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"id":      json.RawMessage(id),
		"error":   map[string]any{"code": code, "message": message},
	})
}

func (c *acpTestClient) request(method string, params any, timeout time.Duration) map[string]any {
	c.t.Helper()
	c.mu.Lock()
	c.nextID++
	id := c.nextID
	ch := make(chan acpWireMessage, 1)
	c.pending[id] = ch
	c.mu.Unlock()

	c.writeJSON(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})

	select {
	case msg := <-ch:
		if msg.Error != nil {
			c.t.Fatalf("%s failed: %d %s", method, msg.Error.Code, msg.Error.Message)
		}
		var result map[string]any
		if len(msg.Result) > 0 {
			_ = json.Unmarshal(msg.Result, &result)
		}
		return result
	case <-c.done:
		c.t.Fatalf("%s: process exited before the response (stderr: %s)", method, c.stderr())
		return nil
	case <-time.After(timeout):
		c.t.Fatalf("%s timed out after %s", method, timeout)
		return nil
	}
}

func (c *acpTestClient) notify(method string, params any) {
	c.writeJSON(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

func (c *acpTestClient) stderr() string {
	c.stderrMu.Lock()
	defer c.stderrMu.Unlock()
	return c.stderrBuf.String()
}

func (c *acpTestClient) handleServerRequest(msg acpWireMessage) {
	params := map[string]any{}
	if len(msg.Params) > 0 {
		_ = json.Unmarshal(msg.Params, &params)
	}
	switch msg.Method {
	case "session/request_permission":
		c.mu.Lock()
		c.permReqs++
		c.mu.Unlock()
		c.respond(msg.ID, map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": "allow_once"}})
	case "fs/read_text_file":
		c.mu.Lock()
		c.fsReads = append(c.fsReads, params)
		c.mu.Unlock()
		c.respond(msg.ID, map[string]any{"content": "from-editor\n"})
	case "fs/write_text_file":
		c.mu.Lock()
		c.fsWrites = append(c.fsWrites, params)
		c.mu.Unlock()
		c.respond(msg.ID, map[string]any{})
	case "terminal/create":
		c.mu.Lock()
		c.termCrea = append(c.termCrea, params)
		c.mu.Unlock()
		c.respond(msg.ID, map[string]any{"terminalId": "terminal-e2e"})
	case "terminal/output":
		if c.termMode == "hang" {
			c.mu.Lock()
			c.bgPolls++
			polls := c.bgPolls
			c.mu.Unlock()
			if polls == 1 {
				c.respond(msg.ID, map[string]any{"output": "bg-partial\n", "truncated": false})
			} else {
				c.respond(msg.ID, map[string]any{
					"output":     "bg-done\n",
					"truncated":  false,
					"exitStatus": map[string]any{"exitCode": 0, "signal": nil},
				})
			}
			return
		}
		c.respond(msg.ID, map[string]any{"output": "client-terminal-output\n", "truncated": false})
	case "terminal/wait_for_exit":
		if c.termMode == "hang" {
			// hang 模式：一直不回，让 CLI 的 foreground 超时路径接管。
			return
		}
		c.respond(msg.ID, map[string]any{"exitCode": 0, "signal": nil})
	case "terminal/kill":
		c.respond(msg.ID, map[string]any{})
	case "terminal/release":
		c.mu.Lock()
		c.termRel = append(c.termRel, params)
		c.mu.Unlock()
		c.respond(msg.ID, map[string]any{})
	default:
		c.respondError(msg.ID, -32601, "method not found: "+msg.Method)
	}
}

func (c *acpTestClient) readLoop(reader io.Reader) {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 0, 64*1024), 10*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var msg acpWireMessage
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			continue
		}
		switch {
		case msg.Method != "" && len(msg.ID) > 0:
			go c.handleServerRequest(msg)
		case msg.Method != "":
			if msg.Method == "session/update" {
				params := map[string]any{}
				_ = json.Unmarshal(msg.Params, &params)
				sessionID, _ := params["sessionId"].(string)
				update, _ := params["update"].(map[string]any)
				c.mu.Lock()
				c.updates = append(c.updates, acpUpdate{SessionID: sessionID, Update: update})
				c.mu.Unlock()
			}
		case len(msg.ID) > 0:
			var id int
			if err := json.Unmarshal(msg.ID, &id); err == nil {
				c.mu.Lock()
				ch := c.pending[id]
				delete(c.pending, id)
				c.mu.Unlock()
				if ch != nil {
					ch <- msg
				}
			}
		}
	}
	close(c.done)
}

func (c *acpTestClient) close() {
	_ = c.stdin.Close()
	if c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
	}
	waited := make(chan struct{})
	go func() {
		_ = c.cmd.Wait()
		close(waited)
	}()
	select {
	case <-waited:
	case <-time.After(2 * time.Second):
	}
}

func (c *acpTestClient) updatesSnapshot() []acpUpdate {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]acpUpdate(nil), c.updates...)
}

// waitForACPUpdate 轮询到指定区间内出现匹配的 session/update 为止，最多等 5 秒。
func waitForACPUpdate(t *testing.T, c *acpTestClient, from int, match func(acpUpdate) bool) bool {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		snapshot := c.updatesSnapshot()
		if from < len(snapshot) {
			for _, entry := range snapshot[from:] {
				if match(entry) {
					return true
				}
			}
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (c *acpTestClient) prompt(sessionID, text string) map[string]any {
	c.t.Helper()
	return c.request("session/prompt", map[string]any{
		"sessionId": sessionID,
		"prompt":    []any{map[string]any{"type": "text", "text": text}},
	}, 20*time.Second)
}

func startACPHarness(t *testing.T, ctx *CLITestContext, project string, opts acpHarnessOptions) *acpTestClient {
	t.Helper()
	client := &acpTestClient{
		t:          t,
		pending:    map[int]chan acpWireMessage{},
		done:       make(chan struct{}),
		termMode:   opts.terminal,
		initResult: map[string]any{},
	}
	cmd := exec.Command(ctx.CLIPath, "--acp", "--config", ctx.ConfigPath)
	cmd.Dir = ctx.TestDir
	cmd.Env = buildEnv(ctx.TestDir, []string{"--acp"}, nil)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatalf("stdin pipe: %v", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatalf("stderr pipe: %v", err)
	}
	client.cmd = cmd
	client.stdin = stdin
	if err := cmd.Start(); err != nil {
		t.Fatalf("start acp: %v", err)
	}
	go client.readLoop(stdout)
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := stderr.Read(buf)
			if n > 0 {
				client.stderrMu.Lock()
				client.stderrBuf.Write(buf[:n])
				client.stderrMu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()
	t.Cleanup(client.close)

	capabilities := opts.clientCapabilities
	if capabilities == nil {
		capabilities = map[string]any{}
	}
	init := client.request("initialize", map[string]any{
		"protocolVersion":    1,
		"clientCapabilities": capabilities,
	}, 20*time.Second)
	client.initResult = init
	agentInfo, _ := init["agentInfo"].(map[string]any)
	if agentInfo == nil || agentInfo["name"] != "tnt" {
		t.Fatalf("unexpected agentInfo: %v", init["agentInfo"])
	}

	mcpServers := opts.mcpServers
	if mcpServers == nil {
		mcpServers = []any{}
	}
	newParams := map[string]any{
		"cwd":        project,
		"mcpServers": mcpServers,
	}
	if len(opts.additionalDirectories) > 0 {
		newParams["additionalDirectories"] = opts.additionalDirectories
	}
	created := client.request("session/new", newParams, 20*time.Second)
	sessionID, _ := created["sessionId"].(string)
	client.sessionID = sessionID
	return client
}

func sessionIDsOf(listResult map[string]any) []string {
	sessions, _ := listResult["sessions"].([]any)
	ids := make([]string, 0, len(sessions))
	for _, entry := range sessions {
		if item, ok := entry.(map[string]any); ok {
			if id, ok := item["sessionId"].(string); ok {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

func updateText(update map[string]any) string {
	if update["sessionUpdate"] != "agent_message_chunk" {
		return ""
	}
	content, _ := update["content"].(map[string]any)
	if content["type"] != "text" {
		return ""
	}
	text, _ := content["text"].(string)
	return text
}

func waitForCondition(t *testing.T, predicate func() bool, label string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !predicate() {
		if time.Now().After(deadline) {
			t.Fatalf("%s did not happen within %s", label, timeout)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestACPAgent(t *testing.T) {
	projectDir := func(ctx *CLITestContext, name string) string {
		project := filepath.Join(ctx.TestDir, name)
		if err := os.MkdirAll(project, 0o755); err != nil {
			t.Fatalf("mkdir project: %v", err)
		}
		return project
	}

	t.Run("runs a prompt and lists the session", func(t *testing.T) {
		ctx := createTestContext(t)
		setupMockLLMTest(t, ctx, MockLLMServerOptions{Response: "pong"})
		project := projectDir(ctx, "project")
		h := startACPHarness(t, ctx, project, acpHarnessOptions{})

		response := h.prompt(h.sessionID, "Reply with pong")
		if response["stopReason"] != "end_turn" {
			t.Errorf("stopReason = %v, want end_turn", response["stopReason"])
		}
		found := false
		for _, entry := range h.updatesSnapshot() {
			if entry.SessionID == h.sessionID && strings.Contains(updateText(entry.Update), "pong") {
				found = true
			}
		}
		if !found {
			t.Error("no agent_message_chunk update containing \"pong\"")
		}

		list := h.request("session/list", map[string]any{"cwd": project}, 20*time.Second)
		ids := sessionIDsOf(list)
		if !strings.Contains(strings.Join(ids, ","), h.sessionID) {
			t.Errorf("session/list = %v, want it to contain %q", ids, h.sessionID)
		}
	})

	t.Run("keeps two sessions isolated and concurrent", func(t *testing.T) {
		ctx := createTestContext(t)
		setupMockLLMTest(t, ctx, MockLLMServerOptions{
			Response: LLMResponseFunc(func(prompt string) string {
				if strings.Contains(prompt, "alpha") {
					return "alpha"
				}
				return "beta"
			}),
		})
		project := projectDir(ctx, "project")
		projectB := projectDir(ctx, "project-b")
		h := startACPHarness(t, ctx, project, acpHarnessOptions{})
		second := h.request("session/new", map[string]any{"cwd": projectB, "mcpServers": []any{}}, 20*time.Second)
		secondID, _ := second["sessionId"].(string)

		var wg sync.WaitGroup
		var firstResp, otherResp map[string]any
		wg.Add(2)
		go func() {
			defer wg.Done()
			firstResp = h.request("session/prompt", map[string]any{
				"sessionId": h.sessionID,
				"prompt":    []any{map[string]any{"type": "text", "text": "Reply with alpha"}},
			}, 20*time.Second)
		}()
		go func() {
			defer wg.Done()
			otherResp = h.request("session/prompt", map[string]any{
				"sessionId": secondID,
				"prompt":    []any{map[string]any{"type": "text", "text": "Reply with beta"}},
			}, 20*time.Second)
		}()
		wg.Wait()
		if firstResp["stopReason"] != "end_turn" || otherResp["stopReason"] != "end_turn" {
			t.Errorf("stopReasons = %v / %v, want end_turn", firstResp["stopReason"], otherResp["stopReason"])
		}

		textFor := func(id string) string {
			var builder strings.Builder
			for _, entry := range h.updatesSnapshot() {
				if entry.SessionID == id {
					builder.WriteString(updateText(entry.Update))
				}
			}
			return builder.String()
		}
		if !strings.Contains(textFor(h.sessionID), "alpha") {
			t.Errorf("session A text = %q, want alpha", textFor(h.sessionID))
		}
		if !strings.Contains(textFor(secondID), "beta") {
			t.Errorf("session B text = %q, want beta", textFor(secondID))
		}

		listA := h.request("session/list", map[string]any{"cwd": project}, 20*time.Second)
		listB := h.request("session/list", map[string]any{"cwd": projectB}, 20*time.Second)
		if got := sessionIDsOf(listA); len(got) != 1 || got[0] != h.sessionID {
			t.Errorf("listA = %v, want [%s]", got, h.sessionID)
		}
		if got := sessionIDsOf(listB); len(got) != 1 || got[0] != secondID {
			t.Errorf("listB = %v, want [%s]", got, secondID)
		}
	})

	t.Run("loads, resumes and deletes a persisted session", func(t *testing.T) {
		ctx := createTestContext(t)
		setupMockLLMTest(t, ctx, MockLLMServerOptions{Response: "persisted"})
		project := projectDir(ctx, "project")
		h := startACPHarness(t, ctx, project, acpHarnessOptions{})

		h.prompt(h.sessionID, "Remember this")
		h.request("session/close", map[string]any{"sessionId": h.sessionID}, 20*time.Second)

		before := len(h.updatesSnapshot())
		h.request("session/load", map[string]any{"sessionId": h.sessionID, "cwd": project, "mcpServers": []any{}}, 20*time.Second)
		afterLoad := h.updatesSnapshot()
		if len(afterLoad) <= before {
			t.Errorf("updates after load = %d, want > %d", len(afterLoad), before)
		}
		sawUserChunk := false
		for _, entry := range afterLoad {
			if entry.Update["sessionUpdate"] == "user_message_chunk" {
				sawUserChunk = true
			}
		}
		if !sawUserChunk {
			t.Error("no user_message_chunk update after load")
		}

		h.request("session/close", map[string]any{"sessionId": h.sessionID}, 20*time.Second)
		beforeResume := len(h.updatesSnapshot())
		h.request("session/resume", map[string]any{"sessionId": h.sessionID, "cwd": project, "mcpServers": []any{}}, 20*time.Second)
		if got := len(h.updatesSnapshot()); got != beforeResume {
			t.Errorf("updates after resume = %d, want %d", got, beforeResume)
		}

		h.request("session/close", map[string]any{"sessionId": h.sessionID}, 20*time.Second)
		h.request("session/delete", map[string]any{"sessionId": h.sessionID}, 20*time.Second)
		list := h.request("session/list", map[string]any{"cwd": project}, 20*time.Second)
		if ids := sessionIDsOf(list); len(ids) != 0 {
			t.Errorf("session/list = %v, want empty", ids)
		}
	})

	t.Run("bridges a permission request and streams tool lifecycle updates", func(t *testing.T) {
		ctx := createTestContext(t)
		setupMockLLMTest(t, ctx, MockLLMServerOptions{
			CustomHandler: func(w http.ResponseWriter, r *http.Request) {
				body := readJSONBody(r)
				if r.Method != http.MethodPost || r.URL.Path != "/chat/completions" {
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte("Not found"))
					return
				}
				hasToolResult := false
				for _, message := range requestMessages(body) {
					if message["role"] == "tool" {
						hasToolResult = true
					}
				}
				streamHead(w)
				if hasToolResult {
					writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
						"delta": map[string]any{"content": "tool finished"}, "index": 0,
					}}})
				} else {
					writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
						"delta": map[string]any{"tool_calls": []any{map[string]any{
							"index": 0, "id": "call_acp", "type": "function",
							"function": map[string]any{"name": "Write", "arguments": `{"filepath":"acp-tool.txt","content":"hello"}`},
						}}},
						"index": 0,
					}}})
					writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
						"delta": map[string]any{}, "finish_reason": "tool_calls",
					}}})
				}
				_, _ = w.Write([]byte("data: [DONE]\n\n"))
			},
		})
		project := projectDir(ctx, "project")
		h := startACPHarness(t, ctx, project, acpHarnessOptions{})

		response := h.prompt(h.sessionID, "Run the command")
		if response["stopReason"] != "end_turn" {
			t.Errorf("stopReason = %v, want end_turn", response["stopReason"])
		}
		h.mu.Lock()
		perm := h.permReqs
		h.mu.Unlock()
		if perm != 1 {
			t.Errorf("permissionRequests = %d, want 1", perm)
		}
		content, err := os.ReadFile(filepath.Join(project, "acp-tool.txt"))
		if err != nil {
			t.Fatalf("read acp-tool.txt: %v", err)
		}
		if string(content) != "hello" {
			t.Errorf("acp-tool.txt = %q, want hello", content)
		}
		var startedID, finishedID any
		for _, entry := range h.updatesSnapshot() {
			if entry.Update["sessionUpdate"] == "tool_call" {
				startedID = entry.Update["toolCallId"]
			}
			if entry.Update["sessionUpdate"] == "tool_call_update" && entry.Update["status"] == "completed" {
				finishedID = entry.Update["toolCallId"]
			}
		}
		if startedID == nil {
			t.Error("no tool_call update")
		}
		if finishedID == nil {
			t.Error("no completed tool_call_update update")
		}
		if startedID != nil && finishedID != nil && startedID != finishedID {
			t.Errorf("toolCallId mismatch: started %v, finished %v", startedID, finishedID)
		}
	})

	t.Run("routes reads and writes through the client's file service", func(t *testing.T) {
		ctx := createTestContext(t)
		var (
			mu       sync.Mutex
			requests []map[string]any
		)
		setupMockLLMTest(t, ctx, MockLLMServerOptions{
			CustomHandler: func(w http.ResponseWriter, r *http.Request) {
				body := readJSONBody(r)
				if r.Method != http.MethodPost || r.URL.Path != "/chat/completions" {
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte("Not found"))
					return
				}
				mu.Lock()
				requests = append(requests, body)
				mu.Unlock()
				toolMessages := 0
				for _, message := range requestMessages(body) {
					if message["role"] == "tool" {
						toolMessages++
					}
				}
				streamHead(w)
				if toolMessages == 0 {
					writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
						"delta": map[string]any{"tool_calls": []any{map[string]any{
							"index": 0, "id": "read_virtual", "type": "function",
							"function": map[string]any{"name": "Read", "arguments": `{"filepath":"virtual.txt"}`},
						}}},
						"index": 0,
					}}})
					writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
						"delta": map[string]any{}, "finish_reason": "tool_calls",
					}}})
				} else if toolMessages == 1 {
					writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
						"delta": map[string]any{"tool_calls": []any{map[string]any{
							"index": 0, "id": "write_virtual", "type": "function",
							"function": map[string]any{"name": "Write", "arguments": `{"filepath":"virtual.txt","content":"from-model"}`},
						}}},
						"index": 0,
					}}})
					writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
						"delta": map[string]any{}, "finish_reason": "tool_calls",
					}}})
				} else {
					writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
						"delta": map[string]any{"content": "done"}, "index": 0,
					}}})
				}
				_, _ = w.Write([]byte("data: [DONE]\n\n"))
			},
		})
		project := projectDir(ctx, "project")
		h := startACPHarness(t, ctx, project, acpHarnessOptions{
			clientCapabilities: map[string]any{
				"fs": map[string]any{"readTextFile": true, "writeTextFile": true},
			},
		})

		response := h.prompt(h.sessionID, "Read then write virtual.txt")
		if response["stopReason"] != "end_turn" {
			t.Errorf("stopReason = %v, want end_turn", response["stopReason"])
		}
		h.mu.Lock()
		reads := append([]map[string]any(nil), h.fsReads...)
		writes := append([]map[string]any(nil), h.fsWrites...)
		perm := h.permReqs
		h.mu.Unlock()
		if len(reads) < 1 {
			t.Fatalf("fsReads = %d, want >= 1", len(reads))
		}
		if reads[0]["path"] != filepath.Join(project, "virtual.txt") {
			t.Errorf("fsReads[0].path = %v, want %s", reads[0]["path"], filepath.Join(project, "virtual.txt"))
		}
		if len(writes) != 1 {
			t.Fatalf("fsWrites = %d, want 1", len(writes))
		}
		if writes[0]["path"] != filepath.Join(project, "virtual.txt") || writes[0]["content"] != "from-model" {
			t.Errorf("fsWrites[0] = %v, want path=%s content=from-model", writes[0], filepath.Join(project, "virtual.txt"))
		}
		if perm < 1 {
			t.Errorf("permissionRequests = %d, want >= 1", perm)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(requests) < 2 {
			t.Fatalf("requests = %d, want >= 2", len(requests))
		}
		ok := false
		for _, message := range requestMessages(requests[1]) {
			if message["role"] == "tool" && strings.Contains(messageContent(message), "from-editor") {
				ok = true
			}
		}
		if !ok {
			t.Error("second request has no tool message carrying from-editor")
		}
		if _, err := os.Stat(filepath.Join(project, "virtual.txt")); err == nil {
			t.Error("virtual.txt must not be saved on disk: the editor owns the write")
		}
	})

	t.Run("applies an ApplyPatch to the client's buffer", func(t *testing.T) {
		ctx := createTestContext(t)
		setupMockLLMTest(t, ctx, MockLLMServerOptions{
			CustomHandler: func(w http.ResponseWriter, r *http.Request) {
				body := readJSONBody(r)
				if r.Method != http.MethodPost || r.URL.Path != "/chat/completions" {
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte("Not found"))
					return
				}
				toolMessages := 0
				for _, message := range requestMessages(body) {
					if message["role"] == "tool" {
						toolMessages++
					}
				}
				streamHead(w)
				if toolMessages == 0 {
					patch := strings.Join([]string{
						"*** Begin Patch",
						"*** Update File: acp-patch.txt",
						"-from-editor",
						"+patched-from-editor",
						"*** End Patch",
					}, "\n")
					args, _ := json.Marshal(map[string]any{"patch": patch})
					writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
						"delta": map[string]any{"tool_calls": []any{map[string]any{
							"index": 0, "id": "patch_virtual", "type": "function",
							"function": map[string]any{"name": "ApplyPatch", "arguments": string(args)},
						}}},
						"index": 0,
					}}})
					writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
						"delta": map[string]any{}, "finish_reason": "tool_calls",
					}}})
				} else {
					writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
						"delta": map[string]any{"content": "done"}, "index": 0,
					}}})
				}
				_, _ = w.Write([]byte("data: [DONE]\n\n"))
			},
		})
		project := projectDir(ctx, "project")
		h := startACPHarness(t, ctx, project, acpHarnessOptions{
			clientCapabilities: map[string]any{
				"fs": map[string]any{"readTextFile": true, "writeTextFile": true},
			},
		})

		response := h.prompt(h.sessionID, "Patch the virtual file")
		if response["stopReason"] != "end_turn" {
			t.Errorf("stopReason = %v, want end_turn", response["stopReason"])
		}
		h.mu.Lock()
		writes := append([]map[string]any(nil), h.fsWrites...)
		h.mu.Unlock()
		if len(writes) != 1 {
			t.Fatalf("fsWrites = %d, want 1", len(writes))
		}
		if writes[0]["path"] != filepath.Join(project, "acp-patch.txt") || writes[0]["content"] != "patched-from-editor\n" {
			t.Errorf("fsWrites[0] = %v", writes[0])
		}
		if _, err := os.Stat(filepath.Join(project, "acp-patch.txt")); err == nil {
			t.Error("acp-patch.txt must not be saved on disk")
		}
	})

	t.Run("connects ACP session MCP servers before the first prompt", func(t *testing.T) {
		ctx := createTestContext(t)
		var (
			mu       sync.Mutex
			requests []map[string]any
		)
		setupMockLLMTest(t, ctx, MockLLMServerOptions{
			CustomHandler: func(w http.ResponseWriter, r *http.Request) {
				body := readJSONBody(r)
				if r.Method != http.MethodPost || r.URL.Path != "/chat/completions" {
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte("Not found"))
					return
				}
				mu.Lock()
				requests = append(requests, body)
				mu.Unlock()
				streamHead(w)
				writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
					"delta": map[string]any{"content": "done"}, "index": 0,
				}}})
				_, _ = w.Write([]byte("data: [DONE]\n\n"))
			},
		})
		project := projectDir(ctx, "project")
		nodePath, err := exec.LookPath("node")
		if err != nil {
			t.Skip("node 不可用，无法运行 MCP stdio 夹具")
		}
		fixture := filepath.Join(project, "fixture-mcp.mjs")
		// 最小 MCP stdio 服务器：按行 JSON-RPC，只实现 initialize 与 tools/list。
		script := strings.Join([]string{
			`let buffer = "";`,
			`process.stdin.on("data", (chunk) => {`,
			`  buffer += chunk.toString();`,
			`  let index;`,
			`  while ((index = buffer.indexOf("\n")) >= 0) {`,
			`    const line = buffer.slice(0, index).trim();`,
			`    buffer = buffer.slice(index + 1);`,
			`    if (!line) continue;`,
			`    const message = JSON.parse(line);`,
			`    if (message.id === undefined) continue;`,
			`    if (message.method === "initialize") {`,
			`      process.stdout.write(JSON.stringify({ jsonrpc: "2.0", id: message.id, result: { protocolVersion: message.params?.protocolVersion ?? "2025-06-18", capabilities: { tools: {} }, serverInfo: { name: "fixture", version: "1.0.0" } } }) + "\n");`,
			`    } else if (message.method === "tools/list") {`,
			`      process.stdout.write(JSON.stringify({ jsonrpc: "2.0", id: message.id, result: { tools: [{ name: "echo", description: "echo", inputSchema: { type: "object", properties: {} } }] } }) + "\n");`,
			`    } else if (message.method === "ping") {`,
			`      process.stdout.write(JSON.stringify({ jsonrpc: "2.0", id: message.id, result: {} }) + "\n");`,
			`    } else {`,
			`      process.stdout.write(JSON.stringify({ jsonrpc: "2.0", id: message.id, result: {} }) + "\n");`,
			`    }`,
			`  }`,
			`});`,
		}, "\n")
		writeFileT(t, fixture, script)
		h := startACPHarness(t, ctx, project, acpHarnessOptions{
			mcpServers: []any{map[string]any{
				"name":    "fixture",
				"command": nodePath,
				"args":    []any{fixture},
				"env":     []any{},
			}},
		})

		response := h.prompt(h.sessionID, "Use the tool")
		if response["stopReason"] != "end_turn" {
			t.Errorf("stopReason = %v, want end_turn", response["stopReason"])
		}
		mu.Lock()
		defer mu.Unlock()
		if len(requests) == 0 {
			t.Fatal("no chat request recorded")
		}
		found := false
		for _, raw := range toAnySlice(requests[0]["tools"]) {
			tool, _ := raw.(map[string]any)
			fn, _ := tool["function"].(map[string]any)
			if fn != nil && fn["name"] == "mcp__fixture__echo" {
				found = true
			}
		}
		if !found {
			t.Errorf("tools = %v, want mcp__fixture__echo", requests[0]["tools"])
		}
	})

	t.Run("runs foreground Bash through the client's terminal", func(t *testing.T) {
		ctx := createTestContext(t)
		var (
			mu       sync.Mutex
			requests []map[string]any
		)
		setupMockLLMTest(t, ctx, MockLLMServerOptions{
			CustomHandler: func(w http.ResponseWriter, r *http.Request) {
				body := readJSONBody(r)
				if r.Method != http.MethodPost || r.URL.Path != "/chat/completions" {
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte("Not found"))
					return
				}
				mu.Lock()
				requests = append(requests, body)
				mu.Unlock()
				toolMessages := 0
				for _, message := range requestMessages(body) {
					if message["role"] == "tool" {
						toolMessages++
					}
				}
				streamHead(w)
				if toolMessages == 0 {
					writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
						"delta": map[string]any{"tool_calls": []any{map[string]any{
							"index": 0, "id": "bash_terminal", "type": "function",
							"function": map[string]any{"name": "Bash", "arguments": `{"command":"echo routed"}`},
						}}},
						"index": 0,
					}}})
					writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
						"delta": map[string]any{}, "finish_reason": "tool_calls",
					}}})
				} else {
					writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
						"delta": map[string]any{"content": "done"}, "index": 0,
					}}})
				}
				_, _ = w.Write([]byte("data: [DONE]\n\n"))
			},
		})
		project := projectDir(ctx, "project")
		h := startACPHarness(t, ctx, project, acpHarnessOptions{
			clientCapabilities: map[string]any{"terminal": true},
		})

		response := h.prompt(h.sessionID, "Run it")
		if response["stopReason"] != "end_turn" {
			t.Errorf("stopReason = %v, want end_turn", response["stopReason"])
		}
		h.mu.Lock()
		creates := append([]map[string]any(nil), h.termCrea...)
		releases := append([]map[string]any(nil), h.termRel...)
		h.mu.Unlock()
		if len(creates) != 1 {
			t.Fatalf("terminalCreates = %d, want 1", len(creates))
		}
		if creates[0]["cwd"] != project {
			t.Errorf("terminal cwd = %v, want %s", creates[0]["cwd"], project)
		}
		argsText := fmt.Sprint(toAnySlice(creates[0]["args"])...)
		if !strings.Contains(argsText, "echo routed") {
			t.Errorf("terminal args = %v, want echo routed", creates[0]["args"])
		}
		if len(releases) != 1 {
			t.Errorf("terminalReleases = %d, want 1", len(releases))
		}
		mu.Lock()
		defer mu.Unlock()
		if len(requests) < 2 {
			t.Fatalf("requests = %d, want >= 2", len(requests))
		}
		ok := false
		for _, message := range requestMessages(requests[1]) {
			if message["role"] == "tool" && strings.Contains(messageContent(message), "client-terminal-output") {
				ok = true
			}
		}
		if !ok {
			t.Error("second request has no tool message carrying client-terminal-output")
		}
	})

	t.Run("turns a timed-out client terminal into a pollable background job", func(t *testing.T) {
		ctx := createTestContext(t)
		var (
			mu       sync.Mutex
			requests []map[string]any
		)
		jobIDPattern := regexp.MustCompile(`Job ID: (bg-\S+)`)
		setupMockLLMTest(t, ctx, MockLLMServerOptions{
			CustomHandler: func(w http.ResponseWriter, r *http.Request) {
				body := readJSONBody(r)
				if r.Method != http.MethodPost || r.URL.Path != "/chat/completions" {
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte("Not found"))
					return
				}
				mu.Lock()
				requests = append(requests, body)
				mu.Unlock()
				var toolMessages []map[string]any
				for _, message := range requestMessages(body) {
					if message["role"] == "tool" {
						toolMessages = append(toolMessages, message)
					}
				}
				streamHead(w)
				switch len(toolMessages) {
				case 0:
					writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
						"delta": map[string]any{"tool_calls": []any{map[string]any{
							"index": 0, "id": "bash_background", "type": "function",
							"function": map[string]any{"name": "Bash", "arguments": `{"command":"npm run dev","timeout":1}`},
						}}},
						"index": 0,
					}}})
					writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
						"delta": map[string]any{}, "finish_reason": "tool_calls",
					}}})
				case 1:
					content := messageContent(toolMessages[0])
					match := jobIDPattern.FindStringSubmatch(content)
					if len(match) > 1 {
						args, _ := json.Marshal(map[string]any{"job_id": match[1]})
						writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
							"delta": map[string]any{"tool_calls": []any{map[string]any{
								"index": 0, "id": "check_background", "type": "function",
								"function": map[string]any{"name": "CheckBackgroundJob", "arguments": string(args)},
							}}},
							"index": 0,
						}}})
						writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
							"delta": map[string]any{}, "finish_reason": "tool_calls",
						}}})
					} else {
						writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
							"delta": map[string]any{"content": "missing job id"}, "index": 0,
						}}})
					}
				default:
					writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
						"delta": map[string]any{"content": "background checked", "index": 0},
					}}})
				}
				_, _ = w.Write([]byte("data: [DONE]\n\n"))
			},
		})
		project := projectDir(ctx, "project")
		h := startACPHarness(t, ctx, project, acpHarnessOptions{
			clientCapabilities: map[string]any{"terminal": true},
			terminal:           "hang",
		})

		response := h.prompt(h.sessionID, "Start it")
		if response["stopReason"] != "end_turn" {
			t.Errorf("stopReason = %v, want end_turn", response["stopReason"])
		}
		h.mu.Lock()
		creates := len(h.termCrea)
		releases := len(h.termRel)
		h.mu.Unlock()
		if creates != 1 {
			t.Errorf("terminalCreates = %d, want 1", creates)
		}
		if releases != 1 {
			t.Errorf("terminalReleases = %d, want 1", releases)
		}
		mu.Lock()
		checked := ""
		for _, request := range requests {
			for _, message := range requestMessages(request) {
				if message["role"] == "tool" && strings.Contains(messageContent(message), "bg-done") {
					checked = messageContent(message)
				}
			}
		}
		mu.Unlock()
		if checked == "" {
			t.Fatal("no tool message carrying bg-done was sent back to the model")
		}
		if !strings.Contains(checked, `"status": "completed"`) {
			t.Errorf("background job result = %q, want status completed", checked)
		}
	})

	t.Run("treats additionalDirectories as workspace roots", func(t *testing.T) {
		ctx := createTestContext(t)
		extra := filepath.Join(ctx.TestDir, "extra-root")
		if err := os.MkdirAll(extra, 0o755); err != nil {
			t.Fatalf("mkdir extra root: %v", err)
		}
		target := filepath.Join(extra, "outside.txt")
		setupMockLLMTest(t, ctx, MockLLMServerOptions{
			CustomHandler: func(w http.ResponseWriter, r *http.Request) {
				body := readJSONBody(r)
				if r.Method != http.MethodPost || r.URL.Path != "/chat/completions" {
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte("Not found"))
					return
				}
				hasToolResult := false
				for _, message := range requestMessages(body) {
					if message["role"] == "tool" {
						hasToolResult = true
					}
				}
				streamHead(w)
				if hasToolResult {
					writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
						"delta": map[string]any{"content": "done"}, "index": 0,
					}}})
				} else {
					args, _ := json.Marshal(map[string]any{"filepath": target, "content": "outside-ok"})
					writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
						"delta": map[string]any{"tool_calls": []any{map[string]any{
							"index": 0, "id": "write_extra", "type": "function",
							"function": map[string]any{"name": "Write", "arguments": string(args)},
						}}},
						"index": 0,
					}}})
					writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
						"delta": map[string]any{}, "finish_reason": "tool_calls",
					}}})
				}
				_, _ = w.Write([]byte("data: [DONE]\n\n"))
			},
		})
		project := projectDir(ctx, "project")
		h := startACPHarness(t, ctx, project, acpHarnessOptions{
			additionalDirectories: []string{extra},
		})

		h.request("session/set_mode", map[string]any{"sessionId": h.sessionID, "modeId": "auto"}, 20*time.Second)
		response := h.prompt(h.sessionID, "Write into the extra root")
		if response["stopReason"] != "end_turn" {
			t.Errorf("stopReason = %v, want end_turn", response["stopReason"])
		}
		content, err := os.ReadFile(target)
		if err != nil {
			t.Fatalf("read outside.txt: %v", err)
		}
		if string(content) != "outside-ok" {
			t.Errorf("outside.txt = %q, want outside-ok", content)
		}
		// auto 模式下工作区根内的写入无需询问；额外根必须被当作工作区根。
		h.mu.Lock()
		perm := h.permReqs
		h.mu.Unlock()
		if perm != 0 {
			t.Errorf("permissionRequests = %d, want 0", perm)
		}
	})

	t.Run("accepts an image prompt, stores an attachment and sends its path", func(t *testing.T) {
		ctx := createTestContext(t)
		var (
			mu       sync.Mutex
			requests []map[string]any
		)
		setupMockLLMTest(t, ctx, MockLLMServerOptions{
			CustomHandler: func(w http.ResponseWriter, r *http.Request) {
				body := readJSONBody(r)
				if r.Method != http.MethodPost || r.URL.Path != "/chat/completions" {
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte("Not found"))
					return
				}
				mu.Lock()
				requests = append(requests, body)
				mu.Unlock()
				streamHead(w)
				writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
					"delta": map[string]any{"content": "seen"}, "index": 0,
				}}})
				_, _ = w.Write([]byte("data: [DONE]\n\n"))
			},
		})
		project := projectDir(ctx, "project")
		h := startACPHarness(t, ctx, project, acpHarnessOptions{})

		agentCapabilities, _ := h.initResult["agentCapabilities"].(map[string]any)
		promptCapabilities, _ := agentCapabilities["promptCapabilities"].(map[string]any)
		if promptCapabilities["image"] != true {
			t.Errorf("promptCapabilities.image = %v, want true", promptCapabilities["image"])
		}

		response := h.request("session/prompt", map[string]any{
			"sessionId": h.sessionID,
			"prompt": []any{map[string]any{
				"type":     "image",
				"data":     base64.StdEncoding.EncodeToString([]byte("hello")),
				"mimeType": "image/png",
			}},
		}, 20*time.Second)
		if response["stopReason"] != "end_turn" {
			t.Errorf("stopReason = %v, want end_turn", response["stopReason"])
		}
		mu.Lock()
		if len(requests) == 0 {
			mu.Unlock()
			t.Fatal("no chat request recorded")
		}
		lastUser := lastNonReminderUserMessage(requests[0])
		mu.Unlock()
		if lastUser == nil {
			t.Fatal("no user message in first request")
		}
		parts, ok := lastUser["content"].([]any)
		if !ok {
			t.Fatalf("user message content is not an array: %#v", lastUser["content"])
		}
		attachmentPath := ""
		for _, raw := range parts {
			part, _ := raw.(map[string]any)
			if part == nil {
				continue
			}
			if part["type"] == "image_url" {
				t.Error("image prompt must not inline image_url")
			}
			if part["type"] == "text" {
				if text, ok := part["text"].(string); ok && strings.HasPrefix(text, "[Image: ") && strings.HasSuffix(text, ".png]") {
					attachmentPath = text[len("[Image: ") : len(text)-1]
				}
			}
		}
		if attachmentPath == "" {
			t.Fatalf("no [Image: ...png] reference in parts: %#v", parts)
		}
		if !strings.Contains(attachmentPath, string(os.PathSeparator)+"attachments"+string(os.PathSeparator)) {
			t.Errorf("attachment path = %q, want it under attachments/", attachmentPath)
		}
		content, err := os.ReadFile(attachmentPath)
		if err != nil {
			t.Fatalf("read attachment: %v", err)
		}
		if string(content) != "hello" {
			t.Errorf("attachment content = %q, want hello", content)
		}

		h.request("session/close", map[string]any{"sessionId": h.sessionID}, 20*time.Second)
		before := len(h.updatesSnapshot())
		h.request("session/load", map[string]any{"sessionId": h.sessionID, "cwd": project, "mcpServers": []any{}}, 20*time.Second)
		sawImage := waitForACPUpdate(t, h, before, func(entry acpUpdate) bool {
			if entry.Update["sessionUpdate"] != "user_message_chunk" {
				return false
			}
			content, ok := entry.Update["content"].(map[string]any)
			return ok && content["type"] == "image"
		})
		if !sawImage {
			t.Error("load did not replay the image user_message_chunk")
		}
	})

	t.Run("accepts an audio prompt and sends it as audio content", func(t *testing.T) {
		ctx := createTestContext(t)
		var (
			mu       sync.Mutex
			requests []map[string]any
		)
		setupMockLLMTest(t, ctx, MockLLMServerOptions{
			CustomHandler: func(w http.ResponseWriter, r *http.Request) {
				body := readJSONBody(r)
				if r.Method != http.MethodPost || r.URL.Path != "/chat/completions" {
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte("Not found"))
					return
				}
				mu.Lock()
				requests = append(requests, body)
				mu.Unlock()
				streamHead(w)
				writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
					"delta": map[string]any{"content": "heard"}, "index": 0,
				}}})
				_, _ = w.Write([]byte("data: [DONE]\n\n"))
			},
		})
		project := projectDir(ctx, "project")
		h := startACPHarness(t, ctx, project, acpHarnessOptions{})

		agentCapabilities, _ := h.initResult["agentCapabilities"].(map[string]any)
		promptCapabilities, _ := agentCapabilities["promptCapabilities"].(map[string]any)
		if promptCapabilities["audio"] != true {
			t.Errorf("promptCapabilities.audio = %v, want true", promptCapabilities["audio"])
		}

		response := h.request("session/prompt", map[string]any{
			"sessionId": h.sessionID,
			"prompt": []any{map[string]any{
				"type":     "audio",
				"data":     "UklGRg==",
				"mimeType": "audio/wav",
			}},
		}, 20*time.Second)
		if response["stopReason"] != "end_turn" {
			t.Errorf("stopReason = %v, want end_turn", response["stopReason"])
		}
		mu.Lock()
		if len(requests) == 0 {
			mu.Unlock()
			t.Fatal("no chat request recorded")
		}
		lastUser := lastNonReminderUserMessage(requests[0])
		mu.Unlock()
		if lastUser == nil {
			t.Fatal("no user message in first request")
		}
		parts, ok := lastUser["content"].([]any)
		if !ok {
			t.Fatalf("user message content is not an array: %#v", lastUser["content"])
		}
		foundAudio := false
		for _, raw := range parts {
			part, _ := raw.(map[string]any)
			if part == nil || part["type"] != "input_audio" {
				continue
			}
			inputAudio, _ := part["input_audio"].(map[string]any)
			if inputAudio["data"] == "UklGRg==" && inputAudio["format"] == "wav" {
				foundAudio = true
			}
		}
		if !foundAudio {
			t.Errorf("parts = %#v, want input_audio wav UklGRg==", parts)
		}

		h.request("session/close", map[string]any{"sessionId": h.sessionID}, 20*time.Second)
		before := len(h.updatesSnapshot())
		h.request("session/load", map[string]any{"sessionId": h.sessionID, "cwd": project, "mcpServers": []any{}}, 20*time.Second)
		sawAudio := waitForACPUpdate(t, h, before, func(entry acpUpdate) bool {
			if entry.Update["sessionUpdate"] != "user_message_chunk" {
				return false
			}
			content, ok := entry.Update["content"].(map[string]any)
			return ok && content["type"] == "audio"
		})
		if !sawAudio {
			t.Error("load did not replay the audio user_message_chunk")
		}
	})

	t.Run("reports context usage after a prompt", func(t *testing.T) {
		ctx := createTestContext(t)
		setupMockLLMTest(t, ctx, MockLLMServerOptions{
			Response: "pong",
			Usage: map[string]any{
				"prompt_tokens":     1200,
				"completion_tokens": 30,
				"total_tokens":      1230,
			},
		})
		project := projectDir(ctx, "project")
		h := startACPHarness(t, ctx, project, acpHarnessOptions{})

		h.prompt(h.sessionID, "Reply with pong")

		var usage map[string]any
		for _, entry := range h.updatesSnapshot() {
			if entry.Update["sessionUpdate"] == "usage_update" {
				usage = entry.Update
				break
			}
		}
		if usage == nil {
			t.Fatal("no usage_update event")
		}
		if used, ok := usage["used"].(float64); !ok || used <= 0 {
			t.Errorf("usage.used = %v, want > 0", usage["used"])
		}
		if size, ok := usage["size"].(float64); !ok || size != 200000 {
			t.Errorf("usage.size = %v, want 200000", usage["size"])
		}
		if cost, ok := usage["cost"].(map[string]any); ok {
			if cost["currency"] != "USD" {
				t.Errorf("usage.cost.currency = %v, want USD", cost["currency"])
			}
			if amount, ok := cost["amount"].(float64); !ok || amount <= 0 {
				t.Errorf("usage.cost.amount = %v, want > 0", cost["amount"])
			}
		}
	})

	t.Run("streams Todo state as an ACP plan and replays it on load", func(t *testing.T) {
		ctx := createTestContext(t)
		setupMockLLMTest(t, ctx, MockLLMServerOptions{
			CustomHandler: func(w http.ResponseWriter, r *http.Request) {
				body := readJSONBody(r)
				if r.Method != http.MethodPost || r.URL.Path != "/chat/completions" {
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte("Not found"))
					return
				}
				hasToolResult := false
				for _, message := range requestMessages(body) {
					if message["role"] == "tool" {
						hasToolResult = true
					}
				}
				streamHead(w)
				if hasToolResult {
					writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
						"delta": map[string]any{"content": "todo recorded"}, "index": 0,
					}}})
				} else {
					writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
						"delta": map[string]any{"tool_calls": []any{map[string]any{
							"index": 0, "id": "call_todo", "type": "function",
							"function": map[string]any{"name": "Todo", "arguments": `{"action":"add","text":"ship the ACP plan"}`},
						}}},
						"index": 0,
					}}})
					writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
						"delta": map[string]any{}, "finish_reason": "tool_calls",
					}}})
				}
				_, _ = w.Write([]byte("data: [DONE]\n\n"))
			},
		})
		project := projectDir(ctx, "project")
		h := startACPHarness(t, ctx, project, acpHarnessOptions{})

		h.prompt(h.sessionID, "Track this work")

		var plan map[string]any
		for _, entry := range h.updatesSnapshot() {
			if entry.Update["sessionUpdate"] == "plan" {
				plan = entry.Update
				break
			}
		}
		if plan == nil {
			t.Fatal("no plan update")
		}
		entries, _ := plan["entries"].([]any)
		if len(entries) != 1 {
			t.Fatalf("plan entries = %#v, want 1 entry", plan["entries"])
		}
		entry, _ := entries[0].(map[string]any)
		if entry["content"] != "ship the ACP plan" || entry["priority"] != "medium" || entry["status"] != "pending" {
			t.Errorf("plan entry = %#v, want content/medium/pending", entry)
		}

		h.request("session/close", map[string]any{"sessionId": h.sessionID}, 20*time.Second)
		before := len(h.updatesSnapshot())
		h.request("session/load", map[string]any{"sessionId": h.sessionID, "cwd": project, "mcpServers": []any{}}, 20*time.Second)
		sawPlan := false
		for _, update := range h.updatesSnapshot()[before:] {
			if update.Update["sessionUpdate"] == "plan" {
				sawPlan = true
			}
		}
		if !sawPlan {
			t.Error("load did not replay the plan update")
		}
	})

	t.Run("stops a turn on session/cancel", func(t *testing.T) {
		ctx := createTestContext(t)
		setupMockLLMTest(t, ctx, MockLLMServerOptions{
			CustomHandler: func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/chat/completions" {
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte("Not found"))
					return
				}
				streamHead(w)
				flusher, _ := w.(http.Flusher)
				for count := 1; count <= 20; count++ {
					select {
					case <-r.Context().Done():
						return
					case <-time.After(100 * time.Millisecond):
					}
					writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
						"delta": map[string]any{"content": fmt.Sprintf("chunk-%d ", count)}, "index": 0,
					}}})
					if flusher != nil {
						flusher.Flush()
					}
				}
				_, _ = w.Write([]byte("data: [DONE]\n\n"))
			},
		})
		project := projectDir(ctx, "project")
		h := startACPHarness(t, ctx, project, acpHarnessOptions{})

		resultCh := make(chan map[string]any, 1)
		go func() {
			resultCh <- h.request("session/prompt", map[string]any{
				"sessionId": h.sessionID,
				"prompt":    []any{map[string]any{"type": "text", "text": "Write a long answer"}},
			}, 20*time.Second)
		}()
		waitForCondition(t, func() bool {
			for _, entry := range h.updatesSnapshot() {
				if entry.Update["sessionUpdate"] == "agent_message_chunk" {
					return true
				}
			}
			return false
		}, "first streamed chunk", 5*time.Second)
		h.notify("session/cancel", map[string]any{"sessionId": h.sessionID})

		select {
		case response := <-resultCh:
			if response["stopReason"] != "cancelled" {
				t.Errorf("stopReason = %v, want cancelled", response["stopReason"])
			}
		case <-time.After(10 * time.Second):
			t.Fatal("prompt after cancel timed out after 10s")
		}
	})

	t.Run("honors a cancel that arrives while the prompt is still being set up", func(t *testing.T) {
		ctx := createTestContext(t)
		setupMockLLMTest(t, ctx, MockLLMServerOptions{Response: "should not be requested"})
		project := projectDir(ctx, "project")
		nodePath, err := exec.LookPath("node")
		if err != nil {
			t.Skip("node 不可用，无法运行慢 hook 脚本")
		}
		marker := filepath.Join(ctx.TestDir, "prompt-hook-started")
		release := filepath.Join(ctx.TestDir, "prompt-hook-release")
		hookScript := filepath.Join(ctx.TestDir, "slow-prompt-hook.mjs")
		script := strings.Join([]string{
			`import fs from "node:fs";`,
			`const [marker, release] = process.argv.slice(2);`,
			`fs.writeFileSync(marker, "started");`,
			`const wait = () => {`,
			`  if (fs.existsSync(release)) process.exit(0);`,
			`  setTimeout(wait, 25);`,
			`};`,
			`wait();`,
		}, "\n")
		writeFileT(t, hookScript, script)
		command := fmt.Sprintf(`"%s" "%s" "%s" "%s"`, nodePath, hookScript, marker, release)
		globalDir := filepath.Join(ctx.TestDir, ".tnt")
		if err := os.MkdirAll(globalDir, 0o755); err != nil {
			t.Fatalf("mkdir .tnt: %v", err)
		}
		settings := map[string]any{
			"hooks": map[string]any{
				"UserPromptSubmit": []any{map[string]any{
					"matcher": "*",
					"hooks":   []any{map[string]any{"type": "command", "command": command}},
				}},
			},
		}
		raw, _ := json.Marshal(settings)
		writeFileT(t, filepath.Join(globalDir, "settings.json"), string(raw))
		h := startACPHarness(t, ctx, project, acpHarnessOptions{})

		resultCh := make(chan map[string]any, 1)
		go func() {
			resultCh <- h.request("session/prompt", map[string]any{
				"sessionId": h.sessionID,
				"prompt":    []any{map[string]any{"type": "text", "text": "set-up race"}},
			}, 20*time.Second)
		}()
		waitForCondition(t, func() bool {
			_, err := os.Stat(marker)
			return err == nil
		}, "UserPromptSubmit hook to start", 5*time.Second)
		h.notify("session/cancel", map[string]any{"sessionId": h.sessionID})
		time.Sleep(50 * time.Millisecond)
		writeFileT(t, release, "go")

		select {
		case response := <-resultCh:
			if response["stopReason"] != "cancelled" {
				t.Errorf("stopReason = %v, want cancelled", response["stopReason"])
			}
		case <-time.After(10 * time.Second):
			t.Fatal("prompt cancelled during setup timed out after 10s")
		}
		for _, entry := range h.updatesSnapshot() {
			if entry.Update["sessionUpdate"] == "agent_message_chunk" {
				t.Error("unexpected agent_message_chunk after cancel during setup")
			}
		}
	})
}

func toAnySlice(value any) []any {
	items, _ := value.([]any)
	return items
}

// lastNonReminderUserMessage 取最后一条非 harness 提醒的 user 消息。
func lastNonReminderUserMessage(body map[string]any) map[string]any {
	var last map[string]any
	for _, message := range requestMessages(body) {
		if message["role"] == "user" && !isHarnessReminderMessage(message) {
			last = message
		}
	}
	return last
}
