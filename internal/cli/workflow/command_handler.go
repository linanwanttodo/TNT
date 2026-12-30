// 文件用途：`/workflow` 与 `/workflows` 斜杠命令的行为实现，与斜杠命令解析
// 分开，便于注入存储与派发做测试。
//
// 运行已保存 workflow 是两步确认：`/workflow <name>` 展示计划与一次性 token；
// `/workflow confirm <token>` 在后台启动运行（`/workflows` 可观察、
// `/workflow stop <runId>` 可取消）。自由文本任务永不直接执行——处理函数引导
// 用户去找主 agent，由主 agent 写脚本并在权限确认下调用 Workflow 工具。
//
// 来源：extensions/cli/src/workflow/commandHandler.ts
package workflow

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	coreworkflow "github.com/linanwanttodo/TNT/internal/core/workflow"
)

// WorkflowCommandDeps 是命令处理的可注入依赖。
type WorkflowCommandDeps struct {
	Dirs      *coreworkflow.SavedWorkflowDirs
	RunsDir   string
	Dispatch  coreworkflow.WorkflowDispatch
	Limits    *coreworkflow.WorkflowLimits
	Now       func() int64
	SkipPrune bool
}

type pendingConfirmation struct {
	name      string
	script    string
	args      any
	hasArgs   bool
	expiresAt int64
}

const confirmTTLMs = 5 * 60 * 1000

var (
	pendingMu sync.Mutex
	pending   = map[string]pendingConfirmation{}
)

// ClearPendingConfirmationsForTest 是测试缝：清空待确认项。
func ClearPendingConfirmationsForTest() {
	pendingMu.Lock()
	pending = map[string]pendingConfirmation{}
	pendingMu.Unlock()
}

// formatElapsed 输出 `1m 28s` / `40s` / `1h 2m`，用于 /workflows 的明细行。
func formatElapsed(ms int64) string {
	totalSeconds := int64(math.Round(float64(ms) / 1000))
	if totalSeconds < 0 {
		totalSeconds = 0
	}
	if totalSeconds < 60 {
		return fmt.Sprintf("%ds", totalSeconds)
	}
	minutes := totalSeconds / 60
	seconds := totalSeconds % 60
	if minutes < 60 {
		if seconds != 0 {
			return fmt.Sprintf("%dm %ds", minutes, seconds)
		}
		return fmt.Sprintf("%dm", minutes)
	}
	hours := minutes / 60
	rest := minutes % 60
	if rest != 0 {
		return fmt.Sprintf("%dh %dm", hours, rest)
	}
	return fmt.Sprintf("%dh", hours)
}

// formatTokens 输出 `56.9k` / `637.5k` / `1.2m`，与进度条风格一致。
func formatTokens(count int) string {
	if count < 1000 {
		return strconv.FormatInt(int64(math.Round(float64(count))), 10)
	}
	var value float64
	unit := "k"
	if count >= 1_000_000 {
		value = float64(count) / 1_000_000
		unit = "m"
	} else {
		value = float64(count) / 1000
	}
	if value == math.Trunc(value) {
		return fmt.Sprintf("%d%s", int64(value), unit)
	}
	return fmt.Sprintf("%.1f%s", value, unit)
}

// 运行中的 agent 静默这么久就标为 idle，与 GUI 一致。
const agentIdleThresholdMs = 10_000

// /workflows 中每次运行最多展示的 agent 行数，超过折叠为计数。
const maxAgentRows = 20

type runGroup struct {
	title    string
	hasTitle bool
	agents   []*coreworkflow.WorkflowAgentRecord
}

func formatPhaseHeader(group runGroup, now int64) string {
	settled := 0
	for _, agent := range group.agents {
		if agent.Status != "running" {
			settled++
		}
	}
	segments := []string{fmt.Sprintf("%s %d/%d", group.title, settled, len(group.agents))}
	tokenTotal := 0
	reported := 0
	for _, agent := range group.agents {
		if agent.Tokens > 0 || agent.CostUsd > 0 {
			reported++
			tokenTotal += agent.Tokens
		}
	}
	if reported > 0 {
		segments = append(segments, fmt.Sprintf("%s tokens", formatTokens(tokenTotal)))
	}
	if len(group.agents) > 0 {
		start := group.agents[0].StartedAt
		end := now
		if group.agents[0].FinishedAt != 0 {
			end = group.agents[0].FinishedAt
		}
		for _, agent := range group.agents[1:] {
			if agent.StartedAt < start {
				start = agent.StartedAt
			}
			finish := now
			if agent.FinishedAt != 0 {
				finish = agent.FinishedAt
			}
			if finish > end {
				end = finish
			}
		}
		segments = append(segments, formatElapsed(end-start))
	}
	return "  " + strings.Join(segments, " · ")
}

