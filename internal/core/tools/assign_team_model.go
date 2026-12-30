// 文件用途：AssignTeamModel 工具：为当前团队某成员设置后续派发使用的模型；
// 校验成员与模型后写入会话覆盖表（不修改共享的 roster 文件）。
//
// 来源：core/tools/assignTeamModel.ts
package tools

import (
	"errors"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// TeamMember 是团队成员的最小视图。
type TeamMember struct {
	Name string
}

// TeamDefinition 是团队定义的最小视图。
type TeamDefinition struct {
	Name    string
	Members []TeamMember
}

// ModelConfigView 是已配置模型的最小视图。
type ModelConfigView struct {
	Name  string
	Model string
}

// ModelServiceState 是模型服务状态的最小视图。
type ModelServiceState struct {
	Assistant *ModelServiceAssistant
}

// ModelServiceAssistant 是 assistant 配置里的模型列表。
type ModelServiceAssistant struct {
	Models []*ModelConfigView
}

// TeamModelAssignmentInput 是校验团队模型分配的输入。
type TeamModelAssignmentInput struct {
	Member     any
	Model      any
	ActiveTeam *TeamDefinition
	ModelState ModelServiceState
}

// TeamModelAssignment 是校验后的分配结果。
type TeamModelAssignment struct {
	Member string
	Model  string
}

func findConfiguredTeamModel(state ModelServiceState, name string) *ModelConfigView {
	if state.Assistant == nil {
		return nil
	}
	for _, model := range state.Assistant.Models {
		if model != nil && (model.Name == name || model.Model == name) {
			return model
		}
	}
	return nil
}

func configuredTeamModelNames(state ModelServiceState) []string {
	names := make([]string, 0)
	seen := make(map[string]struct{})
	if state.Assistant != nil {
		for _, model := range state.Assistant.Models {
			if model == nil {
				continue
			}
			name := model.Name
			if name == "" {
				name = model.Model
			}
			if name == "" {
				continue
			}
			if _, exists := seen[name]; exists {
				continue
			}
			seen[name] = struct{}{}
			names = append(names, name)
		}
	}
	return names
}

// ResolveTeamModelAssignment 在写入会话前校验团队模型分配。
func ResolveTeamModelAssignment(input TeamModelAssignmentInput) (TeamModelAssignment, error) {
	member := ""
	if text, ok := input.Member.(string); ok {
		member = strings.TrimSpace(text)
	}
	if member == "" {
		return TeamModelAssignment{}, errors.New(i18n.T("tools.assignTeamModelMemberRequired", nil))
	}
	team := input.ActiveTeam
	if team == nil {
		return TeamModelAssignment{}, errors.New(i18n.T("tools.assignTeamModelNoActiveTeam", nil))
	}
	foundMember := false
	memberNames := make([]string, 0, len(team.Members))
	for _, candidate := range team.Members {
		memberNames = append(memberNames, candidate.Name)
		if candidate.Name == member {
			foundMember = true
		}
	}
	if !foundMember {
		return TeamModelAssignment{}, errors.New(i18n.T("tools.assignTeamModelUnknownMember", map[string]any{
			"member":  member,
			"team":    team.Name,
			"members": strings.Join(memberNames, ", "),
		}))
	}
	model := ""
	if text, ok := input.Model.(string); ok {
		model = strings.TrimSpace(text)
	}
	if model == "" {
		return TeamModelAssignment{}, errors.New(i18n.T("tools.assignTeamModelModelRequired", map[string]any{"member": member}))
	}
	if findConfiguredTeamModel(input.ModelState, model) == nil {
		available := configuredTeamModelNames(input.ModelState)
		if len(available) > 0 {
			return TeamModelAssignment{}, errors.New(i18n.T("tools.assignTeamModelUnknownModel", map[string]any{
				"model":  model,
				"models": strings.Join(available, ", "),
			}))
		}
		return TeamModelAssignment{}, errors.New(i18n.T("tools.assignTeamModelNoModels", map[string]any{"model": model}))
	}
	return TeamModelAssignment{Member: member, Model: model}, nil
}

// 与 session / team / services 的注入点；对应批次落盘后改为直接调用。
var (
	sessionActiveTeamHook           func() string
	sessionSetTeamModelOverrideHook func(member, model string)
	loadTeamsHook                   func(cwd string) []TeamDefinition
	modelServiceStateHook           func() ModelServiceState
)

// AssignTeamModelTool 是 AssignTeamModel 工具定义（meta 来自 subagent/index.ts）。
var AssignTeamModelTool = &Tool{
	Name:        "AssignTeamModel",
	DisplayName: "Assign Team Model",
	Description: "Set the model a team member runs on for subsequent dispatches. Only works while a team is active: the member must be on that team, and the model must be one of the configured models. The member's persona is unchanged, the assignment lasts for this session (including a resume), and it does not affect work already running.",
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"member", "model"},
		Properties: map[string]ParameterSchema{
			"member": {
				Type:        "string",
				Description: "The team member's name, as shown by the agent listing tool.",
			},
			"model": {
				Type:        "string",
				Description: "The configured model name or model id to run this member on.",
			},
		},
	},
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySelf,
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		var modelState ModelServiceState
		if modelServiceStateHook != nil {
			modelState = modelServiceStateHook()
		}
		activeTeamName := ""
		if sessionActiveTeamHook != nil {
			activeTeamName = sessionActiveTeamHook()
		}
		var activeTeam *TeamDefinition
		if activeTeamName != "" && loadTeamsHook != nil {
			for _, team := range loadTeamsHook(workspaceRoot()) {
				if team.Name == activeTeamName {
					copied := team
					activeTeam = &copied
					break
				}
			}
		}
		assignment, err := ResolveTeamModelAssignment(TeamModelAssignmentInput{
			Member:     args["member"],
			Model:      args["model"],
			ActiveTeam: activeTeam,
			ModelState: modelState,
		})
		if err != nil {
			return nil, err
		}
		if sessionSetTeamModelOverrideHook != nil {
			sessionSetTeamModelOverrideHook(assignment.Member, assignment.Model)
		}
		return fmt.Sprintf("Assigned model %q to team member %q for subsequent dispatches.", assignment.Model, assignment.Member), nil
	},
}
