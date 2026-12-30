// Package e2e 是 tnt CLI 的端到端测试：起真实 CLI 进程、用 mock LLM 服务器驱动 headless/ACP/TUI 路径。
// 来源：extensions/cli/test-utils/cli-helpers.ts
package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

// cliBinaryPath 是 TestMain 构建出的 tnt 二进制，所有用例共用。
var cliBinaryPath string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "tnt-e2e-bin-")
	if err != nil {
		fmt.Fprintf(os.Stderr, "create temp dir: %v\n", err)
		os.Exit(1)
	}
	bin := filepath.Join(dir, "tnt")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err == nil {
		build := exec.Command("go", "build", "-o", bin, "./cmd/tnt")
		build.Dir = root
		if out, buildErr := build.CombinedOutput(); buildErr != nil {
			fmt.Fprintf(os.Stderr, "build CLI: %v\n%s", buildErr, out)
			os.RemoveAll(dir)
			os.Exit(1)
		}
		cliBinaryPath = bin
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// CLITestContext 对应 TS 的 CLITestContext：隔离的测试目录与生成的配置文件路径。
type CLITestContext struct {
	CLIPath     string
	TestDir     string
	ConfigPath  string
	SessionPath string
}

// CLIRunOptions 对应 TS 的 CLIRunOptions。
type CLIRunOptions struct {
	Args        []string
	Input       string
	Env         map[string]string
	Timeout     time.Duration
	ExpectError bool
}

// CLIRunResult 对应 TS 的 CLIRunResult。
type CLIRunResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
	TimedOut bool
	Err      error
}

// createTestContext 创建带隔离测试目录的上下文，测试结束自动清理。
// 来源：createTestContext —— 用 realpath 归一化 /var 与 /private/var 这类别名路径。
func createTestContext(t *testing.T) *CLITestContext {
	t.Helper()
	dir, err := os.MkdirTemp("", "tnt-test-")
	if err != nil {
		t.Fatalf("mkdtemp: %v", err)
	}
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return &CLITestContext{CLIPath: cliBinaryPath, TestDir: dir}
}

// stripFinalNewline 模拟 execa 的 stripFinalNewline：只去掉一个结尾换行。
func stripFinalNewline(text string) string {
	if strings.HasSuffix(text, "\r\n") {
		return text[:len(text)-2]
	}
	return strings.TrimSuffix(text, "\n")
}

// isHarnessReminderContent 判断内容是否只是一条 harness 提醒（如轮次时间提示）。
func isHarnessReminderContent(content any) bool {
	text, ok := content.(string)
	if !ok {
		return false
	}
	trimmed := strings.TrimSpace(text)
	return strings.HasPrefix(trimmed, "<system-reminder>") && strings.HasSuffix(trimmed, "</system-reminder>")
}

// isHarnessReminderMessage 判断消息是否是纯 harness 提醒的 user 消息。
func isHarnessReminderMessage(message map[string]any) bool {
	if message == nil || message["role"] != "user" {
		return false
	}
	return isHarnessReminderContent(message["content"])
}

// buildEnv 组装子进程环境：继承当前进程环境，再叠加 CLI 测试约定变量与用例覆盖值。
func buildEnv(dir string, args []string, extra map[string]string) []string {
	values := map[string]string{}
	for _, entry := range os.Environ() {
		if idx := strings.IndexByte(entry, '='); idx > 0 {
			values[entry[:idx]] = entry[idx+1:]
		}
	}
	globalDir := filepath.Join(dir, ".tnt")
	values["TNT_TEST"] = "true"
	values["HOME"] = dir
	values["TNT_GLOBAL_DIR"] = globalDir
	values["USERPROFILE"] = dir
	vol := filepath.VolumeName(dir)
	values["HOMEDRIVE"] = vol
	values["HOMEPATH"] = strings.TrimPrefix(dir, vol)
	for _, arg := range args {
		if arg == "-p" || arg == "--prompt" {
			values["FORCE_NO_TTY"] = "true"
			break
		}
	}
	for key, value := range extra {
		values[key] = value
	}
	out := make([]string, 0, len(values))
	for key, value := range values {
		out = append(out, key+"="+value)
	}
	sort.Strings(out)
	return out
}

