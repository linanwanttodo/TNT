// 通过 gh 读取 pull request 与抓取 head 提交的 parity 测试。
// 来源：extensions/cli/src/commands/review/prTarget.test.ts
package review

import (
	"errors"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

const prViewFixture = `{
  "number": 42,
  "url": "https://github.com/acme/app/pull/42",
  "title": "Add payments",
  "baseRefName": "main",
  "headRefName": "payments",
  "headRefOid": "abcdef1234567890"
}`

const prDiffFixture = `diff --git a/src/pay.ts b/src/pay.ts
--- a/src/pay.ts
+++ b/src/pay.ts
@@ -1,1 +1,2 @@
 const a = 1;
+const b = 2;
`

func TestReadingPullRequestWithGh(t *testing.T) {
	previousLocale := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previousLocale) })

	t.Run("parses owner, repo and number from a pull request URL", func(t *testing.T) {
		got, ok := ParsePullRequestURL("https://github.com/acme/app/pull/42")
		if !ok || got != (PRUrlRef{Owner: "acme", Repo: "app", Number: 42}) {
			t.Fatalf("parsed = %#v ok=%v", got, ok)
		}
		if _, ok := ParsePullRequestURL("https://example.com/x"); ok {
			t.Fatal("expected non-PR URL to fail")
		}
	})

	t.Run("loads metadata and diff from gh", func(t *testing.T) {
		withMockedExec(t, func(args []string, _ execOptions) (string, string, error) {
			if len(args) >= 2 && args[0] == "pr" && args[1] == "view" {
				return prViewFixture, "", nil
			}
			if len(args) >= 2 && args[0] == "pr" && args[1] == "diff" {
				return prDiffFixture, "", nil
			}
			return "", "", errors.New("unexpected " + strings.Join(args, " "))
		})

		target, err := LoadPullRequest("42")
		if err != nil {
			t.Fatal(err)
		}
		wantMeta := PullRequestMeta{
			Number:      42,
			URL:         "https://github.com/acme/app/pull/42",
			Title:       "Add payments",
			BaseRefName: "main",
			HeadRefName: "payments",
			HeadRefOid:  "abcdef1234567890",
			Owner:       "acme",
			Repo:        "app",
		}
		if target.Meta != wantMeta {
			t.Fatalf("meta = %#v", target.Meta)
		}
		if len(target.DiffContext.ChangedFiles) != 1 || target.DiffContext.ChangedFiles[0] != "src/pay.ts" {
			t.Fatalf("changedFiles = %#v", target.DiffContext.ChangedFiles)
		}
		if !strings.Contains(target.DiffContext.Diff, "+const b = 2;") {
			t.Fatalf("diff = %q", target.DiffContext.Diff)
		}
		if _, ok := target.DiffIndex.Files["src/pay.ts"]; !ok {
			t.Fatal("diff index missing src/pay.ts")
		}
	})

	t.Run("refuses a reference that looks like a flag", func(t *testing.T) {
		_, err := LoadPullRequest("--help")
		if err == nil || !strings.Contains(err.Error(), "Invalid pull request reference") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("surfaces gh's own error text", func(t *testing.T) {
		withMockedExec(t, func(args []string, _ execOptions) (string, string, error) {
			return "", "no pull requests found for branch", errors.New("failed")
		})
		_, err := LoadPullRequest("42")
		if err == nil || err.Error() != "no pull requests found for branch" {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestFetchingPullRequestHead(t *testing.T) {
	t.Run("fetches pull/<n>/head and returns the sha", func(t *testing.T) {
		calls := withMockedExec(t, func(args []string, _ execOptions) (string, string, error) {
			if len(args) > 0 && args[0] == "rev-parse" {
				return "deadbeef\n", "", nil
			}
			return "", "", nil
		})
		sha, err := FetchPullRequestHead(42)
		if err != nil {
			t.Fatal(err)
		}
		if sha != "deadbeef" {
			t.Fatalf("sha = %q", sha)
		}
		foundFetch := false
		for _, call := range *calls {
			if len(call.args) > 0 && call.args[0] == "fetch" && strings.Contains(strings.Join(call.args, " "), "pull/42/head") {
				foundFetch = true
			}
		}
		if !foundFetch {
			t.Fatal("expected git fetch pull/42/head")
		}
	})

	t.Run("reports a fetch failure", func(t *testing.T) {
		withMockedExec(t, func(args []string, _ execOptions) (string, string, error) {
			return "", "", errors.New("could not connect")
		})
		if _, err := FetchPullRequestHead(42); err == nil || err.Error() != "could not connect" {
			t.Fatalf("err = %v", err)
		}
	})
}
