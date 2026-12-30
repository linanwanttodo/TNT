// 文件用途：团队 workflow 脚本生成器测试（1:1 翻译自 teamScript.test.ts）：
// 脚本形状与 args 数据传递、上限计算与环境变量覆盖、旧派发开关，以及在核心
// workflow 运行时下用 mock dispatch 验证 parallel / auto / serial 三种模式的
// 真实执行链路。脚本在 node 子进程执行，本机没有 node 时运行部分以明确原因
// skip，而不是伪装通过。
//
// 来源：extensions/cli/src/workflow/teamScript.test.ts
package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"

	coreteam "github.com/linanwanttodo/TNT/internal/core/team"
	coreworkflow "github.com/linanwanttodo/TNT/internal/core/workflow"
)

// teamTestRequireNode 在没有 node 时跳过依赖脚本沙箱的用例。
func teamTestRequireNode(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is required for the workflow script sandbox")
	}
}

// teamTestDevTeam 取内置 dev 团队（对应 TS 的 DEFAULT_TEAMS.find）。
func teamTestDevTeam(t *testing.T) coreteam.TeamDefinition {
	t.Helper()
	for _, def := range coreteam.DefaultTeams {
		if def.Name == "dev" {
			return def
		}
	}
	t.Fatal("default dev team not found")
	return coreteam.TeamDefinition{}
}

// teamTestMembersOf 按名字从名册里挑出成员，缺任何一名直接失败。
func teamTestMembersOf(t *testing.T, def coreteam.TeamDefinition, names []string) []coreteam.TeamMember {
	t.Helper()
	out := make([]coreteam.TeamMember, 0, len(names))
	for _, name := range names {
		found := false
		for _, member := range def.Members {
			if member.Name == name {
				out = append(out, member)
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("team %s has no member %q", def.Name, name)
		}
	}
	return out
}

// teamTestEnv 把固定 map 包装成环境变量 lookup。
func teamTestEnv(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func teamTestResultMap(t *testing.T, result coreworkflow.WorkflowRunResult) map[string]any {
	t.Helper()
	payload, ok := result.Result.(map[string]any)
	if !ok {
		t.Fatalf("result = %#v, want JSON object", result.Result)
	}
	return payload
}

func teamTestStrings(t *testing.T, value any) []string {
	t.Helper()
	items, ok := value.([]any)
	if !ok {
		t.Fatalf("value = %#v, want JSON array", value)
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			t.Fatalf("array item = %#v, want string", item)
		}
		out = append(out, text)
	}
	return out
}

type teamTestRequest struct {
	label  string
	agent  string
	prompt string
}

type teamTestRecorder struct {
	mu       sync.Mutex
	requests []teamTestRequest
}

func (r *teamTestRecorder) push(req coreworkflow.WorkflowAgentRequest) {
	r.mu.Lock()
	r.requests = append(r.requests, teamTestRequest{
		label:  req.Label,
		agent:  req.AgentType,
		prompt: req.Prompt,
	})
	r.mu.Unlock()
}

func (r *teamTestRecorder) snapshot() []teamTestRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]teamTestRequest, len(r.requests))
	copy(out, r.requests)
	return out
}

func teamTestDispatch(fn func(req coreworkflow.WorkflowAgentRequest) (coreworkflow.WorkflowAgentOutcome, error)) coreworkflow.WorkflowDispatch {
	return func(req coreworkflow.WorkflowAgentRequest, _ <-chan struct{}, _ coreworkflow.WorkflowProgressReporter) (coreworkflow.WorkflowAgentOutcome, error) {
		return fn(req)
	}
}

