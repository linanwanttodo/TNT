package scheduled

import (
	"os"
	"strings"
	"testing"
)

func TestAppendHistoryRotatesAtCap(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	historyPath := historyFile(dir)
	file, err := os.Create(historyPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(scheduledHistoryMaxBytes); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	_ = file.Close()

	store := NewScheduledStore(dir)
	store.AppendHistory(RunRecord{TaskID: "task-1", TaskName: "nightly", Status: "running", Trigger: "schedule"})

	if _, err := os.Stat(historyPath + ".1"); err != nil {
		t.Fatalf("history.jsonl was not rotated: %v", err)
	}
	records := store.History(10)
	if len(records) != 1 || records[0].TaskID != "task-1" {
		t.Fatalf("history after rotation = %+v, want the new record", records)
	}
	raw, err := os.ReadFile(historyPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(raw), "\n") != 1 {
		t.Fatalf("active history file = %q, want one line", string(raw))
	}
}
