// WalkDir / WalkDirAsync / WalkDirs 与忽略规则测试。
// 来源：core/indexing/walkDir.vitest.ts
package indexing

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	coretest "github.com/linanwanttodo/TNT/internal/core/test"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func setupWalkTest(t *testing.T) (*util.FileSystemIde, func()) {
	t.Helper()
	if err := coretest.SetUpTestDir(); err != nil {
		t.Fatal(err)
	}
	ide := util.NewFileSystemIde(coretest.TestDirURI, "vscode")
	cleanup := func() {
		coretest.TearDownTestDir()
		WalkDirCacheInstance.Invalidate()
	}
	t.Cleanup(cleanup)
	return ide, cleanup
}

func TestWalkDirSimpleStructure(t *testing.T) {
	ctx := context.Background()
	ide, _ := setupWalkTest(t)
	if err := coretest.AddToTestDir(
		coretest.Entry("src/"),
		coretest.FileEntry("src/file1.ts", "content1"),
		coretest.FileEntry("src/file2.ts", "content2"),
		coretest.Entry("src/nested/"),
		coretest.FileEntry("src/nested/file3.ts", "content3"),
	); err != nil {
		t.Fatal(err)
	}
	files, err := WalkDir(ctx, coretest.TestDirURI, ide, nil)
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	if len(files) != 3 || !strings.Contains(files[0], "src/file1.ts") ||
		!strings.Contains(files[1], "src/file2.ts") || !strings.Contains(files[2], "src/nested/file3.ts") {
		t.Errorf("files = %v", files)
	}
}

func TestWalkDirRespectsGitignore(t *testing.T) {
	ctx := context.Background()
	ide, _ := setupWalkTest(t)
	if err := coretest.AddToTestDir(
		coretest.FileEntry("src/file1.ts", "content1"),
		coretest.FileEntry("src/file2.ts", "content2"),
		coretest.Entry("node_modules/"),
		coretest.FileEntry("node_modules/pkg/file.js", "ignored"),
		coretest.FileEntry(".gitignore", "node_modules/"),
	); err != nil {
		t.Fatal(err)
	}
	files, err := WalkDir(ctx, coretest.TestDirURI, ide, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if strings.Contains(file, "node_modules/pkg/file.js") {
			t.Errorf("node_modules file should be ignored: %v", files)
		}
	}
	sort.Strings(files)
	if len(files) != 2 || !strings.Contains(files[0], "src/file1.ts") || !strings.Contains(files[1], "src/file2.ts") {
		t.Errorf("files = %v", files)
	}
}

func TestWalkDirIncludeDirs(t *testing.T) {
	ctx := context.Background()
	ide, _ := setupWalkTest(t)
	if err := coretest.AddToTestDir(
		coretest.Entry("src/"),
		coretest.FileEntry("src/file1.ts", "content1"),
		coretest.Entry("src/nested/"),
		coretest.FileEntry("src/nested/file2.ts", "content2"),
	); err != nil {
		t.Fatal(err)
	}
	dirs, err := WalkDir(ctx, coretest.TestDirURI, ide, &WalkerOptions{Include: "dirs"})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(dirs)
	if len(dirs) != 2 || !strings.Contains(dirs[0], "src") || !strings.Contains(dirs[1], "src/nested") {
		t.Errorf("dirs = %v", dirs)
	}
	for _, dir := range dirs {
		if strings.HasSuffix(dir, "/") {
			t.Errorf("dirs should not have trailing slash: %q", dir)
		}
	}
}

func TestWalkDirAsyncYieldsFiles(t *testing.T) {
	ctx := context.Background()
	ide, _ := setupWalkTest(t)
	if err := coretest.AddToTestDir(
		coretest.Entry("src/"),
		coretest.FileEntry("src/file1.ts", "content1"),
		coretest.FileEntry("src/file2.ts", "content2"),
	); err != nil {
		t.Fatal(err)
	}
	files := []string{}
	for file := range WalkDirAsync(ctx, coretest.TestDirURI, ide, nil) {
		files = append(files, file)
	}
	sort.Strings(files)
	if len(files) != 2 || !strings.Contains(files[0], "src/file1.ts") || !strings.Contains(files[1], "src/file2.ts") {
		t.Errorf("files = %v", files)
	}
}

