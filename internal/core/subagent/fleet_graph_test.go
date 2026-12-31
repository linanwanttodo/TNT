package subagent

import (
	"strings"
	"testing"
)

func TestNewFleetPlanValidatesAndOrders(t *testing.T) {
	plan, err := NewFleetPlan([]FleetTask{
		{ID: "a"},
		{ID: "b"},
		{ID: "c", DependsOn: []string{"a", "b"}},
	})
	if err != nil {
		t.Fatalf("NewFleetPlan: %v", err)
	}
	order := plan.TopologicalOrder()
	if strings.Join(order, ",") != "a,b,c" {
		t.Fatalf("order = %v", order)
	}
	if !plan.Ordered(0, 2) || plan.Ordered(0, 1) {
		t.Fatalf("ordered(0,2)=%v ordered(0,1)=%v", plan.Ordered(0, 2), plan.Ordered(0, 1))
	}
	if plan.IndexOf("c") != 2 || plan.IndexOf("missing") != -1 {
		t.Fatalf("IndexOf c=%d missing=%d", plan.IndexOf("c"), plan.IndexOf("missing"))
	}
}

func TestNewFleetPlanRejectsInvalidGraphs(t *testing.T) {
	cases := []struct {
		name  string
		tasks []FleetTask
	}{
		{"duplicate id", []FleetTask{{ID: "a"}, {ID: "a"}}},
		{"unknown dep", []FleetTask{{ID: "a", DependsOn: []string{"zzz"}}}},
		{"self dep", []FleetTask{{ID: "a", DependsOn: []string{"a"}}}},
		{"cycle", []FleetTask{{ID: "a", DependsOn: []string{"b"}}, {ID: "b", DependsOn: []string{"a"}}}},
	}
	for _, tc := range cases {
		if _, err := NewFleetPlan(tc.tasks); err == nil {
			t.Fatalf("%s: expected error", tc.name)
		}
	}
}

func TestFleetConcurrentWriteClaims(t *testing.T) {
	root := t.TempDir()
	shared, err := NormalizeWritePaths(root, []string{"src"})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := NewFleetPlan([]FleetTask{
		{ID: "a"},
		{ID: "b"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.ValidateConcurrentWriteClaims([]WritePathSet{shared, shared}); err == nil {
		t.Fatal("parallel overlapping writers must conflict")
	}
	chained, err := NewFleetPlan([]FleetTask{
		{ID: "a"},
		{ID: "b", DependsOn: []string{"a"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := chained.ValidateConcurrentWriteClaims([]WritePathSet{shared, shared}); err != nil {
		t.Fatalf("dependency-ordered writers may share paths: %v", err)
	}
}

func TestFleetUpstreamResultsAndBudget(t *testing.T) {
	plan, err := NewFleetPlan([]FleetTask{
		{ID: "a"},
		{ID: "b", DependsOn: []string{"a"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	answers := map[string]string{"a": "done-a"}
	upstream := plan.UpstreamFor(1, answers)
	if len(upstream) != 1 || upstream[0].ID != "a" || upstream[0].Answer != "done-a" {
		t.Fatalf("upstream = %#v", upstream)
	}
	if plan.UpstreamFor(0, answers) != nil {
		t.Fatal("root task has no upstream")
	}
	text := FormatUpstreamResults(upstream, 0)
	if !strings.Contains(text, "<upstream-results>") || !strings.Contains(text, "done-a") {
		t.Fatalf("text = %s", text)
	}
	long := []UpstreamResult{{ID: "a", Answer: strings.Repeat("你", 40)}}
	limited := FormatUpstreamResults(long, 30)
	if !strings.Contains(limited, "truncated") {
		t.Fatalf("expected truncation marker: %s", limited)
	}
	if strings.Contains(limited, string(rune(0xFFFD))) {
		t.Fatalf("truncation split a UTF-8 rune: %q", limited)
	}
}
