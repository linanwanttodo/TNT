// E2E：headless 模式的 --resume 行为。本文件同时提供 package e2e 内共用的最小夹具（隔离测试
// 目录、CLI 运行器、mock LLM 服务、会话读取），对应 TS 的 test-utils/cli-helpers 与
// mock-llm-server（由 batch 18 移植）。
//
// 来源：extensions/cli/e2e/resume-flag.test.ts
package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/utils"
)

type hostCLIResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

type hostTestContext struct {
	cliPath    string
	testDir    string
	configPath string
}

var (
	hostBinaryOnce sync.Once
	hostBinaryPath string
	hostBinaryErr  error
)

func hostFindModuleRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("go.mod not found above working directory")
		}
		dir = parent
	}
}

// hostCLIPath 构建一次 tnt 可执行文件（对应 TS 需要先 `npm run build` 得到的 dist/tnt.js）。
func hostCLIPath() (string, error) {
	hostBinaryOnce.Do(func() {
		root, err := hostFindModuleRoot()
		if err != nil {
			hostBinaryErr = err
			return
		}
		dir, err := os.MkdirTemp("", "tnt-e2e-cli-")
		if err != nil {
			hostBinaryErr = err
			return
		}
		out := filepath.Join(dir, "tnt")
		if runtime.GOOS == "windows" {
			out += ".exe"
		}
		cmd := exec.Command("go", "build", "-o", out, "./cmd/tnt")
		cmd.Dir = root
		if output, err := cmd.CombinedOutput(); err != nil {
			hostBinaryErr = fmt.Errorf("go build ./cmd/tnt: %v\n%s", err, output)
			return
		}
		hostBinaryPath = out
	})
	return hostBinaryPath, hostBinaryErr
}

func hostCreateContext(t *testing.T) *hostTestContext {
	t.Helper()
	cliPath, err := hostCLIPath()
	if err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp("", "tnt-test-")
	if err != nil {
		t.Fatal(err)
	}
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	return &hostTestContext{cliPath: cliPath, testDir: dir}
}

func (c *hostTestContext) cleanup() {
	_ = os.RemoveAll(c.testDir)
}

func (c *hostTestContext) globalDir() string {
	return filepath.Join(c.testDir, ".tnt")
}

// run 在隔离目录里跑 CLI；env 覆盖默认隔离变量。
func (c *hostTestContext) run(args []string, env map[string]string, timeout time.Duration) hostCLIResult {
	headless := false
	for _, arg := range args {
		if arg == "-p" || arg == "--prompt" {
			headless = true
		}
	}
	cmdCtx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return c.runCommand(exec.CommandContext(cmdCtx, c.cliPath, args...), headless, env)
}

func (c *hostTestContext) runCommand(cmd *exec.Cmd, headless bool, env map[string]string) hostCLIResult {
	cmd.Dir = c.testDir
	cmdEnv := append(os.Environ(),
		"TNT_TEST=true",
		"HOME="+c.testDir,
		"TNT_GLOBAL_DIR="+c.globalDir(),
		"USERPROFILE="+c.testDir,
	)
	if headless {
		cmdEnv = append(cmdEnv, "FORCE_NO_TTY=true")
	}
	for key, value := range env {
		cmdEnv = append(cmdEnv, key+"="+value)
	}
	cmd.Env = cmdEnv
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	result := hostCLIResult{Stdout: stdout.String(), Stderr: stderr.String()}
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			result.ExitCode = exitErr.ExitCode()
		} else {
			result.ExitCode = 1
		}
	}
	return result
}

// hostMockRequest 是 mock LLM 服务收到的一次请求。
type hostMockRequest struct {
	Method    string
	URL       string
	Body      any
	Timestamp time.Time
}

// hostMockLLM 是记录请求的 mock chat-completions 服务。
type hostMockLLM struct {
	URL      string
	mu       sync.Mutex
	requests []hostMockRequest
	respond  func(prompt string) string
	server   *http.Server
	listener net.Listener
}

func (m *hostMockLLM) requestsSnapshot() []hostMockRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]hostMockRequest{}, m.requests...)
}

func (m *hostMockLLM) close() {
	if m.server != nil {
		_ = m.server.Close()
	}
}

func hostIsHarnessReminderMessage(message map[string]any) bool {
	if message["role"] != "user" {
		return false
	}
	content, ok := message["content"].(string)
	if !ok {
		return false
	}
	trimmed := strings.TrimSpace(content)
	return strings.HasPrefix(trimmed, "<system-reminder>") && strings.HasSuffix(trimmed, "</system-reminder>")
}

