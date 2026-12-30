// workflow 运行的确认文案，Workflow 工具的权限预览与 `/workflow <name>` 的
// 两步确认共用，让两个入口向用户承诺同样的事实。
//
// 脚本自报的 `meta`（name/description/phases）被标注为“未验证”：脚本可以声明
// 无害的阶段却做别的事。因此实际脚本源码也一并给出（过长时首尾保留并标注
// 省略），连同运行时归一化后的有效并发/代理/预算上限，用户批准的是真正会跑
// 的东西。
//
// 来源：core/workflow/plan.ts
package workflow

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

const (
	scriptHeadChars = 3000
	scriptTailChars = 1000
)

type effectiveWorkflowLimits struct {
	concurrency  int
	maxAgents    int
	budgetUsd    *float64
	budgetTokens *int
}

// effectiveLimits 镜像 core 运行时的 normalizeLimits，让卡片展示真正会执行的
// 数值，而不是原始请求。
func effectiveLimits(limits *WorkflowLimits) effectiveWorkflowLimits {
	out := effectiveWorkflowLimits{
		concurrency: WorkflowDefaultConcurrency,
		maxAgents:   WorkflowDefaultMaxAgents,
	}
	if limits == nil {
		return out
	}
	if limits.Concurrency > 0 {
		out.concurrency = maxInt(1, limits.Concurrency)
	}
	if limits.MaxAgents != 0 {
		out.maxAgents = maxInt(0, limits.MaxAgents)
	}
	if limits.BudgetUsd != nil && !math.IsNaN(*limits.BudgetUsd) && !math.IsInf(*limits.BudgetUsd, 0) && *limits.BudgetUsd >= 0 {
		value := *limits.BudgetUsd
		out.budgetUsd = &value
	}
	if limits.BudgetTokens != nil && *limits.BudgetTokens >= 0 {
		value := *limits.BudgetTokens
		out.budgetTokens = &value
	}
	return out
}

func scriptSection(script string) []string {
	total := len([]rune(script))
	if total <= scriptHeadChars+scriptTailChars {
		return []string{fmt.Sprintf("Script (%d chars):", total), script}
	}
	omitted := total - scriptHeadChars - scriptTailChars
	runes := []rune(script)
	head := string(runes[:scriptHeadChars])
	tail := string(runes[total-scriptTailChars:])
	return []string{
		fmt.Sprintf("Script (%d chars, truncated for display — %d chars omitted in the middle; review the full script before approving if the omitted part matters):", total, omitted),
		head,
		fmt.Sprintf("…[%d chars omitted]…", omitted),
		tail,
	}
}

// FormatWorkflowPlanOptions 是确认文案的输入。
type FormatWorkflowPlanOptions struct {
	// Args 是暴露给脚本的 args 值，一并展示让批准覆盖它。
	Args   any
	Meta   *WorkflowMeta
	Limits *WorkflowLimits
	Name   string
	// Script 是真正会跑的脚本；原样（截断后）展示。
	Script    string
	HasScript bool
	HasArgs   bool
}

// FormatWorkflowPlan 生成确认文案。
func FormatWorkflowPlan(options FormatWorkflowPlanOptions) string {
	limits := effectiveLimits(options.Limits)
	lines := []string{"Workflow: " + options.Name}
	if options.Meta != nil && (options.Meta.Description != "" || len(options.Meta.Phases) > 0) {
		lines = append(lines, "Declared by the script itself (meta, not verified — the script below is what actually runs):")
		if options.Meta.Description != "" {
			lines = append(lines, "  "+options.Meta.Description)
		}
		if len(options.Meta.Phases) > 0 {
			lines = append(lines, "  Phases: "+strings.Join(options.Meta.Phases, " → "))
		}
	}
	lines = append(lines, fmt.Sprintf("Concurrency: %d, max agents: %d", limits.concurrency, limits.maxAgents))
	budgets := []string{}
	if limits.budgetUsd != nil {
		budgets = append(budgets, "$"+trimFloat(*limits.budgetUsd))
	}
	if limits.budgetTokens != nil {
		budgets = append(budgets, fmt.Sprintf("%d tokens", *limits.budgetTokens))
	}
	if len(budgets) > 0 {
		lines = append(lines, "Budget cap: "+strings.Join(budgets, ", ")+" (dispatches reserve budget up front and usage is booked as reported, including failed agents; at most one agent beyond the reserved estimate can cross the cap)")
	} else {
		lines = append(lines, "Budget cap: none set (agent-count cap still applies)")
	}
	lines = append(lines,
		"Agents run as subagents under the session permission policy; "+
			"intermediate results stay in the script, only the final result returns.")
	if options.HasArgs {
		rendered := ""
		if data, err := json.MarshalIndent(options.Args, "", "  "); err == nil {
			rendered = string(data)
		} else {
			rendered = fmt.Sprint(options.Args)
		}
		lines = append(lines, "", "Args (exposed to the script as the args global):")
		if len([]rune(rendered)) > 2000 {
			lines = append(lines, fmt.Sprintf("%s\n…[args truncated for display, %d chars total]", sliceChars(rendered, 2000), len([]rune(rendered))))
		} else {
			lines = append(lines, rendered)
		}
	}
	if options.HasScript {
		lines = append(lines, "")
		lines = append(lines, scriptSection(options.Script)...)
	}
	return strings.Join(lines, "\n")
}
