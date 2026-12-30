// SummonTeam 的编排，生成为一段 workflow 脚本。
//
// 名册是预设，不是第二套编排引擎：本模块把（团队、目标、模式、成员）转成
// 给 core workflow 运行时用的确定性脚本，既有 CLI 派发（workflow/host.go）
// 把每个 agent() 当作普通子代理运行，名册 restriction 与模型指定都在内。
// 领队不再在自己的上下文里持有计划、逐轮派发成员；计划就是脚本结构，成员
// 报告留在脚本变量里，只有领队的综合回到主代理。
//
// 模式语义现在是结构性的，不是给模型的指示：
//   - auto：领队先规划（一次受 schema 校验的 agent() 调用，选出本次真正需要的
//     成员子集并各给一个任务），然后这些分派并行运行。保留了 auto 旧含义——
//     领队决定谁需要——而领队不持有派发循环。
//   - parallel：所有选中成员一起派发（parallel 屏障，因为综合需要每份报告）。
//   - serial：成员按给定顺序逐个运行，每个都显式拿到之前的报告。pipeline
//     表达不了：它没有条目之间的顺序，只有单个条目的阶段顺序。
//
// 成员 intercom 在这条路径冻结：成员被告知不能互相发消息，派发时不注入
// 简报（该注入在 Subagent 工具里，本路径绕过它），成员发现的一切必须落在
// 报告里供综合。
//
// 来源：core/workflow/teamScript.ts
package workflow

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/team"
)

// TeamRunMode 是团队运行模式（对应 core/index.d.ts 的 TeamRunMode）。
type TeamRunMode string

const (
	TeamRunModeAuto     TeamRunMode = "auto"
	TeamRunModeParallel TeamRunMode = "parallel"
	TeamRunModeSerial   TeamRunMode = "serial"
)

// TeamWorkflowArgs 是暴露给生成脚本的 args。
type TeamWorkflowArgs struct {
	Team    string                `json:"team"`
	Goal    string                `json:"goal"`
	Mode    TeamRunMode           `json:"mode"`
	Lead    TeamWorkflowRoleRef   `json:"lead"`
	Members []TeamWorkflowRoleRef `json:"members"`
}

// TeamWorkflowRoleRef 是 args 里的角色引用（名字 + 描述）。
type TeamWorkflowRoleRef struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// TeamWorkflowPlan 是生成好的团队 workflow。
type TeamWorkflowPlan struct {
	// Script 是给 core 运行时的脚本源码（async 函数体 + meta）。
	Script string `json:"script"`
	// Args 是暴露给脚本 args 的 JSON 值。
	Args TeamWorkflowArgs `json:"args"`
	// Name 是确认卡片与 workflow 账本上的运行名。
	Name string `json:"name"`
	// Limits 是本次运行的并发 / 代理数 / 预算上限。
	Limits WorkflowLimits `json:"limits"`
}

// IsLegacyTeamDispatch 让旧的领队驱动派发在新路径磨合期保留为显式 opt-in。
// 调用时读取而不是模块加载时，长驻进程只能由启动环境切换，测试也可逐用例切换。
func IsLegacyTeamDispatch(lookup func(string) string) bool {
	if lookup == nil {
		lookup = os.Getenv
	}
	raw := strings.ToLower(strings.TrimSpace(lookup("TNT_TEAM_LEGACY")))
	return raw == "1" || raw == "true" || raw == "yes"
}

func positiveEnvNumber(raw string, present bool) (float64, bool) {
	if !present || strings.TrimSpace(raw) == "" {
		return 0, false
	}
	value, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 {
		return 0, false
	}
	return value, true
}

