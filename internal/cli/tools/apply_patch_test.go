// ApplyPatch 工具测试：多文件 add/update/delete、失败原子性、歧义命名、客户端缓冲与工作区边界。
//
// 来源：extensions/cli/src/tools/applyPatch.test.ts
package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	coretools "github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

func patchWrite(t *testing.T, root, rel, content string) {
	t.Helper()
	full, err := utils.ResolveWithin(root, rel)
	if err != nil {
		t.Fatalf("resolve %s: %v", rel, err)
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func patchRead(t *testing.T, root, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(data)
}

func patchRun(t *testing.T, patch string) (string, error) {
	t.Helper()
	result, err := coretools.ApplyPatchTool.Run(map[string]any{"patch": patch}, &coretools.ToolRunContext{})
	if err != nil {
		return "", err
	}
	return coretools.ToolResultContent(result), nil
}

type patchFakeFileService struct {
	readFn  func(absolutePath string) (string, error)
	writeFn func(absolutePath string, content string) error
	reads   []string
	writes  []patchWriteCall
}

type patchWriteCall struct {
	path    string
	content string
}

func (s *patchFakeFileService) ReadTextFile(absolutePath string) (string, error) {
	s.reads = append(s.reads, absolutePath)
	if s.readFn == nil {
		return "", os.ErrNotExist
	}
	return s.readFn(absolutePath)
}

func (s *patchFakeFileService) WriteTextFile(absolutePath string, content string) error {
	s.writes = append(s.writes, patchWriteCall{path: absolutePath, content: content})
	if s.writeFn == nil {
		return nil
	}
	return s.writeFn(absolutePath, content)
}

func TestApplyPatchTool(t *testing.T) {
	setup := func(t *testing.T) string {
		t.Helper()
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		t.Chdir(dir)
		coretools.ForgetSeenFiles()
		coretools.SetWorkspaceFileService(nil)
		t.Cleanup(func() { coretools.SetWorkspaceFileService(nil) })
		return dir
	}

	t.Run("adds, updates and deletes in one call", func(t *testing.T) {
		dir := setup(t)
		patchWrite(t, dir, "src/old.ts", "const a = 1;\nconst b = 2;\n")
		patchWrite(t, dir, "src/gone.ts", "nothing here\n")
		summary, err := patchRun(t, strings.Join([]string{
			"*** Begin Patch",
			"*** Add File: src/new.ts",
			"+export const value = 1;",
			"*** Update File: src/old.ts",
			"@@ const a = 1;",
			"-const a = 1;",
			"+const a = 5;",
			"*** Delete File: src/gone.ts",
			"*** End Patch",
		}, "\n"))
		if err != nil {
			t.Fatalf("run failed: %v", err)
		}
		if got := patchRead(t, dir, "src/new.ts"); got != "export const value = 1;\n" {
			t.Fatalf("new.ts = %q", got)
		}
		if got := patchRead(t, dir, "src/old.ts"); !strings.Contains(got, "const a = 5;") || !strings.Contains(got, "const b = 2;") {
			t.Fatalf("old.ts = %q", got)
		}
		if _, err := os.Stat(filepath.Join(dir, "src/gone.ts")); err == nil {
			t.Fatal("gone.ts still exists")
		}
		for _, want := range []string{"created", "updated", "deleted"} {
			if !strings.Contains(summary, want) {
				t.Fatalf("summary = %q, want %q", summary, want)
			}
		}
	})

	t.Run("writes nothing when one hunk cannot be located", func(t *testing.T) {
		dir := setup(t)
		patchWrite(t, dir, "src/old.ts", "const a = 1;\n")
		_, err := patchRun(t, strings.Join([]string{
			"*** Begin Patch",
			"*** Add File: src/new.ts",
			"+export const value = 1;",
			"*** Update File: src/old.ts",
			"-const never_there = 9;",
			"+const a = 5;",
			"*** End Patch",
		}, "\n"))
		if err == nil || !strings.Contains(err.Error(), "const never_there = 9") {
			t.Fatalf("err = %v, want mentions never_there", err)
		}
		if _, statErr := os.Stat(filepath.Join(dir, "src/new.ts")); statErr == nil {
			t.Fatal("new.ts was written despite failure")
		}
		if got := patchRead(t, dir, "src/old.ts"); got != "const a = 1;\n" {
			t.Fatalf("old.ts = %q", got)
		}
	})

	t.Run("refuses a hunk whose lines match several places, naming them", func(t *testing.T) {
		dir := setup(t)
		patchWrite(t, dir, "src/dup.ts", "const a = 1;\nconst b = 2;\nconst a = 1;\n")
		_, err := patchRun(t, strings.Join([]string{
			"*** Begin Patch",
			"*** Update File: src/dup.ts",
			"@@",
			"-const a = 1;",
			"+const a = 5;",
			"*** End Patch",
		}, "\n"))
		if err == nil {
			t.Fatal("run succeeded, want ambiguity error")
		}
		message := err.Error()
		for _, want := range []string{"match 2 places", "starting at lines 1, 3", "no file was changed"} {
			if !strings.Contains(message, want) {
				t.Fatalf("error = %q, want %q", message, want)
			}
		}
		content := patchRead(t, dir, "src/dup.ts")
		if !strings.Contains(content, "const a = 1;") || strings.Contains(content, "const a = 5;") {
			t.Fatalf("dup.ts = %q", content)
		}
	})

	t.Run("reports per-file line counts in the summary", func(t *testing.T) {
		dir := setup(t)
		patchWrite(t, dir, "src/old.ts", "const a = 1;\n")
		summary, err := patchRun(t, strings.Join([]string{
			"*** Begin Patch",
			"*** Update File: src/old.ts",
			"@@ const a = 1;",
			"-const a = 1;",
			"+const a = 5;",
			"+const b = 6;",
			"*** End Patch",
		}, "\n"))
		if err != nil {
			t.Fatalf("run failed: %v", err)
		}
		if !strings.Contains(summary, "(+2 -1 lines)") {
			t.Fatalf("summary = %q", summary)
		}
	})

	t.Run("refuses to overwrite a file an Add names", func(t *testing.T) {
		dir := setup(t)
		patchWrite(t, dir, "src/there.ts", "keep me\n")
		_, err := patchRun(t, strings.Join([]string{
			"*** Begin Patch",
			"*** Add File: src/there.ts",
			"+replace me",
			"*** End Patch",
		}, "\n"))
		if err == nil || !strings.Contains(err.Error(), "already exists") {
			t.Fatalf("err = %v, want already exists", err)
		}
		if got := patchRead(t, dir, "src/there.ts"); got != "keep me\n" {
			t.Fatalf("there.ts = %q", got)
		}
	})

	t.Run("updates the client's buffer and leaves the saved file alone", func(t *testing.T) {
		dir := setup(t)
		patchWrite(t, dir, "src/client.ts", "disk copy\n")
		service := &patchFakeFileService{readFn: func(string) (string, error) { return "editor copy\n", nil }}
		coretools.SetWorkspaceFileService(service)
		summary, err := patchRun(t, strings.Join([]string{
			"*** Begin Patch",
			"*** Update File: src/client.ts",
			"-editor copy",
			"+patched",
			"*** End Patch",
		}, "\n"))
		if err != nil {
			t.Fatalf("run failed: %v", err)
		}
		absolute := filepath.Join(dir, "src/client.ts")
		if len(service.reads) == 0 || service.reads[0] != absolute {
			t.Fatalf("reads = %#v, want %q", service.reads, absolute)
		}
		if len(service.writes) == 0 || service.writes[0].path != absolute || service.writes[0].content != "patched\n" {
			t.Fatalf("writes = %#v", service.writes)
		}
		if got := patchRead(t, dir, "src/client.ts"); got != "disk copy\n" {
			t.Fatalf("disk copy changed: %q", got)
		}
		if !strings.Contains(summary, "updated") {
			t.Fatalf("summary = %q", summary)
		}
	})

	t.Run("refuses an Add when the client already holds the file", func(t *testing.T) {
		setup(t)
		service := &patchFakeFileService{readFn: func(string) (string, error) { return "already in the editor\n", nil }}
		coretools.SetWorkspaceFileService(service)
		_, err := patchRun(t, strings.Join([]string{
			"*** Begin Patch",
			"*** Add File: src/editor-only.ts",
			"+replacement",
			"*** End Patch",
		}, "\n"))
		if err == nil || !strings.Contains(err.Error(), "already exists") {
			t.Fatalf("err = %v, want already exists", err)
		}
		if len(service.writes) != 0 {
			t.Fatalf("writes = %#v, want none", service.writes)
		}
	})

	t.Run("does not reject a client buffer for a saved file that moved", func(t *testing.T) {
		dir := setup(t)
		patchWrite(t, dir, "src/moved.ts", "first\n")
		absolute := filepath.Join(dir, "src/moved.ts")
		coretools.MarkFileAsSeen(absolute)
		later := filepath.Join(dir, "src/moved.ts")
		info, _ := os.Stat(later)
		future := info.ModTime().Add(5_000_000_000)
		if err := os.Chtimes(absolute, future, future); err != nil {
			t.Fatal(err)
		}
		service := &patchFakeFileService{readFn: func(string) (string, error) { return "first\n", nil }}
		coretools.SetWorkspaceFileService(service)
		if _, err := patchRun(t, strings.Join([]string{
			"*** Begin Patch",
			"*** Update File: src/moved.ts",
			"-first",
			"+second",
			"*** End Patch",
		}, "\n")); err != nil {
			t.Fatalf("run failed: %v", err)
		}
		if len(service.writes) == 0 || service.writes[0].path != absolute || service.writes[0].content != "second\n" {
			t.Fatalf("writes = %#v", service.writes)
		}
	})

	t.Run("still deletes through local disk because ACP has no delete request", func(t *testing.T) {
		dir := setup(t)
		patchWrite(t, dir, "src/local-gone.ts", "remove me\n")
		service := &patchFakeFileService{readFn: func(string) (string, error) { return "remove me\n", nil }}
		coretools.SetWorkspaceFileService(service)
		if _, err := patchRun(t, strings.Join([]string{
			"*** Begin Patch",
			"*** Delete File: src/local-gone.ts",
			"*** End Patch",
		}, "\n")); err != nil {
			t.Fatalf("run failed: %v", err)
		}
		if _, err := os.Stat(filepath.Join(dir, "src/local-gone.ts")); err == nil {
			t.Fatal("local-gone.ts still exists")
		}
		if len(service.writes) != 0 {
			t.Fatalf("writes = %#v, want none", service.writes)
		}
	})

	t.Run("keeps a patch inside the workspace", func(t *testing.T) {
		dir := setup(t)
		_, err := patchRun(t, strings.Join([]string{
			"*** Begin Patch",
			"*** Add File: ../escaped-write-check.ts",
			"+x",
			"*** End Patch",
		}, "\n"))
		if err == nil || !strings.Contains(err.Error(), "workspace") {
			t.Fatalf("err = %v, want workspace error", err)
		}
		if _, statErr := os.Stat(filepath.Join(dir, "..", "escaped-write-check.ts")); statErr == nil {
			t.Fatal("escaped-write-check.ts was written")
		}
	})

	t.Run("replays a patch on the file's current contents", func(t *testing.T) {
		dir := setup(t)
		patchWrite(t, dir, "src/old.ts", "const a = 1;\n")
		target := filepath.Join(dir, "src", "old.ts")
		coretools.MarkFileAsSeen(target)
		patchWrite(t, dir, "src/old.ts", "const a = 1;\nconst injected = 2;\n")
		if _, err := patchRun(t, strings.Join([]string{
			"*** Begin Patch",
			"*** Update File: src/old.ts",
			"-const a = 1;",
			"+const a = 5;",
			"*** End Patch",
		}, "\n")); err != nil {
			t.Fatalf("run failed: %v", err)
		}
		content := patchRead(t, dir, "src/old.ts")
		if !strings.Contains(content, "const a = 5;") || !strings.Contains(content, "injected") {
			t.Fatalf("old.ts = %q", content)
		}
	})

	t.Run("appends when a hunk has only added lines", func(t *testing.T) {
		dir := setup(t)
		patchWrite(t, dir, "src/old.ts", "const a = 1;\n")
		if _, err := patchRun(t, strings.Join([]string{
			"*** Begin Patch",
			"*** Update File: src/old.ts",
			"+const added = 2;",
			"*** End Patch",
		}, "\n")); err != nil {
			t.Fatalf("run failed: %v", err)
		}
		if got := patchRead(t, dir, "src/old.ts"); !strings.Contains(got, "const added = 2;") {
			t.Fatalf("old.ts = %q", got)
		}
	})

	t.Run("puts every destination in front of the human before anything runs", func(t *testing.T) {
		dir := setup(t)
		patchWrite(t, dir, "src/old.ts", "const a = 1;\n")
		patchWrite(t, dir, "src/gone.ts", "nothing here\n")
		result, err := coretools.ApplyPatchTool.Preprocess(map[string]any{"patch": strings.Join([]string{
			"*** Begin Patch",
			"*** Add File: src/new.ts",
			"+export const value = 1;",
			"*** Update File: src/old.ts",
			"-const a = 1;",
			"+const a = 5;",
			"*** Delete File: src/gone.ts",
			"*** End Patch",
		}, "\n")})
		if err != nil {
			t.Fatalf("preprocess failed: %v", err)
		}
		want := "Will apply a patch to 3 files: add src/new.ts, update src/old.ts, delete src/gone.ts"
		if len(result.Preview) == 0 || result.Preview[0].Content != want {
			t.Fatalf("preview = %#v, want %q", result.Preview, want)
		}
		patchText, _ := result.Args["patch"].(string)
		if !strings.Contains(patchText, "*** Begin Patch") {
			t.Fatalf("args.patch = %q", patchText)
		}
	})

	t.Run("refuses at the preview rather than asking about a patch that cannot land", func(t *testing.T) {
		dir := setup(t)
		_, err := coretools.ApplyPatchTool.Preprocess(map[string]any{"patch": "not a patch"})
		if err == nil || !strings.Contains(err.Error(), "Could not read the patch") {
			t.Fatalf("err = %v, want Could not read the patch", err)
		}
		_, err = coretools.ApplyPatchTool.Preprocess(map[string]any{"patch": strings.Join([]string{
			"*** Begin Patch",
			"*** Add File: ../escaped-preview.ts",
			"+x",
			"*** End Patch",
		}, "\n")})
		if err == nil || !strings.Contains(err.Error(), "workspace") {
			t.Fatalf("err = %v, want workspace error", err)
		}
		if _, statErr := os.Stat(filepath.Join(dir, "..", "escaped-preview.ts")); statErr == nil {
			t.Fatal("escaped-preview.ts exists")
		}
	})

	t.Run("gives the index every file the patch touched", func(t *testing.T) {
		// shortcut: Go 的 scheduleFileRefresh 走 retrieval.ScheduleFileRefresh，没有可替换的
		// 导出 hook，无法像 TS 的 vi.mock 那样观察索引刷新调用；改由检索索引测试覆盖。
		t.Skip("scheduleFileRefreshHook 未导出，索引刷新观察不可达")
	})

	t.Run("refreshes nothing for a patch it refused", func(t *testing.T) {
		// 同上：无法观察 refresh hook。
		t.Skip("scheduleFileRefreshHook 未导出，索引刷新观察不可达")
	})
}

func TestPatchGrammar(t *testing.T) {
	t.Run("names the marker a patch is missing", func(t *testing.T) {
		_, err := coretools.ParseApplyPatch("Update File: src/a.ts\n+1")
		if err == nil || !strings.Contains(err.Error(), "Begin Patch") {
			t.Fatalf("err = %v, want Begin Patch", err)
		}
	})

	t.Run("reads every file section the patch names", func(t *testing.T) {
		files, err := coretools.ParseApplyPatch(strings.Join([]string{
			"*** Begin Patch",
			"*** Add File: a.ts",
			"+x",
			"*** Delete File: b.ts",
			"*** End Patch",
		}, "\n"))
		if err != nil {
			t.Fatalf("parse failed: %v", err)
		}
		got := make([]string, len(files))
		for i, file := range files {
			got[i] = file.Kind + ":" + file.Path
		}
		if len(got) != 2 || got[0] != "add:a.ts" || got[1] != "delete:b.ts" {
			t.Fatalf("files = %#v", got)
		}
	})
}
