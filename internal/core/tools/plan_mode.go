// 计划模式工具：EnterPlanMode / ExitPlanMode / UpdatePlan；权限侧是重点，
// 进入计划模式无需询问，离开时才由策略提示。
// 来源：core/tools/planMode.ts
package tools

import (
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/plans"
)

const enterPlanModeTriggers = `Call this before starting work when any of these is true:
- A feature or behaviour is being added rather than a fault being fixed.
- More than one approach would work and the choice matters.
- The change alters behaviour that already exists, or the architecture around it.
- The work will likely touch more than two or three files.
- The request is unclear enough that finding out what is being asked comes first.
- The user's preferences decide the outcome and they have not said which.`

func emptyObjectParameters() ToolParametersSchema {
	return ToolParametersSchema{Type: "object", Properties: map[string]ParameterSchema{}}
}

// EnterPlanModeTool 让代理主动请求进入计划模式。
var EnterPlanModeTool = Tool{
	Name:        "EnterPlanMode",
	DisplayName: "EnterPlanMode",
	Description: `Ask to work in plan mode: investigate, then produce a plan the user approves before any code is written.

` + enterPlanModeTriggers + `

Do not call this for a request that is already clear and small - a typo, a one-line fix, a rename, a question about the code, or a task the user explicitly asked to be done now. Those are cheaper to do than to plan.

In plan mode you may read everything and write documentation, but a write to code is refused and shell commands that could modify the project are limited. Write the plan to a documentation file, then call ExitPlanMode to hand it over for approval.`,
	Parameters:    emptyObjectParameters(),
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Run: func(args map[string]any, ctx *ToolRunContext) (ToolRunResult, error) {
		if !permissions.EnterPlanProfile() {
			return "Plan mode could not be switched on in this host; ask the user to switch the permission mode to plan instead.", nil
		}
		location := ".tnt/plans/plan.md"
		created := false
		if plan, err := plans.CreatePlanFile(plans.PlanFileOptions{}); err == nil {
			location = plan.Location.RelativePath
			created = plan.Created
		}
		createdSuffix := ""
		if created {
			createdSuffix = " (created)"
		}
		return fmt.Sprintf("Plan mode is on. The plan file is %s%s. Record the plan there with UpdatePlan: the decisions behind it and an ordered checklist of \"- [ ] step\" items. Code cannot be modified while this is on; call ExitPlanMode to hand the plan over for approval.", location, createdSuffix), nil
	},
}

// ExitPlanModeTool 交出完成的计划并离开计划模式。
var ExitPlanModeTool = Tool{
	Name:        "ExitPlanMode",
	DisplayName: "ExitPlanMode",
	Description: `Hand the finished plan over for approval and leave plan mode.

Call this once the plan is written and unambiguous. It does not carry the plan as an argument: the user reads the file you wrote. If part of the request is still unclear, ask about it first and call this only when the plan is ready to be judged.

Do not call this to answer a question or to report research. If no code was going to change, there was nothing to plan and this tool has nothing to approve.`,
	Parameters:    emptyObjectParameters(),
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Run: func(args map[string]any, ctx *ToolRunContext) (ToolRunResult, error) {
		if !permissions.ExitPlanProfile() {
			return "Plan mode could not be switched off in this host; ask the user to switch the permission mode back instead.", nil
		}
		detail := ""
		snapshot := plans.ReadPlanSnapshot(plans.PlanFileOptions{})
		if snapshot.Exists {
			detail = fmt.Sprintf(" Plan file: %s", snapshot.RelativePath)
			if snapshot.Total > 0 {
				detail += fmt.Sprintf(" (%d/%d steps done). While carrying it out, mark each finished step done with UpdatePlan({ action: \"check\", step: N }) or by editing the plan file.", snapshot.Done, snapshot.Total)
			} else {
				detail += "."
			}
		}
		return fmt.Sprintf("Plan mode is off and changes are allowed again.%s Once the user responds to the plan, carry it out.", detail), nil
	},
}

const maxPlanContentBytes = 256 * 1024

