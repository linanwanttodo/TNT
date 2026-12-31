// 文件用途：CheckBackgroundJob 工具测试：轮询任务、阻塞等待、等待超时缓存提示、会话任务列表、
// 空列表、超大输出落盘、未知任务 ID、已完成任务立即返回、跨会话隔离。
//
// 来源：extensions/cli/src/tools/checkBackgroundJob.test.ts
package tools_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/services"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

func t247BgServices(sessionID string) *engine.EngineServices {
	return &engine.EngineServices{
		SessionID: func() string { return sessionID },
		Model: t247ModelPort{state: engine.ModelState{Model: &utils.ModelConfig{
			Name: "test-model", Provider: "anthropic", Model: "claude-sonnet-4-5",
		}}},
	}
}

func t247BgRun(t *testing.T, args map[string]any, sessionID string) map[string]any {
	t.Helper()
	var text string
	engine.RunWithEngineServices(context.Background(), t247BgServices(sessionID), func(ctx context.Context) {
		result, err := tools.CheckBackgroundJobTool.Run(args, &tools.ToolRunContext{Signal: ctx})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		text = tools.ToolResultContent(result)
	})
	var parsed map[string]any
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		t.Fatalf("result %q is not JSON: %v", text, err)
	}
	return parsed
}

func t247BgJob(t *testing.T, command string, poll func() (services.PolledJobResult, error), sessionID string) *services.BackgroundJob {
	t.Helper()
	job := services.BackgroundJobServiceInstance.RegisterPolledJob(
		command,
		services.PolledJob{Poll: poll},
		sessionID,
		"",
		services.BackgroundJobPolled,
	)
	if job == nil {
		t.Fatal("could not register polled job")
	}
	return job
}

func t247BgFinish(code int) *int { return &code }

