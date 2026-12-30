// 工具输出截断测试。
//
// 来源：core/util/truncateOutput.vitest.ts
package util

import (
	"fmt"
	"strings"
	"testing"
)

const (
	testDefaultMaxChars = 50000
	testDefaultMaxLines = 1000
)

var defaultTestLimits = TruncationLimits{MaxChars: testDefaultMaxChars, MaxLines: testDefaultMaxLines}

func TestTruncateOutputFromStartNoTruncation(t *testing.T) {
	if got := TruncateOutputFromStart("", defaultTestLimits); got.Output != "" || got.WasTruncated {
		t.Errorf("empty = %+v", got)
	}
	input := "hello world\nline 2\nline 3"
	if got := TruncateOutputFromStart(input, defaultTestLimits); got.Output != input || got.WasTruncated {
		t.Errorf("short = %+v", got)
	}
	lines := make([]string, testDefaultMaxLines)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %d", i+1)
	}
	exactLines := strings.Join(lines, "\n")
	if got := TruncateOutputFromStart(exactLines, defaultTestLimits); got.Output != exactLines || got.WasTruncated {
		t.Error("exactly max lines should not truncate")
	}
	exactChars := strings.Repeat("a", testDefaultMaxChars)
	if got := TruncateOutputFromStart(exactChars, defaultTestLimits); got.Output != exactChars || got.WasTruncated {
		t.Error("exactly max chars should not truncate")
	}
}

func TestTruncateOutputFromStartByLines(t *testing.T) {
	total := testDefaultMaxLines + 500
	lines := make([]string, total)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %d", i+1)
	}
	result := TruncateOutputFromStart(strings.Join(lines, "\n"), defaultTestLimits)
	if !result.WasTruncated {
		t.Fatal("should be truncated")
	}
	if !strings.Contains(result.Output, "(previous 500 lines truncated)") ||
		!strings.Contains(result.Output, "line 501") ||
		!strings.Contains(result.Output, fmt.Sprintf("line %d", total)) ||
		strings.Contains(result.Output, "line 500\n") {
		t.Errorf("line truncation output = %q", result.Output[:min(len(result.Output), 200)])
	}

	total = testDefaultMaxLines * 2
	lines = make([]string, total)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %d", i+1)
	}
	result = TruncateOutputFromStart(strings.Join(lines, "\n"), defaultTestLimits)
	if !strings.Contains(result.Output, fmt.Sprintf("(previous %d lines truncated)", testDefaultMaxLines)) {
		t.Error("missing truncation header")
	}
	outputLines := strings.Split(result.Output, "\n")
	if outputLines[2] != fmt.Sprintf("line %d", testDefaultMaxLines+1) {
		t.Errorf("first kept line = %q", outputLines[2])
	}
	if outputLines[len(outputLines)-1] != fmt.Sprintf("line %d", total) {
		t.Errorf("last kept line = %q", outputLines[len(outputLines)-1])
	}

	total = testDefaultMaxLines + 1
	lines = make([]string, total)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %d", i+1)
	}
	result = TruncateOutputFromStart(strings.Join(lines, "\n"), defaultTestLimits)
	if !strings.Contains(result.Output, "(previous 1 lines truncated)") ||
		!strings.Contains(result.Output, "line 2") ||
		!strings.Contains(result.Output, fmt.Sprintf("line %d", total)) {
		t.Error("max lines + 1 truncation mismatch")
	}
}

func TestTruncateOutputFromStartByChars(t *testing.T) {
	input := strings.Repeat("a", testDefaultMaxChars+10000)
	result := TruncateOutputFromStart(input, defaultTestLimits)
	if !result.WasTruncated || len(result.Output) > testDefaultMaxChars+100 || !strings.Contains(result.Output, "characters truncated") {
		t.Errorf("char truncation len=%d output=%q", len(result.Output), result.Output[:min(len(result.Output), 80)])
	}

	line := strings.Repeat("x", 100) + "\n"
	input = strings.Repeat(line, 600)
	result = TruncateOutputFromStart(input, defaultTestLimits)
	contentStart := strings.Index(result.Output, "\n\n") + 2
	if result.Output[contentStart] != 'x' {
		t.Errorf("expected line boundary start, got %q", result.Output[contentStart])
	}
}

func TestTruncateOutputFromStartCombined(t *testing.T) {
	line := strings.Repeat("y", 100)
	lines := make([]string, testDefaultMaxLines*2)
	for i := range lines {
		lines[i] = line
	}
	result := TruncateOutputFromStart(strings.Join(lines, "\n"), defaultTestLimits)
	if !result.WasTruncated {
		t.Fatal("should truncate")
	}
	if len(result.Output) > testDefaultMaxChars+100 {
		t.Errorf("output too long: %d", len(result.Output))
	}
	if !strings.Contains(result.Output, "previous output truncated:") ||
		!strings.Contains(result.Output, fmt.Sprintf("%d lines", testDefaultMaxLines)) ||
		!strings.Contains(result.Output, "characters removed") {
		t.Error("missing combined message")
	}
	if strings.Count(result.Output, "(previous") != 1 {
		t.Errorf("duplicate truncation notes: %d", strings.Count(result.Output, "(previous"))
	}
}

