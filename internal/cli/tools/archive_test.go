// Archive 工具测试：zip/tar.gz 列表与提取、二进制落临时目录、路径穿越拦截与格式拒绝。
//
// 来源：extensions/cli/src/tools/archive.test.ts
package tools

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	coretools "github.com/linanwanttodo/TNT/internal/core/tools"
)

func archiveWriteZip(t *testing.T, dir, name string, files map[string][]byte) string {
	t.Helper()
	target := filepath.Join(dir, name)
	file, err := os.Create(target)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	for entry, content := range files {
		var part interface{ Write([]byte) (int, error) }
		var err error
		if strings.HasSuffix(entry, "/") {
			hdr := &zip.FileHeader{Name: entry}
			hdr.SetMode(os.ModeDir | 0o755)
			part, err = writer.CreateHeader(hdr)
		} else {
			part, err = writer.Create(entry)
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return target
}

func archiveWriteTarGz(t *testing.T, dir, name string, files map[string][]byte) string {
	t.Helper()
	var buffer bytes.Buffer
	gz := gzip.NewWriter(&buffer)
	tw := tar.NewWriter(gz)
	for entry, content := range files {
		if err := tw.WriteHeader(&tar.Header{Name: entry, Mode: 0o644, Size: int64(len(content)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, name)
	if err := os.WriteFile(target, buffer.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return target
}

func archiveRun(t *testing.T, args map[string]any) string {
	t.Helper()
	result, err := coretools.ArchiveTool.Run(args, &coretools.ToolRunContext{})
	if err != nil {
		t.Fatalf("archive failed: %v", err)
	}
	return coretools.ToolResultContent(result)
}

func TestArchiveTool(t *testing.T) {
	t.Run("lists zip entries with sizes", func(t *testing.T) {
		dir := t.TempDir()
		file := archiveWriteZip(t, dir, "sample.zip", map[string][]byte{
			"src/":          nil,
			"src/hello.txt": []byte("hello world"),
			"data.bin":      {1, 2, 3, 4},
		})
		output := archiveRun(t, map[string]any{"filepath": file, "action": "list"})
		for _, want := range []string{"zip, 3 total", "src/hello.txt (11 B", "data.bin (4 B"} {
			if !strings.Contains(output, want) {
				t.Fatalf("output = %q, want %q", output, want)
			}
		}
	})

	t.Run("extracts a text entry inline", func(t *testing.T) {
		dir := t.TempDir()
		file := archiveWriteZip(t, dir, "sample.zip", map[string][]byte{
			"docs/readme.md": []byte("# Title\nbody text\n"),
		})
		output := archiveRun(t, map[string]any{"filepath": file, "action": "extract", "entry": "docs/readme.md"})
		for _, want := range []string{"# Title", "body text"} {
			if !strings.Contains(output, want) {
				t.Fatalf("output = %q, want %q", output, want)
			}
		}
	})

	t.Run("writes a binary entry to a temp directory outside the workspace", func(t *testing.T) {
		dir := t.TempDir()
		content := []byte{0x89, 0x50, 0x4e, 0x47, 0, 1, 2, 3}
		file := archiveWriteZip(t, dir, "sample.zip", map[string][]byte{"img/pixel.png": content})
		output := archiveRun(t, map[string]any{"filepath": file, "action": "extract", "entry": "img/pixel.png"})
		match := regexp.MustCompile(` to (.+?)\. The workspace was not modified`).FindStringSubmatch(output)
		if match == nil {
			t.Fatalf("output = %q, no saved path", output)
		}
		saved := match[1]
		t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(saved)) })
		if !strings.HasPrefix(saved, os.TempDir()) {
			t.Fatalf("saved = %q, want under temp dir %q", saved, os.TempDir())
		}
		raw, err := os.ReadFile(saved)
		if err != nil {
			t.Fatalf("read saved: %v", err)
		}
		if !bytes.Equal(raw, content) {
			t.Fatalf("saved content = %v, want %v", raw, content)
		}
	})

	t.Run("keeps a traversal entry name inside the temp directory", func(t *testing.T) {
		dir := t.TempDir()
		file := archiveWriteZip(t, dir, "evil.zip", map[string][]byte{"../../escape.txt": {0, 1, 2, 3}})
		output := archiveRun(t, map[string]any{"filepath": file, "action": "extract", "entry": "../../escape.txt"})
		match := regexp.MustCompile(` to (.+?)\. The workspace was not modified`).FindStringSubmatch(output)
		if match == nil {
			t.Fatalf("output = %q, no saved path", output)
		}
		saved := match[1]
		t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(saved)) })
		if filepath.Base(saved) != "escape.txt" {
			t.Fatalf("saved basename = %q, want escape.txt", filepath.Base(saved))
		}
		if !strings.HasPrefix(saved, os.TempDir()) {
			t.Fatalf("saved = %q, want under temp dir", saved)
		}
		if _, err := os.Stat(filepath.Join(dir, "escape.txt")); err == nil {
			t.Fatal("escape.txt was written inside the archive directory")
		}
	})

	t.Run("lists and extracts from a tar.gz archive", func(t *testing.T) {
		dir := t.TempDir()
		file := archiveWriteTarGz(t, dir, "bundle.tar.gz", map[string][]byte{
			"src/app.ts":   []byte("export const app = 1;\n"),
			"bin/tool.bin": {0, 1, 2, 3},
		})
		list := archiveRun(t, map[string]any{"filepath": file})
		for _, want := range []string{"tar.gz, 2 total", "src/app.ts"} {
			if !strings.Contains(list, want) {
				t.Fatalf("list = %q, want %q", list, want)
			}
		}
		text := archiveRun(t, map[string]any{"filepath": file, "action": "extract", "entry": "src/app.ts"})
		if !strings.Contains(text, "export const app = 1;") {
			t.Fatalf("text = %q", text)
		}
	})

	t.Run("names the missing entry and points at the listing", func(t *testing.T) {
		dir := t.TempDir()
		file := archiveWriteZip(t, dir, "sample.zip", map[string][]byte{"a.txt": []byte("a")})
		output := archiveRun(t, map[string]any{"filepath": file, "action": "extract", "entry": "missing.txt"})
		for _, want := range []string{"not in the archive", `action="list"`} {
			if !strings.Contains(output, want) {
				t.Fatalf("output = %q, want %q", output, want)
			}
		}
	})

	t.Run("refuses unsupported formats instead of guessing", func(t *testing.T) {
		dir := t.TempDir()
		file := filepath.Join(dir, "notes.txt")
		if err := os.WriteFile(file, []byte("plain text"), 0o644); err != nil {
			t.Fatal(err)
		}
		output := archiveRun(t, map[string]any{"filepath": file})
		if !strings.Contains(output, "unsupported archive format") {
			t.Fatalf("output = %q", output)
		}
	})

	t.Run("asks for an entry path when extracting nothing", func(t *testing.T) {
		dir := t.TempDir()
		file := archiveWriteZip(t, dir, "sample.zip", map[string][]byte{"a.txt": []byte("a")})
		output := archiveRun(t, map[string]any{"filepath": file, "action": "extract"})
		if !strings.Contains(output, "needs an entry path") {
			t.Fatalf("output = %q", output)
		}
	})
}
