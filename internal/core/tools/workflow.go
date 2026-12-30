// 文件用途：Workflow 工具：主 agent 写编排脚本，由沙箱运行时执行并把每次 agent() 调用
// 派发为普通子代理；确认卡片展示真实脚本、并发与预算，脚本以哈希钉住确认时的版本。
//
// 来源：core/tools/workflow.ts
package tools

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
)

const maxWorkflowResultChars = 16000

// WorkflowLimits 是工作流运行上限。
type WorkflowLimits struct {
	Concurrency  *float64
	MaxAgents    *float64
	BudgetUsd    *float64
	BudgetTokens *float64
}

// WorkflowMeta 是脚本顶部 export const meta 声明的计划信息。
type WorkflowMeta struct {
	Name        string
	Description string
	Phases      []string
}

// WorkflowUsage 是工作流 token 与成本用量。
type WorkflowUsage struct {
	PromptTokens     int
	CompletionTokens int
	CostUsd          float64
}

// WorkflowRunResult 是工作流运行的最终结果与摘要。
type WorkflowRunResult struct {
	RunID         string
	Status        string
	AgentsStarted int
	Phases        []string
	Usage         WorkflowUsage
	Error         string
	Result        any
}

// WorkflowRunRecord 是一次已启动运行：Promise 读取最终结果。
type WorkflowRunRecord struct {
	RunID   string
	Phases  []string
	Agents  int
	Promise func() WorkflowRunResult
}

// WorkflowSaved 是已保存工作流的脚本。
type WorkflowSaved struct {
	Script string
}

// WorkflowPlanOptions 是确认卡片计划渲染的入参。
type WorkflowPlanOptions struct {
	Name   string
	Meta   *WorkflowMeta
	Limits WorkflowLimits
	Script string
	Args   any
}

// 以下是 core/workflow 与 core/subagent 未落盘模块的注入点。
// shortcut: core/workflow/*（batch 15）与 core/subagent/*（batch 15）尚未落盘；
// 落盘后接入 parseWorkflowMeta / readSavedWorkflow / formatWorkflowPlan / startWorkflowRun / hostWorkflowDispatch。
var (
	ParseWorkflowMetaHook    func(script string) *WorkflowMeta
	ReadSavedWorkflowHook    func(name string) *WorkflowSaved
	FormatWorkflowPlanHook   func(options WorkflowPlanOptions) string
	StartWorkflowRunHook     func(script string, args any, name string, limits WorkflowLimits) *WorkflowRunRecord
	HostWorkflowDispatchHook func(agentType string) any
)

// WORKFLOW_TOOL_META 是 Workflow 工具的元信息，run 返回空串由 workflowTool 覆盖。
var WORKFLOW_TOOL_META = &Tool{
	Name:        "Workflow",
	DisplayName: "Workflow",
	Description: `Run a dynamic workflow: an orchestration script you write, executed by a sandboxed runtime that dispatches subagents. Use it for large fan-out or multi-stage work (audit many files, verify from several angles, migrate many call sites) where the plan is deterministic and intermediate results should NOT enter your context. For one delegated task use Subagent instead.

The script is an async function body (top-level await and return work). It has no filesystem, network, or shell access; every side effect goes through agent() and the subagent permission policy. Available globals:
- agent(prompt, opts?) -> the agent's final text, or a validated object when opts.schema (JSON Schema subset) is given. opts: { agentType?, model?, label?, phase?, schema?, isolation?: "worktree", retries? }. agentType names a configured/markdown/plugin agent or a team roster member (rosters are role templates; their restrictions apply). model overrides the model by configured name/id; an unknown model or agentType is an error, never a silent fallback. Write each prompt as a self-contained brief: the agent has not seen this conversation.
- parallel(thunks) -> barrier: run () => agent(...) thunks concurrently, resolve with all results in order.
- pipeline(items, ...stages) -> no barrier: each item flows through stage(item, originalItem, index) functions as soon as its previous stage finishes.
- phase(title) marks a stage for the timeline; log(message) records progress. Neither enters your context.
- args is the JSON value passed in the tool call; budget exposes remaining budget for the script to check.
- export const meta = { name, description?, phases? } at the top declares the plan shown on the confirmation card.

Limits: concurrency defaults to 8, at most 200 agents per run, and budgetUsd/budgetTokens caps abort in-flight agents and fail later agent() calls once reached. Set a budget for any large fan-out. Workflows cannot nest: dispatched agents do not have the Workflow tool; express depth with parallel/pipeline structure.

Only the script's return value comes back to you, plus a usage summary. Return a compact synthesis, not raw agent reports. The user confirms the plan (the actual script, effective concurrency and budget; meta is shown as script-declared) before the run starts. Saved workflows live in .tnt/workflows/<name>.ts (project) or ~/.tnt/workflows/<name>.ts (global) and can be run by passing name without a script.`,
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySignal,
	Parameters: ToolParametersSchema{
		Type: "object",
		Properties: map[string]ParameterSchema{
			"script": {
				Type:        "string",
				Description: "The orchestration script (async function body using agent/parallel/pipeline/phase/log/args/budget). Omit only when name refers to a saved workflow.",
			},
			"name": {
				Type:        "string",
				Description: "Workflow name for the confirmation card and run ledger. Without a script, the saved workflow of this name is run.",
			},
			"args": {
				Type:        "object",
				Description: "JSON object exposed to the script as the args global.",
			},
			"concurrency": {
				Type:        "number",
				Description: "Max simultaneous agents. Default 8.",
			},
			"maxAgents": {
				Type:        "number",
				Description: "Max agent() calls in the run. Default 200.",
			},
			"budgetUsd": {
				Type:        "number",
				Description: "USD cap for the whole run; reaching it aborts in-flight agents.",
			},
			"budgetTokens": {
				Type:        "number",
				Description: "Token cap (prompt + completion) for the whole run.",
			},
		},
	},
	Run: func(args map[string]any, context *ToolRunContext) (ToolRunResult, error) {
		return "", nil
	},
}

