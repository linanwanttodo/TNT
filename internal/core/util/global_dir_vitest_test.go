// 全局目录解析的 parity 测试。
// 来源：core/util/globalDir.vitest.ts
package util

import (
	"path/filepath"
	"testing"
)

func TestGlobalDirFollowsDocumentedName(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", "/home/lin/.tnt-new")
	if got := GlobalDirOverride(); got != "/home/lin/.tnt-new" {
		t.Fatalf("GlobalDirOverride = %q", got)
	}
	if got := GlobalDir("/home/lin"); got != "/home/lin/.tnt-new" {
		t.Fatalf("GlobalDir = %q", got)
	}
}

func TestGlobalDirDoesNotReadRetiredSpelling(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", "")
	t.Setenv("CONTINUE_GLOBAL_DIR", "/home/lin/.tnt-old")
	want := filepath.Join("/home/lin", ".tnt")
	if got := GlobalDir("/home/lin"); got != want {
		t.Fatalf("GlobalDir = %q, want %q", got, want)
	}
}

func TestGlobalDirFallsBackToHomeUnderGivenRoot(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", "")
	t.Setenv("CONTINUE_GLOBAL_DIR", "")
	want := filepath.Join("/home/lin", ".tnt")
	if got := GlobalDir("/home/lin"); got != want {
		t.Fatalf("GlobalDir = %q, want %q", got, want)
	}
}