func TestT247CheckBackgroundJob(t *testing.T) {
	service := services.BackgroundJobServiceInstance
	t.Cleanup(func() { service.CancelPolledJobs("") })

	t.Run("polls a terminal-backed job before reporting it", func(t *testing.T) {
		job := t247BgJob(t, "sleep 1", func() (services.PolledJobResult, error) {
			return services.PolledJobResult{Done: true, Output: "finished\n", ExitCode: t247BgFinish(0)}, nil
		}, "session-1")
		result := t247BgRun(t, map[string]any{"job_id": job.ID}, "session-1")
		if result["status"] != "completed" || result["output"] != "finished\n" || result["exit_code"] != float64(0) {
			t.Fatalf("result = %#v", result)
		}
	})

	t.Run("waits for a running job and returns as soon as it finishes", func(t *testing.T) {
		polls := 0
		job := t247BgJob(t, "sleep 1", func() (services.PolledJobResult, error) {
			polls++
			if polls >= 2 {
				return services.PolledJobResult{Done: true, Output: "done\n", ExitCode: t247BgFinish(0)}, nil
			}
			return services.PolledJobResult{Done: false, Output: ""}, nil
		}, "session-1")
		started := time.Now()
		result := t247BgRun(t, map[string]any{"job_id": job.ID, "block_until_ms": float64(3000)}, "session-1")
		if result["status"] != "completed" {
			t.Fatalf("status = %v", result["status"])
		}
		if polls < 2 {
			t.Fatalf("polls = %d, want >= 2", polls)
		}
		waited, _ := result["waited_ms"].(float64)
		if waited <= 0 || waited > float64(time.Since(started).Milliseconds()) {
			t.Fatalf("waited_ms = %v", result["waited_ms"])
		}
		if _, present := result["cache_hint"]; present {
			t.Fatalf("cache_hint should be absent: %#v", result)
		}
	})

	t.Run("warns how long the cache survives when a job outlasts the wait", func(t *testing.T) {
		t.Setenv("TNT_CACHE_RETENTION", "")
		job := t247BgJob(t, "sleep 60", func() (services.PolledJobResult, error) {
			return services.PolledJobResult{Done: false, Output: "partial\n"}, nil
		}, "session-1")
		result := t247BgRun(t, map[string]any{"job_id": job.ID, "block_until_ms": float64(200)}, "session-1")
		if result["status"] != "running" || result["output"] != "partial\n" {
			t.Fatalf("result = %#v", result)
		}
		if _, ok := result["waited_ms"].(float64); !ok {
			t.Fatalf("waited_ms missing: %#v", result)
		}
		if result["prompt_cache_ttl_seconds"] != float64(3600) {
			t.Fatalf("prompt_cache_ttl_seconds = %v", result["prompt_cache_ttl_seconds"])
		}
		hint, _ := result["cache_hint"].(string)
		if !strings.Contains(hint, "60 minutes") {
			t.Fatalf("cache_hint = %q", hint)
		}
	})

	t.Run("lists the session's jobs when asked without an id", func(t *testing.T) {
		// 任务服务是进程级单例，会话 ID 按次唯一，避免重复运行看到上一轮的记录。
		sessionID := fmt.Sprintf("session-list-%d", time.Now().UnixNano())
		finished := t247BgJob(t, "ls -la", func() (services.PolledJobResult, error) {
			return services.PolledJobResult{Done: true, Output: "out\n", ExitCode: t247BgFinish(0)}, nil
		}, sessionID)
		running := t247BgJob(t, "npm test", func() (services.PolledJobResult, error) {
			return services.PolledJobResult{Done: false, Output: "still going\n"}, nil
		}, sessionID)
		t247BgRun(t, map[string]any{"job_id": finished.ID}, sessionID)
		result := t247BgRun(t, map[string]any{}, sessionID)
		jobs, _ := result["jobs"].([]any)
		ids := []string{}
		statuses := map[string]any{}
		exitCodes := map[string]any{}
		for _, raw := range jobs {
			entry, _ := raw.(map[string]any)
			id, _ := entry["id"].(string)
			ids = append(ids, id)
			statuses[id] = entry["status"]
			exitCodes[id] = entry["exit_code"]
		}
		if len(ids) != 2 || ids[0] != finished.ID || ids[1] != running.ID {
			t.Fatalf("ids = %v", ids)
		}
		if statuses[finished.ID] != "completed" || exitCodes[finished.ID] != float64(0) {
			t.Fatalf("finished summary = %#v", statuses[finished.ID])
		}
		if statuses[running.ID] != "running" {
			t.Fatalf("running summary = %#v", statuses[running.ID])
		}
	})

	t.Run("says there are none when the session has not started a job", func(t *testing.T) {
		result := t247BgRun(t, map[string]any{}, fmt.Sprintf("session-empty-%d", time.Now().UnixNano()))
		jobs, ok := result["jobs"].([]any)
		if !ok || len(jobs) != 0 || len(result) != 1 {
			t.Fatalf("result = %#v", result)
		}
	})

	t.Run("caps a huge job output inline and spills the whole of it", func(t *testing.T) {
		globalDir := t.TempDir()
		t.Setenv("TNT_GLOBAL_DIR", globalDir)
		huge := strings.Repeat("x", 60000) + "\nthe end\n"
		job := t247BgJob(t, "cat bundle.js", func() (services.PolledJobResult, error) {
			return services.PolledJobResult{Done: true, Output: huge, ExitCode: t247BgFinish(0)}, nil
		}, "session-spill")
		result := t247BgRun(t, map[string]any{"job_id": job.ID}, "session-spill")
		output, _ := result["output"].(string)
		if len(output) >= 25000 {
			t.Fatalf("output length = %d", len(output))
		}
		if !strings.Contains(output, "the end") {
			t.Fatalf("output tail missing: %q", output)
		}
		if result["output_truncated"] != true || result["output_characters"] != float64(len(huge)) {
			t.Fatalf("truncation fields = %#v", result)
		}
		fullPath, _ := result["full_output_path"].(string)
		content, err := os.ReadFile(fullPath)
		if err != nil {
			t.Fatal(err)
		}
		if string(content) != huge {
			t.Fatalf("spilled output differs")
		}
	})

	t.Run("structures an unknown job id with the way back", func(t *testing.T) {
		result := t247BgRun(t, map[string]any{"job_id": "bg-nope"}, "session-1")
		message, _ := result["error"].(string)
		if !strings.Contains(message, "Error: job bg-nope not found") {
			t.Fatalf("error = %q", message)
		}
		next, _ := result["next_step"].(string)
		if !strings.Contains(next, "omit job_id") {
			t.Fatalf("next_step = %q", next)
		}
	})

	t.Run("returns immediately when a finished job is checked", func(t *testing.T) {
		job := t247BgJob(t, "true", func() (services.PolledJobResult, error) {
			return services.PolledJobResult{Done: true, Output: "ok\n", ExitCode: t247BgFinish(0)}, nil
		}, "session-1")
		result := t247BgRun(t, map[string]any{"job_id": job.ID, "block_until_ms": float64(5000)}, "session-1")
		if result["status"] != "completed" {
			t.Fatalf("status = %v", result["status"])
		}
		if _, present := result["waited_ms"]; present {
			t.Fatalf("waited_ms should be absent: %#v", result)
		}
		if _, present := result["cache_hint"]; present {
			t.Fatalf("cache_hint should be absent: %#v", result)
		}
	})

	t.Run("does not expose another session's job to a hosted session", func(t *testing.T) {
		job := t247BgJob(t, "cat ~/.aws/credentials", func() (services.PolledJobResult, error) {
			return services.PolledJobResult{Done: true, Output: "secret output\n", ExitCode: t247BgFinish(0)}, nil
		}, "session-a")
		checked := t247BgRun(t, map[string]any{"job_id": job.ID}, "session-b")
		message, _ := checked["error"].(string)
		if !strings.Contains(message, "not found") {
			t.Fatalf("error = %q", message)
		}
		encoded, _ := json.Marshal(checked)
		if strings.Contains(string(encoded), "secret output") || strings.Contains(string(encoded), "credentials") {
			t.Fatalf("leaked: %s", encoded)
		}
		if available, ok := checked["available_jobs"].([]any); !ok || len(available) != 0 {
			t.Fatalf("available_jobs = %#v", checked["available_jobs"])
		}
		listed := t247BgRun(t, map[string]any{}, "session-b")
		jobs, ok := listed["jobs"].([]any)
		if !ok || len(jobs) != 0 {
			t.Fatalf("listed = %#v", listed)
		}
		own := t247BgRun(t, map[string]any{"job_id": job.ID}, "session-a")
		if own["status"] != "completed" || own["output"] != "secret output\n" {
			t.Fatalf("own = %#v", own)
		}
	})
	_ = filepath.Join
}
