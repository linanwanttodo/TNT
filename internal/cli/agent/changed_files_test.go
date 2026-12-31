// 变化文件提醒的测试：用真实文件生成提醒，因为报告的是文件系统事实，
// mock 的 stat 只会测到 mock。
//
// 来源：extensions/cli/src/agent/changedFiles.test.ts
package agent_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/agent"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func changedFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	target := filepath.Join(dir, name)
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	// 实现按 EvalSymlinks 后的真实路径记录，Windows 8.3 短路径需与之一致。
	if real, err := filepath.EvalSymlinks(target); err == nil {
		target = real
	}
	return target
}

func touchFile(t *testing.T, target, content string) {
	t.Helper()
	// 检测器比较的是 size + mtime + ino，所以重写必须改变文件大小：
	// Windows 上两次同大小写入可能落在同一个 mtime tick 里被读成未变化。
	// 每个调用方都传更长的内容。
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		t.Fatalf("touch fixture: %v", err)
	}
}

func TestDescribeChangedFiles(t *testing.T) {
	t.Run("says nothing while nothing the model read has moved", func(t *testing.T) {
		dir := t.TempDir()
		tools.ForgetSeenFiles()
		t.Cleanup(tools.ForgetSeenFiles)
		seen := changedFile(t, dir, "a.ts", "export const a = 1;\n")
		tools.MarkFileAsSeen(seen)

		if note, ok := agent.DescribeChangedFiles(); ok || note != "" {
			t.Fatalf("expected no note, got %q", note)
		}
	})

	t.Run("names a file that changed after it was read", func(t *testing.T) {
		dir := t.TempDir()
		tools.ForgetSeenFiles()
		t.Cleanup(tools.ForgetSeenFiles)
		seen := changedFile(t, dir, "a.ts", "export const a = 1;\n")
		tools.MarkFileAsSeen(seen)
		touchFile(t, seen, "export const a = 22;\n")

		note, ok := agent.DescribeChangedFiles()
		if !ok {
			t.Fatal("expected a note")
		}
		for _, want := range []string{"<system-reminder>", seen, "changed on disk since you read them"} {
			if !strings.Contains(note, want) {
				t.Errorf("note missing %q:\n%s", want, note)
			}
		}
	})

	t.Run("shows the changed lines, not only the path", func(t *testing.T) {
		dir := t.TempDir()
		tools.ForgetSeenFiles()
		t.Cleanup(tools.ForgetSeenFiles)
		seen := changedFile(t, dir, "a.ts", "export const a = 1;\n")
		tools.MarkFileAsSeen(seen)
		touchFile(t, seen, "export const a = 22;\n")

		note, _ := agent.DescribeChangedFiles()
		for _, want := range []string{"- export const a = 1;", "+ export const a = 22;"} {
			if !strings.Contains(note, want) {
				t.Errorf("note missing %q:\n%s", want, note)
			}
		}
	})

	t.Run("marks a deleted file as deleted", func(t *testing.T) {
		dir := t.TempDir()
		tools.ForgetSeenFiles()
		t.Cleanup(tools.ForgetSeenFiles)
		seen := changedFile(t, dir, "gone.ts", "content\n")
		tools.MarkFileAsSeen(seen)
		if err := os.Remove(seen); err != nil {
			t.Fatalf("remove fixture: %v", err)
		}

		note, ok := agent.DescribeChangedFiles()
		if !ok || !strings.Contains(note, seen+" (deleted)") {
			t.Fatalf("expected deleted marker, got %q", note)
		}
	})

	t.Run("mentions each change once, until the file moves again", func(t *testing.T) {
		dir := t.TempDir()
		tools.ForgetSeenFiles()
		t.Cleanup(tools.ForgetSeenFiles)
		seen := changedFile(t, dir, "a.ts", "one\n")
		tools.MarkFileAsSeen(seen)
		touchFile(t, seen, "two\n\n")

		if note, _ := agent.DescribeChangedFiles(); !strings.Contains(note, seen) {
			t.Fatalf("first note missing path: %q", note)
		}
		if note, ok := agent.DescribeChangedFiles(); ok {
			t.Fatalf("second call should be silent, got %q", note)
		}

		// 同一 mtime tick 里只改大小也要被观察到。
		touchFile(t, seen, "three\n\n\n")
		if note, _ := agent.DescribeChangedFiles(); !strings.Contains(note, seen) {
			t.Fatalf("third note missing path: %q", note)
		}
	})

	t.Run("stops reporting a change once the model has read the file again", func(t *testing.T) {
		dir := t.TempDir()
		tools.ForgetSeenFiles()
		t.Cleanup(tools.ForgetSeenFiles)
		seen := changedFile(t, dir, "a.ts", "one\n")
		tools.MarkFileAsSeen(seen)
		touchFile(t, seen, "two\n\n")

		if note, _ := agent.DescribeChangedFiles(); !strings.Contains(note, seen) {
			t.Fatalf("expected change note, got %q", note)
		}
		tools.MarkFileAsSeen(seen)
		if note, ok := agent.DescribeChangedFiles(); ok {
			t.Fatalf("expected silence after re-read, got %q", note)
		}
	})

	t.Run("lists paths in a stable order", func(t *testing.T) {
		dir := t.TempDir()
		tools.ForgetSeenFiles()
		t.Cleanup(tools.ForgetSeenFiles)
		zebra := changedFile(t, dir, "zebra.ts", "one\n")
		alpha := changedFile(t, dir, "alpha.ts", "one\n")
		tools.MarkFileAsSeen(zebra)
		tools.MarkFileAsSeen(alpha)
		touchFile(t, zebra, "two\n\n")
		touchFile(t, alpha, "two\n\n")

		note, ok := agent.DescribeChangedFiles()
		if !ok {
			t.Fatal("expected a note")
		}
		if strings.Index(note, alpha) >= strings.Index(note, zebra) {
			t.Fatalf("expected alpha before zebra:\n%s", note)
		}
	})

	t.Run("names eight paths and counts the rest", func(t *testing.T) {
		dir := t.TempDir()
		tools.ForgetSeenFiles()
		t.Cleanup(tools.ForgetSeenFiles)
		paths := make([]string, 0, 10)
		for index := 0; index < 10; index++ {
			target := changedFile(t, dir, "f"+itoa(index)+".ts", "one\n")
			tools.MarkFileAsSeen(target)
			paths = append(paths, target)
		}
		for _, target := range paths {
			touchFile(t, target, "two\n\n")
		}

		note, _ := agent.DescribeChangedFiles()
		if !strings.Contains(note, "(and 2 more)") {
			t.Errorf("note missing remainder count:\n%s", note)
		}
		if strings.Count(note, "(deleted)") != 0 {
			t.Errorf("unexpected deleted marker:\n%s", note)
		}
		for _, target := range paths[8:] {
			if strings.Contains(note, target) {
				t.Errorf("note should not name %s:\n%s", target, note)
			}
		}
	})
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	digits := [20]byte{}
	position := len(digits)
	for value > 0 {
		position--
		digits[position] = byte('0' + value%10)
		value /= 10
	}
	return string(digits[position:])
}
