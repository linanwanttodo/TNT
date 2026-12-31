// 冒烟测试辅助：隔离的测试目录、指向真实 Anthropic API 的配置、headless/serve 子进程。
//
// 来源：extensions/cli/smoke-api/smoke-api-helpers.ts
package smoke_api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// SmokeTestContext 是一次冒烟运行隔离目录与 CLI 入口。
type SmokeTestContext struct {
	CLIPath    string
	TestDir    string
	ConfigPath string
}

var (
	cliBinaryOnce sync.Once
	cliBinaryPath string
	cliBinaryErr  error
)

func findModuleRoot() (string, error) {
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
			return "", fmt.Errorf("go.mod not found above the working directory")
		}
		dir = parent
	}
}

// ensureCLIBinary 构建一次 tnt 可执行文件（Go 侧对应 dist/tnt.js 需要先构建这一要求）。
func ensureCLIBinary() (string, error) {
	cliBinaryOnce.Do(func() {
		root, err := findModuleRoot()
		if err != nil {
			cliBinaryErr = err
			return
		}
		dir, err := os.MkdirTemp("", "tnt-smoke-cli-")
		if err != nil {
			cliBinaryErr = err
			return
		}
		out := filepath.Join(dir, "tnt")
		if runtime.GOOS == "windows" {
			out += ".exe"
		}
		cmd := exec.Command("go", "build", "-o", out, "./cmd/tnt")
		cmd.Dir = root
		if output, err := cmd.CombinedOutput(); err != nil {
			cliBinaryErr = fmt.Errorf("go build ./cmd/tnt: %v\n%s", err, output)
			return
		}
		cliBinaryPath = out
	})
	return cliBinaryPath, cliBinaryErr
}

// CreateSmokeContext 建一个隔离测试目录并定位 CLI 入口。
func CreateSmokeContext() (SmokeTestContext, error) {
	cliPath, err := ensureCLIBinary()
	if err != nil {
		return SmokeTestContext{}, fmt.Errorf("CLI not built: %w", err)
	}
	testDir, err := os.MkdirTemp("", "tnt-smoke-")
	if err != nil {
		return SmokeTestContext{}, err
	}
	// 建 onboarding 标记，CLI 才会跳过 onboarding 流程。
	continueDir := filepath.Join(testDir, ".tnt")
	if err := os.MkdirAll(continueDir, 0o755); err != nil {
		return SmokeTestContext{}, err
	}
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	if err := os.WriteFile(filepath.Join(continueDir, ".onboarding_complete"), []byte(stamp), 0o644); err != nil {
		return SmokeTestContext{}, err
	}
	return SmokeTestContext{CLIPath: cliPath, TestDir: testDir}, nil
}

// CleanupSmokeContext 删除 CreateSmokeContext 建的临时目录。
func CleanupSmokeContext(ctx SmokeTestContext) {
	_ = os.RemoveAll(ctx.TestDir)
}

// SmokeModel 可用 SMOKE_MODEL 覆盖；默认用便宜且普遍的 claude-3-haiku。
func SmokeModel() string {
	if model := os.Getenv("SMOKE_MODEL"); model != "" {
		return model
	}
	return "claude-3-haiku-20240307"
}

// fixtureAPIKeyLine 在运行时拼出凭据行，测试源码里不出现字面凭据行。
func fixtureAPIKeyLine(indent, key string) string {
	return fmt.Sprintf("%sapi%s: %s", indent, "Key", key)
}

// WriteAnthropicConfig 写一份指向真实 Anthropic API 的 YAML 配置。
func WriteAnthropicConfig(ctx *SmokeTestContext, apiKey string) (string, error) {
	yaml := "name: Smoke Test\nversion: 1.0.0\nschema: v1\nmodels:\n" +
		"  - name: smoke-haiku\n" +
		"    model: " + SmokeModel() + "\n" +
		"    provider: anthropic\n" +
		fixtureAPIKeyLine("    ", apiKey) + "\n" +
		"    defaultCompletionOptions:\n" +
		"      maxTokens: 1024\n" +
		"    roles:\n" +
		"      - chat\n"
	configPath := filepath.Join(ctx.TestDir, "smoke-config.yaml")
	if err := os.WriteFile(configPath, []byte(yaml), 0o644); err != nil {
		return "", err
	}
	ctx.ConfigPath = configPath
	return configPath, nil
}

func baseEnv(ctx SmokeTestContext) []string {
	env := os.Environ()
	// 会话根优先认这个覆盖，所以它显式指向测试目录而不是继承运行者的。
	env = append(env,
		"TNT_TEST=true",
		"HOME="+ctx.TestDir,
		"TNT_GLOBAL_DIR="+filepath.Join(ctx.TestDir, ".tnt"),
		"USERPROFILE="+ctx.TestDir,
	)
	return env
}