// WorkflowToolInput 是 resolveWorkflowToolInput 的返回。
type WorkflowToolInput struct {
	Script string
	Name   string
	Args   any
	Limits WorkflowLimits
}

func workflowPositiveNumber(value any, field string) (*float64, error) {
	if value == nil {
		return nil, nil
	}
	switch v := value.(type) {
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
			return nil, errors.New(toolText("workflow.positiveNumber", "Workflow {field} must be a positive number.", map[string]any{"field": field}))
		}
		return &v, nil
	case int:
		if v <= 0 {
			return nil, errors.New(toolText("workflow.positiveNumber", "Workflow {field} must be a positive number.", map[string]any{"field": field}))
		}
		f := float64(v)
		return &f, nil
	case json.Number:
		parsed, err := v.Float64()
		if err != nil || parsed <= 0 {
			return nil, errors.New(toolText("workflow.positiveNumber", "Workflow {field} must be a positive number.", map[string]any{"field": field}))
		}
		return &parsed, nil
	default:
		return nil, errors.New(toolText("workflow.positiveNumber", "Workflow {field} must be a positive number.", map[string]any{"field": field}))
	}
}

// ResolveWorkflowToolInput 解析并校验 Workflow 工具入参；脚本缺失时按名字读已保存工作流。
func ResolveWorkflowToolInput(raw map[string]any) (WorkflowToolInput, error) {
	var zero WorkflowToolInput
	name := ""
	if value, ok := raw["name"].(string); ok && strings.TrimSpace(value) != "" {
		name = strings.TrimSpace(value)
	}
	var script string
	if value, ok := raw["script"].(string); ok && strings.TrimSpace(value) != "" {
		script = value
	} else {
		if name == "" {
			return zero, errors.New(toolText("workflow.needsScript", "Workflow needs a script, or the name of a saved workflow.", nil))
		}
		var saved *WorkflowSaved
		if ReadSavedWorkflowHook != nil {
			saved = ReadSavedWorkflowHook(name)
		}
		if saved == nil {
			return zero, errors.New(toolText("workflow.noSaved", "No saved workflow named \"{name}\" in .tnt/workflows or ~/.tnt/workflows.", map[string]any{"name": name}))
		}
		script = saved.Script
	}
	var meta *WorkflowMeta
	if ParseWorkflowMetaHook != nil {
		meta = ParseWorkflowMetaHook(script)
	}
	resolvedName := name
	if resolvedName == "" {
		if meta != nil && meta.Name != "" {
			resolvedName = meta.Name
		} else {
			resolvedName = "workflow"
		}
	}
	concurrency, err := workflowPositiveNumber(raw["concurrency"], "concurrency")
	if err != nil {
		return zero, err
	}
	maxAgents, err := workflowPositiveNumber(raw["maxAgents"], "maxAgents")
	if err != nil {
		return zero, err
	}
	budgetUsd, err := workflowPositiveNumber(raw["budgetUsd"], "budgetUsd")
	if err != nil {
		return zero, err
	}
	budgetTokens, err := workflowPositiveNumber(raw["budgetTokens"], "budgetTokens")
	if err != nil {
		return zero, err
	}
	return WorkflowToolInput{
		Script: script,
		Name:   resolvedName,
		Args:   raw["args"],
		Limits: WorkflowLimits{
			Concurrency:  concurrency,
			MaxAgents:    maxAgents,
			BudgetUsd:    budgetUsd,
			BudgetTokens: budgetTokens,
		},
	}, nil
}