func hostCreateMockLLM(response func(prompt string) string) (*hostMockLLM, error) {
	mock := &hostMockLLM{respond: response}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(res http.ResponseWriter, req *http.Request) {
		res.Header().Set("Access-Control-Allow-Origin", "*")
		res.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		res.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		if req.Method == http.MethodOptions {
			res.WriteHeader(http.StatusOK)
			return
		}
		body, _ := io.ReadAll(req.Body)
		var parsed any
		if len(body) > 0 {
			if err := json.Unmarshal(body, &parsed); err != nil {
				parsed = string(body)
			}
		}
		mock.mu.Lock()
		mock.requests = append(mock.requests, hostMockRequest{
			Method: req.Method, URL: req.URL.Path, Body: parsed, Timestamp: time.Now(),
		})
		mock.mu.Unlock()

		if req.Method != http.MethodPost || req.URL.Path != "/chat/completions" {
			res.Header().Set("Content-Type", "application/json")
			res.WriteHeader(http.StatusNotFound)
			_, _ = res.Write([]byte(`{"error":"Not found"}`))
			return
		}
		prompt := ""
		if object, ok := parsed.(map[string]any); ok {
			if messages, ok := object["messages"].([]any); ok {
				for _, raw := range messages {
					message, ok := raw.(map[string]any)
					if !ok || message["role"] != "user" || hostIsHarnessReminderMessage(message) {
						continue
					}
					if text, ok := message["content"].(string); ok {
						prompt = text
					}
				}
			}
		}
		responseText := mock.respond(prompt)

		res.Header().Set("Content-Type", "text/event-stream")
		res.Header().Set("Cache-Control", "no-cache")
		res.Header().Set("Connection", "keep-alive")
		res.Header().Set("Access-Control-Allow-Origin", "*")
		res.WriteHeader(http.StatusOK)
		for index, word := range strings.Split(responseText, " ") {
			content := word
			if index > 0 {
				content = " " + word
			}
			encoded, _ := json.Marshal(content)
			escaped := string(encoded)[1 : len(encoded)-1]
			fmt.Fprintf(res, "data: {\"choices\":[{\"delta\":{\"content\":\"%s\"},\"index\":0}]}\n\n", escaped)
		}
		_, _ = res.Write([]byte("data: [DONE]\n\n"))
		if flusher, ok := res.(http.Flusher); ok {
			flusher.Flush()
		}
	})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	mock.listener = listener
	mock.URL = "http://" + listener.Addr().String()
	mock.server = &http.Server{Handler: mux}
	go func() { _ = mock.server.Serve(listener) }()
	return mock, nil
}

// hostSetupMockLLM 启动 mock 服务、写测试配置并放 onboarding 标记（对应 setupMockLLMTest）。
func hostSetupMockLLM(t *testing.T, context *hostTestContext, response func(prompt string) string) *hostMockLLM {
	t.Helper()
	mock, err := hostCreateMockLLM(response)
	if err != nil {
		t.Fatal(err)
	}
	config := "name: Test Assistant\nversion: 1.0.0\nschema: v1\nmodels:\n" +
		"  - name: test-gpt-4\n" +
		"    model: gpt-4\n" +
		"    provider: openai\n" +
		"    contextLength: 200000\n" +
		"    apiKey: test-key\n" +
		"    apiBase: " + mock.URL + "\n" +
		"    roles:\n" +
		"      - chat\n"
	configPath := filepath.Join(context.testDir, "test-config.yaml")
	if err := os.WriteFile(configPath, []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	context.configPath = configPath
	flagPath := filepath.Join(context.testDir, ".tnt", ".onboarding_complete")
	if err := os.MkdirAll(filepath.Dir(flagPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(flagPath, []byte(time.Now().UTC().Format(time.RFC3339Nano)), 0o644); err != nil {
		t.Fatal(err)
	}
	return mock
}

// hostSession 是从 v2 存储（session.jsonl）读回来的会话。
type hostSession struct {
	SessionID string
	History   []map[string]any
}

func (c *hostTestContext) sessionCount() int {
	root := filepath.Join(c.globalDir(), "sessions")
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0
	}
	count := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, entry.Name(), "session.jsonl")); err == nil {
			count++
		}
	}
	return count
}