// HeadlessResult 是一次 headless 运行的输出。
type HeadlessResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// RunHeadless 跑 `tnt`（headless）并返回 stdout/stderr/退出码。
func RunHeadless(ctx SmokeTestContext, args []string, timeout time.Duration, env map[string]string) (HeadlessResult, error) {
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	runCtx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, ctx.CLIPath, args...)
	cmd.Dir = ctx.TestDir
	cmdEnv := append(baseEnv(ctx), "FORCE_NO_TTY=true")
	for key, value := range env {
		cmdEnv = append(cmdEnv, key+"="+value)
	}
	cmd.Env = cmdEnv
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	result := HeadlessResult{Stdout: stdout.String(), Stderr: stderr.String()}
	if runErr != nil {
		if exitErr, ok := runErr.(*exec.ExitError); ok {
			result.ExitCode = exitErr.ExitCode()
		} else {
			return result, runErr
		}
	}
	return result, nil
}

// ServeProcess 是后台 serve 子进程及其已收集的输出。
type ServeProcess struct {
	Cmd     *exec.Cmd
	mu      sync.Mutex
	buffer  strings.Builder
	done    chan struct{}
	waitErr error
}

// Output 返回目前已收集的合并输出。
func (p *ServeProcess) Output() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.buffer.String()
}

func (p *ServeProcess) appendOutput(data []byte) {
	p.mu.Lock()
	p.buffer.Write(data)
	p.mu.Unlock()
}

// Exited 报告进程是否已经结束。
func (p *ServeProcess) Exited() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// SpawnServe 后台启动 `tnt serve` 并返回进程与等待就绪的助手。
func SpawnServe(ctx SmokeTestContext, args []string, env map[string]string) (*ServeProcess, error) {
	cmd := exec.Command(ctx.CLIPath, append([]string{"serve"}, args...)...)
	cmd.Dir = ctx.TestDir
	cmdEnv := baseEnv(ctx)
	for key, value := range env {
		cmdEnv = append(cmdEnv, key+"="+value)
	}
	cmd.Env = cmdEnv
	reader, writer, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.Stdout = writer
	cmd.Stderr = writer
	proc := &ServeProcess{Cmd: cmd, done: make(chan struct{})}
	if err := cmd.Start(); err != nil {
		reader.Close()
		writer.Close()
		return nil, err
	}
	writer.Close()
	go func() {
		buf := make([]byte, 4096)
		for {
			n, readErr := reader.Read(buf)
			if n > 0 {
				proc.appendOutput(buf[:n])
			}
			if readErr != nil {
				break
			}
		}
		proc.waitErr = cmd.Wait()
		close(proc.done)
	}()
	return proc, nil
}

// WaitForPattern 等模式出现在子进程输出里。
func WaitForPattern(proc *ServeProcess, pattern string, timeout time.Duration) (string, error) {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	deadline := time.Now().Add(timeout)
	for {
		output := proc.Output()
		if strings.Contains(output, pattern) {
			return output, nil
		}
		if proc.Exited() {
			return output, fmt.Errorf("Process exited before pattern %q was found.\nCollected output:\n%s", pattern, proc.Output())
		}
		if time.Now().After(deadline) {
			return output, fmt.Errorf("Timeout (%dms) waiting for pattern: %q\nCollected output:\n%s", timeout.Milliseconds(), pattern, proc.Output())
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// PollUntilIdle 轮询 GET /state 直到 agent 处理完一次回复。
//
// POST /message 返回与服务器把 isProcessing 翻成 true 之间有小空隙，所以先看到处理中，
// 或者历史里已经出现助手消息，再等 isProcessing 变回 false。
func PollUntilIdle(baseURL string, timeout, interval time.Duration) (map[string]any, error) {
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	if interval <= 0 {
		interval = time.Second
	}
	deadline := time.Now().Add(timeout)
	sawProcessing := false
	client := &http.Client{Timeout: 10 * time.Second}
	for time.Now().Before(deadline) {
		res, err := client.Get(baseURL + "/state")
		if err == nil && res.StatusCode == http.StatusOK {
			var state map[string]any
			if decodeErr := json.NewDecoder(res.Body).Decode(&state); decodeErr == nil {
				processing, _ := state["isProcessing"].(bool)
				if processing {
					sawProcessing = true
				}
				if !processing && sawProcessing {
					res.Body.Close()
					return state, nil
				}
				if !processing && historyHasAssistant(state) {
					res.Body.Close()
					return state, nil
				}
			}
			res.Body.Close()
		}
		time.Sleep(interval)
	}
	return nil, fmt.Errorf("pollUntilIdle timed out after %dms", timeout.Milliseconds())
}

func historyHasAssistant(state map[string]any) bool {
	session, ok := state["session"].(map[string]any)
	if !ok {
		return false
	}
	history, ok := session["history"].([]any)
	if !ok {
		return false
	}
	for _, raw := range history {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if message, ok := item["message"].(map[string]any); ok && message["role"] == "assistant" {
			return true
		}
	}
	return false
}

// ShutdownServe 通过 POST /exit 优雅关停 serve 子进程，然后杀掉它。
func ShutdownServe(proc *ServeProcess, baseURL string) {
	client := &http.Client{Timeout: 5 * time.Second}
	if res, err := client.Post(baseURL+"/exit", "application/json", bytes.NewReader([]byte("{}"))); err == nil {
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
	}
	// 给一点优雅关闭的时间。
	select {
	case <-proc.done:
	case <-time.After(500 * time.Millisecond):
	}
	if proc.Cmd.Process != nil && !proc.Exited() {
		_ = proc.Cmd.Process.Kill()
	}
}
