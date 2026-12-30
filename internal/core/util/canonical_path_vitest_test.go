// 目录 canonical 拼写测试：符号链接、同目录不同写法与缺失路径。
// 来源：core/util/canonicalPath.vitest.ts
package util

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCanonicalPath(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "project")
	link := filepath.Join(root, "opened-as")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}

	t.Run("names a linked directory by what it links to", func(t *testing.T) {
		if CanonicalPath(link) != CanonicalPath(real) {
			t.Errorf("CanonicalPath(%q)=%q != CanonicalPath(%q)=%q", link, CanonicalPath(link), real, CanonicalPath(real))
		}
	})

	t.Run("holds two spellings of one directory equal and two directories apart", func(t *testing.T) {
		if !SameDirectory(link, real) {
			t.Error("link and real should be the same directory")
		}
		if !SameDirectory(filepath.Join(real, "."), real) {
			t.Error("real/. and real should be the same directory")
		}
		other := filepath.Join(root, "other")
		if err := os.Mkdir(other, 0o755); err != nil {
			t.Fatal(err)
		}
		if SameDirectory(other, real) {
			t.Error("two distinct directories should not match")
		}
	})

	t.Run("keeps a missing path comparable instead of throwing", func(t *testing.T) {
		missing := filepath.Join(real, "gone")
		abs, err := filepath.Abs(missing)
		if err != nil {
			t.Fatal(err)
		}
		if CanonicalPath(missing) != abs {
			t.Errorf("CanonicalPath(missing) = %q, want %q", CanonicalPath(missing), abs)
		}
		if !SameDirectory(missing, missing) {
			t.Error("missing path should equal itself")
		}
	})
}
