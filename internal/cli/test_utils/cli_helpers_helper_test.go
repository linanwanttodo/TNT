// 端到端 CLI 测试辅助：隔离目录、跑一次 CLI、读写会话文件。
//
// 来源：extensions/cli/test-utils/cli-helpers.ts
package test_utils

import (
	"bytes"
	stdctx "context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// CLITestContext 是一次 CLI 测试的隔离环境。
type CLITestContext struct {
	CLIPath     string
	TestDir     string
	ConfigPath  string
	SessionPath string
}

// CLIRunOptions 是一次 CLI 运行的参数。
type CLIRunOptions struct {
	Args        []string
	Input       string
	Env         map[string]string
	Timeout     int // 毫秒
	ExpectError bool
}

// CLIRunResult 是一次 CLI 运行的输出。
type CLIRunResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
	Error    error
}

// IsHarnessReminderContent 判断一条线消息是否只带 harness 提醒（如时间/运行时长说明）。
// 真实用户提示也可能以提醒开头，但后面还带着用户的话（与结构化内容）。
func IsHarnessReminderContent(content any) bool {
	text, ok := content.(string)
	if !ok {
		return false
	}
	trimmed := strings.TrimSpace(text)
	return strings.HasPrefix(trimmed, "<system-reminder>") &&
		strings.HasSuffix(trimmed, "</system-reminder>")
}

// IsHarnessReminderMessage 判断线消息是否是一条纯 harness 提醒的 user 消息。
func IsHarnessReminderMessage(message map[string]any) bool {
	if message == nil {
		return false
	}
	role, _ := message["role"].(string)
	return role == "user" && IsHarnessReminderContent(message["content"])
}

// CreateTestContext 创建隔离的测试目录，并确认 CLI 二进制存在。
func CreateTestContext() (*CLITestContext, error) {
	// Go 侧对应 TS 的 dist/tnt.js 包装脚本：make build 产出的 bin/tnt。
	cliPath, err := filepath.Abs(filepath.Join("bin", "tnt"))
	if err != nil {
		return nil, err
	}
	tempDir, err := os.MkdirTemp("", "tnt-test-")
	if err != nil {
		return nil, err
	}
	// macOS 会把 /var 报成 /private/var；CLI 使用前会解析 cwd，
	// 用规范化形式建目录可保证每个 e2e 路径比较针对文件而不是平台的拼法。
	if resolved, err := filepath.EvalSymlinks(tempDir); err == nil {
		tempDir = resolved
	}
	if _, err := os.Stat(cliPath); err != nil {
		return nil, fmt.Errorf("CLI wrapper not found at %s. Please run 'make build' first.", cliPath)
	}
	return &CLITestContext{CLIPath: cliPath, TestDir: tempDir}, nil
}

// CleanupTestContext 删除测试目录，忽略清理错误。
func CleanupTestContext(context *CLITestContext) {
	if context == nil {
		return
	}
	_ = os.RemoveAll(context.TestDir)
}

// stripFinalNewline 去掉末尾一个换行，与 execa 的 stripFinalNewline 一致。
func stripFinalNewline(text string) string {
	if strings.HasSuffix(text, "\r\n") {
		return text[:len(text)-2]
	}
	if strings.HasSuffix(text, "\n") {
		return text[:len(text)-1]
	}
	return text
}

// processEnv 把覆盖项合并进当前进程环境。
func processEnv(overrides map[string]string) []string {
	env := os.Environ()
	for key, value := range overrides {
		env = append(env, key+"="+value)
	}
	return env
}

// RunCLI 按选项跑一次 CLI。
func RunCLI(context *CLITestContext, options CLIRunOptions) (CLIRunResult, error) {
	args := options.Args
	if args == nil {
		args = []string{}
	}
	timeout := options.Timeout
	if timeout == 0 {
		// 20s 而非 10s：这些套件要 spawn CLI，单跑最慢测得约 8.2s，旧预算只在并行时超时，
		// 于是被杀的进程表现为空输出。
		timeout = 20000
	}
	isHeadlessTest := false
	for _, arg := range args {
		if arg == "-p" || arg == "--prompt" {
			isHeadlessTest = true
			break
		}
	}

	globalDir := filepath.Join(context.TestDir, ".tnt")
	env := map[string]string{
		"TNT_TEST":       "true",
		"HOME":           context.TestDir,
		"TNT_GLOBAL_DIR": globalDir,
		"USERPROFILE":    context.TestDir,
	}
	volume := filepath.VolumeName(context.TestDir)
	if volume == "" {
		volume = "/"
	}
	env["HOMEDRIVE"] = volume
	if rel, err := filepath.Rel(volume, context.TestDir); err == nil {
		env["HOMEPATH"] = rel
	}
	if isHeadlessTest {
		env["FORCE_NO_TTY"] = "true"
	}
	for key, value := range options.Env {
		env[key] = value
	}

	ctx, cancel := stdctx.WithTimeout(stdctx.Background(), time.Duration(timeout)*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, context.CLIPath, args...)
	cmd.Dir = context.TestDir
	cmd.Env = processEnv(env)
	cmd.Stdin = strings.NewReader(options.Input)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	result := CLIRunResult{
		Stdout: stripFinalNewline(stdout.String()),
		Stderr: stripFinalNewline(stderr.String()),
	}
	if ctx.Err() == stdctx.DeadlineExceeded {
		// 超时被杀：TS 里 execa 把 timedOut 标在 resolved 结果上，旧实现当成空成功输出。
		return result, fmt.Errorf(
			"tnt %s timed out after %dms\n  stdout (%d chars): %s\n  stderr (%d chars): %s",
			strings.Join(args, " "), timeout,
			len(result.Stdout), firstChars(result.Stdout, 400),
			len(result.Stderr), firstChars(result.Stderr, 400),
		)
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			result.ExitCode = exitErr.ExitCode()
		} else {
			result.ExitCode = 1
		}
		if !options.ExpectError {
			return result, err
		}
		result.Error = err
		return result, nil
	}
	result.ExitCode = 0
	return result, nil
}

