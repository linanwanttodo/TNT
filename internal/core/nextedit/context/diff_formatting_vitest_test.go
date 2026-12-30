// 文件用途：diffFormatting 的等价测试（翻译自 TS vitest）。
// 来源：core/nextEdit/context/diffFormatting.vitest.ts
package context

import (
	"reflect"
	"strings"
	"testing"
)

type diffFormatMocks struct {
	beforeContent string
	afterContent  string
	filePath      string
}

func newDiffFormatMocks() diffFormatMocks {
	return diffFormatMocks{
		beforeContent: "const a = 1;\nconst b = 2;",
		afterContent:  "const a = 1;\nconst b = 3;\nconst c = 4;",
		filePath:      "test/sample.js",
	}
}

func mustContain(t *testing.T, haystack, needle string) {
	t.Helper()
	if !strings.Contains(haystack, needle) {
		t.Fatalf("expected %q to contain %q", haystack, needle)
	}
}

func TestCreateDiff(t *testing.T) {
	m := newDiffFormatMocks()

	cases := []struct {
		name  string
		args  CreateDiffArgs
		check func(t *testing.T, result string)
	}{
		{
			name: "should create unified diff when specified",
			args: CreateDiffArgs{BeforeContent: m.beforeContent, AfterContent: m.afterContent, FilePath: m.filePath, DiffType: DiffFormatTypeUnified, ContextLines: 3},
			check: func(t *testing.T, result string) {
				for _, needle := range []string{"---", "+++", "@@", "-const b = 2;", "+const b = 3;", "+const c = 4;"} {
					mustContain(t, result, needle)
				}
			},
		},
		{
			name: "should create token line diff when specified",
			args: CreateDiffArgs{BeforeContent: m.beforeContent, AfterContent: m.afterContent, FilePath: m.filePath, DiffType: DiffFormatTypeTokenLineDiff, ContextLines: 3},
			check: func(t *testing.T, result string) {
				if result != "" {
					t.Fatalf("got %q, want empty string", result)
				}
			},
		},
		{
			name: "should return empty string for unsupported diff types",
			args: CreateDiffArgs{BeforeContent: m.beforeContent, AfterContent: m.afterContent, FilePath: m.filePath, DiffType: DiffFormatTypeRawBeforeAfter, ContextLines: 3},
			check: func(t *testing.T, result string) {
				if result != "" {
					t.Fatalf("got %q, want empty string", result)
				}
			},
		},
		{
			name: "should handle empty content",
			args: CreateDiffArgs{BeforeContent: "", AfterContent: "new content", FilePath: m.filePath, DiffType: DiffFormatTypeUnified, ContextLines: 3},
			check: func(t *testing.T, result string) {
				mustContain(t, result, "+++")
				mustContain(t, result, "+new content")
			},
		},
		{
			name: "should handle deletion",
			args: CreateDiffArgs{BeforeContent: "old content", AfterContent: "", FilePath: m.filePath, DiffType: DiffFormatTypeUnified, ContextLines: 3},
			check: func(t *testing.T, result string) {
				mustContain(t, result, "---")
				mustContain(t, result, "-old content")
			},
		},
		{
			name: "should handle content without newlines",
			args: CreateDiffArgs{BeforeContent: "line1", AfterContent: "line2", FilePath: m.filePath, DiffType: DiffFormatTypeUnified, ContextLines: 3},
			check: func(t *testing.T, result string) {
				mustContain(t, result, "-line1")
				mustContain(t, result, "+line2")
			},
		},
		{
			name: "should respect contextLines parameter",
			args: func() CreateDiffArgs {
				multiLine := make([]string, 10)
				for i := range multiLine {
					multiLine[i] = "line" + string(rune('0'+i))
				}
				before := strings.Join(multiLine, "\n")
				after := strings.Replace(before, "line5", "modified5", 1)
				return CreateDiffArgs{BeforeContent: before, AfterContent: after, FilePath: m.filePath, DiffType: DiffFormatTypeUnified, ContextLines: 2}
			}(),
			check: func(t *testing.T, result string) {
				mustContain(t, result, "@@ -4,5 +4,5 @@")
			},
		},
		{
			name: "should use relative path when workspaceDir is provided",
			args: CreateDiffArgs{BeforeContent: m.beforeContent, AfterContent: m.afterContent, FilePath: "file:///workspace/project/src/test.js", DiffType: DiffFormatTypeUnified, ContextLines: 3, WorkspaceDir: "file:///workspace/project"},
			check: func(t *testing.T, result string) {
				mustContain(t, result, "--- src/test.js")
				mustContain(t, result, "+++ src/test.js")
				if strings.Contains(result, "file://") || strings.Contains(result, "/workspace/project") {
					t.Fatalf("unexpected absolute path in %q", result)
				}
			},
		},
		{
			name: "should handle workspaceDir with trailing slash",
			args: CreateDiffArgs{BeforeContent: m.beforeContent, AfterContent: m.afterContent, FilePath: "file:///workspace/project/src/test.js", DiffType: DiffFormatTypeUnified, ContextLines: 3, WorkspaceDir: "file:///workspace/project/"},
			check: func(t *testing.T, result string) {
				mustContain(t, result, "--- src/test.js")
				mustContain(t, result, "+++ src/test.js")
			},
		},
		{
			name: "should fallback to basename when path not in workspace",
			args: CreateDiffArgs{BeforeContent: m.beforeContent, AfterContent: m.afterContent, FilePath: "file:///other/location/test.js", DiffType: DiffFormatTypeUnified, ContextLines: 3, WorkspaceDir: "file:///workspace/project"},
			check: func(t *testing.T, result string) {
				mustContain(t, result, "--- test.js")
				mustContain(t, result, "+++ test.js")
			},
		},
		{
			name: "should use full path when no workspaceDir provided",
			args: CreateDiffArgs{BeforeContent: m.beforeContent, AfterContent: m.afterContent, FilePath: "file:///workspace/project/src/test.js", DiffType: DiffFormatTypeUnified, ContextLines: 3},
			check: func(t *testing.T, result string) {
				mustContain(t, result, "--- file:///workspace/project/src/test.js")
				mustContain(t, result, "+++ file:///workspace/project/src/test.js")
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.check(t, CreateDiff(tc.args))
		})
	}
}

