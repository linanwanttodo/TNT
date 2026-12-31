// 文件用途：core/ssh/remoteIde.ts 的单元测试：远端读写/stat/列目录/glob/搜索、
// 路径引用、原子写入与权限、越界拒绝，以及远端工作区文件服务的路径映射。
// 来源：core/ssh/remoteIde.vitest.ts
package ssh

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

const testMaxRead = 64

func testFileURL(localPath string) string {
	abs, err := filepath.Abs(localPath)
	if err != nil {
		abs = localPath
	}
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}).String()
}

type remoteIdeFixture struct {
	ide        *SshIde
	remoteRoot string
	fake       *fakeSshRuntime
	master     *SshMaster
}

func setupRemoteIde(t *testing.T) *remoteIdeFixture {
	t.Helper()
	fake := installFakeSsh(t)
	remoteRoot := t.TempDir()
	master, err := NewSshMaster(SshMasterOptions{Destination: "testhost", SSHBinary: fake.Bin})
	if err != nil {
		t.Fatalf("NewSshMaster: %v", err)
	}
	ide := NewSshIde(SshIdeOptions{Master: master, RemoteRoot: remoteRoot, MaxReadBytes: testMaxRead})
	t.Cleanup(func() {
		_ = master.Exit()
		fake.Cleanup()
	})
	return &remoteIdeFixture{ide: ide, remoteRoot: remoteRoot, fake: fake, master: master}
}

func TestSshIdeReadsWritesStatsAndLists(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SshIde tests skipped on win32")
	}
	fixture := setupRemoteIde(t)
	ide, remoteRoot := fixture.ide, fixture.remoteRoot
	file := filepath.Join(remoteRoot, "nested", "a.txt")
	if err := ide.WritePath(file, "hello\nworld"); err != nil {
		t.Fatalf("writePath: %v", err)
	}
	got, err := ide.ReadPath(file)
	if err != nil || got != "hello\nworld" {
		t.Fatalf("readPath = %q, %v", got, err)
	}
	if exists, err := ide.ExistsPath(file); err != nil || !exists {
		t.Fatalf("existsPath = %v, %v", exists, err)
	}
	if exists, err := ide.ExistsPath(filepath.Join(remoteRoot, "missing.txt")); err != nil || exists {
		t.Fatalf("existsPath missing = %v, %v", exists, err)
	}
	uri := testFileURL(file)
	if content, err := ide.ReadFile(context.Background(), uri); err != nil || content != "hello\nworld" {
		t.Fatalf("readFile = %q, %v", content, err)
	}
	stats, err := ide.GetFileStats(context.Background(), []string{uri})
	if err != nil {
		t.Fatalf("getFileStats: %v", err)
	}
	if stats[uri].Size != 11 {
		t.Fatalf("size = %d", stats[uri].Size)
	}
	if stats[uri].LastModified <= 0 {
		t.Fatalf("lastModified = %d", stats[uri].LastModified)
	}
	bURI := testFileURL(filepath.Join(remoteRoot, "nested", "b.txt"))
	if err := ide.WriteFile(context.Background(), bURI, "second"); err != nil {
		t.Fatalf("writeFile: %v", err)
	}
	entries, err := ide.ListDir(context.Background(), testFileURL(filepath.Join(remoteRoot, "nested")))
	if err != nil {
		t.Fatalf("listDir: %v", err)
	}
	names := []string{}
	for _, entry := range entries {
		names = append(names, entry[0].(string))
	}
	sort.Strings(names)
	if strings.Join(names, ",") != "a.txt,b.txt" {
		t.Fatalf("entries = %v", names)
	}
	if entries[0][1].(core.FileType) != core.FileTypeFile {
		t.Fatalf("entry[0] type = %v", entries[0][1])
	}
}