// FormatWorkflowToolResult 只返回最终结果与摘要，中间 agent 输出不会回来。
func FormatWorkflowToolResult(result WorkflowRunResult) string {
	agentsLine := fmt.Sprintf("Agents started: %d", result.AgentsStarted)
	if len(result.Phases) > 0 {
		agentsLine += "; phases: " + strings.Join(result.Phases, " → ")
	}
	lines := []string{
		fmt.Sprintf("Workflow run %s: %s", result.RunID, result.Status),
		agentsLine,
		fmt.Sprintf("Usage: %d prompt + %d completion tokens, $%.4f", result.Usage.PromptTokens, result.Usage.CompletionTokens, result.Usage.CostUsd),
	}
	if result.Error != "" {
		lines = append(lines, "Error: "+result.Error)
	}
	if result.Status == "completed" {
		rendered := ""
		if text, ok := result.Result.(string); ok {
			rendered = text
		} else {
			encoded, err := json.MarshalIndent(result.Result, "", "  ")
			if err != nil || result.Result == nil {
				rendered = "null"
			} else {
				rendered = string(encoded)
			}
		}
		runes := []rune(rendered)
		if len(runes) > maxWorkflowResultChars {
			rendered = string(runes[:maxWorkflowResultChars]) + fmt.Sprintf("\n[... result truncated at %d characters; return a more compact synthesis from the script]", maxWorkflowResultChars)
		}
		lines = append(lines, "", "Result:", rendered)
	}
	return strings.Join(lines, "\n")
}

func workflowScriptHash(script string) string {
	digest := sha256.Sum256([]byte(script))
	return hex.EncodeToString(digest[:])
}

// workflowTool 构造 Workflow 工具。
func workflowTool() *Tool {
	tool := *WORKFLOW_TOOL_META
	tool.Interruptible = ToolInterruptibilitySignal
	tool.Preprocess = func(args map[string]any) (PreprocessToolCallResult, error) {
		input, err := ResolveWorkflowToolInput(args)
		if err != nil {
			return PreprocessToolCallResult{}, err
		}
		// 以哈希钉住被批准的脚本：确认卡与执行之间被改过的已保存工作流不能未经审核就运行。
		pinned := make(map[string]any, len(args)+1)
		for key, value := range args {
			pinned[key] = value
		}
		pinned["confirmedScriptHash"] = workflowScriptHash(input.Script)
		var meta *WorkflowMeta
		if ParseWorkflowMetaHook != nil {
			meta = ParseWorkflowMetaHook(input.Script)
		}
		plan := ""
		if FormatWorkflowPlanHook != nil {
			plan = FormatWorkflowPlanHook(WorkflowPlanOptions{
				Name:   input.Name,
				Meta:   meta,
				Limits: input.Limits,
				Script: input.Script,
				Args:   input.Args,
			})
		}
		return PreprocessToolCallResult{
			Args:    pinned,
			Preview: []ToolCallPreview{{Type: "text", Content: plan}},
		}, nil
	}
	tool.Run = func(args map[string]any, runContext *ToolRunContext) (ToolRunResult, error) {
		input, err := ResolveWorkflowToolInput(args)
		if err != nil {
			return nil, err
		}
		if expected, ok := args["confirmedScriptHash"].(string); ok {
			if workflowScriptHash(input.Script) != expected {
				return nil, errors.New(toolText("workflow.scriptChanged",
					"The saved workflow changed after it was approved; review the updated script and confirm again before running it.", nil))
			}
		}
		if StartWorkflowRunHook == nil {
			return nil, errors.New("workflow runtime is not available")
		}
		record := StartWorkflowRunHook(input.Script, input.Args, input.Name, input.Limits)
		if record == nil || record.Promise == nil {
			return nil, errors.New("workflow runtime is not available")
		}
		return FormatWorkflowToolResult(record.Promise()), nil
	}
	return &tool
}

// WorkflowTool 是 Workflow 工具实例。
var WorkflowTool = workflowTool()