func TestCreateBeforeAfterDiff(t *testing.T) {
	m := newDiffFormatMocks()

	t.Run("should return BeforeAfterDiff with normalized content", func(t *testing.T) {
		result := CreateBeforeAfterDiff(m.beforeContent, m.afterContent, m.filePath)
		want := BeforeAfterDiff{
			FilePath:      m.filePath,
			BeforeContent: m.beforeContent + "\n",
			AfterContent:  m.afterContent + "\n",
		}
		if !reflect.DeepEqual(result, want) {
			t.Fatalf("got %+v, want %+v", result, want)
		}
	})

	t.Run("should not add extra newline if content already ends with one", func(t *testing.T) {
		contentWithNewline := "const a = 1;\n"
		result := CreateBeforeAfterDiff(contentWithNewline, contentWithNewline, m.filePath)
		if result.BeforeContent != contentWithNewline || result.AfterContent != contentWithNewline {
			t.Fatalf("got %+v", result)
		}
	})

	t.Run("should handle empty content", func(t *testing.T) {
		result := CreateBeforeAfterDiff("", "", m.filePath)
		want := BeforeAfterDiff{FilePath: m.filePath, BeforeContent: "\n", AfterContent: "\n"}
		if !reflect.DeepEqual(result, want) {
			t.Fatalf("got %+v, want %+v", result, want)
		}
	})

	t.Run("should handle mixed newline scenarios", func(t *testing.T) {
		result := CreateBeforeAfterDiff("line1\n", "line2", m.filePath)
		if result.BeforeContent != "line1\n" || result.AfterContent != "line2\n" {
			t.Fatalf("got %+v", result)
		}
	})
}

func strPtr(s string) *string { return &s }
func intPtr(i int) *int       { return &i }