// TeamWorkflowLimits 计算运行上限：并发默认是成员数且不超过默认 8（serial
// 模式为 1，脚本本来就是顺序的），代理数上限收紧为选中成员数加领队的规划与
// 综合调用，预算可由 TNT_TEAM_BUDGET_USD / TNT_TEAM_BUDGET_TOKENS 进程级设置。
// SummonTeam 的参数不变。
func TeamWorkflowLimits(mode TeamRunMode, memberCount int, env func(string) string) WorkflowLimits {
	lookup := env
	if lookup == nil {
		lookup = os.Getenv
	}
	concurrency := 1
	if mode != TeamRunModeSerial {
		concurrency = minInt(8, memberCount)
		if raw, present := lookupOKEnv(lookup, "TNT_TEAM_CONCURRENCY"); present {
			if override, ok := positiveEnvNumber(raw, true); ok {
				concurrency = int(math.Floor(override))
			}
		}
		concurrency = maxInt(1, concurrency)
	}
	limits := WorkflowLimits{
		Concurrency: concurrency,
		MaxAgents:   memberCount + 2,
	}
	if raw, present := lookupOKEnv(lookup, "TNT_TEAM_BUDGET_USD"); present {
		if value, ok := positiveEnvNumber(raw, true); ok {
			usd := value
			limits.BudgetUsd = &usd
		}
	}
	if raw, present := lookupOKEnv(lookup, "TNT_TEAM_BUDGET_TOKENS"); present {
		if value, ok := positiveEnvNumber(raw, true); ok {
			tokens := int(math.Floor(value))
			limits.BudgetTokens = &tokens
		}
	}
	return limits
}

// lookupOKEnv 统一 lookup 的“存在”语义：空串视为不存在。
func lookupOKEnv(lookup func(string) string, key string) (string, bool) {
	value := lookup(key)
	return value, strings.TrimSpace(value) != ""
}

// BuildTeamWorkflow 生成团队 workflow 脚本。名册数据经 args 传递，从不插值
// 进源码，所以包含引号或反引号的目标 / 描述无法破坏（或注入）脚本；只有
// meta 声明（名称、描述、阶段，全部由团队名与模式推导）经 JSON 编码内嵌。
func BuildTeamWorkflow(definition team.TeamDefinition, goal string, mode TeamRunMode, members []team.TeamMember, env func(string) string) (*TeamWorkflowPlan, error) {
	lead := definition.Lead
	if lead.Name == "" {
		return nil, errors.New("Team " + definition.Name + " has no lead")
	}
	name := "team-" + definition.Name
	phases := []string{"members", "synthesis"}
	if mode == TeamRunModeAuto {
		phases = []string{"plan", "members", "synthesis"}
	}
	meta := map[string]any{
		"name":        name,
		"description": "SummonTeam " + definition.Name + " (" + string(mode) + "): roster members dispatched by a generated workflow script, lead synthesizes.",
		"phases":      phases,
	}
	metaJSON, _ := json.Marshal(meta)
	script := "export const meta = " + string(metaJSON) + ";\n\n" + teamWorkflowScriptBody

	roleRefs := make([]TeamWorkflowRoleRef, 0, len(members))
	for _, member := range members {
		roleRefs = append(roleRefs, TeamWorkflowRoleRef{Name: member.Name, Description: member.Description})
	}
	return &TeamWorkflowPlan{
		Script: script,
		Args: TeamWorkflowArgs{
			Team:    definition.Name,
			Goal:    goal,
			Mode:    mode,
			Lead:    TeamWorkflowRoleRef{Name: lead.Name, Description: lead.Description},
			Members: roleRefs,
		},
		Name:   name,
		Limits: TeamWorkflowLimits(mode, len(members), env),
	}, nil
}

