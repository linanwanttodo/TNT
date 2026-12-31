// 每轮附件引擎：把随环境变化的信息（文件外部改动、plan 模式停留提醒、agent/skill
// 列表增量）作为请求尾部的附件发送，而不是改写系统提示词，以保持缓存前缀稳定。
// 统一负责去重与按 token 预算截断。
package loop

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	// DefaultAttachmentTokenBudget 是一轮附件文本的总 token 预算。
	DefaultAttachmentTokenBudget = 1200
	// DefaultPlanModeReminderRounds 是连续停留在 plan 模式多少轮提醒一次。
	DefaultPlanModeReminderRounds = 6
)

// 附件种类。
const (
	AttachmentKindFileChanges = "file_changes"
	AttachmentKindPlanMode    = "plan_mode"
	AttachmentKindListDelta   = "list_delta"
)

// FileChange 是模型看过的文件被外部改动的一条记录。
type FileChange struct {
	Path    string
	Deleted bool
}

// Attachment 是一条待随请求尾部发送的附件。
type Attachment struct {
	Kind string
	Text string
}

// AttachmentInput 是一轮请求收集到的原始信号。
type AttachmentInput struct {
	PlanMode     bool
	ChangedFiles []FileChange
	Agents       []string
	Skills       []string
	// TokenBudget 为 0 时用环境变量或默认值。
	TokenBudget int
	// PlanReminderRounds 为 0 时用环境变量或默认值。
	PlanReminderRounds int
}

// AttachmentsEngine 是跨轮的附件状态：plan 模式轮数、上一版 agent/skill 列表、
// 上一轮已发送的附件文本（同文本不连续重复）。
type AttachmentsEngine struct {
	planRounds int
	agents     []string
	skills     []string
	listsKnown bool
	lastSent   map[string]string
}

// NewAttachmentsEngine 创建附件引擎。
func NewAttachmentsEngine() *AttachmentsEngine {
	return &AttachmentsEngine{lastSent: map[string]string{}}
}

func envPositiveInt(name string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 {
		return fallback
	}
	return value
}

func attachmentTokens(text string) int {
	return (utf8.RuneCountInString(text) + 3) / 4
}

func sortedUniqueLists(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func listDelta(previous, current []string) (added, removed []string) {
	prevSet := map[string]bool{}
	for _, name := range previous {
		prevSet[name] = true
	}
	curSet := map[string]bool{}
	for _, name := range current {
		curSet[name] = true
		if !prevSet[name] {
			added = append(added, name)
		}
	}
	for _, name := range previous {
		if !curSet[name] {
			removed = append(removed, name)
		}
	}
	return added, removed
}

func describeListDelta(label string, added, removed []string) string {
	parts := []string{}
	if len(added) > 0 {
		parts = append(parts, "new: "+strings.Join(added, ", "))
	}
	if len(removed) > 0 {
		parts = append(parts, "gone: "+strings.Join(removed, ", "))
	}
	if len(parts) == 0 {
		return ""
	}
	return label + " (" + strings.Join(parts, "; ") + ")"
}

// FormattedFilesReminder 生成文件外部改动的提醒文本。
func FormattedFilesReminder(files []FileChange) string {
	sorted := make([]FileChange, len(files))
	copy(sorted, files)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })
	lines := make([]string, 0, len(sorted))
	for _, file := range sorted {
		line := "- " + file.Path
		if file.Deleted {
			line += " (deleted)"
		}
		lines = append(lines, line)
	}
	return "These files changed outside this session after you last read them, so your memory of their content may be stale. Read them again before editing:\n" + strings.Join(lines, "\n")
}

