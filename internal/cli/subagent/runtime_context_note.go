// 文件用途：模型看不到的自身运行时上下文，每条用户消息说一次：当前墙钟时间、
// 会话已占用的上下文窗口比例、以及正在并行运行的任务。该注记跟在缓存前缀后的
// 最新用户消息里，只占一行，绝不改写 provider 会缓存的前缀部分。
//
// 每一段都只在能诚实说出时才出现：上下文段使用 provider 对同一前缀上次请求的
// 测量值，没有测量值前保持沉默；任务段没有运行中的任务时保持沉默，所以普通对话
// 只带时钟。
//
// 来源：extensions/cli/src/subagent/runtimeContextNote.ts
package subagent

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/cache"
	"github.com/linanwanttodo/TNT/internal/core/compaction"
	"github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
)

// LiveRunTypeCount 是按 agent 类型聚合的在跑派发数量（按首次出现顺序）。
type LiveRunTypeCount struct {
	Type  string
	Count int
}

// SessionTeamRunMember 是团队运行中的一个成员状态。
type SessionTeamRunMember struct {
	Status string
}

// SessionTeamRun 是当前会话里的团队运行摘要。
type SessionTeamRun struct {
	Team    string
	Mode    string
	Status  string
	Members []SessionTeamRunMember
}

// 以下是 core/subagent/liveRuns 与 core/session 尚未落盘时的注入点。
//
// shortcut: batch 15.1 的 core/subagent/liveRuns 与 batch 14 的 core/session
// 尚未落盘；落盘后在此接入 liveSubagentRuns / getSessionTeamRuns。
var (
	// LiveSubagentRunsHook 返回当前在跑的子代理派发按类型聚合的数量。
	LiveSubagentRunsHook func() []LiveRunTypeCount
	// GetSessionTeamRunsHook 返回当前会话的团队运行列表。
	GetSessionTeamRunsHook func() []SessionTeamRun
)

// RuntimeContextNoteInput 是 RuntimeContextNote 的入参。
type RuntimeContextNoteInput struct {
	Model *schemas.ModelConfig
	Now   time.Time
}

// rounded 取整到百位，因为这里的每个数字本来就只是估算。
func roundedTokens(tokens int) int {
	rounded := math.Round(float64(tokens)/100) * 100
	if rounded < 0 {
		return 0
	}
	return int(rounded)
}

// ClockSegment 返回本地时间、星期、时区与时段。
func ClockSegment(now time.Time) string {
	_, offsetSeconds := now.Zone()
	offsetMinutes := offsetSeconds / 60
	sign := "+"
	if offsetMinutes < 0 {
		sign = "-"
	}
	absMinutes := offsetMinutes
	if absMinutes < 0 {
		absMinutes = -absMinutes
	}
	offsetHours := absMinutes / 60
	offsetRest := absMinutes % 60
	zone := fmt.Sprintf("UTC%s%d", sign, offsetHours)
	if offsetRest != 0 {
		zone += fmt.Sprintf(":%02d", offsetRest)
	}
	weekday := now.Weekday().String()
	local := fmt.Sprintf("%04d-%02d-%02d %02d:%02d",
		now.Year(), int(now.Month()), now.Day(), now.Hour(), now.Minute())
	return fmt.Sprintf("Local time: %s, %s (%s, %s)", local, weekday, zone, periodOfDay(now.Hour()))
}

func periodOfDay(hour int) string {
	if hour >= 22 || hour < 5 {
		return "night"
	}
	if hour < 12 {
		return "morning"
	}
	if hour < 18 {
		return "afternoon"
	}
	return "evening"
}

// configYAMLToUtilsModelConfig 把 config-yaml 的模型配置转成 tokenizer 使用的最小视图。
func configYAMLToUtilsModelConfig(model schemas.ModelConfig) utils.ModelConfig {
	out := utils.ModelConfig{
		Name:          model.Name,
		Model:         model.Model,
		Provider:      model.Provider,
		ContextLength: model.ContextLength,
		MaxTokens:     model.MaxTokens,
	}
	if model.DefaultCompletionOptions != nil {
		out.DefaultCompletionOptions = &utils.ModelCompletionOptions{
			ContextLength: model.DefaultCompletionOptions.ContextLength,
			MaxTokens:     model.DefaultCompletionOptions.MaxTokens,
		}
	}
	return out
}

func contextSegment(model *schemas.ModelConfig) string {
	if model == nil {
		return ""
	}
	prefixKey := ""
	if key := cache.CurrentPromptCacheKey(); key != nil {
		prefixKey = *key
	}
	measured := compaction.MeasuredRequestFor(prefixKey)
	if measured == nil {
		return ""
	}
	limit := utils.GetModelContextLimit(configYAMLToUtilsModelConfig(*model), nil)
	if limit <= 0 {
		return ""
	}
	percent := int(math.Round(float64(measured.PromptTokens) / float64(limit) * 100))
	if percent > 100 {
		percent = 100
	}
	remaining := limit - measured.PromptTokens
	if remaining < 0 {
		remaining = 0
	}
	return fmt.Sprintf("Context window: about %d of %d tokens used (%d%%), about %d remaining",
		roundedTokens(measured.PromptTokens), roundedTokens(limit), percent, roundedTokens(remaining))
}

func tasksSegment() string {
	var parts []string
	if LiveSubagentRunsHook != nil {
		byType := LiveSubagentRunsHook()
		count := 0
		for _, entry := range byType {
			count += entry.Count
		}
		if count > 0 {
			if count == 1 {
				names := make([]string, 0, len(byType))
				for _, entry := range byType {
					names = append(names, entry.Type)
				}
				parts = append(parts, fmt.Sprintf("1 subagent dispatch running (%s)", strings.Join(names, ", ")))
			} else {
				counts := make([]string, 0, len(byType))
				for _, entry := range byType {
					counts = append(counts, fmt.Sprintf("%d %s", entry.Count, entry.Type))
				}
				parts = append(parts, fmt.Sprintf("%d subagent dispatches running (%s)", count, strings.Join(counts, ", ")))
			}
		}
	}
	if GetSessionTeamRunsHook != nil {
		for _, run := range GetSessionTeamRunsHook() {
			if run.Status != "running" {
				continue
			}
			working := 0
			for _, member := range run.Members {
				if member.Status == "running" {
					working++
				}
			}
			parts = append(parts, fmt.Sprintf("team \"%s\" run active (%d of %d members working, mode %s)",
				run.Team, working, len(run.Members), run.Mode))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "Running now: " + strings.Join(parts, "; ")
}

// RuntimeContextNote 组装一条运行时上下文注记。
func RuntimeContextNote(input RuntimeContextNoteInput) string {
	now := input.Now
	if now.IsZero() {
		now = time.Now()
	}
	segments := make([]string, 0, 3)
	segments = append(segments, ClockSegment(now))
	if segment := contextSegment(input.Model); segment != "" {
		segments = append(segments, segment)
	}
	if segment := tasksSegment(); segment != "" {
		segments = append(segments, segment)
	}
	return "Runtime context: " + strings.Join(segments, " ")
}