func firstChars(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

// CreateTestConfig 写一份测试配置（对象序列化为 JSON，字符串原样写入）。
func CreateTestConfig(context *CLITestContext, config any) (string, error) {
	configPath := filepath.Join(context.TestDir, "test-config.yaml")
	var content string
	if text, ok := config.(string); ok {
		content = text
	} else {
		encoded, err := json.MarshalIndent(config, "", "  ")
		if err != nil {
			return "", err
		}
		content = string(encoded)
	}
	if err := os.WriteFile(configPath, []byte(content), 0o644); err != nil {
		return "", err
	}
	context.ConfigPath = configPath
	return configPath, nil
}

// CreateTestRule 写一份测试规则文件。
func CreateTestRule(context *CLITestContext, ruleName string, content string) (string, error) {
	rulePath := filepath.Join(context.TestDir, ruleName+".md")
	if err := os.WriteFile(rulePath, []byte(content), 0o644); err != nil {
		return "", err
	}
	return rulePath, nil
}

// ReadSession 读取最新的会话文件；没有则返回 nil。
func ReadSession(context *CLITestContext) any {
	sessionRoot := filepath.Join(context.TestDir, ".tnt", "sessions")
	entries, err := os.ReadDir(sessionRoot)
	if err != nil {
		return nil
	}
	type candidate struct {
		path  string
		mtime time.Time
	}
	candidates := []candidate{}
	for _, entry := range entries {
		if entry.IsDir() {
			transcript := filepath.Join(sessionRoot, entry.Name(), "session.jsonl")
			if info, err := os.Stat(transcript); err == nil {
				candidates = append(candidates, candidate{path: transcript, mtime: info.ModTime()})
			}
		} else if strings.HasSuffix(entry.Name(), ".json") && entry.Name() != "sessions.json" {
			legacy := filepath.Join(sessionRoot, entry.Name())
			if info, err := os.Stat(legacy); err == nil {
				candidates = append(candidates, candidate{path: legacy, mtime: info.ModTime()})
			}
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	newest := candidates[0]
	for _, c := range candidates[1:] {
		if c.mtime.After(newest.mtime) {
			newest = c
		}
	}
	raw, err := os.ReadFile(newest.path)
	if err != nil {
		return nil
	}
	content := string(raw)
	if !strings.HasSuffix(newest.path, ".jsonl") {
		var parsed any
		if err := json.Unmarshal(raw, &parsed); err != nil {
			return nil
		}
		return parsed
	}

	session := map[string]any{"sessionId": "", "history": []any{}}
	byID := map[string]int{}
	for _, line := range strings.Split(content, "\n") {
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
				session["sessionId"] = id
			}
		case "message":
			history, _ := session["history"].([]any)
			if id, ok := record["messageId"].(string); ok {
				byID[id] = len(history)
			}
			session["history"] = append(history, record["item"])
		case "message-patch":
			if id, ok := record["messageId"].(string); ok {
				if index, ok := byID[id]; ok {
					history := session["history"].([]any)
					history[index] = record["item"]
				}
			}
		case "snapshot", "compaction":
			history, _ := record["history"].([]any)
			if history == nil {
				history = []any{}
			}
			session["history"] = history
			byID = map[string]int{}
			for index, item := range history {
				if entry, ok := item.(map[string]any); ok {
					if id, ok := entry["messageId"].(string); ok && id != "" {
						byID[id] = index
					}
				}
			}
		case "session-info":
			if usage, ok := record["usage"]; ok && usage != nil {
				session["usage"] = usage
			}
		}
	}
	if id, _ := session["sessionId"].(string); id != "" {
		return session
	}
	return nil
}

// CreateMockSession 写一个旧格式的 mock 会话文件。
func CreateMockSession(context *CLITestContext, messages []any) (string, error) {
	sessionDir := filepath.Join(context.TestDir, ".tnt", "sessions")
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		return "", err
	}
	sessionID := fmt.Sprintf("test-session-%d", time.Now().UnixMilli())
	sessionPath := filepath.Join(sessionDir, sessionID+".json")
	session := map[string]any{
		"id":        sessionID,
		"timestamp": time.Now().UTC().Format(time.RFC3339Nano),
		"messages":  messages,
		"config":    map[string]any{},
	}
	encoded, err := json.MarshalIndent(session, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(sessionPath, encoded, 0o644); err != nil {
		return "", err
	}
	context.SessionPath = sessionPath
	return sessionPath, nil
}

// LiveProcess 是带增量输出监听的交互式子进程。
type LiveProcess struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	mu      sync.Mutex
	output  string
	waiters []func(string)
	done    chan error
}

