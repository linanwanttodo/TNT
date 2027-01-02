// Goal 工具：让模型设置、查看或清除当前会话目标（TUI 输入框上方的 GOAL 指示器会同步显示）。
package tools

import (
	"errors"
	"strings"
)

// SessionGoalHooks 由宿主注入会话目标读写（core/session 依赖 core/tools，不能反向 import）。
var (
	GetSessionGoalHook func() string
	SetSessionGoalHook func(goal string)
)

// GoalTool 是模型可调用的会话目标工具。
var GoalTool = &Tool{
	Name:        "Goal",
	DisplayName: "Goal",
	Description: "Set, view, or clear the current session goal. Use action=set with goal text, action=get to read it, or action=clear to remove it.",
	Parameters: ToolParametersSchema{
		Type: "object",
		Properties: map[string]ParameterSchema{
			"action": {
				Type:        "string",
				Description: "set (default), get, or clear",
				Enum:        []string{"set", "get", "clear"},
			},
			"goal": {
				Type:        "string",
				Description: "The goal text to set",
			},
		},
	},
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySelf,
	Run: func(args map[string]any, _ *ToolRunContext) (ToolRunResult, error) {
		action := "set"
		if value, ok := args["action"].(string); ok && strings.TrimSpace(value) != "" {
			action = strings.ToLower(strings.TrimSpace(value))
		}
		switch action {
		case "get":
			current := ""
			if GetSessionGoalHook != nil {
				current = GetSessionGoalHook()
			}
			if current == "" {
				return "No goal is set.", nil
			}
			return "Current goal: " + current, nil
		case "clear":
			if SetSessionGoalHook != nil {
				SetSessionGoalHook("")
			}
			return "Session goal cleared.", nil
		default:
			goal := ""
			if value, ok := args["goal"].(string); ok {
				goal = strings.TrimSpace(value)
			}
			if goal == "" {
				return nil, errors.New("goal is required when action=set")
			}
			if SetSessionGoalHook != nil {
				SetSessionGoalHook(goal)
			}
			return "Session goal set: " + goal, nil
		}
	},
}
