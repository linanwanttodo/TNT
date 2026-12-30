// 计划文件测试：复选框解析、slug 生成、创建/更新/进度、CRLF 保留与提醒。
//
// 来源：core/plans/planFile.vitest.ts
package plans

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestPlanFileParsing(t *testing.T) {
	t.Run("reads checkboxes as ordered steps and ignores bullets", func(t *testing.T) {
		steps := ParsePlanSteps("# Plan\n\n- Not a step\n- [ ] First step\n- [x] Second step\n  * [X] Nested third step\n- [ ]\n")
		if len(steps) != 3 {
			t.Fatalf("steps = %+v", steps)
		}
		want := []PlanStep{
			{Index: 1, Text: "First step", Done: false, Line: 3},
			{Index: 2, Text: "Second step", Done: true, Line: 4},
			{Index: 3, Text: "Nested third step", Done: true, Line: 5},
		}
		for i := range want {
			if steps[i] != want[i] {
				t.Fatalf("step %d = %+v, want %+v", i, steps[i], want[i])
			}
		}
	})

	t.Run("sanitizes session id into slug", func(t *testing.T) {
		if !regexp.MustCompile(`^etc-passwd-[0-9a-f]{8}$`).MatchString(PlanFileSlug("../../etc/passwd")) {
			t.Fatalf("slug = %q", PlanFileSlug("../../etc/passwd"))
		}
		if PlanFileSlug("") != "plan" {
			t.Fatalf("empty slug = %q", PlanFileSlug(""))
		}
		if PlanFileSlug("abc-123_def") != "abc-123_def" {
			t.Fatalf("slug = %q", PlanFileSlug("abc-123_def"))
		}
	})

	t.Run("separates session ids sanitizing to same slug", func(t *testing.T) {
		if PlanFileSlug("a:b") == PlanFileSlug("a-b") {
			t.Fatal("a:b and a-b must differ")
		}
		if PlanFileSlug(strings.Repeat("x", 90)) == PlanFileSlug(strings.Repeat("x", 95)) {
			t.Fatal("long ids must differ")
		}
	})
}

func TestPlanFileStorage(t *testing.T) {
	t.Run("creates skeleton once and keeps across reads", func(t *testing.T) {
		root := t.TempDir()
		first, err := CreatePlanFile(PlanFileOptions{Root: root, SessionID: "session-a"})
		if err != nil {
			t.Fatal(err)
		}
		second, err := CreatePlanFile(PlanFileOptions{Root: root, SessionID: "session-a"})
		if err != nil {
			t.Fatal(err)
		}
		if !first.Created || second.Created {
			t.Fatalf("created flags = %v, %v", first.Created, second.Created)
		}
		if first.Location.RelativePath != ".tnt/plans/session-a.md" {
			t.Fatalf("relativePath = %s", first.Location.RelativePath)
		}
		if _, err := os.Stat(first.Location.Path); err != nil {
			t.Fatal("plan file should exist")
		}
		if snapshot := ReadPlanSnapshot(PlanFileOptions{Root: root, SessionID: "session-a"}); snapshot.Total != 0 {
			t.Fatalf("total = %d", snapshot.Total)
		}
	})

	t.Run("tracks progress and updates one checkbox at a time", func(t *testing.T) {
		root := t.TempDir()
		options := PlanFileOptions{Root: root, SessionID: "session-b"}
		if _, err := WritePlanContent("# Plan\n\n- [ ] Add the module\n- [ ] Wire the command\n", options); err != nil {
			t.Fatal(err)
		}
		snapshot := ReadPlanSnapshot(options)
		if snapshot.Done != 0 || snapshot.Total != 2 || snapshot.CurrentStep == nil || snapshot.CurrentStep.Text != "Add the module" {
			t.Fatalf("snapshot = %+v", snapshot)
		}
		checked := SetPlanStepDone(1, true, options)
		if checked.Err != "" || checked.Snapshot.Done != 1 || checked.Snapshot.CurrentStep == nil || checked.Snapshot.CurrentStep.Text != "Wire the command" {
			t.Fatalf("checked = %+v", checked)
		}
		reopened := SetPlanStepDone(1, false, options)
		if reopened.Snapshot.Done != 0 || reopened.Snapshot.Steps[0].Done {
			t.Fatalf("reopened = %+v", reopened)
		}
	})

	t.Run("preserves CRLF line endings", func(t *testing.T) {
		root := t.TempDir()
		options := PlanFileOptions{Root: root, SessionID: "session-crlf"}
		if _, err := WritePlanContent("# Plan\r\n\r\n- [ ] First\r\n- [ ] Second\r\n", options); err != nil {
			t.Fatal(err)
		}
		result := SetPlanStepDone(1, true, options)
		if result.Snapshot.Content != "# Plan\r\n\r\n- [x] First\r\n- [ ] Second\r\n" {
			t.Fatalf("content = %q", result.Snapshot.Content)
		}
	})

	t.Run("reports missing step instead of corrupting", func(t *testing.T) {
		root := t.TempDir()
		options := PlanFileOptions{Root: root, SessionID: "session-c"}
		if _, err := WritePlanContent("- [ ] Only step\n", options); err != nil {
			t.Fatal(err)
		}
		result := SetPlanStepDone(5, true, options)
		if !strings.Contains(result.Err, "not in the plan") {
			t.Fatalf("err = %q", result.Err)
		}
		if result.Snapshot.Steps[0].Done {
			t.Fatal("step should stay unchecked")
		}
	})

	t.Run("resolves under session own file", func(t *testing.T) {
		root := t.TempDir()
		location := ResolvePlanFile(PlanFileOptions{Root: root, SessionID: "s-1"})
		if location.Path != filepath.Join(root, ".tnt", "plans", "s-1.md") {
			t.Fatalf("path = %s", location.Path)
		}
		if location.RelativePath != ".tnt/plans/s-1.md" {
			t.Fatalf("relative = %s", location.RelativePath)
		}
	})
}

