// 计划文件：计划作为仓库内可编辑的 markdown 文件存在，会话按 id 命名，
// 清单里勾选状态即 /plan 报告的进度。
//
// 来源：core/plans/planFile.ts
package plans

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

const PLAN_DIR = ".tnt/plans"

const PLAN_SKELETON = "# Plan\n\n## Steps\n"

// PlanStep 是清单里的一步。
type PlanStep struct {
	Index int    `json:"index"`
	Text  string `json:"text"`
	Done  bool   `json:"done"`
	Line  int    `json:"line"`
}

// PlanSnapshot 是计划文件当前快照。
type PlanSnapshot struct {
	Path         string     `json:"path"`
	RelativePath string     `json:"relativePath"`
	Exists       bool       `json:"exists"`
	Content      string     `json:"content"`
	Steps        []PlanStep `json:"steps"`
	Done         int        `json:"done"`
	Total        int        `json:"total"`
	CurrentStep  *PlanStep  `json:"currentStep,omitempty"`
}

// PlanFileLocation 是计划文件的绝对与相对路径。
type PlanFileLocation struct {
	Path         string `json:"path"`
	RelativePath string `json:"relativePath"`
	Root         string `json:"root"`
}

// PlanFileOptions 是计划文件选项。
type PlanFileOptions struct {
	Root      string
	SessionID string
}

// activeSessionIDHook 允许会话层提供当前会话 id。
// shortcut: core/session（batch 14）尚未落盘，先保留注入点。
var activeSessionIDHook func() string

// SetActiveSessionIDHook 注入当前活跃会话 id 的来源。
func SetActiveSessionIDHook(hook func() string) {
	activeSessionIDHook = hook
}

func safeActiveSessionID() string {
	if activeSessionIDHook == nil {
		return ""
	}
	defer func() { _ = recover() }()
	return activeSessionIDHook()
}

var planSlugInvalid = regexp.MustCompile(`[^A-Za-z0-9._-]+`)
var planSlugEdge = regexp.MustCompile(`^[-.]+|[-.]+$`)

// PlanFileSlug 返回会话计划文件名使用的安全 slug；归一化有损时附加哈希摘要。
func PlanFileSlug(sessionID string) string {
	raw := sessionID
	if raw == "" {
		raw = safeActiveSessionID()
	}
	if raw == "" {
		raw = "plan"
	}
	raw = strings.TrimSpace(raw)
	cleaned := planSlugEdge.ReplaceAllString(planSlugInvalid.ReplaceAllString(raw, "-"), "")
	if len(cleaned) > 80 {
		cleaned = cleaned[:80]
	}
	if cleaned == "" {
		return "plan"
	}
	if cleaned == raw && len(raw) <= 80 {
		return cleaned
	}
	digest := sha256.Sum256([]byte(raw))
	base := cleaned
	if len(base) > 72 {
		base = base[:72]
	}
	return fmt.Sprintf("%s-%s", base, hex.EncodeToString(digest[:])[:8])
}

// ResolvePlanFile 返回会话计划文件位置。
func ResolvePlanFile(options PlanFileOptions) PlanFileLocation {
	root := options.Root
	if root == "" {
		root = util.WorkspaceRoot(context.Background())
	}
	filePath := filepath.Join(root, filepath.FromSlash(PLAN_DIR), PlanFileSlug(options.SessionID)+".md")
	relative, err := filepath.Rel(root, filePath)
	if err != nil {
		relative = filePath
	}
	return PlanFileLocation{
		Path:         filePath,
		RelativePath: strings.Join(strings.Split(relative, string(filepath.Separator)), "/"),
		Root:         root,
	}
}

// CreatePlanFileResult 是创建计划文件的结果。
type CreatePlanFileResult struct {
	Created  bool             `json:"created"`
	Location PlanFileLocation `json:"location"`
}

// CreatePlanFile 在文件不存在时创建计划骨架。
func CreatePlanFile(options PlanFileOptions) (CreatePlanFileResult, error) {
	location := ResolvePlanFile(options)
	if _, err := os.Stat(location.Path); err == nil {
		return CreatePlanFileResult{Created: false, Location: location}, nil
	}
	if err := os.MkdirAll(filepath.Dir(location.Path), 0o755); err != nil {
		return CreatePlanFileResult{}, err
	}
	if err := util.WriteFileAtomically(location.Path, PLAN_SKELETON); err != nil {
		return CreatePlanFileResult{}, err
	}
	return CreatePlanFileResult{Created: true, Location: location}, nil
}

var planCheckboxPattern = regexp.MustCompile(`^\s*[-*+]\s+\[([ xX])\]\s*(.*)$`)

// ParsePlanSteps 解析 markdown 中的复选框步骤，忽略普通列表项。
func ParsePlanSteps(markdown string) []PlanStep {
	steps := []PlanStep{}
	lines := regexp.MustCompile(`\r?\n`).Split(markdown, -1)
	for line, content := range lines {
		match := planCheckboxPattern.FindStringSubmatch(content)
		if match == nil {
			continue
		}
		text := strings.TrimSpace(match[2])
		if text == "" {
			continue
		}
		steps = append(steps, PlanStep{
			Index: len(steps) + 1,
			Text:  text,
			Done:  strings.ToLower(match[1]) == "x",
			Line:  line,
		})
	}
	return steps
}

