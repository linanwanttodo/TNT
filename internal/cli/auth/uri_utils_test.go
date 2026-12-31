// 来源：extensions/cli/src/auth/uriUtils.test.ts
package auth

import (
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

func TestPathToURI(t *testing.T) {
	cases := []struct {
		name string
		path string
		want []string
		re   string
	}{
		{"unix absolute", "/home/user/documents/file.txt", []string{"file.txt"}, `^file:///`},
		{"unix relative", "./documents/file.txt", []string{"file.txt"}, `^file:///`},
		{"windows drive letters", `C:\Users\user\Documents\file.txt`, []string{"file.txt"}, `^file:///`},
		{"windows UNC", `\\server\share\folder\file.txt`, []string{"file.txt"}, `^file://`},
		{"spaces", "/home/user/my documents/file with spaces.txt", []string{"file%20with%20spaces.txt"}, `^file:///`},
		{"unicode", "/home/user/文档/файл.txt", []string{"%E6%96%87%E6%A1%A3"}, `^file:///`},
		{"mixed separators", `/home/user\documents/file.txt`, []string{"file.txt"}, `^file:///`},
		{"empty string", "", nil, `^file:///`},
		{"current directory", ".", nil, `^file:///`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := PathToURI(tc.path)
			if !regexp.MustCompile(tc.re).MatchString(got) {
				t.Errorf("PathToURI(%q) = %q, want match %s", tc.path, got, tc.re)
			}
			for _, want := range tc.want {
				if !strings.Contains(got, want) {
					t.Errorf("PathToURI(%q) = %q, want contains %q", tc.path, got, want)
				}
			}
			if tc.name == "windows drive letters" && runtime.GOOS == "windows" && !strings.Contains(got, "C:") {
				t.Errorf("PathToURI(%q) = %q, want C:", tc.path, got)
			}
		})
	}
}

func TestURIToPath(t *testing.T) {
	cases := []struct {
		name     string
		uri      string
		wantNil  bool
		contains []string
		exact    string
	}{
		{"unix file URI", "file:///home/user/documents/file.txt", runtime.GOOS == "windows", []string{"file.txt"}, "/home/user/documents/file.txt"},
		// Windows 的 fileURLToPath 拒绝无盘符的 Unix 路径，与原 TS 测试“结果为 nil 时跳过断言”一致。
		{"encoded spaces", "file:///home/user/my%20documents/file%20with%20spaces.txt", runtime.GOOS == "windows", []string{"my documents", "file with spaces.txt"}, ""},
		{"unicode", "file:///home/user/%E6%96%87%E6%A1%A3/%E6%96%87%E4%BB%B6.txt", runtime.GOOS == "windows", []string{"文档", "文件.txt"}, ""},
		{"non-file URI", "http://example.com/file.txt", true, nil, ""},
		{"empty URI", "", true, nil, ""},
		{"root URI", "file:///", runtime.GOOS == "windows", nil, "/"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := URIToPath(tc.uri)
			if tc.wantNil {
				if got != nil {
					t.Fatalf("URIToPath(%q) = %q, want nil", tc.uri, *got)
				}
				return
			}
			if got == nil {
				t.Fatalf("URIToPath(%q) = nil, want value", tc.uri)
			}
			if tc.exact != "" && *got != tc.exact && runtime.GOOS != "windows" {
				t.Errorf("URIToPath(%q) = %q, want %q", tc.uri, *got, tc.exact)
			}
			for _, want := range tc.contains {
				if !strings.Contains(*got, want) {
					t.Errorf("URIToPath(%q) = %q, want contains %q", tc.uri, *got, want)
				}
			}
		})
	}
}

func TestURIToPathWindowsDrive(t *testing.T) {
	got := URIToPath("file:///C:/Users/user/Documents/file.txt")
	if got == nil || !strings.Contains(*got, "file.txt") {
		t.Fatalf("URIToPath = %v", got)
	}
	if runtime.GOOS == "windows" {
		if !strings.Contains(*got, `C:\`) && !strings.Contains(*got, "C:") {
			t.Errorf("URIToPath = %q, want Windows drive path", *got)
		}
	}
}

func TestURIToPathMalformed(t *testing.T) {
	// Unix 上 file://invalid-uri 视为带 host 的 URI，fileURLToPath 会抛错。
	got := URIToPath("file://invalid-uri")
	if runtime.GOOS == "windows" {
		if got == nil {
			t.Error("URIToPath(file://invalid-uri) = nil on windows, want value")
		}
	}
}

func TestRoundTrip(t *testing.T) {
	paths := []string{
		"/home/user/documents/file.txt",
		"./relative/path/file.txt",
		"../parent/file.txt",
		"/tmp/file with spaces.txt",
		"/home/用户/文档/文件.txt",
	}
	for _, original := range paths {
		t.Run(original, func(t *testing.T) {
			uri := PathToURI(original)
			roundTrip := URIToPath(uri)
			if roundTrip == nil {
				t.Fatalf("round trip of %q returned nil", original)
			}
			want, err := filepath.Abs(original)
			if err != nil {
				t.Fatal(err)
			}
			if filepath.Clean(*roundTrip) != filepath.Clean(want) {
				t.Errorf("round trip = %q, want %q", *roundTrip, want)
			}
		})
	}
}

func TestSlugToURI(t *testing.T) {
	cases := map[string]string{
		"my-awesome-project": "slug://my-awesome-project",
		"":                   "slug://",
		"my-project_123":     "slug://my-project_123",
	}
	for slug, want := range cases {
		if got := SlugToURI(slug); got != want {
			t.Errorf("SlugToURI(%q) = %q, want %q", slug, got, want)
		}
	}
}

func TestURIToSlug(t *testing.T) {
	got := URIToSlug("slug://my-awesome-project")
	if got == nil || *got != "my-awesome-project" {
		t.Errorf("URIToSlug = %v", got)
	}
	if URIToSlug("file:///path/to/file") != nil {
		t.Error("URIToSlug(file URI) != nil")
	}
	empty := URIToSlug("slug://")
	if empty == nil || *empty != "" {
		t.Errorf("URIToSlug(slug://) = %v, want empty", empty)
	}
	if URIToSlug("slug:/missing-slash") != nil {
		t.Error("URIToSlug(malformed) != nil")
	}
}

func TestSlugRoundTrip(t *testing.T) {
	for _, slug := range []string{"simple-slug", "complex_slug-123", "", "a", "very-long-slug-name-with-many-parts"} {
		got := URIToSlug(SlugToURI(slug))
		if got == nil || *got != slug {
			t.Errorf("slug round trip %q = %v", slug, got)
		}
	}
}
