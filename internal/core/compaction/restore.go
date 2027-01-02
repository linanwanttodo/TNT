// 压缩后的上下文恢复：摘要替换旧历史后，把模型在压缩前已经读过或加载过的上下文
// 按 token 预算重新注入，避免压缩后为了拿回同样的内容重新读一遍。
//
// 恢复内容以一条 ContextItem 附在摘要消息上：近期读过的文件（路径 + 关键片段）、
// 当前 plan 文件、已加载 skill 的清单与全文、运行中的后台任务状态；
// 某类内容因预算被省略时写明如何用工具重新获取。
package compaction

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/plans"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// RestoreOptions 是压缩后上下文恢复的选项。
type RestoreOptions struct {
	// SessionID 用于定位当前会话的 plan 文件；为空时用宿主注入的活跃会话。
	SessionID string
	// Root 是工作区根目录；为空时用当前工作区。
	Root string
	// BudgetTokens 是恢复内容可占用的 token 预算；<=0 时使用默认值。
	BudgetTokens int
	// BackgroundJobs 是宿主提供的会话后台任务；只展示仍在运行或等待中的。
	BackgroundJobs []RestoreBackgroundJob
	// LiveSubagents 是宿主提供的进程内子 agent 运行摘要；nil 时按无运行处理。
	LiveSubagents *RestoreAgentRuns
	// IndexedOutputs 是压缩前已落盘的大输出索引；压缩后列出 id 便于按需检索。
	IndexedOutputs []RestoreIndexedOutput
	// ExtraContext 是 PreCompact hook 补充的压缩前状态说明。
	ExtraContext string
}

// RestoreIndexedOutput 是一条已落盘的大输出引用。
type RestoreIndexedOutput struct {
	ID       string
	ToolName string
	Chars    int
}

// RestoreAgentRuns 是进行中的子 agent 运行摘要。
type RestoreAgentRuns struct {
	Count     int
	ByType    map[string]int
	LongestMs *int64
}

// RestoreBackgroundJob 是恢复项里展示的一条后台任务状态。
type RestoreBackgroundJob struct {
	ID        string
	Status    string
	Command   string
	StartedAt time.Time
}

const (
	// defaultRestoreBudgetTokens 取整份摘要预算的一小部分，足够保住路径与关键片段，
	// 又不会让压缩后的历史重新变大。
	defaultRestoreBudgetTokens = 1200
	// restoreReadFileLimit 是最多列出的近期文件数，更早的文件只靠摘要记录。
	restoreReadFileLimit = 8
	restoreSnippetLines  = 3
	restoreSnippetChars  = 160
	restoreFallbackBytes = 4096
)

// restoreTextTokens 用与压缩预算一致的分词方式估算一段文本的 token 数。
func restoreTextTokens(text string, model utils.ModelConfig) int {
	if text == "" {
		return 0
	}
	return utils.CountChatHistoryTokens([]core.ChatHistoryItem{
		{Message: core.ChatMessage{Role: "user", Content: text}},
	}, model)
}

// BuildRestoreContextItem 生成压缩后的上下文恢复项。
// 没有任何可恢复内容时也会返回一条说明如何重新获取的提示，调用方直接把它
// 附到摘要消息的 ContextItems 上即可。
func BuildRestoreContextItem(history []core.ChatHistoryItem, model utils.ModelConfig, options RestoreOptions) *core.ContextItemWithID {
	budget := options.BudgetTokens
	if budget <= 0 {
		budget = defaultRestoreBudgetTokens
	}
	files := collectRestoreFiles(history)
	skills := collectRestoreSkills(history)
	plan := plans.ReadPlanSnapshot(plans.PlanFileOptions{Root: options.Root, SessionID: options.SessionID})
	agents := restoreAgentRuns(options.LiveSubagents)
	jobs := collectRunningJobs(options.BackgroundJobs, history)

	hasContent := len(files) > 0 || plan.Exists || len(skills) > 0 || agents.Count > 0 || len(jobs) > 0 ||
		len(options.IndexedOutputs) > 0 || strings.TrimSpace(options.ExtraContext) != ""
	header := restoreHeader(hasContent)
	hints := restoreHints()

	remaining := budget - restoreTextTokens(header, model) - restoreTextTokens(hints, model)
	if remaining < 0 {
		remaining = 0
	}

	var sections []string
	if filesSection := renderRestoreFiles(files, model, &remaining); filesSection != "" {
		sections = append(sections, filesSection)
	}
	if plan.Exists {
		if planSection := renderRestorePlan(plan, model, &remaining); planSection != "" {
			sections = append(sections, planSection)
		}
	}
	if skillsSection := renderRestoreSkills(skills, model, &remaining); skillsSection != "" {
		sections = append(sections, skillsSection)
	}
	if workSection := renderRestoreBackgroundWork(agents, jobs, model, &remaining); workSection != "" {
		sections = append(sections, workSection)
	}
	if outputSection := renderRestoreIndexedOutputs(options.IndexedOutputs, model, &remaining); outputSection != "" {
		sections = append(sections, outputSection)
	}
	if extra := strings.TrimSpace(options.ExtraContext); extra != "" {
		if section, ok := clipToBudget(extra, remaining, model); ok {
			sections = append(sections, "## State noted before compaction\n"+section)
			remaining -= restoreTextTokens(section, model)
		}
	}

	parts := []string{header}
	parts = append(parts, sections...)
	parts = append(parts, hints)
	content := strings.Join(parts, "\n\n")

	return &core.ContextItemWithID{
		ContextItem: core.ContextItem{
			Name:        "post-compact-restore",
			Description: "Context restored after the conversation was compacted",
			Content:     content,
		},
		ID: core.ContextItemID{ProviderTitle: "restore", ItemID: "post-compact-restore"},
	}
}

