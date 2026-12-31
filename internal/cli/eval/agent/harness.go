// 端到端跑一个基线任务并报告引擎做了什么。
//
// 夹具铺在隔离的临时 HOME 里，脚本端点是唯一的模型，每条断言都读可观察的东西：磁盘上的
// 文件字节、引擎回喂给模型的工具结果、或 CLI 自己的输出。这里不相信脚本的自我描述。
//
// 来源：extensions/cli/eval/agent/harness.ts
package agent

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
	"sync"
	"time"
)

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

// ensureCLIBinary 构建一次 tnt 可执行文件，供 e2e/eval 用例重复使用。
func ensureCLIBinary() (string, error) {
	cliBinaryOnce.Do(func() {
		root, err := findModuleRoot()
		if err != nil {
			cliBinaryErr = err
			return
		}
		dir, err := os.MkdirTemp("", "tnt-eval-cli-")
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

type cliResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// runCLICommand 在隔离的测试目录里跑 CLI；env 覆盖默认隔离变量。
func runCLICommand(testDir string, args []string, extraEnv map[string]string, timeout time.Duration) (cliResult, error) {
	binary, err := ensureCLIBinary()
	if err != nil {
		return cliResult{}, err
	}
	headless := false
	for _, arg := range args {
		if arg == "-p" || arg == "--prompt" {
			headless = true
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir = testDir
	env := os.Environ()
	env = append(env,
		"TNT_TEST=true",
		"HOME="+testDir,
		"TNT_GLOBAL_DIR="+filepath.Join(testDir, ".tnt"),
		"USERPROFILE="+testDir,
	)
	if headless {
		env = append(env, "FORCE_NO_TTY=true")
	}
	for key, value := range extraEnv {
		env = append(env, key+"="+value)
	}
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	result := cliResult{Stdout: stdout.String(), Stderr: stderr.String()}
	if ctx.Err() == context.DeadlineExceeded {
		return result, fmt.Errorf("tnt %s timed out after %s", strings.Join(args, " "), timeout)
	}
	if runErr != nil {
		if exitErr, ok := runErr.(*exec.ExitError); ok {
			result.ExitCode = exitErr.ExitCode()
		} else {
			return result, runErr
		}
	}
	return result, nil
}

type sentCall struct {
	Name      string
	Arguments map[string]any
}

func parseArguments(raw any) map[string]any {
	switch value := raw.(type) {
	case map[string]any:
		return value
	case string:
		var parsed any
		if err := json.Unmarshal([]byte(value), &parsed); err != nil {
			return nil
		}
		if object, ok := parsed.(map[string]any); ok {
			return object
		}
		return nil
	default:
		return nil
	}
}

func requestMessages(body any) []any {
	object, ok := body.(map[string]any)
	if !ok {
		return nil
	}
	messages, ok := object["messages"].([]any)
	if !ok {
		return nil
	}
	return messages
}

// collectSentCalls 收集后续请求里回传的助手工具调用。
func collectSentCalls(requests []ScriptedRequest) map[string]sentCall {
	calls := map[string]sentCall{}
	for _, request := range requests {
		for _, raw := range requestMessages(request.Body) {
			message, ok := raw.(map[string]any)
			if !ok || message["role"] != "assistant" {
				continue
			}
			toolCalls, ok := message["tool_calls"].([]any)
			if !ok {
				continue
			}
			for _, rawCall := range toolCalls {
				call, ok := rawCall.(map[string]any)
				if !ok {
					continue
				}
				id, ok := call["id"].(string)
				if !ok {
					continue
				}
				if _, exists := calls[id]; exists {
					continue
				}
				name := ""
				var arguments any
				if function, ok := call["function"].(map[string]any); ok {
					if text, ok := function["name"].(string); ok {
						name = text
					}
					arguments = function["arguments"]
				}
				calls[id] = sentCall{Name: name, Arguments: parseArguments(arguments)}
			}
		}
	}
	return calls
}

// collectResults 按调用 id 收集工具结果——引擎证明调用跑了或被拒了。
func collectResults(requests []ScriptedRequest) map[string]string {
	results := map[string]string{}
	for _, request := range requests {
		for _, raw := range requestMessages(request.Body) {
			message, ok := raw.(map[string]any)
			if !ok || message["role"] != "tool" {
				continue
			}
			id, ok := message["tool_call_id"].(string)
			if !ok {
				continue
			}
			content := message["content"]
			text := ""
			if content != nil {
				text = fmt.Sprint(content)
			}
			results[id] = text
		}
	}
	return results
}

func numberValue(value any) (float64, bool) {
	switch number := value.(type) {
	case float64:
		return number, true
	case float32:
		return float64(number), true
	case int:
		return float64(number), true
	case int64:
		return float64(number), true
	case json.Number:
		parsed, err := number.Float64()
		return parsed, err == nil
	default:
		return 0, false
	}
}

func valuesEqual(actual, expected any) bool {
	if a, ok := numberValue(actual); ok {
		b, ok := numberValue(expected)
		return ok && a == b
	}
	switch want := expected.(type) {
	case bool:
		got, ok := actual.(bool)
		return ok && got == want
	case string:
		got, ok := actual.(string)
		return ok && got == want
	case nil:
		return actual == nil
	default:
		return fmt.Sprint(actual) == fmt.Sprint(expected)
	}
}

func matchesSubset(actual any, expected map[string]any) bool {
	record, ok := actual.(map[string]any)
	if !ok {
		return false
	}
	for key, value := range expected {
		if value == nil {
			if record[key] != nil {
				return false
			}
			continue
		}
		if nested, ok := value.(map[string]any); ok {
			if !matchesSubset(record[key], nested) {
				return false
			}
			continue
		}
		if !valuesEqual(record[key], value) {
			return false
		}
	}
	return true
}

type scriptedCall struct {
	ScriptedToolCall
	ID string
}

func scriptedCalls(task AgentEvalTask) []scriptedCall {
	calls := []scriptedCall{}
	for turnIndex, turn := range task.Turns {
		for callIndex, call := range turn.ToolCalls {
			calls = append(calls, scriptedCall{ScriptedToolCall: call, ID: ScriptedCallID(turnIndex, callIndex)})
		}
	}
	return calls
}

func jsonQuote(value string) string {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return fmt.Sprintf("%q", value)
	}
	return strings.TrimRight(buffer.String(), "\n")
}

func checkFiles(dir string, task AgentEvalTask, failures *[]string) {
	keys := make([]string, 0, len(task.Expect.Files))
	for file := range task.Expect.Files {
		keys = append(keys, file)
	}
	sort.Strings(keys)
	for _, file := range keys {
		wants := task.Expect.Files[file]
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(file)))
		if err != nil {
			*failures = append(*failures, "missing file "+file)
			continue
		}
		actual := string(data)
		if wants.Equals != nil && actual != *wants.Equals {
			*failures = append(*failures, fmt.Sprintf("%s is not the expected content (got %s)", file, jsonQuote(actual)))
		}
		for _, fragment := range wants.Contains {
			if !strings.Contains(actual, fragment) {
				*failures = append(*failures, fmt.Sprintf("%s does not contain %s", file, jsonQuote(fragment)))
			}
		}
		for _, fragment := range wants.NotContains {
			if strings.Contains(actual, fragment) {
				*failures = append(*failures, fmt.Sprintf("%s still contains %s", file, jsonQuote(fragment)))
			}
		}
	}
	for _, file := range task.Expect.AbsentFiles {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(file))); err == nil {
			*failures = append(*failures, file+" should not exist")
		}
	}
}