func TestTruncateOutputFromStartEdgeCases(t *testing.T) {
	input := strings.Repeat("z", testDefaultMaxChars+10000)
	result := TruncateOutputFromStart(input, defaultTestLimits)
	if !result.WasTruncated || !strings.Contains(result.Output, "characters truncated") ||
		len(result.Output) > testDefaultMaxChars+100 || len(result.Output) <= testDefaultMaxChars {
		t.Errorf("long single line len=%d", len(result.Output))
	}

	leading := testDefaultMaxChars + 5000
	input = strings.Repeat("a", leading) + "\n" + strings.Repeat("b", 10)
	result = TruncateOutputFromStart(input, defaultTestLimits)
	contentStart := strings.Index(result.Output, "\n\n") + 2
	if result.Output[contentStart] != 'a' {
		t.Errorf("expected mid-line cut, got %q", result.Output[contentStart])
	}

	input = strings.Repeat("a", testDefaultMaxChars/5) + "\n" + strings.Repeat("b", testDefaultMaxChars)
	result = TruncateOutputFromStart(input, defaultTestLimits)
	contentStart = strings.Index(result.Output, "\n\n") + 2
	if result.Output[contentStart] != 'b' {
		t.Errorf("expected snap to line boundary, got %q", result.Output[contentStart])
	}

	result = TruncateOutputFromStart(strings.Repeat("\n", testDefaultMaxLines+500), defaultTestLimits)
	if !result.WasTruncated || !strings.Contains(result.Output, "lines truncated)") {
		t.Error("all newlines case failed")
	}

	lines := make([]string, testDefaultMaxLines+200)
	for i := range lines {
		if i%2 == 0 {
			lines[i] = fmt.Sprintf("content line %d", i)
		}
	}
	result = TruncateOutputFromStart(strings.Join(lines, "\n"), defaultTestLimits)
	if !strings.Contains(result.Output, "(previous 200 lines truncated)") {
		t.Error("mixed empty lines case failed")
	}
}

func TestTruncateOutputFromStartCustomLimits(t *testing.T) {
	result := TruncateOutputFromStart(strings.Repeat("a", 1500), TruncationLimits{MaxChars: 1000, MaxLines: 10000})
	if !result.WasTruncated || !strings.Contains(result.Output, "characters truncated") || len(result.Output) > 1100 {
		t.Errorf("custom chars len=%d", len(result.Output))
	}

	lines := make([]string, 100)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %d", i+1)
	}
	result = TruncateOutputFromStart(strings.Join(lines, "\n"), TruncationLimits{MaxChars: 100000, MaxLines: 50})
	if !strings.Contains(result.Output, "(previous 50 lines truncated)") ||
		!strings.Contains(result.Output, "line 51") || !strings.Contains(result.Output, "line 100") {
		t.Error("custom lines mismatch")
	}

	lines = make([]string, 200)
	for i := range lines {
		lines[i] = strings.Repeat("x", 10)
	}
	result = TruncateOutputFromStart(strings.Join(lines, "\n"), TruncationLimits{MaxChars: 500, MaxLines: 100})
	if !result.WasTruncated || len(result.Output) > 600 {
		t.Errorf("combined custom len=%d", len(result.Output))
	}

	lines = make([]string, testDefaultMaxLines+500)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %d", i)
	}
	input := strings.Join(lines, "\n")
	result = TruncateOutputFromStart(input, TruncationLimits{MaxChars: 100000, MaxLines: 10000})
	if result.WasTruncated || result.Output != input {
		t.Error("should not truncate under custom limits")
	}
}

func TestParseEnvNumber(t *testing.T) {
	cases := []struct {
		value string
		want  int
	}{
		{"", 1000},
		{"5000", 5000},
		{"not-a-number", 1000},
		{"0", 1000},
		{"-100", 1000},
		{"12345.67", 12345},
	}
	for _, tc := range cases {
		if got := ParseEnvNumber(tc.value, 1000); got != tc.want {
			t.Errorf("ParseEnvNumber(%q) = %d, want %d", tc.value, got, tc.want)
		}
	}
}