func TestExtractMetadataFromUnifiedDiff(t *testing.T) {
	t.Run("should extract basic file information", func(t *testing.T) {
		unifiedDiff := "--- a/old.js\ttimestamp1\n+++ b/new.js\ttimestamp2\n@@ -1,3 +1,3 @@\n line1\n-line2\n+modified2\n line3"
		metadata := ExtractMetadataFromUnifiedDiff(unifiedDiff)
		if metadata.OldFilename == nil || *metadata.OldFilename != "old.js" {
			t.Fatalf("oldFilename = %v", metadata.OldFilename)
		}
		if metadata.NewFilename == nil || *metadata.NewFilename != "new.js" {
			t.Fatalf("newFilename = %v", metadata.NewFilename)
		}
		if metadata.OldTimestamp == nil || *metadata.OldTimestamp != "timestamp1" {
			t.Fatalf("oldTimestamp = %v", metadata.OldTimestamp)
		}
		if metadata.NewTimestamp == nil || *metadata.NewTimestamp != "timestamp2" {
			t.Fatalf("newTimestamp = %v", metadata.NewTimestamp)
		}
		if metadata.IsNew || metadata.IsDeleted || !metadata.IsRename {
			t.Fatalf("flags = new:%v deleted:%v rename:%v", metadata.IsNew, metadata.IsDeleted, metadata.IsRename)
		}
	})

	t.Run("should detect new files", func(t *testing.T) {
		unifiedDiff := "--- /dev/null\n+++ b/new.js\n@@ -0,0 +1,2 @@\n+line1\n+line2"
		metadata := ExtractMetadataFromUnifiedDiff(unifiedDiff)
		if metadata.OldFilename == nil || *metadata.OldFilename != "/dev/null" {
			t.Fatalf("oldFilename = %v", metadata.OldFilename)
		}
		if metadata.NewFilename == nil || *metadata.NewFilename != "new.js" {
			t.Fatalf("newFilename = %v", metadata.NewFilename)
		}
		if !metadata.IsNew || metadata.IsDeleted || metadata.IsRename {
			t.Fatalf("flags = new:%v deleted:%v rename:%v", metadata.IsNew, metadata.IsDeleted, metadata.IsRename)
		}
	})

	t.Run("should detect deleted files", func(t *testing.T) {
		unifiedDiff := "--- a/old.js\n+++ /dev/null\n@@ -1,2 +0,0 @@\n-line1\n-line2"
		metadata := ExtractMetadataFromUnifiedDiff(unifiedDiff)
		if metadata.OldFilename == nil || *metadata.OldFilename != "old.js" {
			t.Fatalf("oldFilename = %v", metadata.OldFilename)
		}
		if metadata.NewFilename == nil || *metadata.NewFilename != "/dev/null" {
			t.Fatalf("newFilename = %v", metadata.NewFilename)
		}
		if metadata.IsNew || !metadata.IsDeleted || metadata.IsRename {
			t.Fatalf("flags = new:%v deleted:%v rename:%v", metadata.IsNew, metadata.IsDeleted, metadata.IsRename)
		}
	})

	t.Run("should parse hunk information", func(t *testing.T) {
		unifiedDiff := strings.Join([]string{
			"--- a/file.js",
			"+++ b/file.js",
			"@@ -1,5 +1,6 @@ function header",
			" line1",
			"-line2",
			"+modified2",
			"+newline",
			" line3",
			"@@ -10,3 +11,3 @@",
			" line10",
			"-line11",
			"+modified11",
			" line12",
		}, "\n")
		metadata := ExtractMetadataFromUnifiedDiff(unifiedDiff)
		if len(metadata.Hunks) != 2 {
			t.Fatalf("got %d hunks, want 2", len(metadata.Hunks))
		}
		wantFirst := DiffHunk{
			OldStart: 1, OldCount: 5, NewStart: 1, NewCount: 6,
			Header: strPtr("function header"),
			Lines: []DiffMetadataLine{
				{Content: "line1", NewLineNumber: intPtr(1), OldLineNumber: intPtr(1), Type: "context"},
				{Content: "line2", OldLineNumber: intPtr(2), Type: "deletion"},
				{Content: "modified2", NewLineNumber: intPtr(2), Type: "addition"},
				{Content: "newline", NewLineNumber: intPtr(3), Type: "addition"},
				{Content: "line3", NewLineNumber: intPtr(4), OldLineNumber: intPtr(3), Type: "context"},
			},
		}
		if !reflect.DeepEqual(metadata.Hunks[0], wantFirst) {
			t.Fatalf("first hunk = %+v, want %+v", metadata.Hunks[0], wantFirst)
		}
		wantSecond := DiffHunk{
			OldStart: 10, OldCount: 3, NewStart: 11, NewCount: 3,
			Lines: []DiffMetadataLine{
				{Content: "line10", NewLineNumber: intPtr(11), OldLineNumber: intPtr(10), Type: "context"},
				{Content: "line11", OldLineNumber: intPtr(11), Type: "deletion"},
				{Content: "modified11", NewLineNumber: intPtr(12), Type: "addition"},
				{Content: "line12", NewLineNumber: intPtr(13), OldLineNumber: intPtr(12), Type: "context"},
			},
		}
		if !reflect.DeepEqual(metadata.Hunks[1], wantSecond) {
			t.Fatalf("second hunk = %+v, want %+v", metadata.Hunks[1], wantSecond)
		}
	})

	t.Run("should handle single line hunks", func(t *testing.T) {
		unifiedDiff := "--- a/file.js\n+++ b/file.js\n@@ -1 +1 @@\n-old\n+new"
		metadata := ExtractMetadataFromUnifiedDiff(unifiedDiff)
		if len(metadata.Hunks) != 1 {
			t.Fatalf("got %d hunks, want 1", len(metadata.Hunks))
		}
		want := DiffHunk{
			OldStart: 1, OldCount: 1, NewStart: 1, NewCount: 1,
			Lines: []DiffMetadataLine{
				{Content: "old", OldLineNumber: intPtr(1), Type: "deletion"},
				{Content: "new", NewLineNumber: intPtr(1), Type: "addition"},
			},
		}
		if !reflect.DeepEqual(metadata.Hunks[0], want) {
			t.Fatalf("hunk = %+v, want %+v", metadata.Hunks[0], want)
		}
	})

	t.Run("should detect binary files", func(t *testing.T) {
		unifiedDiff := "--- a/image.png\n+++ b/image.png\nBinary files a/image.png and b/image.png differ"
		if !ExtractMetadataFromUnifiedDiff(unifiedDiff).IsBinary {
			t.Fatal("expected IsBinary")
		}
	})

	t.Run("should detect git binary patches", func(t *testing.T) {
		unifiedDiff := "--- a/file.bin\n+++ b/file.bin\nGIT binary patch\ndelta 123\n..."
		if !ExtractMetadataFromUnifiedDiff(unifiedDiff).IsBinary {
			t.Fatal("expected IsBinary")
		}
	})

	t.Run("should handle files without a/ b/ prefixes", func(t *testing.T) {
		unifiedDiff := "--- old.js\n+++ new.js\n@@ -1,2 +1,2 @@\n-line1\n+modified1\n line2"
		metadata := ExtractMetadataFromUnifiedDiff(unifiedDiff)
		if metadata.OldFilename == nil || *metadata.OldFilename != "old.js" {
			t.Fatalf("oldFilename = %v", metadata.OldFilename)
		}
		if metadata.NewFilename == nil || *metadata.NewFilename != "new.js" {
			t.Fatalf("newFilename = %v", metadata.NewFilename)
		}
	})

	t.Run("should handle empty diff", func(t *testing.T) {
		metadata := ExtractMetadataFromUnifiedDiff("")
		if metadata.OldFilename != nil || metadata.NewFilename != nil {
			t.Fatalf("filenames = %v / %v", metadata.OldFilename, metadata.NewFilename)
		}
		if len(metadata.Hunks) != 0 {
			t.Fatalf("hunks = %v, want empty", metadata.Hunks)
		}
		if metadata.IsBinary {
			t.Fatal("expected IsBinary false")
		}
	})

	t.Run("should handle malformed diff gracefully", func(t *testing.T) {
		metadata := ExtractMetadataFromUnifiedDiff("not a diff\nrandom text")
		if metadata.OldFilename != nil || metadata.NewFilename != nil {
			t.Fatalf("filenames = %v / %v", metadata.OldFilename, metadata.NewFilename)
		}
		if len(metadata.Hunks) != 0 {
			t.Fatalf("hunks = %v, want empty", metadata.Hunks)
		}
	})

	t.Run("should not consider same filenames as rename", func(t *testing.T) {
		unifiedDiff := "--- a/file.js\n+++ b/file.js\n@@ -1,2 +1,2 @@\n-line1\n+modified1\n line2"
		if ExtractMetadataFromUnifiedDiff(unifiedDiff).IsRename {
			t.Fatal("expected IsRename false")
		}
	})

	t.Run("should handle files with spaces in names", func(t *testing.T) {
		unifiedDiff := "--- a/my file.js\t2023-01-01 00:00:00\n+++ b/my new file.js\t2023-01-01 00:01:00\n@@ -1,1 +1,1 @@\n-content\n+new content"
		metadata := ExtractMetadataFromUnifiedDiff(unifiedDiff)
		if metadata.OldFilename == nil || *metadata.OldFilename != "my file.js" {
			t.Fatalf("oldFilename = %v", metadata.OldFilename)
		}
		if metadata.NewFilename == nil || *metadata.NewFilename != "my new file.js" {
			t.Fatalf("newFilename = %v", metadata.NewFilename)
		}
		if metadata.OldTimestamp == nil || *metadata.OldTimestamp != "2023-01-01 00:00:00" {
			t.Fatalf("oldTimestamp = %v", metadata.OldTimestamp)
		}
		if metadata.NewTimestamp == nil || *metadata.NewTimestamp != "2023-01-01 00:01:00" {
			t.Fatalf("newTimestamp = %v", metadata.NewTimestamp)
		}
		if !metadata.IsRename {
			t.Fatal("expected IsRename true")
		}
	})
}

func TestDiffFormatTypeEnumValues(t *testing.T) {
	if DiffFormatTypeUnified != "unified" || DiffFormatTypeRawBeforeAfter != "beforeAfter" || DiffFormatTypeTokenLineDiff != "linediff" {
		t.Fatal("unexpected DiffFormatType enum values")
	}
}
