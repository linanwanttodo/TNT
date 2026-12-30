// 适配器按文件身份（而非字符串前缀）映射返回路径。
// 来源：extensions/cli/eval/retrieval/adaptersIdentity.test.ts
package retrieval

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func intPtr(value int) *int { return &value }

func identityTestHit(file string) RankedHit {
	return RankedHit{File: file, StartLine: intPtr(1), EndLine: intPtr(1)}
}

// 一个 symlink 父目录在任意机器上都能复现 macOS `/var`→`/private/var` 或 Windows 8.3 短名
// 造成的拼写不一致。
func setupIdentityFixture(t *testing.T) (real, linked string) {
	t.Helper()
	real = t.TempDir()
	linkParent := t.TempDir()
	linked = filepath.Join(linkParent, "workspace")
	if err := os.MkdirAll(filepath.Join(real, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(real, "src", "hit.ts"), []byte("export const hit = 1;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, linked); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}
	return real, linked
}

func TestAdapterPathIdentity(t *testing.T) {
	real, linked := setupIdentityFixture(t)
	expected := []RankedHit{identityTestHit("src/hit.ts")}

	t.Run("maps a hit the index spelled through the resolved directory", func(t *testing.T) {
		hits, err := FromRetrievalHits(linked, []RetrievalHitInput{
			{Filepath: filepath.Join(real, "src", "hit.ts"), StartLine: 1, EndLine: 1},
		})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(hits, expected) {
			t.Errorf("hits = %+v, want %+v", hits, expected)
		}
	})

	t.Run("maps the other direction too, root resolved and hit through the link", func(t *testing.T) {
		hits, err := FromRetrievalHits(real, []RetrievalHitInput{
			{Filepath: filepath.Join(linked, "src", "hit.ts"), StartLine: 1, EndLine: 1},
		})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(hits, expected) {
			t.Errorf("hits = %+v, want %+v", hits, expected)
		}
	})

	t.Run("maps a hit the index handed back as a file URI", func(t *testing.T) {
		hits, err := FromRetrievalHits(linked, []RetrievalHitInput{
			{Filepath: "file://" + filepath.Join(real, "src", "hit.ts"), StartLine: 1, EndLine: 1},
		})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(hits, expected) {
			t.Errorf("hits = %+v, want %+v", hits, expected)
		}
	})

	t.Run("maps the search output and the file listing the same way", func(t *testing.T) {
		absolute := filepath.Join(real, "src", "hit.ts")
		searched, err := FromSearchOutput(linked, absolute+":1:export const hit = 1;")
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(searched, expected) {
			t.Errorf("search hits = %+v, want %+v", searched, expected)
		}
		globbed, err := FromGlobOutput(linked, absolute)
		if err != nil {
			t.Fatal(err)
		}
		if want := []RankedHit{{File: "src/hit.ts"}}; !reflect.DeepEqual(globbed, want) {
			t.Errorf("glob hits = %+v, want %+v", globbed, want)
		}
	})

	t.Run("falls back to the corpus tail when no spelling resolves", func(t *testing.T) {
		base := t.TempDir()
		staged := filepath.Join(base, "a", "corpus")
		if err := os.MkdirAll(filepath.Join(staged, "src"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(staged, "src", "hit.ts"), []byte("export const hit = 1;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		elsewhere := filepath.Join(base, "b", "corpus", "src", "hit.ts")
		hits, err := FromRetrievalHits(staged, []RetrievalHitInput{{Filepath: elsewhere, StartLine: 1, EndLine: 1}})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(hits, expected) {
			t.Errorf("hits = %+v, want %+v", hits, expected)
		}
	})

	t.Run("maps a case-folded spelling, which is how a Windows path arrives", func(t *testing.T) {
		hits, err := FromRetrievalHits(real, []RetrievalHitInput{
			{Filepath: filepath.Join(real, "src", "HIT.TS"), StartLine: 1, EndLine: 1},
		})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(hits, expected) {
			t.Errorf("hits = %+v, want %+v", hits, expected)
		}
	})

	t.Run("refuses to score a hit the corpus cannot name", func(t *testing.T) {
		_, err := FromRetrievalHits(real, []RetrievalHitInput{
			{Filepath: filepath.Join(filepath.Dir(real), "not-in-the-corpus.ts"), StartLine: 1, EndLine: 1},
		})
		if err == nil || !strings.Contains(err.Error(), "cannot name") {
			t.Fatalf("err = %v, want one containing \"cannot name\"", err)
		}
	})
}
