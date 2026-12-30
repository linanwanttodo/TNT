// 文件用途：子代理报告拼装测试（1:1 翻译自 report.test.ts）：verdict 徽章与
// 机器元数据、PASS 报告附带抽查提示、FAIL/未验证不附带、未复核提醒阈值。
//
// 来源：extensions/cli/src/subagent/report.test.ts
package subagent

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/subagent"
)

var passReportTest = strings.Join([]string{
	"### Check: build",
	"**Command run:** npm run build",
	"**Output observed:** ok",
	"**Result:** PASS",
	"",
	"VERDICT: PASS",
}, "\n")

func verdictPtr(value subagent.SubAgentVerdict) *subagent.SubAgentVerdict {
	return &value
}

func TestFormatSubagentToolResultNamesVerdictAndMetadata(t *testing.T) {
	output := subagent.FormatSubagentToolResult(subagent.SubagentToolResultShape{
		Success:  true,
		Response: passReportTest,
		Verdict:  verdictPtr(subagent.VerdictPass),
	})
	if !strings.HasPrefix(output, "[VERDICT: PASS]\n") {
		t.Fatalf("output = %s", output)
	}
	for _, want := range []string{passReportTest, "<task_metadata>", "verdict: pass", subagent.SPOT_CHECK_GUIDANCE} {
		if !strings.Contains(output, want) {
			t.Fatalf("output missing %q: %s", want, output)
		}
	}
}

func TestFormatSubagentToolResultLeavesFailOrUnverifiedWithoutPassGuidance(t *testing.T) {
	failed := subagent.FormatSubagentToolResult(subagent.SubagentToolResultShape{
		Success:  true,
		Response: "report\nVERDICT: FAIL",
		Verdict:  verdictPtr(subagent.VerdictFail),
	})
	unverified := subagent.FormatSubagentToolResult(subagent.SubagentToolResultShape{
		Success:  true,
		Response: "a plain explore answer",
	})
	if strings.Contains(failed, subagent.SPOT_CHECK_GUIDANCE) {
		t.Fatalf("failed = %s", failed)
	}
	if !strings.Contains(failed, "[VERDICT: FAIL]") {
		t.Fatalf("failed = %s", failed)
	}
	if strings.Contains(unverified, subagent.SPOT_CHECK_GUIDANCE) {
		t.Fatalf("unverified = %s", unverified)
	}
	if strings.Contains(unverified, "[VERDICT:") {
		t.Fatalf("unverified = %s", unverified)
	}
}

func TestFormatSubagentToolResultAppendsUnverifiedReminderOnlyWhenTrackerFires(t *testing.T) {
	nudged := subagent.FormatSubagentToolResult(subagent.SubagentToolResultShape{
		Success:  true,
		Response: passReportTest,
		Verdict:  verdictPtr(subagent.VerdictPass),
	}, true)
	quiet := subagent.FormatSubagentToolResult(subagent.SubagentToolResultShape{
		Success:  true,
		Response: passReportTest,
		Verdict:  verdictPtr(subagent.VerdictPass),
	}, false)
	if !strings.Contains(nudged, "Reminder: the last three verification reports") {
		t.Fatalf("nudged = %s", nudged)
	}
	if strings.Contains(quiet, "Reminder:") {
		t.Fatalf("quiet = %s", quiet)
	}
}

func TestNoteVerificationOutcomeFiresAtThreePassesAndRearms(t *testing.T) {
	subagent.ResetVerificationNudge()
	t.Cleanup(subagent.ResetVerificationNudge)
	pass := verdictPtr(subagent.VerdictPass)
	if subagent.NoteVerificationOutcome(pass) {
		t.Fatal("first pass fired")
	}
	if subagent.NoteVerificationOutcome(pass) {
		t.Fatal("second pass fired")
	}
	if !subagent.NoteVerificationOutcome(pass) {
		t.Fatal("third pass did not fire")
	}
	if subagent.NoteVerificationOutcome(pass) {
		t.Fatal("fourth pass fired")
	}
	if subagent.NoteVerificationOutcome(pass) {
		t.Fatal("fifth pass fired")
	}
	if !subagent.NoteVerificationOutcome(pass) {
		t.Fatal("sixth pass did not fire")
	}
}

func TestNoteVerificationOutcomeRestartsStreakOnFailOrPartial(t *testing.T) {
	subagent.ResetVerificationNudge()
	t.Cleanup(subagent.ResetVerificationNudge)
	pass := verdictPtr(subagent.VerdictPass)
	fail := verdictPtr(subagent.VerdictFail)
	partial := verdictPtr(subagent.VerdictPartial)
	subagent.NoteVerificationOutcome(pass)
	subagent.NoteVerificationOutcome(pass)
	subagent.NoteVerificationOutcome(fail)
	subagent.NoteVerificationOutcome(pass)
	subagent.NoteVerificationOutcome(pass)
	if !subagent.NoteVerificationOutcome(pass) {
		t.Fatal("third pass after reset did not fire")
	}
	if subagent.NoteVerificationOutcome(partial) {
		t.Fatal("partial fired")
	}
}

func TestNoteVerificationOutcomeTreatsMissingVerdictAsNonPass(t *testing.T) {
	subagent.ResetVerificationNudge()
	t.Cleanup(subagent.ResetVerificationNudge)
	pass := verdictPtr(subagent.VerdictPass)
	subagent.NoteVerificationOutcome(nil)
	subagent.NoteVerificationOutcome(pass)
	subagent.NoteVerificationOutcome(pass)
	subagent.NoteVerificationOutcome(nil)
	subagent.NoteVerificationOutcome(pass)
	subagent.NoteVerificationOutcome(pass)
	if !subagent.NoteVerificationOutcome(pass) {
		t.Fatal("third pass after missing verdict did not fire")
	}
}
