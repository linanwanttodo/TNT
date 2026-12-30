// 自主目标执行器：在目标工作区里起一个 headless CLI 进程，把它的
// stream-json 结果行转成心跳所需的 AutonomousRunResult。
//
// 非零退出或结果行报错都返回错误，让心跳记失败并应用退避/限流间隔。
//
// 来源：extensions/cli/src/autonomous/executor.ts
package autonomous

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/autonomous"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// AutonomousExecutorOptions 是执行器选项。
type AutonomousExecutorOptions struct {
	// Entry 是要跑的入口脚本；默认当前 CLI 自己的入口。
	Entry string
	// NodePath 是 node 二进制；默认当前进程（executable）。
	NodePath string
	// Env 是给子进程追加的环境变量。
	Env map[string]string
}

type streamResultLine struct {
	Type    string
	Subtype string
	Content string
	Error   string
	Usage   map[string]any
}

func numberFrom(value any) float64 {
	switch typed := value.(type) {
	case float64:
		return typed
	case int:
		return float64(typed)
	case json.Number:
		number, err := typed.Float64()
		if err == nil {
			return number
		}
	case string:
		if number, err := strconv.ParseFloat(strings.TrimSpace(typed), 64); err == nil {
			return number
		}
	}
	return math.NaN()
}

func parseResultLine(output string) *streamResultLine {
	lines := []string{}
	for _, line := range strings.Split(output, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			lines = append(lines, trimmed)
		}
	}
	for index := len(lines) - 1; index >= 0; index-- {
		var parsed map[string]any
		if err := json.Unmarshal([]byte(lines[index]), &parsed); err != nil {
			continue
		}
		if parsed == nil || parsed["type"] != "result" {
			continue
		}
		line := &streamResultLine{}
		line.Type, _ = parsed["type"].(string)
		line.Subtype, _ = parsed["subtype"].(string)
		line.Content, _ = parsed["content"].(string)
		line.Error, _ = parsed["error"].(string)
		line.Usage, _ = parsed["usage"].(map[string]any)
		return line
	}
	return nil
}

func sectionItems(lines []string, label string) []string {
	pattern := regexp.MustCompile(`(?i)^\s*` + regexp.QuoteMeta(label) + `\s*:\s*(.*)$`)
	bullet := regexp.MustCompile(`^\s*(?:[-*]|\d+\.)\s+(.+)$`)
	items := []string{}
	capturing := false
	for _, line := range lines {
		if match := pattern.FindStringSubmatch(line); match != nil {
			capturing = true
			inline := strings.TrimSpace(match[1])
			if inline != "" {
				for _, item := range strings.Split(inline, ";") {
					items = append(items, strings.TrimSpace(item))
				}
			}
			continue
		}
		if !capturing {
			continue
		}
		if match := bullet.FindStringSubmatch(line); match != nil {
			items = append(items, strings.TrimSpace(match[1]))
			continue
		}
		if strings.TrimSpace(line) != "" {
			capturing = false
		}
	}
	result := []string{}
	for _, item := range items {
		if item != "" {
			result = append(result, item)
		}
	}
	return result
}

var progressFlagPattern = regexp.MustCompile(`(?im)^\s*Progress\s*:\s*(yes|no|true|false)\s*$`)

func parseProgress(lines []string, evidenceCount int) bool {
	for _, line := range lines {
		if match := progressFlagPattern.FindStringSubmatch(line); match != nil {
			value := strings.ToLower(match[1])
			return value == "yes" || value == "true"
		}
	}
	return evidenceCount > 0
}

var summarySkipPattern = regexp.MustCompile(`(?i)^(evidence|progress|next step|blockers?)\s*:`)

func firstSummaryLine(content string) string {
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" && !summarySkipPattern.MatchString(trimmed) {
			return truncateRunes(trimmed, 500)
		}
	}
	trimmed := truncateRunes(strings.TrimSpace(content), 500)
	if trimmed == "" {
		return "autonomous run completed"
	}
	return trimmed
}

func truncateRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

func localized(key, english string, params map[string]any) string {
	if i18n.HasKey(key) {
		return i18n.T(key, params)
	}
	text := english
	for name, value := range params {
		text = strings.ReplaceAll(text, "{"+name+"}", fmt.Sprint(value))
	}
	return text
}