// readSession 读取最新的 session.jsonl（或旧式单文件 json）并复原历史。
func (c *hostTestContext) readSession() *hostSession {
	root := filepath.Join(c.globalDir(), "sessions")
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	newestPath := ""
	var newestTime time.Time
	for _, entry := range entries {
		var candidate string
		if entry.IsDir() {
			candidate = filepath.Join(root, entry.Name(), "session.jsonl")
		} else if strings.HasSuffix(entry.Name(), ".json") && entry.Name() != "sessions.json" {
			candidate = filepath.Join(root, entry.Name())
		}
		if candidate == "" {
			continue
		}
		info, err := os.Stat(candidate)
		if err != nil {
			continue
		}
		if newestPath == "" || info.ModTime().After(newestTime) {
			newestPath = candidate
			newestTime = info.ModTime()
		}
	}
	if newestPath == "" {
		return nil
	}
	data, err := os.ReadFile(newestPath)
	if err != nil {
		return nil
	}
	if !strings.HasSuffix(newestPath, ".jsonl") {
		var session hostSession
		if err := json.Unmarshal(data, &session); err != nil {
			return nil
		}
		return &session
	}
	session := &hostSession{History: []map[string]any{}}
	byID := map[string]int{}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			continue
		}
		switch record["type"] {
		case "session":
			if id, ok := record["sessionId"].(string); ok {
				session.SessionID = id
			}
		case "message":
			item, _ := record["item"].(map[string]any)
			id, _ := record["messageId"].(string)
			byID[id] = len(session.History)
			session.History = append(session.History, item)
		case "message-patch":
			id, _ := record["messageId"].(string)
			if index, ok := byID[id]; ok {
				item, _ := record["item"].(map[string]any)
				session.History[index] = item
			}
		case "snapshot", "compaction":
			history, _ := record["history"].([]any)
			rebuilt := make([]map[string]any, 0, len(history))
			byID = map[string]int{}
			for index, raw := range history {
				item, _ := raw.(map[string]any)
				rebuilt = append(rebuilt, item)
				if id, ok := item["messageId"].(string); ok {
					byID[id] = index
				}
			}
			session.History = rebuilt
		}
	}
	if session.SessionID == "" {
		return nil
	}
	return session
}

func messageText(item map[string]any) string {
	message, ok := item["message"].(map[string]any)
	if !ok {
		return ""
	}
	return contentText(message["content"])
}

func contentText(content any) string {
	switch value := content.(type) {
	case string:
		return value
	case []any:
		var parts strings.Builder
		for _, raw := range value {
			part, ok := raw.(map[string]any)
			if ok {
				if text, ok := part["text"].(string); ok {
					parts.WriteString(text)
				}
			}
		}
		return parts.String()
	}
	return ""
}

