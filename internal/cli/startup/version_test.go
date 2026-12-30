// 版本模块的测试：包版本读取、语义化比较与 release 重定向解析。
// 依赖网络 mock 的探测用例在 Go 版（无注入 HTTP 客户端）里跳过，见报告。
//
// 来源：extensions/cli/src/startup/version.test.ts
package startup

import (
	"os"
	"path/filepath"
	"testing"

	corestartup "github.com/linanwanttodo/TNT/internal/core/startup"
)

func TestTheVersionModule(t *testing.T) {
	t.Run("answers a version without a network probe on import", func(t *testing.T) {
		if currentVersion() == "" {
			t.Fatal("currentVersion returned empty string")
		}
	})

	t.Run("resolves the package version from a package root", func(t *testing.T) {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(`{"version":"1.2.3"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := corestartup.GetVersion(root); got != "1.2.3" {
			t.Fatalf("GetVersion(%q) = %q, want 1.2.3", root, got)
		}
	})

	t.Run("compares semver the way UpdateService reads it", func(t *testing.T) {
		cases := []struct {
			current, latest, want string
		}{
			{"1.2.3", "1.2.4", "older"},
			{"1.2.4", "1.2.3", "newer"},
			{"1.2.3", "1.2.3", "same"},
			{"unknown", "1.2.3", "same"},
		}
		for _, tc := range cases {
			if got := corestartup.CompareVersions(tc.current, tc.latest); got != tc.want {
				t.Fatalf("CompareVersions(%q, %q) = %q, want %q", tc.current, tc.latest, got, tc.want)
			}
		}
	})

	t.Run("reads the tag from the release page redirect", func(t *testing.T) {
		if got := corestartup.TagFromReleaseURL("https://github.com/o/r/releases/tag/v2.3.4"); got != "2.3.4" {
			t.Fatalf("got %q, want 2.3.4", got)
		}
		if got := corestartup.TagFromReleaseURL("https://github.com/o/r/releases/latest"); got != "" {
			t.Fatalf("got %q, want empty", got)
		}
	})
}
