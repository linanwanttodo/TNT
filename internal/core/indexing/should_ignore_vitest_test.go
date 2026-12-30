// ShouldIgnore 测试：.gitignore/.tntignore/默认规则与嵌套目录。
// 来源：core/indexing/shouldIgnore.vitest.ts
package indexing

import (
	"context"
	"testing"

	coretest "github.com/linanwanttodo/TNT/internal/core/test"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func TestShouldIgnore(t *testing.T) {
	cases := []struct {
		name     string
		entries  []coretest.TestDirEntry
		target   string
		wantTrue bool
	}{
		{
			name:     "ignored by .gitignore",
			entries:  []coretest.TestDirEntry{coretest.FileEntry("ignored-file.txt", "content"), coretest.FileEntry(".gitignore", "ignored-file.txt")},
			target:   "/ignored-file.txt",
			wantTrue: true,
		},
		{
			name:     "folder ignored by .tntignore",
			entries:  []coretest.TestDirEntry{coretest.FileEntry("ignored-folder/file.txt", "content"), coretest.FileEntry(".tntignore", "ignored-folder/")},
			target:   "/ignored-folder/file.txt",
			wantTrue: true,
		},
		{
			name:     "not ignored",
			entries:  []coretest.TestDirEntry{coretest.FileEntry("kept-file.txt", "contents")},
			target:   "/kept-file.txt",
			wantTrue: false,
		},
		{
			name:     "ignored file with spaces",
			entries:  []coretest.TestDirEntry{coretest.FileEntry("ignored file.txt", "content"), coretest.FileEntry(".gitignore", "ignored file.txt")},
			target:   "/ignored file.txt",
			wantTrue: true,
		},
		{
			name:     ".tntignore override un-ignores file",
			entries:  []coretest.TestDirEntry{coretest.FileEntry("override-file.txt", "content"), coretest.FileEntry(".gitignore", "override-file.txt"), coretest.FileEntry(".tntignore", "!override-file.txt")},
			target:   "/override-file.txt",
			wantTrue: false,
		},
		{
			name: "deeply nested ignored by multiple levels",
			entries: []coretest.TestDirEntry{
				coretest.FileEntry("level1/level2/level3/ignored-file.txt", "content"),
				coretest.FileEntry("level1/.gitignore", "level2/"),
				coretest.FileEntry("level1/level2/.tntignore", "level3/"),
			},
			target:   "/level1/level2/level3/ignored-file.txt",
			wantTrue: true,
		},
		{
			name:     "file with spaces not ignored",
			entries:  []coretest.TestDirEntry{coretest.FileEntry("kept file.txt", "contents")},
			target:   "/kept file.txt",
			wantTrue: false,
		},
		{
			name:     "default ignores top level .env",
			entries:  []coretest.TestDirEntry{coretest.FileEntry(".env", "contents"), coretest.FileEntry("go.sum", "contents"), coretest.Entry(".idea/"), coretest.FileEntry(".idea/test.xml", "contents")},
			target:   "/.env",
			wantTrue: true,
		},
		{
			name:     "default ignores top level .idea dir",
			entries:  []coretest.TestDirEntry{coretest.FileEntry(".env", "contents"), coretest.FileEntry("go.sum", "contents"), coretest.Entry(".idea/"), coretest.FileEntry(".idea/test.xml", "contents")},
			target:   "/.idea",
			wantTrue: true,
		},
		{
			name:     "default ignores nested go.sum",
			entries:  []coretest.TestDirEntry{coretest.FileEntry("nested/.idea/test.xml", "contents"), coretest.FileEntry("nested/.env", "contents"), coretest.FileEntry("nested/go.sum", "contents")},
			target:   "/nested/go.sum",
			wantTrue: true,
		},
	}
	ctx := context.Background()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := coretest.SetUpTestDir(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(coretest.TearDownTestDir)
			if err := coretest.AddToTestDir(tc.entries...); err != nil {
				t.Fatal(err)
			}
			ide := util.NewFileSystemIde(coretest.TestDirURI, "vscode")
			got, err := ShouldIgnore(ctx, coretest.TestDirURI+tc.target, ide, coretest.TestDirURI)
			if err != nil {
				t.Fatalf("ShouldIgnore: %v", err)
			}
			if got != tc.wantTrue {
				t.Errorf("ShouldIgnore(%s) = %v, want %v", tc.target, got, tc.wantTrue)
			}
		})
	}
}

func TestShouldIgnoreMultipleLevelsMixed(t *testing.T) {
	ctx := context.Background()
	if err := coretest.SetUpTestDir(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(coretest.TearDownTestDir)
	if err := coretest.AddToTestDir(
		coretest.FileEntry("nested/dir1/.gitignore", "ignored.txt"),
		coretest.FileEntry("nested/dir1/ignored.txt", "content"),
		coretest.FileEntry("nested/dir2/kept.txt", "content"),
	); err != nil {
		t.Fatal(err)
	}
	ide := util.NewFileSystemIde(coretest.TestDirURI, "vscode")
	if got, _ := ShouldIgnore(ctx, coretest.TestDirURI+"/nested/dir1/ignored.txt", ide, coretest.TestDirURI); !got {
		t.Error("ignored.txt should be ignored")
	}
	if got, _ := ShouldIgnore(ctx, coretest.TestDirURI+"/nested/dir2/kept.txt", ide, coretest.TestDirURI); got {
		t.Error("kept.txt should not be ignored")
	}
}

func TestShouldIgnoreNestedDefaultIgnores(t *testing.T) {
	ctx := context.Background()
	if err := coretest.SetUpTestDir(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(coretest.TearDownTestDir)
	if err := coretest.AddToTestDir(
		coretest.FileEntry("nested/.idea/test.xml", "contents"),
		coretest.FileEntry("nested/.env", "contents"),
		coretest.FileEntry("nested/go.sum", "contents"),
	); err != nil {
		t.Fatal(err)
	}
	ide := util.NewFileSystemIde(coretest.TestDirURI, "vscode")
	for _, target := range []string{"/nested/.idea", "/nested/.idea/test.xml", "/nested/.env", "/nested/go.sum"} {
		if got, _ := ShouldIgnore(ctx, coretest.TestDirURI+target, ide, coretest.TestDirURI); !got {
			t.Errorf("%s should be ignored", target)
		}
	}
}
