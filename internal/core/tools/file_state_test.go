// 读状态缓存测试：未变文件 stub、改动后回全文、partial 视图阻止直接编辑。
package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeStateTestFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func runReadTool(t *testing.T, filePath string, extra map[string]any) string {
	t.Helper()
	args := map[string]any{"filepath": filePath}
	for key, value := range extra {
		args[key] = value
	}
	result, err := readFileTool.Run(args, nil)
	if err != nil {
		t.Fatalf("read %s failed: %v", filePath, err)
	}
	return ToolResultContent(result)
}

func TestRepeatedReadOfUnchangedFileReturnsStub(t *testing.T) {
	ForgetSeenFiles()
	t.Cleanup(ForgetSeenFiles)
	t.Setenv("TNT_READ_UNCHANGED_STUB", "")
	path := writeStateTestFile(t, t.TempDir(), "note.txt", "alpha\nbeta\n")

	first := runReadTool(t, path, nil)
	if !strings.Contains(first, "alpha") {
		t.Fatalf("first read = %q, want file content", first)
	}

	second := runReadTool(t, path, nil)
	if !strings.HasPrefix(second, "File unchanged since last read:") {
		t.Fatalf("second read = %q, want unchanged stub", second)
	}
	if strings.Contains(second, "alpha") || strings.Contains(second, "\n") {
		t.Fatalf("stub should be one line without content, got %q", second)
	}

	t.Setenv("TNT_READ_UNCHANGED_STUB", "0")
	if disabled := runReadTool(t, path, nil); !strings.Contains(disabled, "alpha") {
		t.Fatalf("disabled stub read = %q, want full content", disabled)
	}
}

func TestRepeatedRangeReadStubOnlyMatchesSameRange(t *testing.T) {
	ForgetSeenFiles()
	t.Cleanup(ForgetSeenFiles)
	t.Setenv("TNT_READ_UNCHANGED_STUB", "")
	path := writeStateTestFile(t, t.TempDir(), "lines.txt", "one\ntwo\nthree\n")

	first := runReadTool(t, path, map[string]any{"offset": 1, "limit": 1})
	if !strings.Contains(first, "one") {
		t.Fatalf("range read = %q", first)
	}
	if second := runReadTool(t, path, map[string]any{"offset": 1, "limit": 1}); !strings.HasPrefix(second, "File unchanged since last read:") {
		t.Fatalf("same range reread = %q, want stub", second)
	}
	other := runReadTool(t, path, map[string]any{"offset": 2, "limit": 1})
	if !strings.Contains(other, "two") {
		t.Fatalf("different range read = %q, want content", other)
	}
	whole := runReadTool(t, path, nil)
	if !strings.Contains(whole, "three") {
		t.Fatalf("whole read after range read = %q, want full content", whole)
	}
}

func TestChangedFileReturnsFullContentAfterStub(t *testing.T) {
	ForgetSeenFiles()
	t.Cleanup(ForgetSeenFiles)
	t.Setenv("TNT_READ_UNCHANGED_STUB", "")
	dir := t.TempDir()
	path := writeStateTestFile(t, dir, "changing.txt", "alpha\nbeta\n")

	if first := runReadTool(t, path, nil); !strings.Contains(first, "alpha") {
		t.Fatalf("first read = %q", first)
	}
	if second := runReadTool(t, path, nil); !strings.HasPrefix(second, "File unchanged since last read:") {
		t.Fatalf("second read = %q, want stub", second)
	}

	// 同长度改写：大小与 mtime 可能完全相同，靠内容摘要识别变化。
	if err := os.WriteFile(path, []byte("alphX\nbeta\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if third := runReadTool(t, path, nil); !strings.Contains(third, "alphX") || strings.HasPrefix(third, "File unchanged") {
		t.Fatalf("after change read = %q, want full new content", third)
	}

	if err := os.WriteFile(path, []byte("gamma\ndelta\nmore\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if fourth := runReadTool(t, path, nil); !strings.Contains(fourth, "gamma") || strings.HasPrefix(fourth, "File unchanged") {
		t.Fatalf("after second change read = %q, want full new content", fourth)
	}
}

func TestPartialViewBlocksEditUntilExplicitRead(t *testing.T) {
	ForgetSeenFiles()
	t.Cleanup(ForgetSeenFiles)
	t.Setenv("TNT_READ_UNCHANGED_STUB", "")
	path := writeStateTestFile(t, t.TempDir(), "rules.md", "rule one\nrule two\n")

	MarkFilePartialView(path)
	if !IsPartialView(path) {
		t.Fatal("injected file should be marked partial")
	}
	if !HasSeenFile(path) {
		t.Fatal("injected file should still be recorded as seen")
	}
	if _, err := validateAndResolveFilePath(map[string]any{"file_path": path}); err == nil {
		t.Fatal("edit on a partial view should be rejected")
	} else if !strings.Contains(err.Error(), "partial view") {
		t.Fatalf("partial view edit error = %v", err)
	}

	if first := runReadTool(t, path, nil); !strings.Contains(first, "rule one") {
		t.Fatalf("explicit read = %q", first)
	}
	if IsPartialView(path) {
		t.Fatal("explicit read should clear the partial view flag")
	}
	if _, err := validateAndResolveFilePath(map[string]any{"file_path": path}); err != nil {
		t.Fatalf("edit after explicit read = %v, want allowed", err)
	}
}

func TestFailedEditInvalidatesReadView(t *testing.T) {
	ForgetSeenFiles()
	t.Cleanup(ForgetSeenFiles)
	t.Setenv("TNT_READ_UNCHANGED_STUB", "")
	path := writeStateTestFile(t, t.TempDir(), "value.txt", "alpha\nbeta\n")

	if first := runReadTool(t, path, nil); !strings.Contains(first, "alpha") {
		t.Fatalf("first read = %q", first)
	}
	_, err := editTool.Preprocess(map[string]any{
		"file_path":  path,
		"old_string": "missing",
		"new_string": "gamma",
	})
	if err == nil {
		t.Fatal("edit with stale old_string should fail")
	}
	if retry := runReadTool(t, path, nil); !strings.Contains(retry, "alpha") {
		t.Fatalf("read after failed edit = %q, want full content", retry)
	}
}
