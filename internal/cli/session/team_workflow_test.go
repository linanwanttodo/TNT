// 团队工作流因果图构建与显示包装的 parity 测试。
// 来源：extensions/cli/src/session/teamWorkflow.test.ts
package session

import (
	"reflect"
	"testing"

	coresession "github.com/linanwanttodo/TNT/internal/core/session"
)

func expectValidTeamGraph(t *testing.T, graph coresession.ToolCallCreateWorkflowCausalityGraph) {
	t.Helper()
	display := coresession.TeamWorkflowDisplay(graph, true)
	if display.Kind != "create_workflow" {
		t.Fatalf("display kind = %q, want create_workflow", display.Kind)
	}
	if display.CausalityGraph == nil {
		t.Fatal("display causalityGraph is nil")
	}
}

func TestBuildTeamWorkflowGraph(t *testing.T) {
	members := []coresession.TeamWorkflowGraphMember{
		{Name: "implementer", Description: "Writes the feature"},
		{Name: "tester", Description: "Verifies the feature"},
		{Name: "reviewer", Description: "Reviews the diff"},
	}

	t.Run("draws serial waves as consecutive phases with phase edges", func(t *testing.T) {
		graph := coresession.BuildTeamWorkflowGraph(coresession.TeamWorkflowGraphInput{
			Team: "dev", Goal: "Ship the feature", Mode: "serial", Members: members,
		})
		expectValidTeamGraph(t, graph)

		lanes := make([]string, len(graph.Lanes))
		for i, lane := range graph.Lanes {
			lanes[i] = lane.ID
		}
		if !reflect.DeepEqual(lanes, []string{"main", "member-1", "member-2", "member-3"}) {
			t.Fatalf("lanes = %v", lanes)
		}
		names := make([]string, 0, len(graph.Lanes)-1)
		for _, lane := range graph.Lanes[1:] {
			names = append(names, lane.Name)
		}
		if !reflect.DeepEqual(names, []string{"implementer", "tester", "reviewer"}) {
			t.Fatalf("lane names = %v", names)
		}
		if len(graph.Steps) != 3 {
			t.Fatalf("steps = %d, want 3", len(graph.Steps))
		}
		for i, want := range []string{"wave-1", "wave-2", "wave-3"} {
			if graph.Steps[i].Phase != want {
				t.Fatalf("step[%d].phase = %q, want %q", i, graph.Steps[i].Phase, want)
			}
		}
		for i, want := range []string{"Writes the feature", "Verifies the feature", "Reviews the diff"} {
			if graph.Steps[i].Label != want {
				t.Fatalf("step[%d].label = %q, want %q", i, graph.Steps[i].Label, want)
			}
		}
		phaseIDs := make([]string, len(graph.Phases))
		for i, phase := range graph.Phases {
			phaseIDs[i] = phase.ID
		}
		if !reflect.DeepEqual(phaseIDs, []string{"wave-1", "wave-2", "wave-3"}) {
			t.Fatalf("phases = %v", phaseIDs)
		}
		wantEdges := []coresession.WorkflowEdge{{From: "wave-1", To: "wave-2"}, {From: "wave-2", To: "wave-3"}}
		if !reflect.DeepEqual(graph.PhaseEdges, wantEdges) {
			t.Fatalf("phaseEdges = %+v", graph.PhaseEdges)
		}
		if len(graph.Participants) != 3 {
			t.Fatalf("participants = %d", len(graph.Participants))
		}
		for i, want := range []string{"wave-1", "wave-2", "wave-3"} {
			if graph.Participants[i].Phase != want {
				t.Fatalf("participant[%d].phase = %q", i, graph.Participants[i].Phase)
			}
		}
		first := graph.Participants[0]
		if first.Lane != "member-1" || !reflect.DeepEqual(first.Steps, []string{"step-1"}) || first.Member == nil || first.Member.Index != 0 || first.Member.Of != 3 {
			t.Fatalf("participant[0] = %+v (member %+v)", first, first.Member)
		}
		wantHandoffs := []coresession.WorkflowHandoff{
			{From: "main", To: "participant-1-wave-1"},
			{From: "participant-1-wave-1", To: "main"},
			{From: "main", To: "participant-2-wave-2"},
			{From: "participant-2-wave-2", To: "main"},
			{From: "main", To: "participant-3-wave-3"},
			{From: "participant-3-wave-3", To: "main"},
		}
		if !reflect.DeepEqual(graph.Handoffs, wantHandoffs) {
			t.Fatalf("handoffs = %+v", graph.Handoffs)
		}
		if !reflect.DeepEqual(graph.Exits, []string{"wave-3"}) {
			t.Fatalf("exits = %v", graph.Exits)
		}
		if !reflect.DeepEqual(graph.Sink, []string{"report"}) {
			t.Fatalf("sink = %v", graph.Sink)
		}
	})

	t.Run("puts parallel members in one wave without ordering edges", func(t *testing.T) {
		graph := coresession.BuildTeamWorkflowGraph(coresession.TeamWorkflowGraphInput{
			Team: "dev", Goal: "Ship the feature", Mode: "parallel", Members: members,
		})
		expectValidTeamGraph(t, graph)
		if !reflect.DeepEqual(graph.Phases, []coresession.WorkflowPhase{{ID: "wave-1", Name: "wave-1"}}) {
			t.Fatalf("phases = %+v", graph.Phases)
		}
		if len(graph.PhaseEdges) != 0 {
			t.Fatalf("phaseEdges = %+v, want empty", graph.PhaseEdges)
		}
		for i, participant := range graph.Participants {
			if participant.Phase != "wave-1" {
				t.Fatalf("participant[%d].phase = %q", i, participant.Phase)
			}
		}
		for i, step := range graph.Steps {
			if step.Phase != "wave-1" {
				t.Fatalf("step[%d].phase = %q", i, step.Phase)
			}
		}
		if !reflect.DeepEqual(graph.Exits, []string{"wave-1"}) {
			t.Fatalf("exits = %v", graph.Exits)
		}
	})

	t.Run("falls back to the goal head when a member has no description", func(t *testing.T) {
		graph := coresession.BuildTeamWorkflowGraph(coresession.TeamWorkflowGraphInput{
			Team:    "dev",
			Goal:    "Ship the feature\nwith tests",
			Mode:    "auto",
			Members: []coresession.TeamWorkflowGraphMember{{Name: "implementer"}},
		})
		if graph.Steps[0].Label != "Ship the feature" {
			t.Fatalf("label = %q", graph.Steps[0].Label)
		}
		if !reflect.DeepEqual(graph.Phases, []coresession.WorkflowPhase{{ID: "wave-1", Name: "wave-1"}}) {
			t.Fatalf("phases = %+v", graph.Phases)
		}
	})

	t.Run("produces an empty but valid graph for no members", func(t *testing.T) {
		graph := coresession.BuildTeamWorkflowGraph(coresession.TeamWorkflowGraphInput{
			Team: "dev", Goal: "Nothing to do", Mode: "serial", Members: []coresession.TeamWorkflowGraphMember{},
		})
		expectValidTeamGraph(t, graph)
		if len(graph.Steps) != 0 || len(graph.Participants) != 0 || len(graph.Handoffs) != 0 || len(graph.Phases) != 0 || len(graph.Exits) != 0 {
			t.Fatalf("graph not empty: %+v", graph)
		}
		if !reflect.DeepEqual(graph.Sink, []string{"report"}) {
			t.Fatalf("sink = %v", graph.Sink)
		}
		if got := coresession.TeamRunWaveIds("serial", 0); len(got) != 0 {
			t.Fatalf("TeamRunWaveIds = %v, want empty", got)
		}
	})

	t.Run("wraps the graph in a valid create_workflow display", func(t *testing.T) {
		graph := coresession.BuildTeamWorkflowGraph(coresession.TeamWorkflowGraphInput{
			Team: "dev", Goal: "Ship the feature", Mode: "parallel", Members: members,
		})
		display := coresession.TeamWorkflowDisplay(graph, false)
		if display.Kind != "create_workflow" || display.OK || display.ErrorCount != 0 || len(display.Diagnostics) != 0 {
			t.Fatalf("display = %+v", display)
		}
	})
}