func hasPlanControlChars(text string) bool {
	for _, r := range text {
		if (r >= 0x00 && r <= 0x08) || r == 0x0b || r == 0x0c || (r >= 0x0e && r <= 0x1f) || r == 0x7f {
			return true
		}
	}
	return false
}

func describePlan(snapshot plans.PlanSnapshot, headline string) string {
	lines := []string{headline, fmt.Sprintf("Plan file: %s", snapshot.RelativePath)}
	if snapshot.Total > 0 {
		lines = append(lines, fmt.Sprintf("Progress: %d/%d steps done.", snapshot.Done, snapshot.Total))
		if snapshot.CurrentStep != nil {
			lines = append(lines, fmt.Sprintf("Current step #%d: %s", snapshot.CurrentStep.Index, snapshot.CurrentStep.Text))
		} else {
			lines = append(lines, "All steps are done.")
		}
	} else {
		lines = append(lines, `The plan has no checklist steps yet. Add ordered steps as "- [ ] step" lines.`)
	}
	return strings.Join(lines, "\n")
}

// UpdatePlanTool 是计划模式里唯一允许的写入：只写会话的计划 markdown 文件，绝不写项目代码。
var UpdatePlanTool = Tool{
	Name:        "UpdatePlan",
	DisplayName: "UpdatePlan",
	Description: `Write or update the session's markdown plan file (.tnt/plans/<session>.md).
Actions:
- write (content required): replace the plan file with the given markdown. Use "- [ ] step" lines for the ordered checklist; include the decisions that explain the steps.
- check (step required): mark the 1-based checklist step done.
- uncheck (step required): reopen that step.
Use this in plan mode to produce the plan; it only touches the plan file. Do not use it for project files.`,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"action"},
		Properties: map[string]ParameterSchema{
			"action": {
				Type:        "string",
				Enum:        []string{"write", "check", "uncheck"},
				Description: "The operation to perform",
			},
			"content": {
				Type:        "string",
				Description: `Full markdown plan content for write. Use "- [ ] step" lines for ordered steps.`,
			},
			"step": {
				Type:        "number",
				Description: "1-based checklist step number for check/uncheck",
			},
		},
	},
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Run: func(args map[string]any, ctx *ToolRunContext) (ToolRunResult, error) {
		action, _ := args["action"].(string)
		switch action {
		case "write":
			content, ok := args["content"].(string)
			if !ok {
				return `Error: content is required for write. Next step: pass the full markdown plan via { action: "write", content: "..." }.`, nil
			}
			if len([]byte(content)) > maxPlanContentBytes {
				return fmt.Sprintf("Error: the plan content is larger than the %d byte limit. Next step: keep the plan to the decisions and checklist steps that matter, not the full transcript.", maxPlanContentBytes), nil
			}
			if hasPlanControlChars(content) {
				return "Error: the plan content contains control characters. Next step: write plain markdown text with tabs and newlines only.", nil
			}
			snapshot, err := plans.WritePlanContent(content, plans.PlanFileOptions{})
			if err != nil {
				return "", err
			}
			return describePlan(snapshot, "Plan saved."), nil
		case "check", "uncheck":
			step, isNumber := args["step"].(float64)
			if !isNumber {
				if intStep, ok := args["step"].(int); ok {
					step = float64(intStep)
					isNumber = true
				}
			}
			if !isNumber || step != step { // NaN 检查
				return `Error: step is required for check/uncheck. Next step: pass the 1-based step number, for example { action: "check", step: 1 }.`, nil
			}
			stepNumber := int(step)
			done := action == "check"
			result := plans.SetPlanStepDone(stepNumber, done, plans.PlanFileOptions{})
			if result.Err != "" {
				return fmt.Sprintf("Error: %s", result.Err), nil
			}
			state := "not done"
			if done {
				state = "done"
			}
			return describePlan(result.Snapshot, fmt.Sprintf("Step %d marked %s.", stepNumber, state)), nil
		}
		return `Error: action must be "write", "check" or "uncheck".`, nil
	},
}