func TestBuildTeamWorkflowScriptShape(t *testing.T) {
	team := teamTestDevTeam(t)

	t.Run("carries roster data in args, not interpolated into the script", func(t *testing.T) {
		plan, err := coreworkflow.BuildTeamWorkflow(
			team,
			`ship "it" `+"`now`"+` ${process.exit()}`,
			coreworkflow.TeamRunModeParallel,
			teamTestMembersOf(t, team, []string{"implementer", "tester"}),
			nil,
		)
		if err != nil {
			t.Fatal(err)
		}
		if plan.Name != "team-dev" {
			t.Errorf("plan.Name = %q, want %q", plan.Name, "team-dev")
		}
		if plan.Args.Team != "dev" {
			t.Errorf("plan.Args.Team = %q, want %q", plan.Args.Team, "dev")
		}
		if plan.Args.Mode != coreworkflow.TeamRunModeParallel {
			t.Errorf("plan.Args.Mode = %q, want %q", plan.Args.Mode, coreworkflow.TeamRunModeParallel)
		}
		if plan.Args.Lead.Name != "project-manager" {
			t.Errorf("plan.Args.Lead.Name = %q, want %q", plan.Args.Lead.Name, "project-manager")
		}
		memberNames := make([]string, 0, len(plan.Args.Members))
		for _, member := range plan.Args.Members {
			memberNames = append(memberNames, member.Name)
		}
		if !reflect.DeepEqual(memberNames, []string{"implementer", "tester"}) {
			t.Errorf("plan.Args.Members = %v, want [implementer tester]", memberNames)
		}
		// 敌意目标不得以任何形式出现在脚本源码里。
		if strings.Contains(plan.Script, "process.exit") {
			t.Error("plan.Script must not contain the goal text")
		}
		meta := coreworkflow.ParseWorkflowMeta(plan.Script)
		if meta == nil {
			t.Fatal("ParseWorkflowMeta(plan.Script) = nil")
		}
		if meta.Name != "team-dev" {
			t.Errorf("meta.Name = %q, want %q", meta.Name, "team-dev")
		}
		if !reflect.DeepEqual(meta.Phases, []string{"members", "synthesis"}) {
			t.Errorf("meta.Phases = %v, want [members synthesis]", meta.Phases)
		}
		for _, want := range []string{"await parallel(", `phase("synthesis")`} {
			if !strings.Contains(plan.Script, want) {
				t.Errorf("plan.Script missing %q", want)
			}
		}
	})

	t.Run("auto mode plans with the lead under a schema before dispatching", func(t *testing.T) {
		plan, err := coreworkflow.BuildTeamWorkflow(
			team,
			"ship it",
			coreworkflow.TeamRunModeAuto,
			teamTestMembersOf(t, team, []string{"implementer", "tester"}),
			nil,
		)
		if err != nil {
			t.Fatal(err)
		}
		meta := coreworkflow.ParseWorkflowMeta(plan.Script)
		if meta == nil {
			t.Fatal("ParseWorkflowMeta(plan.Script) = nil")
		}
		if !reflect.DeepEqual(meta.Phases, []string{"plan", "members", "synthesis"}) {
			t.Errorf("meta.Phases = %v, want [plan members synthesis]", meta.Phases)
		}
		for _, want := range []string{`phase("plan")`, "schema:", "assignments"} {
			if !strings.Contains(plan.Script, want) {
				t.Errorf("plan.Script missing %q", want)
			}
		}
	})

	t.Run("serial mode hands each member the previous reports, in order", func(t *testing.T) {
		plan, err := coreworkflow.BuildTeamWorkflow(
			team,
			"ship it",
			coreworkflow.TeamRunModeSerial,
			teamTestMembersOf(t, team, []string{"tester", "implementer"}),
			nil,
		)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			"for (const assignment of assignments)",
			"Reports from the members who ran before you",
		} {
			if !strings.Contains(plan.Script, want) {
				t.Errorf("plan.Script missing %q", want)
			}
		}
		if plan.Limits.Concurrency != 1 {
			t.Errorf("plan.Limits.Concurrency = %d, want 1", plan.Limits.Concurrency)
		}
	})

	t.Run("tells members intercom is frozen and reports are the only channel", func(t *testing.T) {
		plan, err := coreworkflow.BuildTeamWorkflow(
			team,
			"ship it",
			coreworkflow.TeamRunModeParallel,
			teamTestMembersOf(t, team, []string{"implementer"}),
			nil,
		)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(plan.Script, "cannot message the other members") {
			t.Error(`plan.Script missing "cannot message the other members"`)
		}
	})
}

