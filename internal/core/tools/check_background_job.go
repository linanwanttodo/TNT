// 文件用途：CheckBackgroundJob 工具：查看后台任务状态/输出，可阻塞等待完成，
// 或列出本会话启动的任务。
//
// 来源：core/tools/checkBackgroundJob.ts
package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

const (
	checkBackgroundPollIntervalMs = 250
	checkBackgroundMaxBlockMs     = 120_000
)

// BackgroundJob 是后台任务的状态快照。
type BackgroundJob struct {
	ID        string
	Status    string
	Command   string
	Output    string
	StartTime time.Time
	EndTime   time.Time
	HasEnd    bool
	ExitCode  *int
	Error     string
}

// BackgroundJobServicePort 是后台任务服务端口。
type BackgroundJobServicePort interface {
	GetJobsForSession(sessionID string) []BackgroundJob
	RefreshJob(ctx context.Context, jobID, sessionID string) *BackgroundJob
}

// backgroundJobServiceHook 注入后台任务服务；对应批次落盘后改为直接调用。
var backgroundJobServiceHook func() BackgroundJobServicePort

// SetBackgroundJobServiceHook 注入后台任务服务（宿主在启动时接线）。
func SetBackgroundJobServiceHook(hook func() BackgroundJobServicePort) {
	backgroundJobServiceHook = hook
}

func checkBackgroundBlockedFor(raw any) int {
	value := 0.0
	if parsed, ok := asFloat(raw); ok && !math.IsNaN(parsed) && !math.IsInf(parsed, 0) {
		value = math.Floor(parsed)
	}
	if value < 0 {
		value = 0
	}
	if value > checkBackgroundMaxBlockMs {
		value = checkBackgroundMaxBlockMs
	}
	return int(value)
}

func describeBackgroundTTL(ms int64) string {
	minutes := int(math.Round(float64(ms) / 60000))
	if minutes >= 120 {
		return fmt.Sprintf("%d hours", int(math.Round(float64(minutes)/60)))
	}
	if minutes == 1 {
		return "1 minute"
	}
	return fmt.Sprintf("%d minutes", minutes)
}

func backgroundJobSummary(job BackgroundJob) map[string]any {
	command := job.Command
	if len([]rune(command)) > 50 {
		command = string([]rune(command)[:50]) + "..."
	}
	summary := map[string]any{
		"id":         job.ID,
		"status":     job.Status,
		"command":    command,
		"started_at": job.StartTime.UTC().Format("2006-01-02T15:04:05.000Z"),
	}
	if job.ExitCode != nil {
		summary["exit_code"] = *job.ExitCode
	}
	return summary
}

