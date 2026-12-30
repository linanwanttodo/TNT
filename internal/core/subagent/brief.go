// 把简短的委派扩展成委派 agent 需要的形状：它是什么角色、被要求做什么、
// 不能做什么以及如何汇报。全部确定性，不调用模型；目标逐字保留调用方文本，
// 约束来自本次委派已经解析好的限制与禁用工具列表。
// 已经是 brief 的提示词原样保留，不重复包裹模板。
//
// 来源：core/subagent/brief.ts
package subagent

import (
	"regexp"
	"strings"
	"unicode/utf16"
)

// SubagentBriefInput 是合成 brief 的输入。
type SubagentBriefInput struct {
	MemberName  string
	Description string
	Prompt      string
	Restriction *SubagentRestriction
	DeniedTools []string
	Files       []string
	// Goal 是调用方给出的显式目标；存在时作为逐字目标，原始提示词也一并保留。
	Goal string
}

// SubagentBrief 是合成后的 brief。
type SubagentBrief struct {
	// Prompt 是发给子 agent 的提示词（合成或原样）。
	Prompt string
	// Composed 为 true 表示本模块扩展了简短提示词。
	Composed bool
}

const (
	structuredMinChars = 480
	structuredMinLines = 4
	structuredMinWords = 40
)

// sectionHeading 只识别行首的标签，所以 "the task: fix it" 这类散文不算结构化。
var sectionHeading = regexp.MustCompile(`(?im)^[ \t]*(?:#{1,6}[ \t]+\S|(?:objective|goal|task|scope|files|context|background|constraints?|requirements?|acceptance|expected|deliverables?|plan|steps|report|verification|notes)[ \t]*:)`)

var whitespaceRun = regexp.MustCompile(`\s+`)
var newlineRun = regexp.MustCompile(`\n+`)
var spacesRun = regexp.MustCompile(`\s+`)

func trimForLine(text string) string {
	return strings.TrimSpace(whitespaceRun.ReplaceAllString(text, " "))
}

func utf16Length(text string) int {
	return len(utf16.Encode([]rune(text)))
}

// IsStructuredSubagentPrompt 判断调用方是否已经给出结构化 brief。
func IsStructuredSubagentPrompt(prompt string) bool {
	trimmed := strings.TrimSpace(prompt)
	if trimmed == "" {
		return false
	}
	if utf16Length(trimmed) >= structuredMinChars {
		return true
	}
	if sectionHeading.MatchString(trimmed) {
		return true
	}
	lines := make([]string, 0)
	for _, line := range newlineRun.Split(trimmed, -1) {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) < structuredMinLines {
		return false
	}
	words := 0
	for _, word := range spacesRun.Split(trimmed, -1) {
		if word != "" {
			words++
		}
	}
	return words >= structuredMinWords
}

func objectiveOf(input SubagentBriefInput) string {
	if strings.TrimSpace(input.Goal) == "" {
		return input.Prompt
	}
	return input.Goal
}

func roleLine(input SubagentBriefInput) string {
	description := ""
	if input.Description != "" {
		description = trimForLine(input.Description)
	}
	if description != "" {
		return "Role: " + input.MemberName + " - " + description
	}
	return "Role: " + input.MemberName
}

func scopeLines(files []string) []string {
	if len(files) == 0 {
		return []string{"Scope (files): none declared."}
	}
	return []string{"Scope (files): " + strings.Join(files, ", ")}
}

func constraintLines(input SubagentBriefInput) []string {
	lines := make([]string, 0, 2)
	if input.Restriction != nil {
		switch *input.Restriction {
		case RestrictionReadonly:
			lines = append(lines, "- Read-only: you cannot create or modify files, and you cannot run commands.")
		case RestrictionNoWrites:
			lines = append(lines, "- No file writes: you cannot create or modify files. Reading the workspace and running commands are allowed.")
		}
	}
	if len(input.DeniedTools) > 0 {
		lines = append(lines, "- Unavailable tools: "+strings.Join(input.DeniedTools, ", ")+".")
	}
	return lines
}

var reportLines = []string{
	"Report:",
	"- Close with one status word: progress, waiting, ready, blocked, failed, or dropped.",
	"- If the job is to verify work, finish with one line alone: VERDICT: PASS | FAIL | PARTIAL.",
	"- Include what you changed or found, the paths and line numbers that matter, the commands you ran with their output, and anything you could not verify.",
}

func renderBrief(input SubagentBriefInput) string {
	objective := objectiveOf(input)
	lines := []string{
		roleLine(input),
		"",
		"Objective (verbatim from the caller):",
		objective,
		"",
	}
	lines = append(lines, scopeLines(input.Files)...)
	constraints := constraintLines(input)
	if len(constraints) > 0 {
		lines = append(lines, "", "Constraints:")
		lines = append(lines, constraints...)
	}
	if objective != input.Prompt && strings.TrimSpace(input.Prompt) != "" {
		lines = append(lines, "", "Caller's prompt (verbatim):", input.Prompt)
	}
	lines = append(lines, "")
	lines = append(lines, reportLines...)
	return strings.Join(lines, "\n")
}

// ComposeSubagentBrief 合成发给委派 agent 的提示词。调用方的目标从不转述。
func ComposeSubagentBrief(input SubagentBriefInput) SubagentBrief {
	prompt := input.Prompt
	hasGoal := strings.TrimSpace(input.Goal) != ""
	if strings.TrimSpace(prompt) == "" && !hasGoal {
		return SubagentBrief{Prompt: prompt, Composed: false}
	}
	if IsStructuredSubagentPrompt(prompt) {
		return SubagentBrief{Prompt: prompt, Composed: false}
	}
	return SubagentBrief{Prompt: renderBrief(input), Composed: true}
}