func TestTruncateOutputFromEnd(t *testing.T) {
	if got := TruncateOutputFromEnd("", 1000, ""); got.Output != "" || got.WasTruncated {
		t.Errorf("empty = %+v", got)
	}
	if got := TruncateOutputFromEnd("hello world", 1000, ""); got.Output != "hello world" || got.WasTruncated {
		t.Errorf("short = %+v", got)
	}
	input := strings.Repeat("a", 100) + strings.Repeat("b", 100)
	result := TruncateOutputFromEnd(input, 100, "")
	if !result.WasTruncated || !strings.Contains(result.Output, strings.Repeat("a", 100)) ||
		strings.Contains(result.Output, "b") || !strings.Contains(result.Output, "characters") ||
		!strings.Contains(result.Output, "truncated") {
		t.Errorf("truncate from end = %q", result.Output)
	}
	result = TruncateOutputFromEnd(strings.Repeat("x", 200), 100, "file content")
	if !strings.Contains(result.Output, "of file content") {
		t.Error("missing context")
	}
	result = TruncateOutputFromEnd("line1\nline2\nline3\nline4\nline5", 15, "")
	if !strings.Contains(result.Output, "line1\nline2") {
		t.Errorf("snap to line = %q", result.Output)
	}
}

func TestTruncateLinesByCount(t *testing.T) {
	if got := TruncateLinesByCount("", 100, ""); got.Output != "" || got.WasTruncated {
		t.Errorf("empty = %+v", got)
	}
	input := "line1\nline2\nline3"
	if got := TruncateLinesByCount(input, 10, ""); got.Output != input || got.WasTruncated {
		t.Errorf("under limit = %+v", got)
	}
	lines := make([]string, 100)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %d", i+1)
	}
	result := TruncateLinesByCount(strings.Join(lines, "\n"), 50, "")
	if !result.WasTruncated || !strings.Contains(result.Output, "line 1") ||
		!strings.Contains(result.Output, "line 50") || strings.Contains(result.Output, "line 51") ||
		!strings.Contains(result.Output, "50 lines") || !strings.Contains(result.Output, "truncated") {
		t.Error("line count truncation mismatch")
	}
	result = TruncateLinesByCount(strings.Join(lines, "\n"), 50, "test output")
	if !strings.Contains(result.Output, "of test output") {
		t.Error("missing context")
	}
}

func TestTruncateByLinesAndChars(t *testing.T) {
	if got := TruncateByLinesAndChars("", 100, 1000, ""); got.Output != "" || got.WasTruncated {
		t.Errorf("empty = %+v", got)
	}
	lines := make([]string, 100)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %d", i+1)
	}
	result := TruncateByLinesAndChars(strings.Join(lines, "\n"), 50, 100000, "")
	if !result.WasTruncated || !strings.Contains(result.Output, "line 1") ||
		!strings.Contains(result.Output, "line 50") || strings.Contains(result.Output, "line 51") {
		t.Error("line truncation mismatch")
	}
	lines = make([]string, 50)
	for i := range lines {
		lines[i] = strings.Repeat("x", 100)
	}
	result = TruncateByLinesAndChars(strings.Join(lines, "\n"), 100, 500, "")
	if !result.WasTruncated || len(result.Output) >= 700 {
		t.Errorf("char truncation len=%d", len(result.Output))
	}
	lines = make([]string, 100)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %d", i+1)
	}
	result = TruncateByLinesAndChars(strings.Join(lines, "\n"), 50, 100000, "file content")
	if !strings.Contains(result.Output, "of file content") {
		t.Error("missing context")
	}
}

func TestScaledOutputChars(t *testing.T) {
	if got := ScaledOutputChars(25_000, intPtr(200_000)); got != 25_000 {
		t.Errorf("reference window = %d", got)
	}
	if got := ScaledOutputChars(25_000, nil); got != 25_000 {
		t.Errorf("nil window = %d", got)
	}
	if got := ScaledOutputChars(25_000, intPtr(0)); got != 25_000 {
		t.Errorf("zero window = %d", got)
	}
	if got := ScaledOutputChars(25_000, intPtr(8_192)); got != 2_000 {
		t.Errorf("8k window = %d", got)
	}
	if got := ScaledOutputChars(50_000, intPtr(32_000)); got != 8_000 {
		t.Errorf("32k window = %d", got)
	}
	if got := ScaledOutputChars(12_000, intPtr(100_000)); got != 6_000 {
		t.Errorf("100k window = %d", got)
	}
	if got := ScaledOutputChars(25_000, intPtr(400_000)); got != 50_000 {
		t.Errorf("400k window = %d", got)
	}
	if got := ScaledOutputChars(25_000, intPtr(1_000_000)); got != 100_000 {
		t.Errorf("1M window = %d", got)
	}
}

func TestEnvOrScaledOutputChars(t *testing.T) {
	if got := EnvOrScaledOutputChars("12345", 25_000, intPtr(8_192)); got != 12_345 {
		t.Errorf("explicit override small = %d", got)
	}
	if got := EnvOrScaledOutputChars("12345", 25_000, intPtr(1_000_000)); got != 12_345 {
		t.Errorf("explicit override large = %d", got)
	}
	if got := EnvOrScaledOutputChars("", 25_000, intPtr(400_000)); got != 50_000 {
		t.Errorf("unset env = %d", got)
	}
	if got := EnvOrScaledOutputChars("junk", 25_000, intPtr(400_000)); got != 50_000 {
		t.Errorf("junk env = %d", got)
	}
}