func formatAgentRow(agent *coreworkflow.WorkflowAgentRecord, now int64) string {
	label := agent.Label
	if label == "" {
		label = agent.AgentType
	}
	if label == "" {
		label = agent.ID
	}
	segments := []string{label}
	if agent.Model != "" {
		segments = append(segments, agent.Model)
	}
	if agent.Tokens > 0 || agent.CostUsd > 0 {
		segments = append(segments, fmt.Sprintf("%s tokens", formatTokens(agent.Tokens)))
	}
	if len(agent.ToolCalls) > 0 {
		suffix := "s"
		if len(agent.ToolCalls) == 1 {
			suffix = ""
		}
		segments = append(segments, fmt.Sprintf("%d tool%s", len(agent.ToolCalls), suffix))
	}
	if agent.Status == "running" {
		idle := now - agent.LastActivityAt
		if idle >= agentIdleThresholdMs {
			segments = append(segments, "idle "+formatElapsed(idle))
		}
	} else if agent.Status == "failed" {
		segments = append(segments, "failed")
	}
	finish := now
	if agent.FinishedAt != 0 {
		finish = agent.FinishedAt
	}
	segments = append(segments, formatElapsed(finish-agent.StartedAt))
	return "    " + strings.Join(segments, " · ")
}

// formatRun 把一次运行格式化为标题行加阶段/agent 明细：标题上有
// settled/total、耗时与已落定 token 合计；每个阶段有自己的 settled/total、
// 上报 token 与跨度；每个 agent 有模型、token、idle 时间、工具数与耗时——
// 每段只在事件流真的上报过时才出现（运行中的 agent 没有实时 token 来源，
// token 段在落定时才出现）。
func formatRun(record *coreworkflow.WorkflowRunRecord, now int64) string {
	finish := now
	if record.FinishedAt != 0 {
		finish = record.FinishedAt
	}
	elapsed := finish - record.StartedAt
	parts := []string{
		fmt.Sprintf("%s  %s  %s", record.RunID, record.Name, record.Status),
		fmt.Sprintf("agents %d/%d", record.AgentsFinished, record.AgentsStarted),
		formatElapsed(elapsed),
	}
	tokens := record.TokensUsed
	if record.Result != nil {
		tokens = record.Result.Usage.PromptTokens + record.Result.Usage.CompletionTokens
	}
	if tokens > 0 {
		parts = append(parts, fmt.Sprintf("%s tokens", formatTokens(tokens)))
	}
	if record.AgentsFailed > 0 {
		parts = append(parts, fmt.Sprintf("%d failed", record.AgentsFailed))
	}
	if record.Result != nil {
		parts = append(parts, fmt.Sprintf("$%.4f", record.Result.Usage.CostUsd))
	} else if record.Status == "running" && record.LastEvent != "" {
		parts = append(parts, record.LastEvent)
	}
	lines := []string{"- " + strings.Join(parts, " · ")}

	phaseTitles := append([]string{}, record.Phases...)
	knownPhase := map[string]struct{}{}
	for _, title := range phaseTitles {
		knownPhase[title] = struct{}{}
	}
	for _, agent := range record.Agents {
		if agent.Phase != "" {
			if _, exists := knownPhase[agent.Phase]; !exists {
				knownPhase[agent.Phase] = struct{}{}
				phaseTitles = append(phaseTitles, agent.Phase)
			}
		}
	}
	groups := make([]runGroup, 0, len(phaseTitles)+1)
	for _, title := range phaseTitles {
		group := runGroup{title: title, hasTitle: true}
		for _, agent := range record.Agents {
			if agent.Phase == title {
				group.agents = append(group.agents, agent)
			}
		}
		groups = append(groups, group)
	}
	unphased := runGroup{}
	for _, agent := range record.Agents {
		if agent.Phase == "" {
			unphased.agents = append(unphased.agents, agent)
		}
	}
	if len(unphased.agents) > 0 {
		groups = append(groups, unphased)
	}

	rowsLeft := maxAgentRows
	shown := 0
	for _, group := range groups {
		if group.hasTitle {
			lines = append(lines, formatPhaseHeader(group, now))
		}
		for _, agent := range group.agents {
			if rowsLeft <= 0 {
				break
			}
			rowsLeft--
			shown++
			lines = append(lines, formatAgentRow(agent, now))
		}
	}
	hidden := len(record.Agents) - shown
	if hidden > 0 {
		lines = append(lines, fmt.Sprintf("    … %d more agents", hidden))
	}
	return strings.Join(lines, "\n")
}