func restoreHeader(hasContent bool) string {
	if hasContent {
		return "The conversation above was compacted into a summary. The notes below restore what you had " +
			"already read or loaded before the compaction so you do not have to read it again. " +
			"Excerpts are only highlights: the full content is still on disk or behind the tool named for it."
	}
	return "The conversation above was compacted into a summary. Nothing was available to restore: no recently " +
		"read files, plan, loaded skills or running background work were recorded before compaction. " +
		"Use the tools listed below to fetch whatever you need again."
}

func restoreHints() string {
	return "## Getting anything else back\n" +
		"- Re-read a file with Read({ filepath: \"...\" }); the excerpts above are not the full text.\n" +
		"- Search or read a large tool output saved before compaction with ContextSearch({ query: \"...\" }) or ContextSearch({ action: \"read\", id: \"...\" }).\n" +
		"- Reload a skill's full instructions with Skills({ skill_name: \"...\" }).\n" +
		"- List or check background jobs with CheckBackgroundJob without a job_id.\n" +
		"- Read or update the plan file with Read and UpdatePlan."
}

type restoreFile struct {
	path    string
	snippet string
	// order 是该路径最后一次被读取的序号，越大越近。
	order int
}

type restoreSkill struct {
	name    string
	content string
	order   int
}

// collectRestoreFiles 从压缩前的历史中提取 Read 过的文件，按最后读取时间倒序去重。
func collectRestoreFiles(history []core.ChatHistoryItem) []restoreFile {
	lastOrder := map[string]int{}
	snippets := map[string]string{}
	seq := 0
	for _, item := range history {
		for _, state := range item.ToolCallStates {
			seq++
			if state.ToolCall.Function.Name != "Read" {
				continue
			}
			path := toolCallStringArg(state, "filepath", "file_path", "path")
			if path == "" {
				continue
			}
			lastOrder[path] = seq
			if snippet := snippetFromOutputs(state.Output); snippet != "" {
				snippets[path] = snippet
			}
		}
	}
	files := make([]restoreFile, 0, len(lastOrder))
	for path, order := range lastOrder {
		snippet := snippets[path]
		if snippet == "" {
			// 旧输出可能已被微压缩清空：退回磁盘读一小段作为关键片段。
			snippet = snippetFromDisk(path)
		}
		files = append(files, restoreFile{path: path, snippet: snippet, order: order})
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].order != files[j].order {
			return files[i].order > files[j].order
		}
		return files[i].path < files[j].path
	})
	if len(files) > restoreReadFileLimit {
		files = files[:restoreReadFileLimit]
	}
	return files
}

