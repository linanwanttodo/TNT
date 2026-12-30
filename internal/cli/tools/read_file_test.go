// 文件用途：Read 工具测试：行范围解析与读取、文件状态登记、超大文件拒绝、行号预算、
// offset/limit 别名与结构化失败。
//
// 来源：extensions/cli/src/tools/readFile.test.ts
package tools_test

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func t247FloatPtr(v float64) *float64 { return &v }

func t247ReadText(t *testing.T, args map[string]any) (string, error) {
	t.Helper()
	read := t247FindTool(t, "Read")
	result, err := read.Run(args, &tools.ToolRunContext{ParallelToolCallCount: 1})
	if err != nil {
		return "", err
	}
	return tools.ToolResultContent(result), nil
}

func TestT247ReadRange(t *testing.T) {
	t.Run("is absent when neither end is given", func(t *testing.T) {
		_, _, ok, err := tools.ReadRange(tools.ReadRangeArgs{}, 100)
		if err != nil || ok {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
	})

	t.Run("demands both ends, so a half range cannot read to the end by accident", func(t *testing.T) {
		if _, _, _, err := tools.ReadRange(tools.ReadRangeArgs{StartLine: t247FloatPtr(5)}, 100); err == nil || !strings.Contains(err.Error(), "both be given") {
			t.Fatalf("start only: %v", err)
		}
		if _, _, _, err := tools.ReadRange(tools.ReadRangeArgs{EndLine: t247FloatPtr(20)}, 100); err == nil || !strings.Contains(err.Error(), "both be given") {
			t.Fatalf("end only: %v", err)
		}
		if _, _, _, err := tools.ReadRange(tools.ReadRangeArgs{StartLine: t247FloatPtr(20), EndLine: t247FloatPtr(5)}, 100); err == nil || !strings.Contains(err.Error(), "end_line at or after start_line") {
			t.Fatalf("reversed: %v", err)
		}
	})

	t.Run("counts from one and clamps the tail to the file", func(t *testing.T) {
		start, end, ok, err := tools.ReadRange(tools.ReadRangeArgs{StartLine: t247FloatPtr(2), EndLine: t247FloatPtr(4)}, 100)
		if err != nil || !ok || start != 2 || end != 4 {
			t.Fatalf("got %d-%d ok=%v err=%v", start, end, ok, err)
		}
		start, end, ok, err = tools.ReadRange(tools.ReadRangeArgs{StartLine: t247FloatPtr(2), EndLine: t247FloatPtr(500)}, 4)
		if err != nil || !ok || start != 2 || end != 4 {
			t.Fatalf("clamped got %d-%d ok=%v err=%v", start, end, ok, err)
		}
		if _, _, _, err := tools.ReadRange(tools.ReadRangeArgs{StartLine: t247FloatPtr(0), EndLine: t247FloatPtr(3)}, 100); err == nil || !strings.Contains(err.Error(), "counts from 1") {
			t.Fatalf("zero: %v", err)
		}
		if _, _, _, err := tools.ReadRange(tools.ReadRangeArgs{StartLine: t247FloatPtr(101), EndLine: t247FloatPtr(110)}, 100); err == nil || !strings.Contains(err.Error(), "past the end") {
			t.Fatalf("past end: %v", err)
		}
	})
}

func TestT247ReadWithLineRange(t *testing.T) {
	setup := func(t *testing.T) (string, string) {
		t.Helper()
		tools.ForgetSeenFiles()
		dir := t.TempDir()
		lines := make([]string, 10)
		for i := range lines {
			lines[i] = "line " + itoa247(i+1)
		}
		target := filepath.Join(dir, "ten.txt")
		if err := os.WriteFile(target, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir, target
	}

	t.Run("returns only the section asked for, saying which lines they are", func(t *testing.T) {
		_, target := setup(t)
		result, err := t247ReadText(t, map[string]any{"filepath": target, "start_line": float64(3), "end_line": float64(5)})
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"lines 3-5 of 11", "line 3", "line 5", "3\tline 3", "5\tline 5"} {
			if !strings.Contains(result, want) {
				t.Fatalf("result %q missing %q", result, want)
			}
		}
		for _, unwanted := range []string{"line 6", "line 2", "\nline 4\n"} {
			if strings.Contains(result, unwanted) {
				t.Fatalf("result %q unexpectedly contains %q", result, unwanted)
			}
		}
	})

	t.Run("records the file as read, so a later edit is judged against its contents", func(t *testing.T) {
		_, target := setup(t)
		if _, err := t247ReadText(t, map[string]any{"filepath": target, "start_line": float64(1), "end_line": float64(2)}); err != nil {
			t.Fatal(err)
		}
		if tools.ChangedSinceSeen(target) {
			t.Fatal("file should not read as changed right after a read")
		}
		if err := os.WriteFile(target, []byte("changed\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if !tools.ChangedSinceSeen(target) {
			t.Fatal("file should read as changed after an external rewrite")
		}
	})

	t.Run("still refuses an oversized file with no range, and points at the range", func(t *testing.T) {
		dir, _ := setup(t)
		big := filepath.Join(dir, "big.txt")
		lines := make([]string, 6000)
		for i := range lines {
			lines[i] = "line " + itoa247(i)
		}
		if err := os.WriteFile(big, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := t247ReadText(t, map[string]any{"filepath": big})
		var tntErr *util.TntError
		if !errors.As(err, &tntErr) {
			t.Fatalf("expected TntError, got %v", err)
		}
		if !strings.Contains(err.Error(), "start_line and end_line") {
			t.Fatalf("error = %q, want it to point at start_line and end_line", err.Error())
		}
	})

	t.Run("reads a section of a file too large for one whole read", func(t *testing.T) {
		dir, _ := setup(t)
		big := filepath.Join(dir, "big.txt")
		lines := make([]string, 6000)
		for i := range lines {
			lines[i] = "line " + itoa247(i)
		}
		if err := os.WriteFile(big, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
			t.Fatal(err)
		}
		result, err := t247ReadText(t, map[string]any{"filepath": big, "start_line": float64(100), "end_line": float64(105)})
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"lines 100-105 of 6000", "line 99", "line 104"} {
			if !strings.Contains(result, want) {
				t.Fatalf("result missing %q", want)
			}
		}
		for _, unwanted := range []string{"line 105", "line 98"} {
			if strings.Contains(result, unwanted) {
				t.Fatalf("result unexpectedly contains %q", unwanted)
			}
		}
	})
}

func TestT247ReadCharCap(t *testing.T) {
	const readCharCap = 25000
	setup := func(t *testing.T) (string, string) {
		t.Helper()
		tools.ForgetSeenFiles()
		dir := t.TempDir()
		target := filepath.Join(dir, "saturated.txt")
		lines := make([]string, 520)
		for i := range lines {
			lines[i] = strings.Repeat("x", 46)
		}
		if err := os.WriteFile(target, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir, target
	}

	statedRe := regexp.MustCompile(`(?m)^\S.*\(lines 1-(\d+) of (\d+)\):`)

	t.Run("hands over a numbered file that fits the cap it states", func(t *testing.T) {
		_, target := setup(t)
		raw, err := os.ReadFile(target)
		if err != nil {
			t.Fatal(err)
		}
		if len(raw) >= readCharCap {
			t.Fatalf("fixture raw length %d should be below cap", len(raw))
		}
		result, err := t247ReadText(t, map[string]any{"filepath": target})
		if err != nil {
			t.Fatal(err)
		}
		if len([]rune(result)) > readCharCap {
			t.Fatalf("result length %d exceeds cap %d", len([]rune(result)), readCharCap)
		}
		stated := statedRe.FindStringSubmatch(result)
		if stated == nil {
			t.Fatalf("result does not state its line bounds: %q", result)
		}
		lastShown := stated[1]
		if stated[2] != "520" {
			t.Fatalf("total = %q, want 520", stated[2])
		}
		lastNumber, _ := strconv.Atoi(lastShown)
		if lastNumber >= 520 {
			t.Fatalf("expected truncation before the end, got %d", lastNumber)
		}
		if !strings.Contains(result, "\n"+lastShown+"\t") {
			t.Fatalf("result missing the last shown line %s", lastShown)
		}
		if !strings.Contains(result, "[Truncated:") {
			t.Fatalf("result should contain a truncation note: %q", result)
		}
		if !strings.Contains(result, "Resume with start_line="+itoa247(lastNumber+1)+", end_line=520.") {
			t.Fatalf("result missing resume hint")
		}
		lines := strings.Split(result, "\n")
		if len(lines) < 3 || !regexp.MustCompile(`^`+lastShown+`\t`).MatchString(lines[len(lines)-3]) {
			t.Fatalf("third-from-last line = %q, want the last shown numbered line", lines[len(lines)-3])
		}
	})

	t.Run("fits a requested section to the same cap without inventing a refusal", func(t *testing.T) {
		_, target := setup(t)
		result, err := t247ReadText(t, map[string]any{"filepath": target, "start_line": float64(1), "end_line": float64(520)})
		if err != nil {
			t.Fatal(err)
		}
		if len([]rune(result)) > readCharCap {
			t.Fatalf("result length %d exceeds cap", len([]rune(result)))
		}
		stated := regexp.MustCompile(`\(lines 1-(\d+) of (\d+)\)`).FindStringSubmatch(result)
		if stated == nil {
			t.Fatalf("missing line bounds: %q", result)
		}
		if stated[2] != "520" {
			t.Fatalf("total = %q", stated[2])
		}
		last, _ := strconv.Atoi(stated[1])
		if last >= 520 {
			t.Fatalf("expected truncation, last=%d", last)
		}
		if !strings.Contains(result, "[Truncated:") {
			t.Fatalf("missing truncation note")
		}
		lines := strings.Split(result, "\n")
		if len(lines) < 3 || !regexp.MustCompile(`^`+stated[1]+`\t`).MatchString(lines[len(lines)-3]) {
			t.Fatalf("third-from-last line = %q", lines[len(lines)-3])
		}
	})

	t.Run("leaves a numbered answer that already fits the header it has always used", func(t *testing.T) {
		dir, _ := setup(t)
		small := filepath.Join(dir, "small.txt")
		if err := os.WriteFile(small, []byte("alpha\nbeta\ngamma"), 0o644); err != nil {
			t.Fatal(err)
		}
		result, err := t247ReadText(t, map[string]any{"filepath": small})
		if err != nil {
			t.Fatal(err)
		}
		want := "Content of " + small + ":\n1\talpha\n2\tbeta\n3\tgamma"
		if result != want {
			t.Fatalf("got %q, want %q", result, want)
		}
	})

	t.Run("refuses on the bytes on disk, which the trim does not replace", func(t *testing.T) {
		dir, _ := setup(t)
		oversized := filepath.Join(dir, "oversized.txt")
		lines := make([]string, 2200)
		for i := range lines {
			lines[i] = strings.Repeat("x", 46)
		}
		if err := os.WriteFile(oversized, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := t247ReadText(t, map[string]any{"filepath": oversized})
		if err == nil || !strings.Contains(err.Error(), "too large to read") || !strings.Contains(err.Error(), "start_line and end_line") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestT247ReadOffsetLimitAndFailures(t *testing.T) {
	setup := func(t *testing.T) (string, string) {
		t.Helper()
		tools.ForgetSeenFiles()
		dir := t.TempDir()
		target := filepath.Join(dir, "ten.txt")
		lines := make([]string, 10)
		for i := range lines {
			lines[i] = "line " + itoa247(i+1)
		}
		if err := os.WriteFile(target, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir, target
	}

	t.Run("honours offset and limit, the spelling other agent tools use", func(t *testing.T) {
		_, target := setup(t)
		result, err := t247ReadText(t, map[string]any{"filepath": target, "offset": float64(3), "limit": float64(2)})
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"lines 3-4 of 10", "3\tline 3"} {
			if !strings.Contains(result, want) {
				t.Fatalf("result missing %q: %q", want, result)
			}
		}
		if strings.Contains(result, "line 5") {
			t.Fatalf("result unexpectedly contains line 5")
		}
	})

	t.Run("reads from offset to the cap when no limit is given", func(t *testing.T) {
		_, target := setup(t)
		result, err := t247ReadText(t, map[string]any{"filepath": target, "offset": float64(8)})
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"lines 8-10 of 10", "10\tline 10"} {
			if !strings.Contains(result, want) {
				t.Fatalf("result missing %q", want)
			}
		}
	})

	t.Run("refuses both spellings at once instead of ignoring one", func(t *testing.T) {
		_, target := setup(t)
		_, err := t247ReadText(t, map[string]any{
			"filepath": target, "start_line": float64(1), "end_line": float64(2), "offset": float64(3),
		})
		if err == nil || !strings.Contains(err.Error(), "Next step: send only one") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("names what failed, why, and the next step for a missing file", func(t *testing.T) {
		dir, _ := setup(t)
		missing := filepath.Join(dir, "nope.txt")
		_, err := t247ReadText(t, map[string]any{"filepath": missing})
		if err == nil {
			t.Fatal("expected an error")
		}
		pattern := regexp.MustCompile(`(?s)Error: file does not exist:.*Why:.*Next step:.*Glob`)
		if !pattern.MatchString(err.Error()) {
			t.Fatalf("err = %q", err.Error())
		}
	})

	t.Run("refuses a binary file by name instead of returning decoded noise", func(t *testing.T) {
		dir, _ := setup(t)
		binary := filepath.Join(dir, "blob.bin")
		if err := os.WriteFile(binary, []byte{0x00, 0x01, 0x02, 0x00, 0xff}, 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := t247ReadText(t, map[string]any{"filepath": binary})
		if err == nil {
			t.Fatal("expected an error")
		}
		pattern := regexp.MustCompile(`(?s)binary file, not text.*Next step:`)
		if !pattern.MatchString(err.Error()) {
			t.Fatalf("err = %q", err.Error())
		}
	})
}