func TestSshIdeQuotesPathsWithSpacesAndQuotes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SshIde tests skipped on win32")
	}
	fixture := setupRemoteIde(t)
	file := filepath.Join(fixture.remoteRoot, "dir with space", "it's.txt")
	if err := fixture.ide.WritePath(file, "quoted"); err != nil {
		t.Fatalf("writePath: %v", err)
	}
	if got, err := fixture.ide.ReadPath(file); err != nil || got != "quoted" {
		t.Fatalf("readPath = %q, %v", got, err)
	}
}

func TestSshIdeReplacesAtomicallyAndKeepsPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SshIde tests skipped on win32")
	}
	fixture := setupRemoteIde(t)
	file := filepath.Join(fixture.remoteRoot, "script.sh")
	if err := os.WriteFile(file, []byte("old"), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := os.Chmod(file, 0o755); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	if err := fixture.ide.WritePath(file, "new"); err != nil {
		t.Fatalf("writePath: %v", err)
	}
	if content := readFileOrEmpty(file); content != "new" {
		t.Fatalf("content = %q", content)
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Fatalf("mode = %o", info.Mode().Perm())
	}
	entries, err := os.ReadDir(fixture.remoteRoot)
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "script.sh" {
		t.Fatalf("unexpected entries: %v", entries)
	}
}

func TestSshIdeRejectsOversizedReadsAndCleansUpFailedWrites(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SshIde tests skipped on win32")
	}
	fixture := setupRemoteIde(t)
	remoteRoot := fixture.remoteRoot
	big := filepath.Join(remoteRoot, "big.txt")
	if err := os.WriteFile(big, []byte(strings.Repeat("x", testMaxRead+1)), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := fixture.ide.ReadPath(big); err == nil || !strings.Contains(strings.ToLower(err.Error()), "too large") {
		t.Fatalf("expected too large error, got %v", err)
	}
	if _, err := fixture.ide.ReadPath(filepath.Join(remoteRoot, "nope.txt")); err == nil || !strings.Contains(strings.ToLower(err.Error()), "does not exist") {
		t.Fatalf("expected missing error, got %v", err)
	}
	directory := filepath.Join(remoteRoot, "target-dir")
	if err := os.Mkdir(directory, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := fixture.ide.WritePath(directory, "data"); err == nil || !strings.Contains(strings.ToLower(err.Error()), "could not write") {
		t.Fatalf("expected write error, got %v", err)
	}
	entries, err := os.ReadDir(remoteRoot)
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	names := []string{}
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	if strings.Join(names, ",") != "big.txt,target-dir" {
		t.Fatalf("unexpected entries: %v", names)
	}
}

func TestSshIdeGivesNewRemoteFilesNormalPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SshIde tests skipped on win32")
	}
	fixture := setupRemoteIde(t)
	file := filepath.Join(fixture.remoteRoot, "fresh.txt")
	if err := fixture.ide.WritePath(file, "content"); err != nil {
		t.Fatalf("writePath: %v", err)
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("mode = %o", info.Mode().Perm())
	}
}

func TestSshIdeRefusesPathsOutsideWorkspaceRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SshIde tests skipped on win32")
	}
	fixture := setupRemoteIde(t)
	if _, err := fixture.ide.ReadPath("/etc/passwd"); err == nil || !strings.Contains(strings.ToLower(err.Error()), "outside the ssh workspace root") {
		t.Fatalf("expected outside-root error, got %v", err)
	}
	escape := filepath.Join(fixture.remoteRoot, "..", "escape.txt")
	if err := fixture.ide.WritePath(escape, "x"); err == nil || !strings.Contains(strings.ToLower(err.Error()), "outside the ssh workspace root") {
		t.Fatalf("expected outside-root error, got %v", err)
	}
	if _, err := fixture.ide.GlobFiles("*.ts", GlobOptions{BaseDir: "/"}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "outside the ssh workspace root") {
		t.Fatalf("expected outside-root error, got %v", err)
	}
}

