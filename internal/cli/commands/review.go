// `tnt review` 主流程：解析目标、计算 diff、解析评审来源、建工作树并 fork
// 评审 worker、汇总结果（可选写回 PR / check run）并输出报告。
//
// 来源：extensions/cli/src/commands/review.ts
package commands

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/commands/review"
	"github.com/linanwanttodo/TNT/internal/cli/startup"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// ReviewOptions 是 `tnt review` 的选项。
type ReviewOptions struct {
	Config       string
	Org          string
	Base         string
	Commit       string
	Range        string
	Format       string
	ReviewModel  string
	PR           string
	Rule         []string
	ReviewAgents []string
	Verbose      bool
	Uncommitted  bool
	Fix          bool
	Patch        bool
	FailFast     bool
	Check        bool
}

const (
	reviewAnsiRed    = "\x1b[31m"
	reviewAnsiGreen  = "\x1b[32m"
	reviewAnsiYellow = "\x1b[33m"
	reviewAnsiDim    = "\x1b[2m"
	reviewAnsiEnd    = "\x1b[39m"
	reviewAnsiDimEnd = "\x1b[22m"
)

func reviewStdoutTTY() bool {
	info, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

func reviewColor(code, text, reset string) string {
	if !reviewStdoutTTY() {
		return text
	}
	return code + text + reset
}

func reviewRed(text string) string    { return reviewColor(reviewAnsiRed, text, reviewAnsiEnd) }
func reviewGreen(text string) string  { return reviewColor(reviewAnsiGreen, text, reviewAnsiEnd) }
func reviewYellow(text string) string { return reviewColor(reviewAnsiYellow, text, reviewAnsiEnd) }
func reviewDim(text string) string    { return reviewColor(reviewAnsiDim, text, reviewAnsiDimEnd) }

type reviewWorkerMessage struct {
	Type   string               `json:"type"`
	Config *review.WorkerConfig `json:"config,omitempty"`
	Result *review.WorkerResult `json:"result,omitempty"`
}

func reviewErrorResult(message string) review.WorkerResult {
	return review.WorkerResult{Patch: "", AgentOutput: "", Duration: 0, Error: message}
}

// runReviewInWorker 在一个子进程里跑单个评审（stdio JSON 行协议）。
func runReviewInWorker(agentSource, worktreePath string, diffContext review.DiffContext, options ReviewOptions) review.WorkerResult {
	executable, err := os.Executable()
	if err != nil {
		return reviewErrorResult(err.Error())
	}
	cmd := exec.Command(executable, "--internal-review-worker")
	cmd.Env = append(os.Environ(), review.WorkerEnvVar+"=1")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return reviewErrorResult(err.Error())
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return reviewErrorResult(err.Error())
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return reviewErrorResult(err.Error())
	}
	review.TrackWorker(cmd)

	settled := false
	var mu sync.Mutex
	results := make(chan review.WorkerResult, 1)
	resolve := func(result review.WorkerResult) {
		mu.Lock()
		if settled {
			mu.Unlock()
			return
		}
		settled = true
		mu.Unlock()
		results <- result
	}
	kill := func() {
		review.UntrackWorker(cmd)
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}

	timeout := time.AfterFunc(5*time.Minute, func() {
		kill()
		resolve(reviewErrorResult(i18n.T("reviewCli.timedOut", nil)))
	})

	go func() {
		decoder := json.NewDecoder(bufio.NewReader(stdout))
		for {
			var message reviewWorkerMessage
			if err := decoder.Decode(&message); err != nil {
				waitErr := cmd.Wait()
				code := 0
				if exitErr, ok := waitErr.(*exec.ExitError); ok {
					code = exitErr.ExitCode()
				} else if waitErr != nil {
					code = 1
				}
				if code != 0 {
					resolve(reviewErrorResult(i18n.T("reviewCli.workerExited", map[string]any{"code": code})))
				} else {
					resolve(reviewErrorResult(i18n.T("reviewCli.workerNoResult", nil)))
				}
				return
			}
			switch message.Type {
			case "ready":
				config := review.WorkerConfig{
					AgentSource:  agentSource,
					WorktreePath: worktreePath,
					DiffContext:  diffContext,
					Options: review.WorkerOptions{
						Config:      options.Config,
						Org:         options.Org,
						Rule:        options.Rule,
						Verbose:     options.Verbose,
						ReviewModel: options.ReviewModel,
					},
				}
				encoded, err := json.Marshal(reviewWorkerMessage{Type: "run-review", Config: &config})
				if err == nil {
					_, _ = stdin.Write(append(encoded, '\n'))
				}
			case "result":
				if message.Result != nil {
					resolve(*message.Result)
					return
				}
			}
		}
	}()

	var result review.WorkerResult
	select {
	case result = <-results:
	case <-timeout.C:
		result = <-results
	}
	timeout.Stop()
	kill()
	if trimmed := strings.TrimSpace(stderr.String()); trimmed != "" {
		coreutil.SessionLog.Debug("Worker stderr:", map[string]any{"stderr": trimmed})
	}
	return result
}