func TestTeamWorkflowLimits(t *testing.T) {
	t.Run("caps concurrency at 8 and agents at members + plan + synthesis", func(t *testing.T) {
		parallelLimits := coreworkflow.TeamWorkflowLimits(coreworkflow.TeamRunModeParallel, 12, teamTestEnv(map[string]string{}))
		if parallelLimits.Concurrency != 8 || parallelLimits.MaxAgents != 14 {
			t.Errorf("parallel limits = concurrency %d, maxAgents %d; want 8, 14", parallelLimits.Concurrency, parallelLimits.MaxAgents)
		}
		autoLimits := coreworkflow.TeamWorkflowLimits(coreworkflow.TeamRunModeAuto, 3, teamTestEnv(map[string]string{}))
		if autoLimits.Concurrency != 3 || autoLimits.MaxAgents != 5 {
			t.Errorf("auto limits = concurrency %d, maxAgents %d; want 3, 5", autoLimits.Concurrency, autoLimits.MaxAgents)
		}
	})

	t.Run("reads budget and concurrency overrides from the environment", func(t *testing.T) {
		limits := coreworkflow.TeamWorkflowLimits(coreworkflow.TeamRunModeParallel, 12, teamTestEnv(map[string]string{
			"TNT_TEAM_BUDGET_USD":    "2.5",
			"TNT_TEAM_BUDGET_TOKENS": "100000",
			"TNT_TEAM_CONCURRENCY":   "4",
		}))
		if limits.Concurrency != 4 {
			t.Errorf("limits.Concurrency = %d, want 4", limits.Concurrency)
		}
		if limits.BudgetUsd == nil || *limits.BudgetUsd != 2.5 {
			t.Errorf("limits.BudgetUsd = %v, want 2.5", limits.BudgetUsd)
		}
		if limits.BudgetTokens == nil || *limits.BudgetTokens != 100000 {
			t.Errorf("limits.BudgetTokens = %v, want 100000", limits.BudgetTokens)
		}
		// 非法值被忽略，不崩溃也不落成零上限。
		invalid := coreworkflow.TeamWorkflowLimits(coreworkflow.TeamRunModeParallel, 2, teamTestEnv(map[string]string{
			"TNT_TEAM_BUDGET_USD": "free",
		}))
		if invalid.BudgetUsd != nil {
			t.Errorf("invalid BudgetUsd = %v, want nil", *invalid.BudgetUsd)
		}
	})
}

func TestIsLegacyTeamDispatch(t *testing.T) {
	t.Run("defaults to the workflow path and accepts explicit opt-ins", func(t *testing.T) {
		cases := []struct {
			env  map[string]string
			want bool
		}{
			{map[string]string{}, false},
			{map[string]string{"TNT_TEAM_LEGACY": "0"}, false},
			{map[string]string{"TNT_TEAM_LEGACY": "1"}, true},
			{map[string]string{"TNT_TEAM_LEGACY": "true"}, true},
		}
		for _, testCase := range cases {
			if got := coreworkflow.IsLegacyTeamDispatch(teamTestEnv(testCase.env)); got != testCase.want {
				t.Errorf("IsLegacyTeamDispatch(%v) = %v, want %v", testCase.env, got, testCase.want)
			}
		}
	})
}

