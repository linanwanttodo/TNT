// 进程优雅退出：刷日志、清理后台任务、上报元数据，并按未处理错误调整退出码。
//
// 来源：core/utils/exit.ts
package utils

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// UpdateAgentMetadataOptions 是更新 agent 元数据的选项。
type UpdateAgentMetadataOptions struct {
	History    []core.ChatHistoryItem
	IsComplete bool
}

// SessionUsage 是当前会话的用量汇总。
type SessionUsage struct {
	TotalCost        float64
	PromptTokens     int
	CompletionTokens int
	CachedTokens     int
	CacheWriteTokens int
}

// 以下钩子由尚未落盘的对应批次注册，避免 exit 反向依赖它们：
// 后台任务清理（16.2 JobManager）、遥测刷写（09.2 telemetryService）、
// 会话用量（14.2 session）。未注册时对应步骤跳过。
var (
	// ExitRunningJobs 返回正在运行的后台任务数。
	ExitRunningJobs func() int
	// ExitKillAllJobs 杀掉所有后台任务。
	ExitKillAllJobs func()
	// ExitTelemetryShutdown 刷写并关闭遥测。
	ExitTelemetryShutdown func() error
	// ExitSessionUsage 返回会话用量。
	ExitSessionUsage func() SessionUsage
)

// collectDiffStats 收集 diff 统计并写入元数据，返回是否有改动。
func collectDiffStats(metadata map[string]any) bool {
	snapshot, err := GetGitDiffSnapshot(context.Background())
	if err != nil {
		util.GetLogger().Debug("Failed to calculate diff stats (non-critical)", err)
		return false
	}
	if snapshot.RepoFound && snapshot.Diff != "" {
		stats := CalculateDiffStats(snapshot.Diff)
		if stats.Additions > 0 || stats.Deletions > 0 {
			metadata["additions"] = stats.Additions
			metadata["deletions"] = stats.Deletions
			return true
		}
	}
	return false
}

// collectSummary 从会话历史提取摘要并写入元数据。
func collectSummary(metadata map[string]any, history []core.ChatHistoryItem) {
	if len(history) == 0 {
		return
	}
	if summary := ExtractSummary(history); summary != nil && *summary != "" {
		metadata["summary"] = *summary
	}
}

// collectSessionUsage 取会话用量并写入元数据。
func collectSessionUsage(metadata map[string]any) {
	if ExitSessionUsage == nil {
		return
	}
	usage := ExitSessionUsage()
	if usage.TotalCost > 0 {
		rounded := usage.TotalCost * 1e6
		if rounded < 0 {
			rounded -= 0.5
		} else {
			rounded += 0.5
		}
		entry := map[string]any{
			"totalCost":        float64(int64(rounded)) / 1e6,
			"promptTokens":     usage.PromptTokens,
			"completionTokens": usage.CompletionTokens,
		}
		if usage.CachedTokens != 0 {
			entry["cachedTokens"] = usage.CachedTokens
		}
		if usage.CacheWriteTokens != 0 {
			entry["cacheWriteTokens"] = usage.CacheWriteTokens
		}
		metadata["usage"] = entry
	}
}

// UpdateAgentMetadata 更新控制面上的 agent 会话元数据（非关键，失败只记日志）。
func UpdateAgentMetadata(history []core.ChatHistoryItem, isComplete bool) {
	log := util.GetLogger()
	agentID := GetAgentIDFromArgs()
	if agentID == "" {
		log.Debug("No agent ID found, skipping metadata update")
		return
	}
	metadata := map[string]any{}
	hasChanges := collectDiffStats(metadata)
	if isComplete {
		metadata["isComplete"] = true
		metadata["hasChanges"] = hasChanges
	}
	collectSummary(metadata, history)
	collectSessionUsage(metadata)
	if len(metadata) > 0 {
		PostAgentMetadata(context.Background(), agentID, metadata)
	}
}

func verboseArgPresent() bool {
	for _, arg := range os.Args[1:] {
		if arg == "--verbose" {
			return true
		}
	}
	return false
}