// ReadPlanSnapshot 读取计划文件快照；文件不存在返回空计划。
func ReadPlanSnapshot(options PlanFileOptions) PlanSnapshot {
	location := ResolvePlanFile(options)
	exists := false
	content := ""
	if data, err := os.ReadFile(location.Path); err == nil {
		content = string(data)
		exists = true
	}
	steps := []PlanStep{}
	if exists {
		steps = ParsePlanSteps(content)
	}
	done := 0
	for _, step := range steps {
		if step.Done {
			done++
		}
	}
	snapshot := PlanSnapshot{
		Path:         location.Path,
		RelativePath: location.RelativePath,
		Exists:       exists,
		Content:      content,
		Steps:        steps,
		Done:         done,
		Total:        len(steps),
	}
	for i := range steps {
		if !steps[i].Done {
			current := steps[i]
			snapshot.CurrentStep = &current
			break
		}
	}
	return snapshot
}

// WritePlanContent 写入计划内容并返回新快照。
func WritePlanContent(content string, options PlanFileOptions) (PlanSnapshot, error) {
	location := ResolvePlanFile(options)
	if err := os.MkdirAll(filepath.Dir(location.Path), 0o755); err != nil {
		return PlanSnapshot{}, err
	}
	if err := util.WriteFileAtomically(location.Path, content); err != nil {
		return PlanSnapshot{}, err
	}
	return ReadPlanSnapshot(options), nil
}

// SetPlanStepDoneResult 是更新一步勾选状态的结果。
type SetPlanStepDoneResult struct {
	Snapshot PlanSnapshot `json:"snapshot"`
	Err      string       `json:"error,omitempty"`
}

var planCheckboxMarkPattern = regexp.MustCompile(`^(.*?\[)([ xX])(\])`)

// SetPlanStepDone 把清单第 stepNumber 步标记为 done，保留原换行风格与其余内容。
func SetPlanStepDone(stepNumber int, done bool, options PlanFileOptions) SetPlanStepDoneResult {
	snapshot := ReadPlanSnapshot(options)
	if !snapshot.Exists {
		return SetPlanStepDoneResult{Snapshot: snapshot, Err: "No plan file yet. Write the plan with UpdatePlan first."}
	}
	var target *PlanStep
	for i := range snapshot.Steps {
		if snapshot.Steps[i].Index == stepNumber {
			target = &snapshot.Steps[i]
			break
		}
	}
	if target == nil {
		return SetPlanStepDoneResult{
			Snapshot: snapshot,
			Err:      fmt.Sprintf("Step %d is not in the plan checklist (the plan has %d steps).", stepNumber, snapshot.Total),
		}
	}
	eol := "\n"
	if strings.Contains(snapshot.Content, "\r\n") {
		eol = "\r\n"
	}
	lines := regexp.MustCompile(`\r?\n`).Split(snapshot.Content, -1)
	mark := " "
	if done {
		mark = "x"
	}
	lines[target.Line] = planCheckboxMarkPattern.ReplaceAllStringFunc(lines[target.Line], func(match string) string {
		parts := planCheckboxMarkPattern.FindStringSubmatch(match)
		return parts[1] + mark + parts[3]
	})
	updated, err := WritePlanContent(strings.Join(lines, eol), options)
	if err != nil {
		return SetPlanStepDoneResult{Snapshot: snapshot, Err: err.Error()}
	}
	return SetPlanStepDoneResult{Snapshot: updated}
}

var planWhitespacePattern = regexp.MustCompile(`\s+`)

func clipStepText(text string) string {
	normalized := strings.TrimSpace(planWhitespacePattern.ReplaceAllString(text, " "))
	if len(normalized) > 240 {
		// 按 rune 截断，避免切断多字节字符。
		runes := []rune(normalized)
		if len(runes) > 240 {
			return string(runes[:240]) + "…"
		}
		return normalized + "…"
	}
	return normalized
}

// BuildPlanStepReminder 生成只含当前未完成步骤与进度的提示；无需提醒时返回 false。
func BuildPlanStepReminder(snapshot PlanSnapshot) (string, bool) {
	if !snapshot.Exists || snapshot.CurrentStep == nil {
		return "", false
	}
	step := snapshot.CurrentStep
	return fmt.Sprintf(
		`Plan progress: %d/%d steps done. Current step #%d: %s. Plan file: %s. When this step is finished, mark it done with UpdatePlan({ action: "check", step: %d }).`,
		snapshot.Done, snapshot.Total, step.Index, clipStepText(step.Text), snapshot.RelativePath, step.Index,
	), true
}

// CurrentPlanStepReminder 返回当前步骤提醒；异常时返回 false。
func CurrentPlanStepReminder(options PlanFileOptions) (reminder string, ok bool) {
	defer func() {
		if recover() != nil {
			reminder, ok = "", false
		}
	}()
	return BuildPlanStepReminder(ReadPlanSnapshot(options))
}
