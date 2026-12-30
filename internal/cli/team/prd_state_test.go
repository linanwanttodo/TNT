// 文件用途：PRD 确定性状态表与非法迁移的测试。
//
// 来源：extensions/cli/src/team/prdState.test.ts
package team

import (
	"reflect"
	"testing"
)

func prdDispatched(requirement string) PrdEvidence {
	return PrdEvidence{Requirement: requirement, Kind: PrdKindDispatch}
}

func TestPrdStateTableOrdersFiveRowsTopDown(t *testing.T) {
	statuses := make([]string, 0, len(StateTable))
	for _, row := range StateTable {
		statuses = append(statuses, row.Status)
	}
	want := []string{"未通过", "已验收", "已实现", "开发中", "待开发"}
	if !reflect.DeepEqual(statuses, want) {
		t.Fatalf("StateTable statuses = %v, want %v", statuses, want)
	}
}

func TestPrdStatusOfDerivesFailedFromFailPartialVerdictWithoutLaterPass(t *testing.T) {
	status := PrdStatusOf("R1", []PrdEvidence{
		prdDispatched("R1"),
		{Requirement: "R1", Kind: PrdKindVerification, Verdict: "FAIL"},
	})
	if status != "未通过" {
		t.Errorf("status = %q, want 未通过", status)
	}
}

func TestPrdStatusOfDerivesAcceptedWhenPassIsLatest(t *testing.T) {
	status := PrdStatusOf("R1", []PrdEvidence{
		{Requirement: "R1", Kind: PrdKindVerification, Verdict: "FAIL"},
		{Requirement: "R1", Kind: PrdKindVerification, Verdict: "PASS"},
	})
	if status != "已验收" {
		t.Errorf("status = %q, want 已验收", status)
	}
}

func TestPrdStatusOfKeepsFailedWhenFailIsLaterThanPass(t *testing.T) {
	status := PrdStatusOf("R1", []PrdEvidence{
		{Requirement: "R1", Kind: PrdKindVerification, Verdict: "PASS"},
		{Requirement: "R1", Kind: PrdKindVerification, Verdict: "FAIL"},
	})
	if status != "未通过" {
		t.Errorf("status = %q, want 未通过", status)
	}
}

func TestPrdStatusOfDerivesImplementedOnlyFromTesterOrReviewer(t *testing.T) {
	claimed := PrdStatusOf("R1", []PrdEvidence{
		prdDispatched("R1"),
		{Requirement: "R1", Kind: PrdKindImplementer},
	})
	if claimed != "开发中" {
		t.Errorf("implementer claim = %q, want 开发中", claimed)
	}

	tested := PrdStatusOf("R1", []PrdEvidence{
		prdDispatched("R1"),
		{Requirement: "R1", Kind: PrdKindTester},
	})
	if tested != "已实现" {
		t.Errorf("tester evidence = %q, want 已实现", tested)
	}

	reviewed := PrdStatusOf("R1", []PrdEvidence{
		prdDispatched("R1"),
		{Requirement: "R1", Kind: PrdKindCodeReviewer},
	})
	if reviewed != "已实现" {
		t.Errorf("reviewer evidence = %q, want 已实现", reviewed)
	}
}

func TestPrdStatusOfDerivesDevelopingFromDispatchAlone(t *testing.T) {
	if got := PrdStatusOf("R1", []PrdEvidence{prdDispatched("R1")}); got != "开发中" {
		t.Errorf("status = %q, want 开发中", got)
	}
}

func TestPrdStatusOfFallsBackToPendingWithoutEvidence(t *testing.T) {
	if got := PrdStatusOf("R1", []PrdEvidence{}); got != "待开发" {
		t.Errorf("no evidence = %q, want 待开发", got)
	}
	if got := PrdStatusOf("R1", []PrdEvidence{prdDispatched("R2")}); got != "待开发" {
		t.Errorf("other requirement = %q, want 待开发", got)
	}
}

func TestPrdStatusOfTreatsTesterReportAndPartialOnSameRoundAsFailed(t *testing.T) {
	status := PrdStatusOf("R1", []PrdEvidence{
		prdDispatched("R1"),
		{Requirement: "R1", Kind: PrdKindTester},
		{Requirement: "R1", Kind: PrdKindVerification, Verdict: "PARTIAL"},
	})
	if status != "未通过" {
		t.Errorf("status = %q, want 未通过", status)
	}
}

func TestIllegalTransitionsOutlawsAcceptedToPendingWithoutChangeRecord(t *testing.T) {
	found := false
	for _, transition := range IllegalTransitions {
		if transition == (IllegalTransition{From: "已验收", To: "待开发", Bypass: "变更记录"}) {
			found = true
		}
	}
	if !found {
		t.Errorf("IllegalTransitions = %+v, want entry 已验收 -> 待开发 (bypass 变更记录)", IllegalTransitions)
	}
}

func TestIllegalTransitionsDoesNotOutlawLoopBackToDevelopingWithNewDispatch(t *testing.T) {
	blocked := PrdStatusOf("R1", []PrdEvidence{
		{Requirement: "R1", Kind: PrdKindVerification, Verdict: "FAIL"},
		prdDispatched("R1"),
	})
	if blocked != "开发中" {
		t.Errorf("status = %q, want 开发中", blocked)
	}
}