func formatSaved(sw coreworkflow.SavedWorkflow) string {
	description := ""
	if sw.Meta != nil && sw.Meta.Description != "" {
		description = " — " + sw.Meta.Description
	}
	phases := ""
	if sw.Meta != nil && len(sw.Meta.Phases) > 0 {
		phases = " [" + strings.Join(sw.Meta.Phases, " → ") + "]"
	}
	return fmt.Sprintf("- %s (%s)%s%s", sw.Name, sw.Scope, description, phases)
}

func formatHistory(entry coreworkflow.WorkflowHistoryEntry) string {
	name := entry.Name
	if name == "" {
		name = "workflow"
	}
	parts := []string{
		fmt.Sprintf("%s  %s  %s", entry.RunID, name, entry.Status),
		fmt.Sprintf("agents %d/%d", entry.AgentsFinished, entry.AgentsStarted),
	}
	if entry.StartedAt != 0 && entry.FinishedAt != 0 {
		parts = append(parts, formatElapsed(entry.FinishedAt-entry.StartedAt))
	}
	if entry.Tokens > 0 {
		parts = append(parts, fmt.Sprintf("%s tokens", formatTokens(entry.Tokens)))
	}
	parts = append(parts, fmt.Sprintf("$%.4f", entry.CostUsd))
	return "- " + strings.Join(parts, " · ")
}

func resolveCommandDirs(deps WorkflowCommandDeps) coreworkflow.SavedWorkflowDirs {
	if deps.Dirs != nil {
		return *deps.Dirs
	}
	return coreworkflow.DefaultSavedWorkflowDirs()
}

func commandNow(deps WorkflowCommandDeps) int64 {
	if deps.Now != nil {
		return deps.Now()
	}
	return time.Now().UnixMilli()
}

// HandleWorkflowsCommand 处理 `/workflows`：运行中、本会话最近、已保存与历史。
func HandleWorkflowsCommand(deps WorkflowCommandDeps) string {
	now := commandNow(deps)
	runs := coreworkflow.ListWorkflowRuns()
	running := []*coreworkflow.WorkflowRunRecord{}
	recent := []*coreworkflow.WorkflowRunRecord{}
	for _, record := range runs {
		if record.Status == "running" {
			running = append(running, record)
		} else {
			recent = append(recent, record)
		}
	}
	dirs := resolveCommandDirs(deps)
	saved := coreworkflow.ListSavedWorkflows(dirs)
	history := coreworkflow.ReadWorkflowHistory(deps.RunsDir, 10)

	sections := []string{}
	if len(running) > 0 {
		lines := make([]string, 0, len(running))
		for _, record := range running {
			lines = append(lines, formatRun(record, now))
		}
		sections = append(sections, "Running:\n"+strings.Join(lines, "\n"))
	} else {
		sections = append(sections, "Running: none")
	}
	if len(recent) > 0 {
		lines := make([]string, 0, len(recent))
		for _, record := range recent {
			lines = append(lines, formatRun(record, now))
		}
		sections = append(sections, "Recent (this session):\n"+strings.Join(lines, "\n"))
	}
	if len(saved) > 0 {
		lines := make([]string, 0, len(saved))
		for _, workflow := range saved {
			lines = append(lines, formatSaved(workflow))
		}
		sections = append(sections, "Saved workflows:\n"+strings.Join(lines, "\n"))
	} else {
		sections = append(sections, "Saved workflows: none (.tnt/workflows/*.ts or ~/.tnt/workflows/*.ts)")
	}
	if len(history) > 0 {
		lines := make([]string, 0, len(history))
		for _, entry := range history {
			lines = append(lines, formatHistory(entry))
		}
		sections = append(sections, "History:\n"+strings.Join(lines, "\n"))
	}
	sections = append(sections, "Run one with /workflow <name> [jsonArgs]; stop one with /workflow stop <runId>.")
	return strings.Join(sections, "\n\n")
}