// StartLiveProcess 启动 CLI，stdout/stderr 合并进同一份输出（对应 TS 里两个 data 监听）。
func StartLiveProcess(context *CLITestContext, args []string, extraEnv map[string]string) (*LiveProcess, error) {
	globalDir := filepath.Join(context.TestDir, ".tnt")
	env := map[string]string{
		"TNT_TEST":       "true",
		"HOME":           context.TestDir,
		"TNT_GLOBAL_DIR": globalDir,
		"USERPROFILE":    context.TestDir,
	}
	volume := filepath.VolumeName(context.TestDir)
	if volume == "" {
		volume = "/"
	}
	env["HOMEDRIVE"] = volume
	if rel, err := filepath.Rel(volume, context.TestDir); err == nil {
		env["HOMEPATH"] = rel
	}
	for key, value := range extraEnv {
		env[key] = value
	}

	cmd := exec.Command(context.CLIPath, args...)
	cmd.Dir = context.TestDir
	cmd.Env = processEnv(env)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	proc := &LiveProcess{cmd: cmd, stdin: stdin, done: make(chan error, 1)}
	pump := func(reader io.Reader) {
		buffer := make([]byte, 4096)
		for {
			n, readErr := reader.Read(buffer)
			if n > 0 {
				chunk := string(buffer[:n])
				proc.mu.Lock()
				proc.output += chunk
				waiters := append([]func(string){}, proc.waiters...)
				proc.mu.Unlock()
				for _, waiter := range waiters {
					waiter(chunk)
				}
			}
			if readErr != nil {
				return
			}
		}
	}
	go pump(stdout)
	go pump(stderr)
	go func() {
		proc.done <- cmd.Wait()
	}()
	return proc, nil
}

// Output 返回目前收集到的输出。
func (p *LiveProcess) Output() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.output
}

// WriteInput 往 stdin 写一行输入。
func (p *LiveProcess) WriteInput(line string) error {
	_, err := io.WriteString(p.stdin, line+"\n")
	return err
}

// CloseStdin 关闭 stdin 表示输入结束。
func (p *LiveProcess) CloseStdin() { _ = p.stdin.Close() }

// Kill 杀掉子进程。
func (p *LiveProcess) Kill() {
	if p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
	}
}

// Wait 等待子进程退出并返回退出码。
func (p *LiveProcess) Wait() (int, error) {
	err := <-p.done
	if err == nil {
		return 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), err
	}
	return 1, err
}

// WaitForPattern 等待 proc 输出匹配 pattern（字符串包含或正则），超时则杀掉进程并报错。
func WaitForPattern(proc *LiveProcess, pattern any, timeoutMs int) (string, error) {
	if timeoutMs == 0 {
		timeoutMs = 5000
	}
	matches := func(text string) bool {
		switch typed := pattern.(type) {
		case string:
			return strings.Contains(text, typed)
		case *regexp.Regexp:
			return typed.MatchString(text)
		}
		return false
	}
	if matches(proc.Output()) {
		return proc.Output(), nil
	}
	resultCh := make(chan struct{}, 1)
	proc.mu.Lock()
	proc.waiters = append(proc.waiters, func(string) {
		select {
		case resultCh <- struct{}{}:
		default:
		}
	})
	proc.mu.Unlock()
	timer := time.NewTimer(time.Duration(timeoutMs) * time.Millisecond)
	defer timer.Stop()
	for {
		select {
		case <-resultCh:
			if text := proc.Output(); matches(text) {
				return text, nil
			}
		case <-timer.C:
			proc.Kill()
			return "", fmt.Errorf("Timeout waiting for pattern: %v", pattern)
		}
	}
}

// WithInteractiveInput 启动交互模式 CLI 并依次输入若干行。
func WithInteractiveInput(context *CLITestContext, args []string, inputs []string) (CLIRunResult, error) {
	proc, err := StartLiveProcess(context, args, nil)
	if err != nil {
		return CLIRunResult{ExitCode: 1, Error: err}, err
	}
	for _, input := range inputs {
		time.Sleep(100 * time.Millisecond)
		_ = proc.WriteInput(input)
	}
	proc.CloseStdin()
	exitCode, waitErr := proc.Wait()
	result := CLIRunResult{Stdout: proc.Output(), Stderr: "", ExitCode: exitCode}
	if waitErr != nil {
		result.Error = waitErr
	}
	return result, nil
}