// Next 收集本轮附件，完成去重与预算截断；没有内容时返回空切片。
func (e *AttachmentsEngine) Next(input AttachmentInput) []Attachment {
	if e.lastSent == nil {
		e.lastSent = map[string]string{}
	}
	budget := input.TokenBudget
	if budget <= 0 {
		budget = envPositiveInt("TNT_ATTACHMENT_TOKEN_BUDGET", DefaultAttachmentTokenBudget)
	}
	interval := input.PlanReminderRounds
	if interval <= 0 {
		interval = envPositiveInt("TNT_PLAN_MODE_REMINDER_ROUNDS", DefaultPlanModeReminderRounds)
	}

	candidates := []Attachment{}

	if len(input.ChangedFiles) > 0 {
		candidates = append(candidates, Attachment{
			Kind: AttachmentKindFileChanges,
			Text: FormattedFilesReminder(input.ChangedFiles),
		})
	}

	if input.PlanMode {
		e.planRounds++
		if e.planRounds%interval == 0 {
			candidates = append(candidates, Attachment{
				Kind: AttachmentKindPlanMode,
				Text: fmt.Sprintf(
					"You are still in plan mode after %d rounds. Keep investigating and present a plan for approval instead of making edits; finish with a concrete proposal and leave plan mode when the user approves it.",
					e.planRounds,
				),
			})
		}
	} else {
		e.planRounds = 0
	}

	agents := sortedUniqueLists(input.Agents)
	skills := sortedUniqueLists(input.Skills)
	if !e.listsKnown {
		e.listsKnown = true
		e.agents = agents
		e.skills = skills
	} else {
		agentAdded, agentRemoved := listDelta(e.agents, agents)
		skillAdded, skillRemoved := listDelta(e.skills, skills)
		parts := []string{}
		if text := describeListDelta("Agents", agentAdded, agentRemoved); text != "" {
			parts = append(parts, text)
		}
		if text := describeListDelta("Skills", skillAdded, skillRemoved); text != "" {
			parts = append(parts, text)
		}
		if len(parts) > 0 {
			candidates = append(candidates, Attachment{
				Kind: AttachmentKindListDelta,
				Text: "The available agent/skill lists changed. Use the listing tools to see the full set before choosing one.\n" + strings.Join(parts, "\n"),
			})
		}
		e.agents = agents
		e.skills = skills
	}

	// 统一去重：与上一轮同种类同文本的附件不再发送；信号消失时清掉记录，
	// 这样同一文件以后再次变化或列表再次变动仍能提醒。
	present := map[string]bool{}
	filtered := make([]Attachment, 0, len(candidates))
	for _, candidate := range candidates {
		present[candidate.Kind] = true
		if e.lastSent[candidate.Kind] == candidate.Text {
			continue
		}
		filtered = append(filtered, candidate)
	}
	for kind := range e.lastSent {
		if !present[kind] {
			delete(e.lastSent, kind)
		}
	}
	for _, candidate := range filtered {
		e.lastSent[candidate.Kind] = candidate.Text
	}

	return truncateAttachments(filtered, budget)
}

// truncateAttachments 按 token 预算截断候选附件，超出的尾部文本切到剩余预算。
func truncateAttachments(attachments []Attachment, budget int) []Attachment {
	if budget <= 0 {
		return nil
	}
	out := make([]Attachment, 0, len(attachments))
	remaining := budget
	for _, attachment := range attachments {
		if remaining <= 0 {
			break
		}
		tokens := attachmentTokens(attachment.Text)
		if tokens <= remaining {
			out = append(out, attachment)
			remaining -= tokens
			continue
		}
		limit := remaining * 4
		if limit <= 0 {
			break
		}
		runes := []rune(attachment.Text)
		if limit >= len(runes) {
			out = append(out, attachment)
			remaining -= tokens
			continue
		}
		const marker = "\n[truncated]"
		keep := limit - utf8.RuneCountInString(marker)
		if keep < 0 {
			keep = limit
		}
		text := string(runes[:keep]) + marker
		if attachmentTokens(text) > remaining {
			text = string(runes[:limit])
		}
		if text == "" {
			break
		}
		out = append(out, Attachment{Kind: attachment.Kind, Text: text})
		remaining -= attachmentTokens(text)
		break
	}
	return out
}

// FormatAttachments 把附件拼成一段尾部提醒文本；空列表返回空串。
func FormatAttachments(attachments []Attachment) string {
	parts := make([]string, 0, len(attachments))
	for _, attachment := range attachments {
		if strings.TrimSpace(attachment.Text) != "" {
			parts = append(parts, attachment.Text)
		}
	}
	return strings.Join(parts, "\n\n")
}