// teamWorkflowScriptBody 是生成脚本的主体，与 TS 模板里的脚本体逐字一致。
const teamWorkflowScriptBody = `const { team: teamName, goal, mode, lead, members } = args;
const REPORT_CAP = 12000;
const cap = (text) =>
  text.length > REPORT_CAP
    ? text.slice(0, REPORT_CAP) + "\n[... report truncated for synthesis]"
    : text;
const goalText = goal
  ? "Goal from the main agent:\n" + goal
  : "The main agent did not state a separate goal. Do your role's standard pass over the current state of the work and report what you find; do not invent a larger task.";
const noIntercom =
  "You cannot message the other members during this run and they cannot see your work in progress: everything the lead needs must be in your final report.";

function memberPrompt(member, task, prior) {
  const lines = [
    "You are " + member.name + " on the " + teamName + " team.",
    "Your role: " + member.description,
    goalText,
  ];
  if (task) {
    lines.push("Your assignment from the lead:\n" + task);
  }
  if (prior && prior.length) {
    lines.push(
      "Reports from the members who ran before you:\n" +
        prior
          .map((entry) => "## " + entry.member + "\n" + cap(entry.report))
          .join("\n\n"),
    );
  }
  lines.push(
    "Do your part of the work, verify what you claim, and report back: what you did or found, the evidence, and anything still open. " +
      noIntercom,
  );
  return lines.join("\n\n");
}

let assignments;
if (mode === "auto") {
  phase("plan");
  const roster = members
    .map((member) => "- " + member.name + ": " + member.description)
    .join("\n");
  const plan = await agent(
    [
      "You are the lead of the " + teamName + " team. Your role: " + lead.description,
      goalText,
      "Team members in scope for this run:\n" + roster,
      "Plan the work: choose only the members this goal actually needs and give each a self-contained assignment (they have not seen the main conversation and cannot message each other). Do not assign work to yourself. Return the assignments as structured output.",
    ].join("\n\n"),
    {
      agentType: lead.name,
      label: lead.name + " (plan)",
      retries: 1,
      schema: {
        type: "object",
        required: ["assignments"],
        properties: {
          assignments: {
            type: "array",
            items: {
              type: "object",
              required: ["member", "task"],
              properties: {
                member: { type: "string" },
                task: { type: "string" },
              },
            },
          },
        },
      },
    },
  );
  const byName = new Map(members.map((member) => [member.name, member]));
  const seen = new Set();
  assignments = [];
  for (const entry of plan.assignments ?? []) {
    const member = byName.get(entry.member);
    if (!member || seen.has(member.name)) continue;
    seen.add(member.name);
    assignments.push({ member, task: String(entry.task ?? "") });
  }
  if (!assignments.length) {
    throw new Error(
      "The lead's plan assigned no in-scope members, so the team run dispatched nobody.",
    );
  }
  log("lead assigned " + assignments.map((a) => a.member.name).join(", "));
} else {
  assignments = members.map((member) => ({ member, task: "" }));
}

phase("members");
let reports;
if (mode === "serial") {
  reports = [];
  for (const assignment of assignments) {
    try {
      const report = await agent(
        memberPrompt(
          assignment.member,
          assignment.task,
          reports.filter((entry) => entry.report),
        ),
        { agentType: assignment.member.name, label: assignment.member.name },
      );
      reports.push({ member: assignment.member.name, report });
    } catch (error) {
      reports.push({
        member: assignment.member.name,
        report: null,
        error: String(error && error.message ? error.message : error),
      });
    }
  }
} else {
  const results = await parallel(
    assignments.map(
      (assignment) => () =>
        agent(memberPrompt(assignment.member, assignment.task, null), {
          agentType: assignment.member.name,
          label: assignment.member.name,
        }),
    ),
  );
  reports = assignments.map((assignment, index) => ({
    member: assignment.member.name,
    report: results[index] ?? null,
    error: results[index] == null ? "member dispatch failed" : undefined,
  }));
}

const failed = reports.filter((entry) => !entry.report);
if (failed.length === reports.length) {
  throw new Error(
    "Every dispatched member failed: " +
      failed.map((entry) => entry.member).join(", "),
  );
}

phase("synthesis");
const synthesis = await agent(
  [
    "You are the lead of the " + teamName + " team. Your role: " + lead.description,
    goalText,
    "Member reports:\n" +
      reports
        .map(
          (entry) =>
            "## " +
            entry.member +
            "\n" +
            (entry.report ? cap(entry.report) : "[failed: " + entry.error + "]"),
        )
        .join("\n\n"),
    "Report back to the main agent with the result: what was done, what verification found, and what still needs a decision. Name any member whose work failed or is missing instead of papering over it. If the goal was to verify work, end with a stand-alone VERDICT: PASS, VERDICT: FAIL or VERDICT: PARTIAL line.",
  ].join("\n\n"),
  { agentType: lead.name, label: lead.name + " (synthesis)" },
);

return {
  report: synthesis,
  dispatched: assignments.map((assignment) => assignment.member.name),
  failed: failed.map((entry) => entry.member),
};
`