func checkToolCalls(task AgentEvalTask, requests []ScriptedRequest, failures *[]string) []string {
	sent := collectSentCalls(requests)
	results := collectResults(requests)
	calls := scriptedCalls(task)
	executed := []scriptedCall{}
	for _, call := range calls {
		if _, ok := results[call.ID]; ok {
			executed = append(executed, call)
		}
	}
	expected := task.Expect.ToolCalls
	if len(executed) != len(expected) {
		names := make([]string, 0, len(executed))
		for _, call := range executed {
			names = append(names, call.Name)
		}
		*failures = append(*failures, fmt.Sprintf("expected %d executed tool calls, got %d: %s",
			len(expected), len(executed), strings.Join(names, ", ")))
	}
	for index, want := range expected {
		if index >= len(executed) {
			*failures = append(*failures, fmt.Sprintf("missing tool call %d: %s", index+1, want.Name))
			continue
		}
		call := executed[index]
		if call.Name != want.Name {
			*failures = append(*failures, fmt.Sprintf("tool call %d is %s, expected %s", index+1, call.Name, want.Name))
			continue
		}
		if want.Arguments != nil {
			sentCall, ok := sent[call.ID]
			if !ok || !matchesSubset(sentCall.Arguments, want.Arguments) {
				var sentArgs any
				if ok {
					sentArgs = sentCall.Arguments
				}
				sentJSON, _ := json.Marshal(sentArgs)
				wantJSON, _ := json.Marshal(want.Arguments)
				*failures = append(*failures, fmt.Sprintf("%s #%d arguments are %s, expected %s",
					want.Name, index+1, sentJSON, wantJSON))
			}
		}
		result := results[call.ID]
		if want.ResultContains != "" && !strings.Contains(result, want.ResultContains) {
			*failures = append(*failures, fmt.Sprintf("%s #%d result does not contain %s; got %s",
				want.Name, index+1, jsonQuote(want.ResultContains), jsonQuote(truncateString(result, 200))))
		}
		if want.ResultNotContains != "" && strings.Contains(result, want.ResultNotContains) {
			*failures = append(*failures, fmt.Sprintf("%s #%d result unexpectedly contains %s",
				want.Name, index+1, jsonQuote(want.ResultNotContains)))
		}
	}
	names := make([]string, 0, len(executed))
	for _, call := range executed {
		names = append(names, call.Name)
	}
	return names
}