// ParseAutonomousRunOutput 把一次 headless stream-json 运行转成心跳结果形状。
func ParseAutonomousRunOutput(output string, exitCode int) (autonomous.AutonomousRunResult, error) {
	resultLine := parseResultLine(output)
	if exitCode != 0 || (resultLine != nil && resultLine.Subtype == "error") {
		detail := ""
		if resultLine != nil && strings.TrimSpace(resultLine.Error) != "" {
			detail = strings.TrimSpace(resultLine.Error)
		} else {
			trimmed := strings.TrimSpace(output)
			runes := []rune(trimmed)
			if len(runes) > 2000 {
				trimmed = string(runes[len(runes)-2000:])
			}
			detail = trimmed
		}
		if detail == "" {
			detail = localized("goals.executorFailed", "autonomous run failed with exit code {exitCode}", map[string]any{"exitCode": exitCode})
		}
		return autonomous.AutonomousRunResult{}, errors.New(detail)
	}
	content := strings.TrimSpace(output)
	if resultLine != nil && resultLine.Content != "" {
		content = resultLine.Content
	}
	lines := strings.Split(content, "\n")
	evidence := sectionItems(lines, "evidence")
	if len(evidence) == 0 {
		evidence = append(evidence, sectionItems(lines, "proof")...)
	}
	blockers := append(sectionItems(lines, "blockers"), sectionItems(lines, "blocker")...)

	var tokensRaw, costRaw float64
	if resultLine != nil {
		tokensRaw = numberFrom(resultLine.Usage["promptTokens"]) + numberFrom(resultLine.Usage["completionTokens"])
		costRaw = numberFrom(resultLine.Usage["totalCost"])
	} else {
		tokensRaw = math.NaN() + math.NaN()
		costRaw = math.NaN()
	}
	nextSteps := sectionItems(lines, "next step")
	result := autonomous.AutonomousRunResult{
		Summary:  firstSummaryLine(content),
		Evidence: evidence,
		Progress: parseProgress(lines, len(evidence)),
	}
	if !math.IsNaN(tokensRaw) && !math.IsInf(tokensRaw, 0) && tokensRaw > 0 {
		value := tokensRaw
		result.Tokens = &value
	}
	if !math.IsNaN(costRaw) && !math.IsInf(costRaw, 0) && costRaw > 0 {
		value := costRaw
		result.CostUsd = &value
	}
	if len(nextSteps) > 0 {
		value := nextSteps[0]
		result.NextStep = &value
	}
	if len(blockers) > 0 {
		result.Blockers = blockers
	}
	return result, nil
}

func buildAutonomousArgs(heartbeatContext autonomous.AutonomousHeartbeatContext, entry string) []string {
	cliArgs := []string{
		"-p",
		heartbeatContext.WakePrompt,
		"--format",
		"stream-json",
		"--permission-mode",
		"auto",
	}
	if strings.HasSuffix(entry, ".ts") {
		return append([]string{"--import", "tsx", entry}, cliArgs...)
	}
	return append([]string{entry}, cliArgs...)
}

// tailBuffer 只保留最后 64000 个字符的输出。
type tailBuffer struct {
	limit int
	data  []rune
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.data = append(b.data, []rune(string(p))...)
	if len(b.data) > b.limit {
		b.data = b.data[len(b.data)-b.limit:]
	}
	return len(p), nil
}

func (b *tailBuffer) String() string { return string(b.data) }

// ExecuteAutonomousGoal 在目标工作区里起本 CLI 的 headless 运行，把结果行转成
// 自主运行结果。非零退出或结果出错返回错误。
func ExecuteAutonomousGoal(heartbeatContext autonomous.AutonomousHeartbeatContext, options AutonomousExecutorOptions) (autonomous.AutonomousRunResult, error) {
	entry := options.Entry
	if entry == "" {
		if len(os.Args) > 1 {
			entry = os.Args[1]
		} else {
			entry = os.Args[0]
		}
	}
	nodePath := options.NodePath
	if nodePath == "" {
		nodePath = "node"
	}
	args := buildAutonomousArgs(heartbeatContext, entry)
	workspace := ""
	goalID := ""
	if heartbeatContext.Goal != nil {
		workspace = heartbeatContext.Goal.Workspace
		goalID = heartbeatContext.Goal.ID
	}
	if workspace == "" || !filepath.IsAbs(workspace) {
		encoded, _ := json.Marshal(workspace)
		return autonomous.AutonomousRunResult{}, fmt.Errorf("Autonomous goal workspace must be an absolute path: %s", string(encoded))
	}

	parentCtx := heartbeatContext.Signal
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	cmd := exec.Command(nodePath, args...)
	cmd.Dir = workspace
	env := append([]string{}, os.Environ()...)
	for key, value := range options.Env {
		env = append(env, key+"="+value)
	}
	env = append(env, "TNT_AUTONOMOUS_GOAL_ID="+goalID)
	cmd.Env = env
	output := &tailBuffer{limit: 64_000}
	cmd.Stdout = output
	cmd.Stderr = output

	if err := cmd.Start(); err != nil {
		return autonomous.AutonomousRunResult{}, errors.New(localized(
			"goals.executorStartFailed",
			"cannot start autonomous CLI ({entry}): {message}",
			map[string]any{"entry": entry, "message": err.Error()},
		))
	}
	done := make(chan struct{})
	go func() {
		select {
		case <-parentCtx.Done():
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
		case <-done:
		}
	}()
	waitErr := cmd.Wait()
	close(done)
	if parentCtx.Err() != nil {
		return autonomous.AutonomousRunResult{}, errors.New(localized(
			"goals.executorAborted",
			"autonomous run aborted",
			nil,
		))
	}
	exitCode := 0
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = 1
		}
	}
	return ParseAutonomousRunOutput(output.String(), exitCode)
}
