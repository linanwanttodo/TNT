// 工具输出摘录测试。
//
// 来源：core/util/toolOutputExcerpt.vitest.ts
package util

import (
	"fmt"
	"strings"
	"testing"
)

func logWithError() string {
	lines := []string{"$ npm test"}
	for i := 0; i < 400; i++ {
		lines = append(lines, fmt.Sprintf("ok %d - passing case with some padding text here", i))
	}
	lines = append(lines, "FAIL src/auth.test.ts > rejects expired token")
	lines = append(lines, "Error: expected 401 but received 500")
	for i := 0; i < 400; i++ {
		lines = append(lines, fmt.Sprintf("ok %d - passing case with some padding text here", 400+i))
	}
	lines = append(lines, "Tests: 1 failed, 800 passed")
	return strings.Join(lines, "\n")
}

func TestExcerptToolOutputShortUnchanged(t *testing.T) {
	result := ExcerptToolOutput("short output", 5120)
	if result.Excerpted || result.Text != "short output" {
		t.Errorf("result = %+v", result)
	}
}

func TestExcerptToolOutputKeepsHeadKeyLinesAndTail(t *testing.T) {
	content := logWithError()
	result := ExcerptToolOutput(content, 5120)
	if !result.Excerpted {
		t.Fatal("expected excerpted")
	}
	for _, want := range []string{"$ npm test", "FAIL src/auth.test.ts", "Error: expected 401 but received 500", "Tests: 1 failed, 800 passed"} {
		if !strings.Contains(result.Text, want) {
			t.Errorf("excerpt missing %q", want)
		}
	}
	if result.KeyLinesKept < 2 {
		t.Errorf("keyLinesKept = %d", result.KeyLinesKept)
	}
	if len(result.Text) >= len(content)/2 {
		t.Errorf("excerpt too long: %d vs %d", len(result.Text), len(content))
	}
}

func TestExcerptToolOutputStatesOmittedCounts(t *testing.T) {
	result := ExcerptToolOutput(logWithError(), 5120)
	if result.OmittedChars <= 0 {
		t.Errorf("omittedChars = %d", result.OmittedChars)
	}
	marker := fmt.Sprintf("omitted %d chars / %d lines", result.OmittedChars, result.OmittedLines)
	if !strings.Contains(result.Text, marker) {
		t.Errorf("marker %q missing in excerpt", marker)
	}
}

func TestExcerptToolOutputDeterministicAndIdempotent(t *testing.T) {
	content := logWithError()
	once := ExcerptToolOutput(content, 5120)
	again := ExcerptToolOutput(content, 5120)
	twice := ExcerptToolOutput(once.Text, 5120)
	if again.Text != once.Text {
		t.Error("not deterministic")
	}
	if twice.Excerpted || twice.Text != once.Text {
		t.Error("not idempotent")
	}
	if !IsToolOutputExcerpt(once.Text, 5120) {
		t.Error("IsToolOutputExcerpt false for produced excerpt")
	}
}

func TestExcerptToolOutputLeavesLegacyExcerptAlone(t *testing.T) {
	legacy := strings.Repeat("h", 4096) + "\n[... middle of tool result omitted ...]\n" + strings.Repeat("t", 1024)
	result := ExcerptToolOutput(legacy, 5120)
	if result.Excerpted || result.Text != legacy {
		t.Errorf("legacy excerpt reshaped: excerpted=%v", result.Excerpted)
	}
}

func TestExcerptToolOutputStillExcerptsOversizedWithMarker(t *testing.T) {
	body := strings.Repeat("h", 6000) + "[... middle of tool result omitted ...]" + strings.Repeat("t", 6000)
	result := ExcerptToolOutput(body, 5120)
	if !result.Excerpted {
		t.Error("expected oversized body to be excerpted")
	}
	if len(result.Text) >= len(body) {
		t.Error("excerpt should be shorter")
	}
}

func TestExcerptToolOutputPrefixStable(t *testing.T) {
	content := logWithError()
	before := ExcerptToolOutput(content, 5120).Text
	after := ExcerptToolOutput(content, 5120).Text
	if after != before {
		t.Error("prefix not stable")
	}
}