func TestWalkDirRelativePaths(t *testing.T) {
	ctx := context.Background()
	ide, _ := setupWalkTest(t)
	if err := coretest.AddToTestDir(
		coretest.Entry("src/"),
		coretest.FileEntry("src/file1.ts", "content1"),
		coretest.FileEntry("src/file2.ts", "content2"),
	); err != nil {
		t.Fatal(err)
	}
	files := []string{}
	for file := range WalkDirAsync(ctx, coretest.TestDirURI, ide, &WalkerOptions{ReturnRelativeUrisPaths: true}) {
		files = append(files, file)
	}
	sort.Strings(files)
	if len(files) != 2 || files[0] != "src/file1.ts" || files[1] != "src/file2.ts" {
		t.Errorf("files = %v", files)
	}
}

func TestWalkDirsMultipleWorkspaces(t *testing.T) {
	ctx := context.Background()
	ide, _ := setupWalkTest(t)
	if err := coretest.AddToTestDir(
		coretest.Entry("workspace1/src/"),
		coretest.FileEntry("workspace1/src/file1.ts", "content1"),
		coretest.Entry("workspace2/src/"),
		coretest.FileEntry("workspace2/src/file2.ts", "content2"),
	); err != nil {
		t.Fatal(err)
	}
	files, err := WalkDirs(ctx, ide, nil, coretest.TestDirURI+"/workspace1", coretest.TestDirURI+"/workspace2")
	if err != nil {
		t.Fatal(err)
	}
	hasFile1, hasFile2 := false, false
	for _, file := range files {
		if strings.Contains(file, "file1.ts") {
			hasFile1 = true
		}
		if strings.Contains(file, "file2.ts") {
			hasFile2 = true
		}
	}
	if !hasFile1 || !hasFile2 {
		t.Errorf("files = %v", files)
	}
}