func TestSshIdeGlobsFilesAndSearchesContents(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SshIde tests skipped on win32")
	}
	fixture := setupRemoteIde(t)
	remoteRoot := fixture.remoteRoot
	if err := os.MkdirAll(filepath.Join(remoteRoot, "src"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(remoteRoot, "src", "a.ts"), []byte("const needle = 1\n"), 0o644); err != nil {
		t.Fatalf("seed a.ts: %v", err)
	}
	if err := os.WriteFile(filepath.Join(remoteRoot, "src", "b.js"), []byte("// needle here\n"), 0o644); err != nil {
		t.Fatalf("seed b.js: %v", err)
	}
	if err := os.WriteFile(filepath.Join(remoteRoot, "README.md"), []byte("readme\n"), 0o644); err != nil {
		t.Fatalf("seed README: %v", err)
	}

	tsFiles, err := fixture.ide.GlobFiles("**/*.ts", GlobOptions{})
	if err != nil {
		t.Fatalf("globFiles: %v", err)
	}
	want := filepath.Join(remoteRoot, "src", "a.ts")
	if len(tsFiles) != 1 || tsFiles[0] != want {
		t.Fatalf("globFiles = %v, want [%s]", tsFiles, want)
	}
	scoped, err := fixture.ide.GlobFiles("*.ts", GlobOptions{BaseDir: filepath.Join(remoteRoot, "src")})
	if err != nil {
		t.Fatalf("globFiles scoped: %v", err)
	}
	if len(scoped) != 1 || scoped[0] != want {
		t.Fatalf("scoped = %v", scoped)
	}
	nested, err := fixture.ide.GlobFiles("*.ts", GlobOptions{})
	if err != nil {
		t.Fatalf("globFiles nested: %v", err)
	}
	if len(nested) != 1 || nested[0] != want {
		t.Fatalf("nested = %v", nested)
	}

	allMatches, err := fixture.ide.SearchText("needle", SearchOptions{})
	if err != nil {
		t.Fatalf("searchText: %v", err)
	}
	if !strings.Contains(allMatches, "a.ts:1:const needle = 1") {
		t.Errorf("missing a.ts match: %s", allMatches)
	}
	if !strings.Contains(allMatches, "b.js:1:// needle here") {
		t.Errorf("missing b.js match: %s", allMatches)
	}
	tsMatches, err := fixture.ide.SearchText("needle", SearchOptions{FilePattern: "*.ts"})
	if err != nil {
		t.Fatalf("searchText scoped: %v", err)
	}
	if !strings.Contains(tsMatches, "a.ts") || strings.Contains(tsMatches, "b.js") {
		t.Errorf("unexpected scoped matches: %s", tsMatches)
	}
}

func TestSshWorkspaceFileServiceMapsLocalPathsOntoRemoteRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SshIde tests skipped on win32")
	}
	fixture := setupRemoteIde(t)
	localRoot := t.TempDir()
	service := NewSshWorkspaceFileService(fixture.ide, localRoot, fixture.remoteRoot)
	localPath := filepath.Join(localRoot, "pkg", "x.txt")
	if err := service.WriteTextFile(localPath, "mapped"); err != nil {
		t.Fatalf("writeTextFile: %v", err)
	}
	if content := readFileOrEmpty(filepath.Join(fixture.remoteRoot, "pkg", "x.txt")); content != "mapped" {
		t.Fatalf("remote content = %q", content)
	}
	if content, err := service.ReadTextFile(localPath); err != nil || content != "mapped" {
		t.Fatalf("readTextFile = %q, %v", content, err)
	}
	remotePath := filepath.Join(fixture.remoteRoot, "pkg", "x.txt")
	if content, err := service.ReadTextFile(remotePath); err != nil || content != "mapped" {
		t.Fatalf("readTextFile remote = %q, %v", content, err)
	}
	if _, err := service.ToRemotePath("/etc/passwd"); err == nil || !strings.Contains(strings.ToLower(err.Error()), "outside the ssh workspace root") {
		t.Fatalf("expected outside-root error, got %v", err)
	}
}