func TestE2EResumeFlag(t *testing.T) {
	t.Run("should resume from previous session when using --resume flag", func(t *testing.T) {
		context := hostCreateContext(t)
		defer context.cleanup()
		mock := hostSetupMockLLM(t, context, func(string) string { return "Hello! Nice to meet you." })
		defer mock.close()

		firstResult := context.run([]string{"-p", "--config", context.configPath, "hello"}, map[string]string{
			// 固定会话 id，让两次 CLI 调用落在同一个会话里。
			"TNT_TEST_SESSION_ID": "test-session-123",
			"TNT_GLOBAL_DIR":      context.globalDir(),
		}, 15*time.Second)
		if firstResult.ExitCode != 0 {
			t.Fatalf("exit code = %d, stderr=%s", firstResult.ExitCode, firstResult.Stderr)
		}
		if !strings.Contains(firstResult.Stdout, "Hello! Nice to meet you.") {
			t.Errorf("stdout = %q", firstResult.Stdout)
		}
		if got := context.sessionCount(); got != 1 {
			t.Errorf("session count = %d, want 1", got)
		}
		sessionData := context.readSession()
		if sessionData == nil {
			t.Fatal("session not found")
		}
		if sessionData.SessionID != "test-session-123" {
			t.Errorf("sessionId = %q", sessionData.SessionID)
		}
		if len(sessionData.History) == 0 {
			t.Fatal("history is empty")
		}
		var userText, assistantText string
		for _, item := range sessionData.History {
			message, _ := item["message"].(map[string]any)
			if message == nil {
				continue
			}
			if message["role"] == "user" && userText == "" {
				userText, _ = utils.SplitServedPrompt(contentText(message["content"]))
			}
			if message["role"] == "assistant" && assistantText == "" {
				assistantText = contentText(message["content"])
			}
		}
		if userText != "hello" {
			t.Errorf("user text = %q, want hello", userText)
		}
		if assistantText != "Hello! Nice to meet you." {
			t.Errorf("assistant content = %q", assistantText)
		}

		resumeResult := context.run([]string{"-p", "--resume", "--config", context.configPath}, map[string]string{
			"TNT_TEST_SESSION_ID": "test-session-123",
			"TNT_GLOBAL_DIR":      context.globalDir(),
		}, 15*time.Second)
		if resumeResult.ExitCode != 0 {
			t.Errorf("resume exit code = %d, stderr=%s", resumeResult.ExitCode, resumeResult.Stderr)
		}
	})

	t.Run("should handle --resume when no previous session exists", func(t *testing.T) {
		context := hostCreateContext(t)
		defer context.cleanup()
		_ = hostSetupMockLLM(t, context, func(string) string { return "Hello!" })

		result := context.run([]string{"-p", "--resume", "--config", context.configPath}, map[string]string{
			"TNT_TEST_SESSION_ID": "no-session-456",
			"TNT_GLOBAL_DIR":      context.globalDir(),
		}, 15*time.Second)
		if result.ExitCode != 0 {
			t.Errorf("exit code = %d, want 0, stderr=%s", result.ExitCode, result.Stderr)
		}
	})

	t.Run("should resume and allow new messages to be added", func(t *testing.T) {
		context := hostCreateContext(t)
		defer context.cleanup()
		responseCount := 0
		firstMock := hostSetupMockLLM(t, context, func(string) string { return "" })
		firstMock.close()
		time.Sleep(100 * time.Millisecond)
		mock := hostSetupMockLLM(t, context, func(string) string {
			responseCount++
			if responseCount == 1 {
				return "First response"
			}
			return "Second response"
		})
		defer mock.close()

		sessionID := "test-session-789"
		firstResult := context.run([]string{"-p", "--config", context.configPath, "first message"}, map[string]string{
			"TNT_TEST_SESSION_ID": sessionID,
			"TNT_GLOBAL_DIR":      context.globalDir(),
		}, 15*time.Second)
		if firstResult.ExitCode != 0 {
			t.Fatalf("first exit code = %d, stderr=%s", firstResult.ExitCode, firstResult.Stderr)
		}
		if !strings.Contains(firstResult.Stdout, "First response") {
			t.Errorf("first stdout = %q", firstResult.Stdout)
		}
		if got := context.sessionCount(); got != 1 {
			t.Errorf("session count = %d, want 1", got)
		}
		saved := context.readSession()
		if saved == nil {
			t.Fatal("session not saved")
		}
		// 可见对话是 user + assistant；隐藏的 harness 提醒夹在两者之间的追加历史里。
		visible, hidden := 0, 0
		for _, item := range saved.History {
			if hiddenFlag, _ := item["hidden"].(bool); hiddenFlag {
				hidden++
			} else {
				visible++
			}
		}
		if visible != 2 || hidden != 1 {
			t.Errorf("visible = %d hidden = %d, want 2 and 1", visible, hidden)
		}

		resumeResult := context.run([]string{"--resume", "-p", "--config", context.configPath, "second message"}, map[string]string{
			"TNT_TEST_SESSION_ID": sessionID,
			"TNT_GLOBAL_DIR":      context.globalDir(),
		}, 15*time.Second)
		if resumeResult.ExitCode != 0 {
			t.Fatalf("resume exit code = %d, stderr=%s", resumeResult.ExitCode, resumeResult.Stderr)
		}
		if !strings.Contains(resumeResult.Stdout, "Second response") {
			t.Errorf("resume stdout = %q", resumeResult.Stdout)
		}
		// 新会话运行（prompt + title）与 resume 运行（prompt）。
		if got := len(mock.requestsSnapshot()); got != 3 {
			t.Errorf("mock requests = %d, want 3", got)
		}
		if got := context.sessionCount(); got != 1 {
			t.Errorf("session count = %d, want 1", got)
		}
		sessionData := context.readSession()
		userTexts := []string{}
		assistantTexts := []string{}
		for _, item := range sessionData.History {
			hiddenFlag, _ := item["hidden"].(bool)
			message, _ := item["message"].(map[string]any)
			if message == nil {
				continue
			}
			if !hiddenFlag && message["role"] == "user" {
				text, _ := utils.SplitServedPrompt(contentText(message["content"]))
				userTexts = append(userTexts, text)
			}
			if message["role"] == "assistant" {
				assistantTexts = append(assistantTexts, contentText(message["content"]))
			}
		}
		if len(userTexts) != 2 || len(assistantTexts) != 2 {
			t.Fatalf("user = %v assistant = %v", userTexts, assistantTexts)
		}
		if userTexts[0] != "first message" || userTexts[1] != "second message" {
			t.Errorf("user texts = %v", userTexts)
		}
		if assistantTexts[0] != "First response" || assistantTexts[1] != "Second response" {
			t.Errorf("assistant texts = %v", assistantTexts)
		}
	})
}