func TestWalkDirsEmptyDirectory(t *testing.T) {
	ctx := context.Background()
	ide, _ := setupWalkTest(t)
	if err := coretest.AddToTestDir(coretest.Entry("empty/")); err != nil {
		t.Fatal(err)
	}
	files, err := WalkDirs(ctx, ide, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 0 {
		t.Errorf("files = %v, want empty", files)
	}
}

func TestWalkDirsSkipsSymlinks(t *testing.T) {
	ctx := context.Background()
	ide, _ := setupWalkTest(t)
	filePath := filepath.Join(coretest.TestDirPath, "real.ts")
	if err := coretest.AddToTestDir(coretest.FileEntry("real.ts", "content")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filePath, filepath.Join(coretest.TestDirPath, "symlink.ts")); err != nil {
		t.Fatal(err)
	}
	files, err := WalkDirs(ctx, ide, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if strings.Contains(file, "symlink.ts") {
			t.Errorf("symlink should be skipped: %v", files)
		}
	}
}

func relativeFiles(t *testing.T, entries ...coretest.TestDirEntry) []string {
	t.Helper()
	ctx := context.Background()
	ide, _ := setupWalkTest(t)
	if err := coretest.AddToTestDir(entries...); err != nil {
		t.Fatal(err)
	}
	files, err := WalkDir(ctx, coretest.TestDirURI, ide, &WalkerOptions{ReturnRelativeUrisPaths: true})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func containsFile(files []string, target string) bool {
	for _, file := range files {
		if file == target {
			return true
		}
	}
	return false
}

func TestWalkDirIgnorePatternsNegation(t *testing.T) {
	files := relativeFiles(t,
		coretest.FileEntry(".gitignore", "**/*\n!*.py"),
		coretest.FileEntry("a.txt", "content"),
		coretest.FileEntry("b.py", "content"),
		coretest.FileEntry("c.ts", "content"),
	)
	if !containsFile(files, "b.py") {
		t.Errorf("b.py should remain: %v", files)
	}
	if containsFile(files, "a.txt") || containsFile(files, "c.ts") {
		t.Errorf("unexpected files: %v", files)
	}
}

func TestWalkDirIgnorePatternsLeadingSlash(t *testing.T) {
	files := relativeFiles(t,
		coretest.FileEntry(".gitignore", "/no.txt"),
		coretest.FileEntry("no.txt", "content"),
		coretest.Entry("sub/"),
		coretest.FileEntry("sub/no.txt", "content"),
		coretest.FileEntry("a.txt", "content"),
	)
	if containsFile(files, "no.txt") {
		t.Errorf("root no.txt should be ignored: %v", files)
	}
	if !containsFile(files, "sub/no.txt") || !containsFile(files, "a.txt") {
		t.Errorf("files = %v", files)
	}
}

func TestWalkDirIgnorePatternsNestedGitignore(t *testing.T) {
	files := relativeFiles(t,
		coretest.FileEntry(".gitignore", "*.txt"),
		coretest.FileEntry("a.py", "content"),
		coretest.FileEntry("b.txt", "content"),
		coretest.Entry("c/"),
		coretest.FileEntry("c/.gitignore", "*.py"),
		coretest.FileEntry("c/d.txt", "content"),
		coretest.FileEntry("c/e.py", "content"),
	)
	if !containsFile(files, "a.py") {
		t.Errorf("a.py missing: %v", files)
	}
	for _, ignored := range []string{"b.txt", "c/d.txt", "c/e.py"} {
		if containsFile(files, ignored) {
			t.Errorf("%s should be ignored: %v", ignored, files)
		}
	}
}

func TestWalkDirIgnorePatternsGitignoreAndTntignore(t *testing.T) {
	files := relativeFiles(t,
		coretest.FileEntry(".gitignore", "*.py"),
		coretest.FileEntry(".tntignore", "*.ts"),
		coretest.FileEntry("a.txt", "content"),
		coretest.FileEntry("b.py", "content"),
		coretest.FileEntry("c.ts", "content"),
		coretest.FileEntry("d.js", "content"),
	)
	if !containsFile(files, "a.txt") || !containsFile(files, "d.js") {
		t.Errorf("files = %v", files)
	}
	if containsFile(files, "b.py") || containsFile(files, "c.ts") {
		t.Errorf("ignored files remain: %v", files)
	}
}

func TestWalkDirIgnorePatternsComplexWildcards(t *testing.T) {
	files := relativeFiles(t,
		coretest.FileEntry(".gitignore", "*.what\n!important.what\ntemp/\n/root_only.txt"),
		coretest.FileEntry("a.what", "content"),
		coretest.FileEntry("important.what", "content"),
		coretest.FileEntry("root_only.txt", "content"),
		coretest.Entry("subdir/"),
		coretest.FileEntry("subdir/root_only.txt", "content"),
		coretest.FileEntry("subdir/b.what", "content"),
		coretest.Entry("temp/"),
		coretest.FileEntry("temp/c.txt", "content"),
	)
	if !containsFile(files, "important.what") || !containsFile(files, "subdir/root_only.txt") {
		t.Errorf("files = %v", files)
	}
	for _, ignored := range []string{"a.what", "root_only.txt", "subdir/b.what", "temp/c.txt"} {
		if containsFile(files, ignored) {
			t.Errorf("%s should be ignored: %v", ignored, files)
		}
	}
}

func TestWalkDirSkipsSystemDirsByDefault(t *testing.T) {
	files := relativeFiles(t,
		coretest.FileEntry("normal/file.txt", "content"),
		coretest.FileEntry(".git/config", "content"),
		coretest.FileEntry("node_modules/package/index.js", "content"),
		coretest.FileEntry("dist/bundle.js", "content"),
		coretest.FileEntry("coverage/lcov.env", "content"),
		coretest.FileEntry("nested/node_modules/package/index.js", "content"),
		coretest.FileEntry("nested/dist/bundle.js", "content"),
		coretest.FileEntry("nested/coverage/lcov.env", "content"),
	)
	if !containsFile(files, "normal/file.txt") {
		t.Errorf("normal file missing: %v", files)
	}
	for _, ignored := range []string{
		".git/config", "node_modules/package/index.js", "coverage/lcov.env",
		"nested/node_modules/package/index.js", "nested/dist/bundle.js", "nested/coverage/lcov.env",
	} {
		if containsFile(files, ignored) {
			t.Errorf("%s should be ignored: %v", ignored, files)
		}
	}
}

func TestWalkDirDirectorySpecificIgnorePatterns(t *testing.T) {
	files := relativeFiles(t,
		coretest.FileEntry(".gitignore", "/abc"),
		coretest.FileEntry("abc", "content"),
		coretest.Entry("xyz/"),
		coretest.FileEntry("xyz/.gitignore", "xyz"),
		coretest.FileEntry("xyz/abc", "content"),
		coretest.FileEntry("xyz/xyz", "content"),
		coretest.FileEntry("xyz/normal.txt", "content"),
	)
	if containsFile(files, "abc") {
		t.Errorf("abc should be ignored: %v", files)
	}
	if !containsFile(files, "xyz/abc") || !containsFile(files, "xyz/normal.txt") {
		t.Errorf("files = %v", files)
	}
	if containsFile(files, "xyz/xyz") {
		t.Errorf("xyz/xyz should be ignored: %v", files)
	}
}