func TestCurrentPlanStepReminder(t *testing.T) {
	t.Run("sends only current step and progress", func(t *testing.T) {
		root := t.TempDir()
		options := PlanFileOptions{Root: root, SessionID: "session-reminder"}
		if _, err := WritePlanContent("# Plan\n\nDecisions that do not belong in every request.\n\n- [x] One\n- [ ] Two\n- [ ] Three\n", options); err != nil {
			t.Fatal(err)
		}
		reminder, ok := BuildPlanStepReminder(ReadPlanSnapshot(options))
		if !ok {
			t.Fatal("reminder should exist")
		}
		for _, want := range []string{
			"1/3 steps done",
			"Current step #2: Two",
			".tnt/plans/session-reminder.md",
			`UpdatePlan({ action: "check", step: 2 })`,
		} {
			if !strings.Contains(reminder, want) {
				t.Fatalf("reminder missing %q: %s", want, reminder)
			}
		}
		if strings.Contains(reminder, "Decisions that do not belong") || strings.Contains(reminder, "Three") {
			t.Fatalf("reminder leaks whole plan: %s", reminder)
		}
	})

	t.Run("stays silent when plan complete or absent", func(t *testing.T) {
		root := t.TempDir()
		if _, err := WritePlanContent("- [x] Done\n", PlanFileOptions{Root: root, SessionID: "session-done"}); err != nil {
			t.Fatal(err)
		}
		if _, err := WritePlanContent("# Plan\n", PlanFileOptions{Root: root, SessionID: "session-empty"}); err != nil {
			t.Fatal(err)
		}
		if _, ok := CurrentPlanStepReminder(PlanFileOptions{Root: root, SessionID: "session-done"}); ok {
			t.Fatal("complete plan should have no reminder")
		}
		if _, ok := CurrentPlanStepReminder(PlanFileOptions{Root: root, SessionID: "session-empty"}); ok {
			t.Fatal("empty plan should have no reminder")
		}
		if _, ok := CurrentPlanStepReminder(PlanFileOptions{Root: root, SessionID: "session-missing"}); ok {
			t.Fatal("missing plan should have no reminder")
		}
	})
}
