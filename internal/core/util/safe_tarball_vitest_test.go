// 安全解包 tarball 测试。
//
// 来源：core/util/safeTarball.vitest.ts
package util

import (
	"archive/tar"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type tarEntry struct {
	name     string
	typeflag byte
	content  string
	linkname string
}

func writeTarArchive(t *testing.T, file string, entries []tarEntry) {
	t.Helper()
	f, err := os.Create(file)
	if err != nil {
		t.Fatalf("create tar: %v", err)
	}
	defer f.Close()
	w := tar.NewWriter(f)
	for _, entry := range entries {
		hdr := &tar.Header{
			Name:     entry.name,
			Mode:     0o644,
			Typeflag: entry.typeflag,
			Linkname: entry.linkname,
		}
		if entry.typeflag == tar.TypeDir {
			hdr.Mode = 0o755
		}
		if entry.typeflag == tar.TypeReg {
			hdr.Size = int64(len(entry.content))
		}
		if err := w.WriteHeader(hdr); err != nil {
			t.Fatalf("write header %s: %v", entry.name, err)
		}
		if entry.typeflag == tar.TypeReg && entry.content != "" {
			if _, err := w.Write([]byte(entry.content)); err != nil {
				t.Fatalf("write content %s: %v", entry.name, err)
			}
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close tar: %v", err)
	}
}

func packageFileArchive(t *testing.T, content string) string {
	t.Helper()
	root := t.TempDir()
	file := filepath.Join(root, "archive.tar")
	writeTarArchive(t, file, []tarEntry{
		{name: "package/", typeflag: tar.TypeDir},
		{name: "package/file.txt", typeflag: tar.TypeReg, content: content},
	})
	return file
}

func TestSafeExtractTarballExtractsOrdinaryPackageFiles(t *testing.T) {
	target := filepath.Join(t.TempDir(), "target")
	if err := SafeExtractTarball(packageFileArchive(t, "content"), target, ExtractionLimits{}); err != nil {
		t.Fatalf("SafeExtractTarball error: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(target, "package", "file.txt"))
	if err != nil {
		t.Fatalf("read extracted: %v", err)
	}
	if string(data) != "content" {
		t.Errorf("extracted content = %q", string(data))
	}
}

func TestSafeExtractTarballRejectsSymbolicLinks(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "archive.tar")
	writeTarArchive(t, file, []tarEntry{
		{name: "package/", typeflag: tar.TypeDir},
		{name: "package/first.txt", typeflag: tar.TypeReg, content: "content"},
		{name: "package/link", typeflag: tar.TypeSymlink, linkname: "../../outside"},
	})
	target := filepath.Join(root, "target")
	err := SafeExtractTarball(file, target, ExtractionLimits{})
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "entry type") && !strings.Contains(strings.ToLower(err.Error()), "link") {
		t.Fatalf("error = %v, want entry type/link", err)
	}
	if _, statErr := os.Stat(target); statErr == nil {
		t.Error("target should not exist after rejected preflight")
	}
}

func TestSafeExtractTarballRejectsHardLinks(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "archive.tar")
	writeTarArchive(t, file, []tarEntry{
		{name: "package/", typeflag: tar.TypeDir},
		{name: "package/first.txt", typeflag: tar.TypeReg, content: "content"},
		{name: "package/second.txt", typeflag: tar.TypeLink, linkname: "package/first.txt"},
	})
	err := SafeExtractTarball(file, filepath.Join(root, "target"), ExtractionLimits{})
	if err == nil || (!strings.Contains(strings.ToLower(err.Error()), "entry type") && !strings.Contains(strings.ToLower(err.Error()), "link")) {
		t.Fatalf("error = %v, want entry type/link", err)
	}
}

func TestSafeExtractTarballRejectsPathsOutsidePackage(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "archive.tar")
	writeTarArchive(t, file, []tarEntry{
		{name: "outside.txt", typeflag: tar.TypeReg, content: "content"},
	})
	err := SafeExtractTarball(file, filepath.Join(root, "target"), ExtractionLimits{})
	if err == nil || !strings.Contains(err.Error(), "outside the package") {
		t.Fatalf("error = %v, want outside the package", err)
	}
}

func TestSafeExtractTarballBoundsUncompressedBytes(t *testing.T) {
	root := t.TempDir()
	file := packageFileArchive(t, "1234567890")
	target := filepath.Join(root, "target")
	err := SafeExtractTarball(file, target, ExtractionLimits{MaxBytes: 5})
	if err == nil || !strings.Contains(err.Error(), "size limit") {
		t.Fatalf("error = %v, want size limit", err)
	}
	if _, statErr := os.Stat(target); statErr == nil {
		t.Error("target should not exist after rejected preflight")
	}
}

func TestSafeExtractTarballBoundsEntryCount(t *testing.T) {
	root := t.TempDir()
	file := packageFileArchive(t, "content")
	err := SafeExtractTarball(file, filepath.Join(root, "target"), ExtractionLimits{MaxEntries: 1})
	if err == nil || !strings.Contains(err.Error(), "entry limit") {
		t.Fatalf("error = %v, want entry limit", err)
	}
}

func TestSafeExtractTarballRefusesDestinationSymlink(t *testing.T) {
	root := t.TempDir()
	file := packageFileArchive(t, "new")
	outside := filepath.Join(root, "outside")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatalf("mkdir outside: %v", err)
	}
	target := filepath.Join(root, "target")
	if err := os.Symlink(outside, target); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	err := SafeExtractTarball(file, target, ExtractionLimits{})
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "symbolic link") {
		t.Fatalf("error = %v, want symbolic link", err)
	}
	entries, readErr := os.ReadDir(outside)
	if readErr != nil {
		t.Fatalf("readdir outside: %v", readErr)
	}
	if len(entries) != 0 {
		t.Errorf("outside dir not empty: %v", entries)
	}
}

var _ = fmt.Sprintf
