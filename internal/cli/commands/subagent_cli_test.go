package commands

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/subagent"
	subagentruntime "github.com/linanwanttodo/TNT/internal/core/subagent/runtime"
)

func setupSubagentCLITest(t *testing.T) {
	t.Helper()
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	subagentruntime.ResetSubagentLedgerForTests()
	t.Cleanup(subagentruntime.ResetSubagentLedgerForTests)
	subagentruntime.UpsertSubagentLedgerEntry(subagentruntime.SubagentRunLedgerEntry{
		RunID:           "run-1",
		SessionID:       "child-1",
		ParentSessionID: "parent-1",
		RealmID:         1,
		AgentType:       "explore",
		CreatedAt:       1000,
		UpdatedAt:       2000,
		Status:          subagentruntime.RunStatusRunning,
		PendingMessages: []string{},
	})
	subagentruntime.UpsertSubagentLedgerEntry(subagentruntime.SubagentRunLedgerEntry{
		RunID:           "run-2",
		SessionID:       "child-2",
		ParentSessionID: "parent-1",
		RealmID:         1,
		AgentType:       "review",
		CreatedAt:       1500,
		UpdatedAt:       2500,
		Status:          subagentruntime.RunStatusDone,
		PendingMessages: []string{},
		Result:          &subagentruntime.SubagentRunResult{Success: true, Response: "review result"},
	})
}

func TestSubagentCLIListReadCancel(t *testing.T) {
	setupSubagentCLITest(t)

	var stdout, stderr bytes.Buffer
	if code := RunSubagentCLI([]string{"list", "--json", "--parent", "parent-1"}, &stdout, &stderr); code != 0 {
		t.Fatalf("list exit=%d stderr=%s", code, stderr.String())
	}
	var records []map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &records); err != nil {
		t.Fatalf("list json: %v (%s)", err, stdout.String())
	}
	if len(records) != 2 {
		t.Fatalf("records = %v", records)
	}

	stdout.Reset()
	stderr.Reset()
	if code := RunSubagentCLI([]string{"read", "run-2", "--limit", "6"}, &stdout, &stderr); code != 0 {
		t.Fatalf("read exit=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "review") || !strings.Contains(stdout.String(), "More remains") {
		t.Fatalf("read output = %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := RunSubagentCLI([]string{"cancel", "run-1", "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("cancel exit=%d stderr=%s", code, stderr.String())
	}
	var cancelled map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &cancelled); err != nil || cancelled["cancelled"] != true {
		t.Fatalf("cancel json = %s err=%v", stdout.String(), err)
	}
	if len(subagent.ListSubagentResults("", "cancelled")) != 1 {
		t.Fatalf("run-1 should be cancelled")
	}

	if code := RunSubagentCLI([]string{"read"}, &stdout, &stderr); code != 2 {
		t.Fatalf("missing ref exit=%d", code)
	}
	if code := RunSubagentCLI([]string{"bogus"}, &stdout, &stderr); code != 2 {
		t.Fatalf("unknown action exit=%d", code)
	}
}

func TestSubagentCLIListTextAndCancelSettled(t *testing.T) {
	setupSubagentCLITest(t)
	var stdout, stderr bytes.Buffer
	if code := RunSubagentCLI([]string{"list"}, &stdout, &stderr); code != 0 {
		t.Fatalf("list exit=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "run-1") || !strings.Contains(stdout.String(), "running") {
		t.Fatalf("list text = %s", stdout.String())
	}
	stdout.Reset()
	if code := RunSubagentCLI([]string{"cancel", "run-2"}, &stdout, &stderr); code != 0 {
		t.Fatalf("cancel settled exit=%d", code)
	}
	if !strings.Contains(stdout.String(), "already settled") {
		t.Fatalf("cancel settled text = %s", stdout.String())
	}
}
