// URI 工具测试。
//
// 来源：core/util/uri.vitest.ts
package util

import (
	"reflect"
	"testing"
)

func TestPathToURIPathSegment(t *testing.T) {
	cases := map[string]string{
		"\\path\\to\\folder\\":  "path/to/folder",
		"\\this\\is\\afile.ts":  "this/is/afile.ts",
		"/path/to/folder/":      "path/to/folder",
		"is/already/clean":      "is/already/clean",
		"path/with spaces/file": "path/with%20spaces/file",
		"special#chars?in&path": "special%23chars%3Fin%26path",
	}
	for input, want := range cases {
		if got := PathToURIPathSegment(input); got != want {
			t.Errorf("PathToURIPathSegment(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestFindURIInDirs(t *testing.T) {
	dirURIs := []string{"file:///workspace/project1", "file:///workspace/project2"}
	found, err := FindURIInDirs("file:///workspace/project1/src/file.ts", dirURIs)
	if err != nil {
		t.Fatalf("FindURIInDirs error: %v", err)
	}
	if found.URI != "file:///workspace/project1/src/file.ts" ||
		found.RelativePathOrBasename != "src/file.ts" ||
		found.FoundInDir == nil || *found.FoundInDir != "file:///workspace/project1" {
		t.Errorf("FindURIInDirs = %+v", found)
	}

	other, err := FindURIInDirs("file:///other/location/file.ts", dirURIs)
	if err != nil {
		t.Fatalf("FindURIInDirs error: %v", err)
	}
	if other.URI != "file:///other/location/file.ts" ||
		other.RelativePathOrBasename != "file.ts" ||
		other.FoundInDir != nil {
		t.Errorf("FindURIInDirs outside = %+v", other)
	}

	if _, err := FindURIInDirs("invalid-uri", dirURIs); err == nil || err.Error() != "Invalid uri: invalid-uri" {
		t.Errorf("FindURIInDirs invalid error = %v, want Invalid uri: invalid-uri", err)
	}
}

func TestURIPathOperations(t *testing.T) {
	if got := GetURIPathBasename("file:///path/to/file.txt"); got != "file.txt" {
		t.Errorf("basename = %q", got)
	}
	if got := GetURIPathBasename("file:///path/to/folder/"); got != "folder" {
		t.Errorf("folder basename = %q", got)
	}
	if got := GetURIFileExtension("file:///path/to/file.TXT"); got != "txt" {
		t.Errorf("extension = %q", got)
	}
	if got := GetURIFileExtension("file:///path/to/file"); got != "" {
		t.Errorf("empty extension = %q", got)
	}
	if got := GetFileExtensionFromBasename("file.txt"); got != "txt" {
		t.Errorf("basename extension = %q", got)
	}
	if got := GetFileExtensionFromBasename("file"); got != "" {
		t.Errorf("basename empty extension = %q", got)
	}
}

func TestJoinPathsToURI(t *testing.T) {
	if got := JoinPathsToURI("file:///base", "path", "to", "file.txt"); got != "file:///base/path/to/file.txt" {
		t.Errorf("JoinPathsToURI = %q", got)
	}
	if got := JoinPathsToURI("file:///base", "path with spaces", "file.txt"); got != "file:///base/path%20with%20spaces/file.txt" {
		t.Errorf("JoinPathsToURI encoded = %q", got)
	}
	if got := JoinPathsToURI("/workspace", ".tntrc.json"); got != "/workspace/.tntrc.json" {
		t.Errorf("JoinPathsToURI scheme-less absolute = %q", got)
	}
	if got := JoinPathsToURI("dir", "file.txt"); got != "dir/file.txt" {
		t.Errorf("JoinPathsToURI scheme-less relative = %q", got)
	}
}

func TestGetShortestUniqueRelativeURIPaths(t *testing.T) {
	uris := []string{
		"file:///workspace/project1/src/components/Button.tsx",
		"file:///workspace/project1/src/utils/Button.tsx",
	}
	dirURIs := []string{"file:///workspace/project1"}
	result := GetShortestUniqueRelativeURIPaths(uris, dirURIs)
	want := []UniqueURIPath{
		{URI: uris[0], UniquePath: "components/Button.tsx"},
		{URI: uris[1], UniquePath: "utils/Button.tsx"},
	}
	if !reflect.DeepEqual(result, want) {
		t.Errorf("shortest unique = %+v, want %+v", result, want)
	}
}

func TestGetLastNPathParts(t *testing.T) {
	if got := GetLastNPathParts("path/to/some/file.txt", 2); got != "some/file.txt" {
		t.Errorf("last parts = %q", got)
	}
	if got := GetLastNPathParts("path/to/some/file.txt", 0); got != "" {
		t.Errorf("last zero parts = %q", got)
	}
	if got := GetLastNPathParts("path\\to\\some\\file.txt", 2); got != "some/file.txt" {
		t.Errorf("windows last parts = %q", got)
	}
}

func TestGetLastNURIRelativePathParts(t *testing.T) {
	dirURIs := []string{"file:///workspace/project1"}
	uri := "file:///workspace/project1/src/components/Button.tsx"
	if got := GetLastNURIRelativePathParts(dirURIs, uri, 2); got != "components/Button.tsx" {
		t.Errorf("relative parts = %q", got)
	}
	other := "file:///other/path/file.txt"
	if got := GetLastNURIRelativePathParts(dirURIs, other, 2); got != "file.txt" {
		t.Errorf("outside relative parts = %q", got)
	}
}