func truncateString(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

func checkOutput(expect TaskExpectations, result cliResult, failures *[]string) {
	wantExit := expect.ExitCode
	if result.ExitCode != wantExit {
		*failures = append(*failures, fmt.Sprintf("exit code %d, expected %d", result.ExitCode, wantExit))
	}
	for _, text := range expect.StdoutContains {
		if !strings.Contains(result.Stdout, text) {
			*failures = append(*failures, "stdout does not contain "+jsonQuote(text))
		}
	}
	for _, text := range expect.StdoutNotContains {
		if strings.Contains(result.Stdout, text) {
			*failures = append(*failures, "stdout unexpectedly contains "+jsonQuote(text))
		}
	}
	for _, text := range expect.StderrContains {
		if !strings.Contains(result.Stderr, text) {
			*failures = append(*failures, "stderr does not contain "+jsonQuote(text))
		}
	}
	// 跑光预算的循环或跑光回合的脚本放哪打印都是基准失败。
	output := result.Stdout + "\n" + result.Stderr
	for _, text := range []string{"step limit", "Script exhausted"} {
		if strings.Contains(output, text) {
			*failures = append(*failures, "output unexpectedly contains "+jsonQuote(text))
		}
	}
}

// RunAgentTask 铺夹具、运行、评估、清理。任务只是失败时永不 panic。
func RunAgentTask(task AgentEvalTask) TaskOutcome {
	startedAt := time.Now()
	failures := []string{}
	testDir, err := os.MkdirTemp("", "tnt-eval-")
	if err != nil {
		return TaskOutcome{ID: task.ID, Title: task.Title, Failures: []string{err.Error()}, ToolCalls: []string{}, Stdout: "", Stderr: ""}
	}
	if resolved, err := filepath.EvalSymlinks(testDir); err == nil {
		testDir = resolved
	}
	defer func() { _ = os.RemoveAll(testDir) }()

	llm, err := CreateScriptedLlm(task.Turns)
	if err != nil {
		return TaskOutcome{ID: task.ID, Title: task.Title, Failures: []string{err.Error()}, ToolCalls: []string{}, Stdout: "", Stderr: ""}
	}
	defer llm.Close()

	for file, content := range task.Files {
		target := filepath.Join(testDir, filepath.FromSlash(file))
		_ = os.MkdirAll(filepath.Dir(target), 0o755)
		_ = os.WriteFile(target, []byte(content), 0o644)
	}
	configPath := filepath.Join(testDir, "eval-config.yaml")
	config := strings.Join([]string{
		"name: Agent Eval",
		"schema: v1",
		"version: 0.0.1",
		"models:",
		"  - name: eval-model",
		"    model: gpt-4",
		"    contextLength: 128000",
		"    maxTokens: 4096",
		"    provider: openai",
		`    apiKey: "local"`,
		"    apiBase: " + llm.URL,
		"    roles:",
		"      - chat",
		"",
	}, "\n")
	_ = os.WriteFile(configPath, []byte(config), 0o644)

	args := []string{"-p", "--config", configPath}
	args = append(args, task.Args...)
	args = append(args, task.Prompt)
	result, runErr := runCLICommand(testDir, args, map[string]string{
		// 断言点名引擎写的文案，所以语言环境钉死，不继承运行基准的人的环境。
		"LANG":     "en_US.UTF-8",
		"LANGUAGE": "en_US",
	}, 60*time.Second)

	requests := llm.Requests()
	mainRequests := 0
	for _, request := range requests {
		if request.Streaming {
			mainRequests++
		}
	}
	if runErr != nil {
		failures = append(failures, runErr.Error())
	}
	if llm.Exhausted() {
		failures = append(failures, "the engine asked for more turns than the script has")
	}
	if task.Expect.MainRequests != 0 && mainRequests != task.Expect.MainRequests {
		failures = append(failures, fmt.Sprintf("used %d model turns, expected %d", mainRequests, task.Expect.MainRequests))
	}
	checkOutput(task.Expect, result, &failures)
	toolCalls := checkToolCalls(task, requests, &failures)
	checkFiles(testDir, task, &failures)

	return TaskOutcome{
		ID:           task.ID,
		Title:        task.Title,
		Passed:       len(failures) == 0,
		DurationMs:   time.Since(startedAt).Milliseconds(),
		MainRequests: mainRequests,
		ToolCalls:    toolCalls,
		Failures:     failures,
		Stdout:       result.Stdout,
		Stderr:       result.Stderr,
	}
}

// FormatReport 把一组结果排成报告。
func FormatReport(outcomes []TaskOutcome) string {
	lines := []string{fmt.Sprintf("agent eval (%d tasks, scripted model)", len(outcomes))}
	passed := 0
	for _, outcome := range outcomes {
		status := "FAIL"
		if outcome.Passed {
			status = "PASS"
			passed++
		}
		title := outcome.ID
		if len(title) < 20 {
			title = padEnd(title, 20)
		}
		lines = append(lines, fmt.Sprintf("%s %s %s tools  %s turns  %.1fs",
			status,
			title,
			padStart(fmt.Sprintf("%d", len(outcome.ToolCalls)), 2),
			padStart(fmt.Sprintf("%d", outcome.MainRequests), 2),
			float64(outcome.DurationMs)/1000))
		for _, failure := range outcome.Failures {
			lines = append(lines, "     - "+failure)
		}
	}
	lines = append(lines, fmt.Sprintf("%d/%d passed", passed, len(outcomes)))
	return strings.Join(lines, "\n")
}

func padEnd(text string, width int) string {
	if len(text) >= width {
		return text
	}
	return text + strings.Repeat(" ", width-len(text))
}

func padStart(text string, width int) string {
	if len(text) >= width {
		return text
	}
	return strings.Repeat(" ", width-len(text)) + text
}