// collectRestoreSkills 从压缩前的历史中提取通过 Skills 工具读取过的 skill 全文。
func collectRestoreSkills(history []core.ChatHistoryItem) []restoreSkill {
	lastOrder := map[string]int{}
	contents := map[string]string{}
	seq := 0
	for _, item := range history {
		for _, state := range item.ToolCallStates {
			seq++
			if state.ToolCall.Function.Name != "Skills" {
				continue
			}
			name := toolCallStringArg(state, "skill_name")
			if name == "" {
				continue
			}
			lastOrder[name] = seq
			if content := joinOutputs(state.Output); content != "" {
				contents[name] = content
			}
		}
	}
	skills := make([]restoreSkill, 0, len(lastOrder))
	for name, order := range lastOrder {
		skills = append(skills, restoreSkill{name: name, content: contents[name], order: order})
	}
	sort.Slice(skills, func(i, j int) bool {
		if skills[i].order != skills[j].order {
			return skills[i].order > skills[j].order
		}
		return skills[i].name < skills[j].name
	})
	return skills
}

// toolCallStringArg 依次从解析后的参数与原始 JSON 参数里取字符串参数。
func toolCallStringArg(state core.ToolCallState, keys ...string) string {
	if args, ok := state.ParsedArgs.(map[string]any); ok {
		for _, key := range keys {
			if value, ok := args[key].(string); ok && strings.TrimSpace(value) != "" {
				return strings.TrimSpace(value)
			}
		}
	}
	raw := strings.TrimSpace(state.ToolCall.Function.Arguments)
	if raw == "" || !strings.HasPrefix(raw, "{") {
		return ""
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return ""
	}
	for _, key := range keys {
		if value, ok := parsed[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func joinOutputs(outputs []core.ContextItem) string {
	parts := make([]string, 0, len(outputs))
	for _, output := range outputs {
		text := strings.TrimSpace(output.Content)
		if text == "" || text == CLEARED_TOOL_RESULT_CONTENT {
			continue
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, "\n")
}

func snippetFromOutputs(outputs []core.ContextItem) string {
	text := joinOutputs(outputs)
	if text == "" {
		return ""
	}
	return clipRestoreSnippet(text)
}

func snippetFromDisk(path string) string {
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, restoreFallbackBytes))
	if err != nil {
		return ""
	}
	return clipRestoreSnippet(string(data))
}

// clipRestoreSnippet 只保留开头几行，够让模型认出这段内容即可。
func clipRestoreSnippet(text string) string {
	lines := make([]string, 0, restoreSnippetLines)
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		lines = append(lines, trimmed)
		if len(lines) >= restoreSnippetLines {
			break
		}
	}
	if len(lines) == 0 {
		return ""
	}
	snippet := strings.Join(lines, "\n")
	runes := []rune(snippet)
	if len(runes) > restoreSnippetChars {
		snippet = string(runes[:restoreSnippetChars]) + "…"
	}
	return snippet
}

// clipToBudget 把文本截短到剩余的 token 预算内；一点都放不下时返回 false。
func clipToBudget(text string, remaining int, model utils.ModelConfig) (string, bool) {
	if remaining <= 0 || text == "" {
		return "", false
	}
	if restoreTextTokens(text, model) <= remaining {
		return text, true
	}
	runes := []rune(text)
	low, high := 0, len(runes)
	best := ""
	for low <= high {
		mid := (low + high) / 2
		candidate := strings.TrimRight(string(runes[:mid]), " \t\r\n") + "…"
		if restoreTextTokens(candidate, model) <= remaining {
			best = candidate
			low = mid + 1
		} else {
			high = mid - 1
		}
	}
	return best, best != ""
}

func renderRestoreFiles(files []restoreFile, model utils.ModelConfig, remaining *int) string {
	if len(files) == 0 || *remaining <= 0 {
		return ""
	}
	const header = "## Recently read files (most recent first)"
	headerCost := restoreTextTokens(header, model)
	if headerCost > *remaining {
		return ""
	}
	*remaining -= headerCost
	lines := []string{header}
	shown := 0
	for _, file := range files {
		base := fmt.Sprintf("- %s — re-read with Read({ filepath: %q }) for the full text", file.path, file.path)
		candidate := base
		if file.snippet != "" {
			candidate = base + "\n  " + strings.ReplaceAll(file.snippet, "\n", "\n  ")
		}
		if cost := restoreTextTokens(candidate, model); cost <= *remaining {
			*remaining -= cost
			lines = append(lines, candidate)
			shown++
			continue
		}
		// 片段放不下就退到只有路径，让模型至少知道读过哪些文件。
		if file.snippet != "" {
			if cost := restoreTextTokens(base, model); cost <= *remaining {
				*remaining -= cost
				lines = append(lines, base)
				shown++
				continue
			}
		}
		break
	}
	if shown == 0 {
		return ""
	}
	if omitted := len(files) - shown; omitted > 0 {
		lines = append(lines, fmt.Sprintf("(%d more recently read file(s) omitted to fit the restore budget; find them with Glob or Read.)", omitted))
	}
	return strings.Join(lines, "\n")
}

// renderRestoreIndexedOutputs 列出压缩前已落盘的大输出索引，压缩后模型可按需检索而不必重跑。
func renderRestoreIndexedOutputs(outputs []RestoreIndexedOutput, model utils.ModelConfig, remaining *int) string {
	if len(outputs) == 0 || *remaining <= 0 {
		return ""
	}
	const header = "## Saved large tool outputs (query with ContextSearch)"
	headerCost := restoreTextTokens(header, model)
	if headerCost > *remaining {
		return ""
	}
	*remaining -= headerCost
	lines := []string{header}
	shown := 0
	for _, output := range outputs {
		toolName := output.ToolName
		if toolName == "" {
			toolName = "Tool"
		}
		entry := fmt.Sprintf("- %s (%s, %d chars) — ContextSearch({ action: \"read\", id: %q }) or search by words",
			output.ID, toolName, output.Chars, output.ID)
		if cost := restoreTextTokens(entry, model); cost <= *remaining {
			*remaining -= cost
			lines = append(lines, entry)
			shown++
			continue
		}
		break
	}
	if shown == 0 {
		return ""
	}
	if omitted := len(outputs) - shown; omitted > 0 {
		lines = append(lines, fmt.Sprintf("(%d more saved output(s) omitted to fit the restore budget; list them with ContextSearch({ action: \"list\" }).)", omitted))
	}
	return strings.Join(lines, "\n")
}

func renderRestorePlan(snapshot plans.PlanSnapshot, model utils.ModelConfig, remaining *int) string {
	if *remaining <= 0 {
		return ""
	}
	head := fmt.Sprintf("## Plan file\nPath: %s (%d/%d steps done", snapshot.RelativePath, snapshot.Done, snapshot.Total)
	if snapshot.CurrentStep != nil {
		head += fmt.Sprintf("; current step #%d: %s", snapshot.CurrentStep.Index, snapshot.CurrentStep.Text)
	}
	head += ")"
	headCost := restoreTextTokens(head, model)
	if headCost > *remaining {
		return ""
	}
	*remaining -= headCost
	trimmed := strings.TrimSpace(snapshot.Content)
	if trimmed == "" {
		return head
	}
	content, ok := clipToBudget(trimmed, *remaining, model)
	if !ok {
		return head + fmt.Sprintf("\n(plan content omitted to fit the restore budget; read it with Read({ filepath: %q }))", snapshot.RelativePath)
	}
	*remaining -= restoreTextTokens(content, model)
	if content != trimmed {
		content += fmt.Sprintf("\n(truncated; read the full plan with Read({ filepath: %q }))", snapshot.RelativePath)
	}
	return head + "\n" + content
}

func renderRestoreSkills(skills []restoreSkill, model utils.ModelConfig, remaining *int) string {
	if len(skills) == 0 || *remaining <= 0 {
		return ""
	}
	const header = "## Skills loaded"
	headerCost := restoreTextTokens(header, model)
	if headerCost > *remaining {
		return ""
	}
	*remaining -= headerCost
	lines := []string{header}
	restored := make([]restoreSkill, 0, len(skills))
	for _, skill := range skills {
		entryCost := 0
		cost := 0
		entry := fmt.Sprintf("- %s", skill.name)
		if skill.content != "" && restoreTextTokens(skill.content, model) <= *remaining {
			entry += ": full instructions restored below"
			cost = restoreTextTokens(skill.content, model)
		} else {
			entry += fmt.Sprintf(": reload with Skills({ skill_name: %q })", skill.name)
		}
		entryCost = restoreTextTokens(entry, model)
		if entryCost > *remaining {
			continue
		}
		*remaining -= entryCost
		lines = append(lines, entry)
		if cost > 0 {
			*remaining -= cost
			restored = append(restored, skill)
		}
	}
	if len(lines) == 1 {
		return ""
	}
	for _, skill := range restored {
		lines = append(lines, fmt.Sprintf("### %s\n%s", skill.name, skill.content))
	}
	return strings.Join(lines, "\n")
}

func renderRestoreBackgroundWork(agents RestoreAgentRuns, jobs []RestoreBackgroundJob, model utils.ModelConfig, remaining *int) string {
	if *remaining <= 0 || (agents.Count == 0 && len(jobs) == 0) {
		return ""
	}
	lines := []string{"## Running background work"}
	if agents.Count > 0 {
		types := make([]string, 0, len(agents.ByType))
		for name := range agents.ByType {
			types = append(types, name)
		}
		sort.Strings(types)
		parts := make([]string, 0, len(types))
		for _, name := range types {
			parts = append(parts, fmt.Sprintf("%s x%d", name, agents.ByType[name]))
		}
		line := fmt.Sprintf("- %d subagent run(s) in progress: %s", agents.Count, strings.Join(parts, ", "))
		if agents.LongestMs != nil {
			line += fmt.Sprintf(" (oldest running %s)", formatRestoreDuration(time.Duration(*agents.LongestMs)*time.Millisecond))
		}
		line += ". Their results arrive in task completion notices; do not re-dispatch the same work."
		lines = append(lines, line)
	}
	for _, job := range jobs {
		command := job.Command
		if runes := []rune(command); len(runes) > 80 {
			command = string(runes[:80]) + "…"
		}
		lines = append(lines, fmt.Sprintf(
			"- background job %s: %s, command %q, started %s — check with CheckBackgroundJob({ job_id: %q })",
			job.ID, job.Status, command, job.StartedAt.UTC().Format(time.RFC3339), job.ID,
		))
	}
	section := strings.Join(lines, "\n")
	cost := restoreTextTokens(section, model)
	if cost > *remaining {
		return ""
	}
	*remaining -= cost
	return section
}

func restoreAgentRuns(in *RestoreAgentRuns) RestoreAgentRuns {
	if in == nil {
		return RestoreAgentRuns{}
	}
	return *in
}

// collectRunningJobs 合并宿主注入的后台任务与历史里最后一次 CheckBackgroundJob 的结果；
// 后者是压缩前最近一次观察到的状态，输出里仍提示模型用 CheckBackgroundJob 确认。
func collectRunningJobs(injected []RestoreBackgroundJob, history []core.ChatHistoryItem) []RestoreBackgroundJob {
	seen := map[string]RestoreBackgroundJob{}
	for _, job := range injected {
		if job.Status == "running" || job.Status == "pending" {
			seen[job.ID] = job
		}
	}
	for _, job := range jobsFromHistory(history) {
		if _, exists := seen[job.ID]; !exists {
			seen[job.ID] = job
		}
	}
	running := make([]RestoreBackgroundJob, 0, len(seen))
	for _, job := range seen {
		running = append(running, job)
	}
	sort.Slice(running, func(i, j int) bool { return running[i].ID < running[j].ID })
	return running
}

// jobsFromHistory 从 CheckBackgroundJob 的 JSON 结果里找最后已知仍在运行的任务。
func jobsFromHistory(history []core.ChatHistoryItem) []RestoreBackgroundJob {
	last := map[string]RestoreBackgroundJob{}
	for _, item := range history {
		for _, state := range item.ToolCallStates {
			if state.ToolCall.Function.Name != "CheckBackgroundJob" {
				continue
			}
			payload := joinOutputs(state.Output)
			if payload == "" {
				continue
			}
			var parsed struct {
				JobID     string `json:"job_id"`
				Status    string `json:"status"`
				Command   string `json:"command"`
				StartedAt string `json:"started_at"`
			}
			if err := json.Unmarshal([]byte(payload), &parsed); err != nil || parsed.JobID == "" {
				continue
			}
			if parsed.Status != "running" && parsed.Status != "pending" {
				delete(last, parsed.JobID)
				continue
			}
			started, _ := time.Parse(time.RFC3339, parsed.StartedAt)
			last[parsed.JobID] = RestoreBackgroundJob{
				ID:        parsed.JobID,
				Status:    parsed.Status,
				Command:   parsed.Command,
				StartedAt: started,
			}
		}
	}
	jobs := make([]RestoreBackgroundJob, 0, len(last))
	for _, job := range last {
		jobs = append(jobs, job)
	}
	return jobs
}

func formatRestoreDuration(duration time.Duration) string {
	seconds := int(duration.Seconds())
	if seconds < 1 {
		return "<1s"
	}
	if seconds < 60 {
		return fmt.Sprintf("%ds", seconds)
	}
	minutes := seconds / 60
	if minutes < 60 {
		return fmt.Sprintf("%dm%ds", minutes, seconds%60)
	}
	hours := minutes / 60
	return fmt.Sprintf("%dh%dm", hours, minutes%60)
}
