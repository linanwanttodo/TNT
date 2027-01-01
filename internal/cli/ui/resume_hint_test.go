package ui

import (
	"strings"
	"testing"
)

func TestResumeHintLine(t *testing.T) {
	line := resumeHintLine("01a2b113-4a0e-725c-a59b-f4836f14d4af", "/tmp/tnt-project")
	if !strings.Contains(line, "tnt --resume 01a2b113-4a0e-725c-a59b-f4836f14d4af") {
		t.Fatalf("resume hint missing command: %q", line)
	}
	if !strings.Contains(line, "cd /tmp/tnt-project") {
		t.Fatalf("resume hint missing cd hint: %q", line)
	}
	if resumeHintLine("", "/tmp/tnt-project") != "" {
		t.Fatal("empty session id should render no hint")
	}
}