// CheckBackgroundJobTool 是 CheckBackgroundJob 工具定义。
var CheckBackgroundJobTool = &Tool{
	Name:        "CheckBackgroundJob",
	DisplayName: "Check Background Job",
	Description: `Check the status and output of a background job.
Returns the current status, exit code (if finished), and all available output.
If the job is still running, returns partial output with "running" status.
Pass block_until_ms to wait for the job to finish before returning.
Leave job_id out to list the jobs this session started, with their status.`,
	Parameters: ToolParametersSchema{
		Type: "object",
		Properties: map[string]ParameterSchema{
			"job_id": {
				Type:        "string",
				Description: "The ID of the background job to check (e.g., bg-1-1234567890); omit to list the jobs this session started",
			},
			"block_until_ms": {
				Type:        "number",
				Description: "Wait up to this many milliseconds for a running job to finish before returning. Capped at 120000.",
			},
		},
	},
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySelf,
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		ctx := context.Background()
		if runCtx != nil && runCtx.Signal != nil {
			ctx = runCtx.Signal
		}
		sessionID := ""
		if services, ok := engine.TryEngineServices(ctx); ok && services != nil {
			sessionID = engine.CurrentEngineSessionID(ctx)
		}
		var service BackgroundJobServicePort
		if backgroundJobServiceHook != nil {
			service = backgroundJobServiceHook()
		}
		if service == nil {
			return `{"error":"Error: background job service is unavailable","why":"no background job service is attached to this host","next_step":"run the command in the foreground instead"}`, nil
		}
		jobID, _ := args["job_id"].(string)
		if jobID == "" {
			jobs := service.GetJobsForSession(sessionID)
			summaries := make([]map[string]any, 0, len(jobs))
			for _, job := range jobs {
				summaries = append(summaries, backgroundJobSummary(job))
			}
			encoded, _ := json.Marshal(map[string]any{"jobs": summaries})
			return string(encoded), nil
		}
		job := service.RefreshJob(ctx, jobID, sessionID)
		if job == nil {
			jobs := service.GetJobsForSession(sessionID)
			available := make([]map[string]any, 0, len(jobs))
			for _, candidate := range jobs {
				available = append(available, backgroundJobSummary(candidate))
			}
			payload := map[string]any{
				"error":          fmt.Sprintf("Error: job %s not found", jobID),
				"why":            "no background job with that ID exists in this session; it may belong to an earlier session or have been mistyped",
				"next_step":      "use one of the available_jobs IDs below, or omit job_id to list this session's jobs",
				"available_jobs": available,
			}
			encoded, _ := json.Marshal(payload)
			return string(encoded), nil
		}
		blockMs := checkBackgroundBlockedFor(args["block_until_ms"])
		waitStarted := time.Now()
		waited := int64(0)
		for blockMs > 0 && (job.Status == "running" || job.Status == "pending") {
			remaining := int64(blockMs) - time.Since(waitStarted).Milliseconds()
			if remaining <= 0 {
				break
			}
			delay := int64(checkBackgroundPollIntervalMs)
			if remaining < delay {
				delay = remaining
			}
			select {
			case <-ctx.Done():
				return nil, ThrowIfAborted(ctx)
			case <-time.After(time.Duration(delay) * time.Millisecond):
			}
			refreshed := service.RefreshJob(ctx, jobID, sessionID)
			if refreshed == nil {
				break
			}
			job = refreshed
			waited = time.Since(waitStarted).Milliseconds()
		}

		inlineBudget := inlineToolResultMaxChars() - 1000
		if inlineBudget < 500 {
			inlineBudget = 500
		}
		truncation := util.TruncateOutputFromStart(job.Output, util.TruncationLimits{
			MaxChars: inlineBudget,
			MaxLines: math.MaxInt32,
		})
		result := map[string]any{
			"job_id":     job.ID,
			"status":     job.Status,
			"command":    job.Command,
			"output":     truncation.Output,
			"started_at": job.StartTime.UTC().Format("2006-01-02T15:04:05.000Z"),
		}
		if truncation.WasTruncated {
			result["output_truncated"] = true
			result["output_characters"] = len([]rune(job.Output))
			if spillPath := SpillToolOutput("CheckBackgroundJob", job.Output); spillPath != nil {
				result["full_output_path"] = *spillPath
			}
		}
		if job.HasEnd || !job.EndTime.IsZero() {
			result["ended_at"] = job.EndTime.UTC().Format("2006-01-02T15:04:05.000Z")
			result["duration_seconds"] = int(math.Round(float64(job.EndTime.Unix() - job.StartTime.Unix())))
		}
		if job.ExitCode != nil {
			result["exit_code"] = *job.ExitCode
		}
		if job.Error != "" {
			result["error"] = job.Error
		}
		if waited > 0 {
			result["waited_ms"] = waited
		}
		if waited > 0 && (job.Status == "running" || job.Status == "pending") {
			if services, ok := engine.TryEngineServices(ctx); ok && services != nil && services.Model != nil {
				state := services.Model.GetState()
				provider := ""
				modelName := ""
				if state.Model != nil {
					provider = state.Model.Provider
					modelName = state.Model.Model
				}
				policy := apis.ResolveCachePolicy(provider, modelName, "", apis.CachePolicyOptions{})
				if policy.TtlMs > 0 {
					result["prompt_cache_ttl_seconds"] = int(math.Round(float64(policy.TtlMs) / 1000))
					result["cache_hint"] = fmt.Sprintf(
						"This provider's prompt cache lasts about %s; waiting longer than that means the next request re-writes the prefix.",
						describeBackgroundTTL(policy.TtlMs),
					)
				}
			}
		}
		encoded, err := json.MarshalIndent(result, "", "  ")
		if err != nil {
			return nil, err
		}
		return string(encoded), nil
	},
}