// applyPatches 把 --fix 模式下评审建议的补丁应用到真实工作区。
func applyPatches(results []review.ReviewResult) {
	patchResults := make([]review.ReviewResult, 0)
	for _, result := range results {
		if result.Status == "fail" && strings.TrimSpace(result.Patch) != "" {
			patchResults = append(patchResults, result)
		}
	}
	if len(patchResults) == 0 {
		fmt.Println(reviewDim(i18n.T("review.noPatches", nil)))
		return
	}

	applied, failed := 0, 0
	for _, result := range patchResults {
		applyErr := func() error {
			check := exec.Command("git", "apply", "--check", "-")
			check.Stdin = strings.NewReader(result.Patch)
			if err := check.Run(); err != nil {
				return err
			}
			apply := exec.Command("git", "apply", "-")
			apply.Stdin = strings.NewReader(result.Patch)
			return apply.Run()
		}()
		if applyErr == nil {
			applied++
			fmt.Println(reviewGreen(i18n.T("review.appliedPatch", map[string]any{"name": result.Name})))
		} else {
			failed++
			fmt.Println(reviewRed(i18n.T("review.patchConflict", map[string]any{"name": result.Name})))
		}
	}

	suffix := ""
	if failed > 0 {
		suffix = i18n.T("review.conflictsSuffix", map[string]any{"count": failed})
	}
	fmt.Println(i18n.T("review.appliedSummary", map[string]any{"applied": applied, "total": len(patchResults)}) + suffix)
}

// mountProgressUI 在 TTY 下渲染进度表；非 TTY / --patch / --format json 时返回空实现。
func mountProgressUI(props *review.ReviewProgressProps, options ReviewOptions) (func(), func()) {
	useLiveUI := reviewStdoutTTY() && !options.Patch && options.Format != "json"
	if !useLiveUI {
		return func() {}, func() {}
	}
	render := func() {
		fmt.Print("\x1b[2J\x1b[H" + review.RenderReviewProgress(*props) + "\n")
	}
	return render, func() {}
}

type resolvedReviewTarget struct {
	target      *review.ReviewTarget
	pullRequest *review.PullRequestReviewTarget
	worktreeRef *string
	diffContext review.DiffContext
}

func resolveReviewTarget(options ReviewOptions) (resolvedReviewTarget, error) {
	if options.PR != "" {
		combined := make([]string, 0, 4)
		if options.Base != "" {
			combined = append(combined, "--base")
		}
		if options.Uncommitted {
			combined = append(combined, "--uncommitted")
		}
		if options.Commit != "" {
			combined = append(combined, "--commit")
		}
		if options.Range != "" {
			combined = append(combined, "--range")
		}
		if len(combined) > 0 {
			return resolvedReviewTarget{}, fmt.Errorf("%s", i18n.T("review.prCannotCombine", map[string]any{"flags": strings.Join(combined, ", ")}))
		}

		pullRequest, err := review.LoadPullRequest(options.PR)
		if err != nil {
			return resolvedReviewTarget{}, fmt.Errorf("%s", i18n.T("review.prFetchFailed", map[string]any{"pr": options.PR, "message": err.Error()}))
		}
		worktreeRef, err := review.FetchPullRequestHead(pullRequest.Meta.Number)
		if err != nil {
			return resolvedReviewTarget{}, fmt.Errorf("%s", i18n.T("review.prHeadFetchFailed", map[string]any{"number": pullRequest.Meta.Number, "message": err.Error()}))
		}
		return resolvedReviewTarget{
			pullRequest: &pullRequest,
			worktreeRef: &worktreeRef,
			diffContext: pullRequest.DiffContext,
		}, nil
	}

	target, err := review.ReviewTargetFromOptions(review.ReviewTargetOptions{
		Base:        options.Base,
		Uncommitted: options.Uncommitted,
		Commit:      options.Commit,
		Range:       options.Range,
	})
	if err != nil {
		return resolvedReviewTarget{}, fmt.Errorf("%s", i18n.T("review.failed", map[string]any{"message": err.Error()}))
	}
	return resolvedReviewTarget{target: &target, diffContext: review.ComputeDiffContext(target)}, nil
}

