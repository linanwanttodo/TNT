// 评审工作进程：由 `tnt review` fork 出来，通过 stdio JSON 行协议收配置、
// 初始化服务、在工作树里跑一轮 agent，然后采集 diff 并把结果发回父进程。
//
// 来源：extensions/cli/src/commands/review/reviewWorker.ts
package review

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coresession "github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// WorkerOptions 是父进程透传给 worker 的 CLI 选项。
type WorkerOptions struct {
	Config      string   `json:"config,omitempty"`
	Org         string   `json:"org,omitempty"`
	Rule        []string `json:"rule,omitempty"`
	Verbose     bool     `json:"verbose,omitempty"`
	ReviewModel string   `json:"reviewModel,omitempty"`
}

// WorkerConfig 是 worker 运行一轮评审的配置。
type WorkerConfig struct {
	AgentSource  string        `json:"agentSource"`
	WorktreePath string        `json:"worktreePath"`
	DiffContext  DiffContext   `json:"diffContext"`
	Options      WorkerOptions `json:"options"`
}

// WorkerResult 是 worker 回传的结果。
type WorkerResult struct {
	Patch       string  `json:"patch"`
	AgentOutput string  `json:"agentOutput"`
	Duration    float64 `json:"duration"`
	Error       string  `json:"error,omitempty"`
}

type workerMessage struct {
	Type   string        `json:"type"`
	Config *WorkerConfig `json:"config,omitempty"`
	Result *WorkerResult `json:"result,omitempty"`
}

// WorkerEnvVar 标记本进程是被 fork 出来的评审 worker。
const WorkerEnvVar = "TNT_REVIEW_WORKER"

// BuildReviewPrompt 生成前置在代理自身指令之前的评审提示词。
func BuildReviewPrompt(diffContext DiffContext) string {
	fileLines := make([]string, 0, len(diffContext.ChangedFiles))
	for _, file := range diffContext.ChangedFiles {
		fileLines = append(fileLines, "- "+file)
	}
	fileList := strings.Join(fileLines, "\n")
	if fileList == "" {
		fileList = "(no files changed)"
	}
	diffText := diffContext.Diff
	if diffText == "" {
		diffText = "(no diff available)"
	}

	prompt := `You are a code review agent. Your job is to review ONLY the changed lines in the diff below and check them against your review rules.

## Scope — READ THIS CAREFULLY
- You MUST only review the files and lines shown in the diff.
- Do NOT read, scan, or report on files outside the diff.
- Do NOT report pre-existing issues in unchanged code — even in files that appear in the diff, only the changed lines are in scope.
- If you need surrounding context to understand a change, you may read that file, but you must NOT flag issues in the unchanged parts.

## Changes (base: ` + diffContext.BaseBranch + `)
### Changed files
` + fileList + `

### Diff
` + "```diff" + `
` + diffText + `
` + "```" + `
`

	if diffContext.Truncated {
		prompt += "\nNote: The diff was truncated due to size. You may use Read tool to view the full content of the changed files listed above — but do NOT explore beyond them.\n"
	}

	prompt += `
## Rules
- You are in a temporary worktree. Dependencies (node_modules, etc.) are not installed.
- ONLY flag issues that exist in the changed lines of the diff.
- ONLY make edits to files listed in the changed files above, and only to fix violations of your specific review rules in the changed code.
- Do NOT make general improvements, refactoring, documentation changes, or style fixes.
- If there are no violations in the changed code, do NOT edit any files. State that no issues were found and exit.
`

	prompt += `
## Findings
` + FINDINGS_CONTRACT + `
`

	return prompt
}

func loadLocalAgentInstructions(filePath string) string {
	content, err := readFileString(filePath)
	if err != nil {
		return ""
	}
	return content
}

// InitializeReviewServices 对应 services.initializeServices + getService(MODEL)。
//
// shortcut: services 装配层（batch 16/17）尚未落盘；未注入时 worker 初始化失败并回报错误，
// 落盘后由装配层注入真实初始化。
var InitializeReviewServices = func(ctx context.Context, options WorkerOptions, worktreePath string) (ReadyModelState, error) {
	return ReadyModelState{}, errors.New("Failed to initialize model service")
}

// runReviewAgentTurn 是 runAgentTurn 的测试替换点，默认直接调用 core/session。
var runReviewAgentTurn = func(ctx context.Context, history []core.ChatHistoryItem, model schemas.ModelConfig, llmAPI apis.BaseLlmApi) (string, error) {
	return coresession.RunAgentTurn(coresession.AgentTurnOptions{
		ChatHistory: history,
		Model:       model,
		LLMAPI:      llmAPI,
		Context:     ctx,
	})
}

func runWorkerReview(ctx context.Context, config WorkerConfig, startTime time.Time) WorkerResult {
	failure := func(err error) WorkerResult {
		message := err.Error()
		if message == "" {
			message = fmt.Sprint(err)
		}
		return WorkerResult{
			Patch:       "",
			AgentOutput: "",
			Duration:    time.Since(startTime).Seconds(),
			Error:       message,
		}
	}

	if err := os.Chdir(config.WorktreePath); err != nil {
		return failure(err)
	}

	serviceState, err := InitializeReviewServices(ctx, config.Options, config.WorktreePath)
	if err != nil {
		return failure(err)
	}
	if serviceState.Model == nil || serviceState.LlmAPI == nil {
		return failure(errors.New("Failed to initialize model service"))
	}

	reviewState := ResolveReviewModelState(serviceState, config.Options.ReviewModel)
	reviewPrompt := BuildReviewPrompt(config.DiffContext)

	agentInstructions := ""
	if strings.HasSuffix(config.AgentSource, ".md") {
		if _, err := os.Stat(config.AgentSource); err == nil {
			agentInstructions = loadLocalAgentInstructions(config.AgentSource)
		}
	}

	parts := make([]string, 0, 2)
	if agentInstructions != "" {
		parts = append(parts, "## Agent Instructions\n\n"+agentInstructions)
	}
	parts = append(parts, reviewPrompt)
	userMessage := strings.Join(parts, "\n\n")

	history := []core.ChatHistoryItem{{
		Message:      core.ChatMessage{Role: "user", Content: userMessage},
		ContextItems: []core.ContextItemWithID{},
	}}

	llmAPI, _ := reviewState.LlmAPI.(apis.BaseLlmApi)
	response, err := runReviewAgentTurn(ctx, history, *reviewState.Model, llmAPI)
	if err != nil {
		return failure(err)
	}

	patch := CaptureWorktreeDiff(config.WorktreePath)
	return WorkerResult{
		Patch:       patch,
		AgentOutput: response,
		Duration:    time.Since(startTime).Seconds(),
	}
}

// RunReviewWorker 是评审 worker 子进程的入口；返回进程退出码。
func RunReviewWorker() int {
	if os.Getenv(WorkerEnvVar) != "1" {
		fmt.Fprintln(os.Stderr, i18n.T("review.workerNeedsFork", nil))
		return 1
	}

	encoder := json.NewEncoder(os.Stdout)
	_ = encoder.Encode(workerMessage{Type: "ready"})

	var message workerMessage
	if err := json.NewDecoder(os.Stdin).Decode(&message); err != nil {
		return 0
	}
	if message.Type != "run-review" || message.Config == nil {
		return 0
	}

	startTime := time.Now()
	result := runWorkerReview(context.Background(), *message.Config, startTime)
	_ = encoder.Encode(workerMessage{Type: "result", Result: &result})
	return 0
}