// runCLIWithError 运行 CLI 并返回结果；超时以错误返回（对应 TS 的 throw）。
func runCLIWithError(ctx *CLITestContext, opts CLIRunOptions) (*CLIRunResult, error) {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	cmdCtx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, ctx.CLIPath, opts.Args...)
	cmd.Dir = ctx.TestDir
	cmd.Env = buildEnv(ctx.TestDir, opts.Args, opts.Env)
	if opts.Input != "" {
		cmd.Stdin = strings.NewReader(opts.Input)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	result := &CLIRunResult{
		Stdout: stripFinalNewline(stdout.String()),
		Stderr: stripFinalNewline(stderr.String()),
	}
	if cmdCtx.Err() == context.DeadlineExceeded {
		result.TimedOut = true
		result.ExitCode = -1
		return result, fmt.Errorf(
			"tnt %s timed out after %dms\n  stdout (%d chars): %s\n  stderr (%d chars): %s",
			strings.Join(opts.Args, " "), timeout.Milliseconds(),
			len(result.Stdout), sliceRunes(result.Stdout, 400),
			len(result.Stderr), sliceRunes(result.Stderr, 400),
		)
	}
	if err != nil {
		var exitErr *exec.ExitError
		if ok := asExitError(err, &exitErr); ok {
			result.ExitCode = exitErr.ExitCode()
		} else {
			result.Err = err
			if !opts.ExpectError {
				return result, err
			}
			result.ExitCode = 1
		}
	}
	return result, nil
}

func asExitError(err error, target **exec.ExitError) bool {
	if exitErr, ok := err.(*exec.ExitError); ok {
		*target = exitErr
		return true
	}
	return false
}

// sliceRunes 截断为最多 n 个字符（与 JS slice 的字符语义近似）。
func sliceRunes(text string, n int) string {
	runes := []rune(text)
	if len(runes) <= n {
		return text
	}
	return string(runes[:n])
}

// tailRunes 取末尾最多 n 个字符（对应 JS 的 slice(-n)）。
func tailRunes(text string, n int) string {
	runes := []rune(text)
	if len(runes) <= n {
		return text
	}
	return string(runes[len(runes)-n:])
}

// runCLI 运行 CLI；超时直接让当前测试失败。
func runCLI(t *testing.T, ctx *CLITestContext, opts CLIRunOptions) *CLIRunResult {
	t.Helper()
	result, err := runCLIWithError(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// createTestConfig 写入 test-config.yaml 并记到 context.ConfigPath。
func createTestConfig(t *testing.T, ctx *CLITestContext, config string) string {
	t.Helper()
	configPath := filepath.Join(ctx.TestDir, "test-config.yaml")
	if err := os.WriteFile(configPath, []byte(config), 0o644); err != nil {
		t.Fatalf("write test config: %v", err)
	}
	ctx.ConfigPath = configPath
	return configPath
}

// SessionTranscript 是 readSession 解析出的会话摘要。
type SessionTranscript struct {
	SessionID string
	History   []map[string]any
	Usage     map[string]any
}

// readSession 读取测试目录下最新的会话记录（v2 的 session.jsonl 或旧的 <id>.json）。
// 来源：cli-helpers.ts 的 readSession。
func readSession(ctx *CLITestContext) *SessionTranscript {
	sessionRoot := filepath.Join(ctx.TestDir, ".tnt", "sessions")
	entries, err := os.ReadDir(sessionRoot)
	if err != nil {
		return nil
	}
	type candidate struct {
		path string
		mod  time.Time
	}
	var candidates []candidate
	for _, entry := range entries {
		full := filepath.Join(sessionRoot, entry.Name())
		if entry.IsDir() {
			transcript := filepath.Join(full, "session.jsonl")
			if info, err := os.Stat(transcript); err == nil {
				candidates = append(candidates, candidate{transcript, info.ModTime()})
			}
		} else if strings.HasSuffix(entry.Name(), ".json") && entry.Name() != "sessions.json" {
			if info, err := os.Stat(full); err == nil {
				candidates = append(candidates, candidate{full, info.ModTime()})
			}
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].mod.After(candidates[j].mod) })
	newest := candidates[0]
	content, err := os.ReadFile(newest.path)
	if err != nil {
		return nil
	}
	if !strings.HasSuffix(newest.path, ".jsonl") {
		var legacy SessionTranscript
		if err := json.Unmarshal(content, &legacy); err != nil {
			return nil
		}
		return &legacy
	}
	session := &SessionTranscript{History: []map[string]any{}}
	byID := map[string]int{}
	for _, line := range strings.Split(string(content), "\n") {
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
			messageID, _ := record["messageId"].(string)
			byID[messageID] = len(session.History)
			item, _ := record["item"].(map[string]any)
			session.History = append(session.History, item)
		case "message-patch":
			messageID, _ := record["messageId"].(string)
			if index, ok := byID[messageID]; ok {
				item, _ := record["item"].(map[string]any)
				session.History[index] = item
			}
		case "snapshot", "compaction":
			session.History = toMapSlice(record["history"])
			byID = map[string]int{}
			for index, item := range session.History {
				if id, ok := item["messageId"].(string); ok && id != "" {
					byID[id] = index
				}
			}
		case "session-info":
			if usage, ok := record["usage"].(map[string]any); ok {
				session.Usage = usage
			}
		}
	}
	if session.SessionID == "" {
		return nil
	}
	return session
}