func publishToPullRequest(pullRequest *review.PullRequestReviewTarget, results []review.ReviewResult, check bool) bool {
	meta := pullRequest.Meta
	findings := review.CollectReviewFindings(results)
	issuesFound := review.ReviewHasIssues(results, findings)

	outcome, err := review.PublishPullRequestReview(review.PublishInput{
		Meta:      meta,
		Results:   results,
		DiffIndex: pullRequest.DiffIndex,
	})
	if err != nil {
		fmt.Println(reviewRed(i18n.T("review.prPublishFailed", map[string]any{"number": meta.Number, "message": err.Error()})))
		issuesFound = true
	} else {
		fmt.Println(i18n.T("review.prPublishSummary", map[string]any{"number": meta.Number, "inline": outcome.InlineComments}))
	}

	if check {
		if err := review.PostReviewCheckRun(review.CheckRunInput{Meta: meta, Results: results, Findings: findings}); err != nil {
			fmt.Println(reviewRed(i18n.T("review.prCheckFailed", map[string]any{"message": err.Error()})))
			issuesFound = true
		} else {
			conclusion := "success"
			if issuesFound {
				conclusion = "failure"
			}
			fmt.Println(i18n.T("review.prCheckPosted", map[string]any{"conclusion": conclusion}))
		}
	}
	return issuesFound
}

func outputReviewResults(results []review.ReviewResult, options ReviewOptions, issuesFound bool) int {
	format := "text"
	if options.Format == "json" {
		format = "json"
	}
	report := review.RenderReport(results, review.RenderOptions{Format: format})

	code := 0
	if issuesFound {
		code = 1
	}

	if options.Patch {
		patches := make([]string, 0)
		for _, result := range results {
			if strings.TrimSpace(result.Patch) != "" {
				patches = append(patches, result.Patch)
			}
		}
		fmt.Print(strings.Join(patches, "\n"))
		return code
	}

	fmt.Println("\n" + report)
	if options.Fix {
		fmt.Println(reviewDim(i18n.T("review.applyingFixes", nil)))
		applyPatches(results)
	}
	return code
}