// formatWithCommas 复刻 JS 的 toLocaleString() 千分位输出。
func formatWithCommas(value int) string {
	raw := strconv.Itoa(value)
	negative := strings.HasPrefix(raw, "-")
	if negative {
		raw = raw[1:]
	}
	var builder strings.Builder
	first := len(raw) % 3
	if first == 0 {
		first = 3
	}
	for i := 0; i < len(raw); i++ {
		if i > 0 && (i-first)%3 == 0 {
			builder.WriteByte(',')
		}
		builder.WriteByte(raw[i])
	}
	if negative {
		return "-" + builder.String()
	}
	return builder.String()
}

// displaySessionUsage 在 verbose 模式下打印会话用量明细。
func displaySessionUsage() {
	if !verboseArgPresent() || ExitSessionUsage == nil {
		return
	}
	usage := ExitSessionUsage()
	if usage.TotalCost == 0 {
		return
	}
	log := util.GetLogger()
	separator := strings.Repeat("=", 60)
	log.Info("\n" + separator)
	log.Info("Session Usage Summary")
	log.Info(separator)
	log.Info(fmt.Sprintf("Total Cost: $%.6f", usage.TotalCost))
	log.Info("")
	log.Info("Token Usage:")
	log.Info(fmt.Sprintf("  Input Tokens:      %s", formatWithCommas(usage.PromptTokens)))
	log.Info(fmt.Sprintf("  Output Tokens:     %s", formatWithCommas(usage.CompletionTokens)))
	if usage.CachedTokens != 0 {
		log.Info(fmt.Sprintf("  Cache Read Tokens: %s", formatWithCommas(usage.CachedTokens)))
	}
	if usage.CacheWriteTokens != 0 {
		log.Info(fmt.Sprintf("  Cache Write Tokens: %s", formatWithCommas(usage.CacheWriteTokens)))
	}
	totalTokens := usage.PromptTokens + usage.CompletionTokens
	log.Info(fmt.Sprintf("  Total Tokens:      %s", formatWithCommas(totalTokens)))
	log.Info(separator + "\n")
}

// FlushableStream 对应 TS 的流抽象：WritableLength 返回已缓冲字节数，
// WriteFlush 写空串并在数据到达管道后调用回调。
type FlushableStream interface {
	WritableLength() int
	WriteFlush(callback func())
}

// FlushStream 等待已交给流的字节落到管道；最多等 timeoutMs。
// Windows 上 process.exit() 可能先于 stdout 排空导致截断，回调或超时是唯一可移植信号。
func FlushStream(stream FlushableStream, timeoutMs int) {
	if stream == nil || stream.WritableLength() == 0 {
		return
	}
	done := make(chan struct{})
	var once sync.Once
	finish := func() {
		once.Do(func() { close(done) })
	}
	timer := time.AfterFunc(time.Duration(timeoutMs)*time.Millisecond, finish)
	defer timer.Stop()
	func() {
		defer func() {
			if recover() != nil {
				finish()
			}
		}()
		stream.WriteFlush(finish)
	}()
	<-done
}

// GracefulExit 刷写遥测与日志后退出进程。
// 若出现过未处理错误且请求退出码为 0，则改用 1 表示进程遇到错误。
func GracefulExit(code int) {
	displaySessionUsage()

	if ExitRunningJobs != nil && ExitKillAllJobs != nil {
		if running := ExitRunningJobs(); running > 0 {
			util.GetLogger().Debug(fmt.Sprintf("Killing %d background job(s) on exit", running))
			func() {
				defer func() { _ = recover() }()
				ExitKillAllJobs()
			}()
		}
	}

	if ExitTelemetryShutdown != nil {
		func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					util.GetLogger().Debug("Telemetry shutdown error (ignored)", recovered)
				}
			}()
			_ = ExitTelemetryShutdown()
		}()
	}

	// CoreLogger 每行直接写文件，无缓冲区需要刷写；日志只是调试辅助，
	// 刷写失败也不得阻塞退出。

	finalCode := code
	if code == 0 && HadUnhandledError() {
		finalCode = 1
	}
	os.Exit(finalCode)
}