func toMapSlice(value any) []map[string]any {
	items, ok := value.([]any)
	if !ok {
		return []map[string]any{}
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// requestMessages 取出一次请求体里的 messages 列表。
func requestMessages(body map[string]any) []map[string]any {
	return toMapSlice(body["messages"])
}

// messageContent 把消息 content 转成字符串（数组形式则拼出 JSON 文本）。
func messageContent(message map[string]any) string {
	switch content := message["content"].(type) {
	case string:
		return content
	case nil:
		return ""
	default:
		raw, _ := json.Marshal(content)
		return string(raw)
	}
}

// parseEventsStrict 解析 stream-json 的每行事件；任一行不是 JSON 即失败。
func parseEventsStrict(t *testing.T, stdout string) []map[string]any {
	t.Helper()
	var events []map[string]any
	for _, line := range strings.Split(stdout, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var event map[string]any
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("invalid event line %q: %v", line, err)
		}
		events = append(events, event)
	}
	return events
}

// eventsOf 宽松解析 stdout 中所有以 { 开头的行（对应 TS 里 filter+try/catch 的版本）。
func eventsOf(stdout string) []map[string]any {
	var events []map[string]any
	for _, line := range strings.Split(stdout, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "{") {
			continue
		}
		var event map[string]any
		if err := json.Unmarshal([]byte(trimmed), &event); err != nil {
			continue
		}
		events = append(events, event)
	}
	return events
}

// hasEvent 判断是否存在某类事件且 reason/subtype 等字段匹配。
func hasEvent(events []map[string]any, typ string, fields ...any) bool {
	for _, event := range events {
		if event["type"] != typ {
			continue
		}
		matched := true
		for i := 0; i+1 < len(fields); i += 2 {
			if event[fields[i].(string)] != fields[i+1] {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

// turnEndReason 返回 turn-end 事件的 reason，没有则返回空串。
func turnEndReason(stdout string) string {
	for _, event := range eventsOf(stdout) {
		if event["type"] == "turn-end" {
			if reason, ok := event["reason"].(string); ok {
				return reason
			}
		}
	}
	return ""
}

// findUserMessage 找第一条（或内容包含 needle 的）user 消息。
func findUserMessage(body map[string]any, needles ...string) map[string]any {
	for _, message := range requestMessages(body) {
		if message["role"] != "user" {
			continue
		}
		if len(needles) == 0 {
			return message
		}
		content := messageContent(message)
		for _, needle := range needles {
			if strings.Contains(content, needle) {
				return message
			}
		}
	}
	return nil
}
