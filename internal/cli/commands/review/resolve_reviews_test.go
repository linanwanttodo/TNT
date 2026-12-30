// 本地评审发现（.tnt/agents 与 .tnt/checks）的 parity 测试。
// 来源：extensions/cli/src/commands/review/resolveReviews.test.ts
package review

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeReviewDir(t *testing.T, dir string, names ...string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("# review\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestResolveReviewsLocalDiscovery(t *testing.T) {
	setup := func(t *testing.T) string {
		t.Helper()
		repo := t.TempDir()
		t.Chdir(repo)
		return repo
	}

	t.Run("discovers files from .tnt/agents/", func(t *testing.T) {
		repo := setup(t)
		writeReviewDir(t, filepath.Join(repo, ".tnt", "agents"), "security-review.md", "style-check.md")
		reviews, err := ResolveReviews()
		if err != nil {
			t.Fatal(err)
		}
		if len(reviews) != 2 {
			t.Fatalf("reviews = %#v", reviews)
		}
		if reviews[0].Name != "security review" {
			t.Fatalf("name = %q", reviews[0].Name)
		}
		if reviews[0].SourceType != "local" {
			t.Fatalf("sourceType = %q", reviews[0].SourceType)
		}
		if !strings.Contains(reviews[0].Source, "agents") {
			t.Fatalf("source = %q", reviews[0].Source)
		}
	})

	t.Run("discovers files from .tnt/checks/", func(t *testing.T) {
		repo := setup(t)
		writeReviewDir(t, filepath.Join(repo, ".tnt", "checks"), "anti-slop.md")
		reviews, err := ResolveReviews()
		if err != nil {
			t.Fatal(err)
		}
		if len(reviews) != 1 {
			t.Fatalf("reviews = %#v", reviews)
		}
		if reviews[0].Name != "anti slop" {
			t.Fatalf("name = %q", reviews[0].Name)
		}
		if !strings.Contains(reviews[0].Source, "checks") {
			t.Fatalf("source = %q", reviews[0].Source)
		}
	})

	t.Run("discovers files from both directories without duplicates", func(t *testing.T) {
		repo := setup(t)
		writeReviewDir(t, filepath.Join(repo, ".tnt", "agents"), "security-review.md", "shared.md")
		writeReviewDir(t, filepath.Join(repo, ".tnt", "checks"), "anti-slop.md", "shared.md")
		reviews, err := ResolveReviews()
		if err != nil {
			t.Fatal(err)
		}
		// agents/security-review.md, agents/shared.md, checks/anti-slop.md
		// checks/shared.md 因同名被跳过（agents/ 优先）
		if len(reviews) != 3 {
			t.Fatalf("reviews = %#v", reviews)
		}
		names := map[string]string{}
		for _, review := range reviews {
			names[review.Name] = review.Source
		}
		for _, want := range []string{"security review", "shared", "anti slop"} {
			if _, ok := names[want]; !ok {
				t.Fatalf("missing review %q in %#v", want, names)
			}
		}
		if !strings.Contains(names["shared"], "agents") {
			t.Fatalf("shared source = %q", names["shared"])
		}
	})

	t.Run("returns empty array when neither directory exists", func(t *testing.T) {
		setup(t)
		reviews, err := ResolveReviews()
		if err != nil {
			t.Fatal(err)
		}
		if len(reviews) != 0 {
			t.Fatalf("reviews = %#v", reviews)
		}
	})

	t.Run("handles directory read errors gracefully", func(t *testing.T) {
		repo := setup(t)
		// .tnt/agents 是文件而非目录：exists 为真但 readdir 失败（对应 TS 的 readdir 抛错）。
		if err := os.MkdirAll(filepath.Join(repo, ".tnt"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, ".tnt", "agents"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		reviews, err := ResolveReviews()
		if err != nil {
			t.Fatal(err)
		}
		if len(reviews) != 0 {
			t.Fatalf("reviews = %#v", reviews)
		}
	})

	t.Run("refuses a hub-shaped name instead of labelling it resolvable", func(t *testing.T) {
		setup(t)
		// 没有 hub 可解析，必须在这里失败；否则这个字符串会被 worker 当成文件读。
		if _, err := ResolveReviews("org/agent-name"); err == nil || !strings.Contains(err.Error(), "hub review sources are not available") {
			t.Fatalf("err = %v", err)
		}
	})
}