// Review 是 review 子命令的主处理函数；返回进程退出码。
func Review(options ReviewOptions) int {
	startup.ConfigureConsoleForHeadless(false)

	hubShaped := make([]string, 0)
	for _, agentName := range options.ReviewAgents {
		if !review.IsLocalPath(agentName) {
			hubShaped = append(hubShaped, agentName)
		}
	}
	if len(hubShaped) > 0 {
		fmt.Println(reviewRed(i18n.T("review.hubUnavailable", map[string]any{"names": strings.Join(hubShaped, ", ")})))
		return 1
	}

	if options.Verbose {
		coreutil.SessionLog.SetLevel("debug")
	}

	props := &review.ReviewProgressProps{Checks: []review.ReviewState{}, Loading: true}
	var uiMu sync.Mutex
	rerender, unmountUI := mountProgressUI(props, options)
	defer review.KillTrackedWorkers()

	resolved, err := resolveReviewTarget(options)
	if err != nil {
		unmountUI()
		fmt.Println(reviewRed(err.Error()))
		return 1
	}
	diffContext := resolved.diffContext

	if strings.TrimSpace(diffContext.Diff) == "" && len(diffContext.ChangedFiles) == 0 {
		unmountUI()
		fmt.Println(reviewYellow(i18n.T("review.noChanges", nil)))
		return 0
	}

	props.BaseBranch = diffContext.BaseBranch
	props.ChangedFileCount = len(diffContext.ChangedFiles)
	rerender()

	reviews, err := review.ResolveReviews(options.ReviewAgents...)
	if err != nil {
		unmountUI()
		fmt.Println(reviewRed(err.Error()))
		return 1
	}
	if len(reviews) == 0 {
		unmountUI()
		fmt.Println(reviewYellow(i18n.T("review.none", nil)))
		return 0
	}

	reviewStates := make([]review.ReviewState, 0, len(reviews))
	for _, entry := range reviews {
		reviewStates = append(reviewStates, review.ReviewState{Name: entry.Name, Status: "pending"})
	}
	props.Checks = reviewStates
	props.Loading = false
	rerender()

	updateState := func(index int, mutate func(*review.ReviewState)) {
		uiMu.Lock()
		mutate(&reviewStates[index])
		uiMu.Unlock()
		uiMu.Lock()
		snapshot := append([]review.ReviewState{}, reviewStates...)
		props.Checks = snapshot
		uiMu.Unlock()
		rerender()
	}

	runSingleReview := func(resolvedReview review.ResolvedReview, index int) review.ReviewResult {
		startTime := time.Now()
		worktreePath := ""
		ctx := context.Background()

		failResult := func(err error) review.ReviewResult {
			duration := time.Since(startTime).Seconds()
			updateState(index, func(state *review.ReviewState) {
				state.Status = "error"
				state.Duration = &duration
			})
			message := err.Error()
			if message == "" {
				message = fmt.Sprint(err)
			}
			return review.ReviewResult{
				Agent:    resolvedReview.Source,
				Name:     resolvedReview.Name,
				Status:   "error",
				Patch:    "",
				Output:   "",
				Duration: duration,
				Error:    message,
			}
		}

		startMillis := time.Now().UnixMilli()
		updateState(index, func(state *review.ReviewState) {
			state.Status = "running"
			state.StartTime = &startMillis
		})

		worktreeOptions := review.WorktreeOptions{}
		if resolved.pullRequest != nil && resolved.worktreeRef != nil {
			worktreeOptions.Ref = *resolved.worktreeRef
			include := false
			worktreeOptions.IncludeWorkingTree = &include
		} else if resolved.target != nil {
			targetOptions := review.WorktreeOptionsForTarget(*resolved.target)
			if targetOptions.Ref != nil {
				worktreeOptions.Ref = *targetOptions.Ref
			}
			worktreeOptions.IncludeWorkingTree = targetOptions.IncludeWorkingTree
		}

		createdPath, err := review.CreateWorktree(ctx, index, worktreeOptions)
		if err != nil {
			return failResult(err)
		}
		worktreePath = createdPath
		defer review.CleanupWorktree(ctx, worktreePath)

		workerResult := runReviewInWorker(resolvedReview.Source, worktreePath, diffContext, options)
		status := "pass"
		if workerResult.Error != "" {
			status = "error"
		} else if strings.TrimSpace(workerResult.Patch) != "" {
			status = "fail"
		}
		duration := time.Since(startTime).Seconds()
		updateState(index, func(state *review.ReviewState) {
			state.Status = status
			state.Duration = &duration
		})
		return review.ReviewResult{
			Agent:    resolvedReview.Source,
			Name:     resolvedReview.Name,
			Status:   status,
			Patch:    workerResult.Patch,
			Output:   workerResult.AgentOutput,
			Duration: duration,
			Error:    workerResult.Error,
		}
	}

	results := make([]review.ReviewResult, 0, len(reviews))
	if options.FailFast {
		for i, entry := range reviews {
			result := runSingleReview(entry, i)
			results = append(results, result)
			if result.Status == "fail" || result.Status == "error" {
				break
			}
		}
	} else {
		ordered := make([]review.ReviewResult, len(reviews))
		var waitGroup sync.WaitGroup
		for i, entry := range reviews {
			waitGroup.Add(1)
			go func(index int, resolvedReview review.ResolvedReview) {
				defer waitGroup.Done()
				ordered[index] = runSingleReview(resolvedReview, index)
			}(i, entry)
		}
		waitGroup.Wait()
		results = append(results, ordered...)
	}

	unmountUI()

	findings := review.CollectReviewFindings(results)
	issuesFound := false
	if resolved.pullRequest != nil {
		issuesFound = publishToPullRequest(resolved.pullRequest, results, options.Check)
	} else {
		issuesFound = review.ReviewHasIssues(results, findings)
	}

	return outputReviewResults(results, options, issuesFound)
}