func freeTextGuidance(task string) string {
	return strings.Join([]string{
		fmt.Sprintf(`Not running "%s" directly: a workflow is a script the main agent writes and you confirm.`, task),
		"Ask the agent, for example:",
		"  Use the Workflow tool to: " + task,
		"It will write an orchestration script (agent/parallel/pipeline/phase), show you the plan — phases, concurrency, budget — for confirmation, and only the final synthesis will come back into the conversation.",
		"To reuse a script, save it as .tnt/workflows/<name>.ts (project) or ~/.tnt/workflows/<name>.ts (global) with an `export const meta = { name, description, phases }` declaration, then run /workflow <name>.",
	}, "\n")
}

var jsonArgsPattern = regexp.MustCompile(`^[{\["\d-]`)

// HandleWorkflowCommand 处理 `/workflow ...` 的参数。
func HandleWorkflowCommand(args []string, deps WorkflowCommandDeps) string {
	now := commandNow(deps)
	if len(args) == 0 {
		return HandleWorkflowsCommand(deps)
	}
	first := args[0]
	rest := args[1:]

	if first == "stop" {
		if len(rest) == 0 || rest[0] == "" {
			return "Usage: /workflow stop <runId> (see /workflows)."
		}
		runID := rest[0]
		if coreworkflow.StopWorkflowRun(runID) {
			return "Stopping workflow run " + runID + "."
		}
		return "No running workflow with id " + runID + "."
	}

	if first == "confirm" {
		token := ""
		if len(rest) > 0 {
			token = rest[0]
		}
		var confirmation pendingConfirmation
		found := false
		if token != "" {
			pendingMu.Lock()
			confirmation, found = pending[token]
			delete(pending, token)
			pendingMu.Unlock()
		}
		if !found || confirmation.expiresAt < now {
			return "That confirmation token is unknown or expired. Run /workflow <name> again to see a fresh plan."
		}
		if deps.Dispatch == nil {
			return "Workflow dispatch is not wired in this surface."
		}
		record := coreworkflow.StartWorkflowRun(coreworkflow.StartWorkflowRunOptions{
			Script:    confirmation.script,
			Args:      confirmation.args,
			Name:      confirmation.name,
			Limits:    deps.Limits,
			Dispatch:  deps.Dispatch,
			RunsDir:   deps.RunsDir,
			SkipPrune: deps.SkipPrune,
		})
		return strings.Join([]string{
			fmt.Sprintf(`Workflow "%s" started in the background: %s`, confirmation.name, record.RunID),
			"Watch it with /workflows; cancel with /workflow stop " + record.RunID + ".",
		}, "\n")
	}

	// 单个已保存 workflow 名（加可选 JSON args）是运行请求；其它都是给主
	// agent 的自由文本任务。
	dirs := resolveCommandDirs(deps)
	saved, err := coreworkflow.ReadSavedWorkflow(first, dirs)
	if err != nil || saved == nil {
		return freeTextGuidance(strings.Join(args, " "))
	}

	var parsedArgs any
	hasArgs := false
	if len(rest) > 0 {
		joined := strings.Join(rest, " ")
		// "/workflow audit the whole repo" 是恰好以已保存名字开头的自由文本
		// 任务，不是参数坏掉的运行。只有看起来像 JSON 的文本才当参数（且必须可解析）。
		if !jsonArgsPattern.MatchString(joined) && joined != "true" && joined != "false" && joined != "null" {
			return freeTextGuidance(strings.Join(args, " "))
		}
		if err := json.Unmarshal([]byte(joined), &parsedArgs); err != nil {
			return fmt.Sprintf("Could not parse JSON args for /workflow %s: %s", first, joined)
		}
		hasArgs = true
	}

	token := uuid.NewString()[:8]
	pendingMu.Lock()
	pending[token] = pendingConfirmation{
		name:      saved.Name,
		script:    saved.Script,
		args:      parsedArgs,
		hasArgs:   hasArgs,
		expiresAt: now + confirmTTLMs,
	}
	pendingMu.Unlock()
	return strings.Join([]string{
		coreworkflow.FormatWorkflowPlan(coreworkflow.FormatWorkflowPlanOptions{
			Name:      saved.Name,
			Meta:      saved.Meta,
			Limits:    deps.Limits,
			Script:    saved.Script,
			HasScript: true,
			Args:      parsedArgs,
			HasArgs:   hasArgs,
		}),
		fmt.Sprintf("Source: %s (%s)", saved.FilePath, saved.Scope),
		"",
		fmt.Sprintf("Confirm within 5 minutes with: /workflow confirm %s", token),
	}, "\n")
}