func TestGeneratedScriptUnderCoreRuntime(t *testing.T) {
	teamTestRequireNode(t)
	team := teamTestDevTeam(t)

	t.Run("parallel: dispatches every member by agentType, lead synthesizes", func(t *testing.T) {
		plan, err := coreworkflow.BuildTeamWorkflow(
			team,
			"ship it",
			coreworkflow.TeamRunModeParallel,
			teamTestMembersOf(t, team, []string{"implementer", "tester"}),
			nil,
		)
		if err != nil {
			t.Fatal(err)
		}
		recorder := &teamTestRecorder{}
		result, err := coreworkflow.RunWorkflow(coreworkflow.RunWorkflowOptions{
			Script: plan.Script,
			Args:   plan.Args,
			Limits: &plan.Limits,
			Dispatch: teamTestDispatch(func(req coreworkflow.WorkflowAgentRequest) (coreworkflow.WorkflowAgentOutcome, error) {
				recorder.push(req)
				if req.AgentType == "project-manager" {
					return coreworkflow.WorkflowAgentOutcome{Text: "synthesized report"}, nil
				}
				return coreworkflow.WorkflowAgentOutcome{Text: fmt.Sprintf("%s report", req.AgentType)}, nil
			}),
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != coreworkflow.RunStatusCompleted {
			t.Fatalf("result.Status = %q, want completed (error: %s)", result.Status, result.Error)
		}
		payload := teamTestResultMap(t, result)
		if payload["report"] != "synthesized report" {
			t.Errorf("result.report = %v, want %q", payload["report"], "synthesized report")
		}
		if got := teamTestStrings(t, payload["dispatched"]); !reflect.DeepEqual(got, []string{"implementer", "tester"}) {
			t.Errorf("result.dispatched = %v, want [implementer tester]", got)
		}
		if got := teamTestStrings(t, payload["failed"]); len(got) != 0 {
			t.Errorf("result.failed = %v, want []", got)
		}
		seen := []string{}
		for _, request := range recorder.snapshot() {
			agent := request.agent
			if agent == "" {
				agent = "?"
			}
			seen = append(seen, agent)
		}
		sort.Strings(seen)
		if !reflect.DeepEqual(seen, []string{"implementer", "project-manager", "tester"}) {
			t.Errorf("dispatched agentTypes = %v, want [implementer project-manager tester]", seen)
		}
		if !reflect.DeepEqual(result.Phases, []string{"members", "synthesis"}) {
			t.Errorf("result.Phases = %v, want [members synthesis]", result.Phases)
		}
	})

	t.Run("auto: lead plan picks a subset; unknown and duplicate picks are dropped", func(t *testing.T) {
		plan, err := coreworkflow.BuildTeamWorkflow(
			team,
			"ship it",
			coreworkflow.TeamRunModeAuto,
			teamTestMembersOf(t, team, []string{"implementer", "tester", "code-reviewer"}),
			nil,
		)
		if err != nil {
			t.Fatal(err)
		}
		recorder := &teamTestRecorder{}
		result, err := coreworkflow.RunWorkflow(coreworkflow.RunWorkflowOptions{
			Script: plan.Script,
			Args:   plan.Args,
			Limits: &plan.Limits,
			Dispatch: teamTestDispatch(func(req coreworkflow.WorkflowAgentRequest) (coreworkflow.WorkflowAgentOutcome, error) {
				recorder.push(req)
				if strings.HasSuffix(req.Label, "(plan)") {
					assignments, err := json.Marshal(map[string]any{
						"assignments": []map[string]string{
							{"member": "tester", "task": "test the change"},
							{"member": "tester", "task": "duplicate"},
							{"member": "ghost", "task": "not in scope"},
						},
					})
					if err != nil {
						return coreworkflow.WorkflowAgentOutcome{}, err
					}
					return coreworkflow.WorkflowAgentOutcome{Text: string(assignments)}, nil
				}
				if strings.HasSuffix(req.Label, "(synthesis)") {
					return coreworkflow.WorkflowAgentOutcome{Text: "final"}, nil
				}
				return coreworkflow.WorkflowAgentOutcome{Text: "tester report"}, nil
			}),
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != coreworkflow.RunStatusCompleted {
			t.Fatalf("result.Status = %q, want completed (error: %s)", result.Status, result.Error)
		}
		payload := teamTestResultMap(t, result)
		if payload["report"] != "final" {
			t.Errorf("result.report = %v, want %q", payload["report"], "final")
		}
		if got := teamTestStrings(t, payload["dispatched"]); !reflect.DeepEqual(got, []string{"tester"}) {
			t.Errorf("result.dispatched = %v, want [tester]", got)
		}
		seen := []string{}
		for _, request := range recorder.snapshot() {
			seen = append(seen, request.label)
			if strings.HasSuffix(request.label, "(synthesis)") {
				if !strings.Contains(request.prompt, "tester report") {
					t.Errorf("synthesis prompt missing %q: %q", "tester report", request.prompt)
				}
			} else if request.label == "tester" {
				if !strings.Contains(request.prompt, "test the change") {
					t.Errorf("member prompt missing %q: %q", "test the change", request.prompt)
				}
			}
		}
		if !reflect.DeepEqual(seen, []string{
			"project-manager (plan)",
			"tester",
			"project-manager (synthesis)",
		}) {
			t.Errorf("dispatch sequence = %v", seen)
		}
	})

	t.Run("serial: runs in order and chains reports into the next prompt", func(t *testing.T) {
		plan, err := coreworkflow.BuildTeamWorkflow(
			team,
			"ship it",
			coreworkflow.TeamRunModeSerial,
			teamTestMembersOf(t, team, []string{"implementer", "tester"}),
			nil,
		)
		if err != nil {
			t.Fatal(err)
		}
		recorder := &teamTestRecorder{}
		result, err := coreworkflow.RunWorkflow(coreworkflow.RunWorkflowOptions{
			Script: plan.Script,
			Args:   plan.Args,
			Limits: &plan.Limits,
			Dispatch: teamTestDispatch(func(req coreworkflow.WorkflowAgentRequest) (coreworkflow.WorkflowAgentOutcome, error) {
				recorder.push(req)
				return coreworkflow.WorkflowAgentOutcome{Text: fmt.Sprintf("%s report", req.AgentType)}, nil
			}),
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != coreworkflow.RunStatusCompleted {
			t.Fatalf("result.Status = %q, want completed (error: %s)", result.Status, result.Error)
		}
		order := []string{}
		for _, request := range recorder.snapshot() {
			agent := request.agent
			if agent == "" {
				agent = "?"
			}
			order = append(order, agent)
			if request.agent == "tester" && !strings.Contains(request.prompt, "implementer report") {
				t.Errorf("tester prompt missing prior report %q: %q", "implementer report", request.prompt)
			}
		}
		if !reflect.DeepEqual(order, []string{"implementer", "tester", "project-manager"}) {
			t.Errorf("dispatch order = %v, want [implementer tester project-manager]", order)
		}
	})

	t.Run("a failed member degrades synthesis instead of sinking the run", func(t *testing.T) {
		plan, err := coreworkflow.BuildTeamWorkflow(
			team,
			"ship it",
			coreworkflow.TeamRunModeParallel,
			teamTestMembersOf(t, team, []string{"implementer", "tester"}),
			nil,
		)
		if err != nil {
			t.Fatal(err)
		}
		recorder := &teamTestRecorder{}
		result, err := coreworkflow.RunWorkflow(coreworkflow.RunWorkflowOptions{
			Script: plan.Script,
			Args:   plan.Args,
			Limits: &plan.Limits,
			Dispatch: teamTestDispatch(func(req coreworkflow.WorkflowAgentRequest) (coreworkflow.WorkflowAgentOutcome, error) {
				recorder.push(req)
				if req.AgentType == "tester" {
					return coreworkflow.WorkflowAgentOutcome{}, errors.New("tester exploded")
				}
				if req.AgentType == "project-manager" {
					return coreworkflow.WorkflowAgentOutcome{Text: "partial synthesis"}, nil
				}
				return coreworkflow.WorkflowAgentOutcome{Text: "implementer report"}, nil
			}),
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != coreworkflow.RunStatusCompleted {
			t.Fatalf("result.Status = %q, want completed (error: %s)", result.Status, result.Error)
		}
		payload := teamTestResultMap(t, result)
		if payload["report"] != "partial synthesis" {
			t.Errorf("result.report = %v, want %q", payload["report"], "partial synthesis")
		}
		if got := teamTestStrings(t, payload["failed"]); !reflect.DeepEqual(got, []string{"tester"}) {
			t.Errorf("result.failed = %v, want [tester]", got)
		}
		for _, request := range recorder.snapshot() {
			if request.agent == "project-manager" && !strings.Contains(request.prompt, "[failed:") {
				t.Errorf("synthesis prompt missing [failed: marker: %q", request.prompt)
			}
		}
	})

	t.Run("all members failing fails the run with no synthesis dispatch", func(t *testing.T) {
		plan, err := coreworkflow.BuildTeamWorkflow(
			team,
			"ship it",
			coreworkflow.TeamRunModeParallel,
			teamTestMembersOf(t, team, []string{"implementer"}),
			nil,
		)
		if err != nil {
			t.Fatal(err)
		}
		recorder := &teamTestRecorder{}
		result, err := coreworkflow.RunWorkflow(coreworkflow.RunWorkflowOptions{
			Script: plan.Script,
			Args:   plan.Args,
			Limits: &plan.Limits,
			Dispatch: teamTestDispatch(func(req coreworkflow.WorkflowAgentRequest) (coreworkflow.WorkflowAgentOutcome, error) {
				recorder.push(req)
				return coreworkflow.WorkflowAgentOutcome{}, errors.New("boom")
			}),
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != coreworkflow.RunStatusFailed {
			t.Fatalf("result.Status = %q, want failed", result.Status)
		}
		if !strings.Contains(result.Error, "Every dispatched member failed") {
			t.Errorf("result.Error = %q, want it to contain %q", result.Error, "Every dispatched member failed")
		}
		seen := []string{}
		for _, request := range recorder.snapshot() {
			agent := request.agent
			if agent == "" {
				agent = "?"
			}
			seen = append(seen, agent)
		}
		if !reflect.DeepEqual(seen, []string{"implementer"}) {
			t.Errorf("dispatched agentTypes = %v, want [implementer]", seen)
		}
	})
}
