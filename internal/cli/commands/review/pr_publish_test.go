// PR 发布流程（删旧行内评论、发新评论、更新汇总、提交 check run）的 parity 测试。
// 来源：extensions/cli/src/commands/review/prPublish.test.ts
package review

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

const publishDiff = `diff --git a/src/pay.ts b/src/pay.ts
--- a/src/pay.ts
+++ b/src/pay.ts
@@ -10,2 +10,3 @@
 const a = 1;
+const b = 2;
 return a;
`

type recordedCall struct {
	args  []string
	input string
}

type fakeComment struct {
	ID        int                        `json:"id"`
	Body      string                     `json:"body"`
	CreatedAt string                     `json:"created_at,omitempty"`
	User      map[string]json.RawMessage `json:"user,omitempty"`
}

func publishResults() []ReviewResult {
	return []ReviewResult{{
		Agent:  "review.md",
		Name:   "review",
		Status: "fail",
		Patch:  "",
		Output: `<tnt-findings>
high|src/pay.ts:11|amount can be negative
low|src/other.ts:3|not in the diff
</tnt-findings>`,
		Duration: 1,
	}}
}

func withMockedExec(t *testing.T, impl func(args []string, opts execOptions) (string, string, error)) *[]recordedCall {
	t.Helper()
	calls := make([]recordedCall, 0)
	original := execFileSync
	execFileSync = func(name string, args []string, opts execOptions) (string, string, error) {
		input := ""
		if opts.Input != nil {
			input = *opts.Input
		}
		calls = append(calls, recordedCall{args: append([]string{}, args...), input: input})
		stdout, stderr, err := impl(args, opts)
		return stdout, stderr, err
	}
	viewerLoginCached = false
	cachedViewerLogin = nil
	t.Cleanup(func() {
		execFileSync = original
		viewerLoginCached = false
		cachedViewerLogin = nil
	})
	return &calls
}

func routeGithub(inlineComments, issueComments []fakeComment) func(args []string, opts execOptions) (string, string, error) {
	return func(args []string, opts execOptions) (string, string, error) {
		call := strings.Join(args, " ")
		if call == "api user" {
			return `{"login":"tester"}`, "", nil
		}
		if strings.Contains(call, "--paginate") {
			if strings.Contains(call, "/pulls/42/comments") {
				if inlineComments == nil {
					inlineComments = []fakeComment{}
				}
				encoded, _ := json.Marshal([][]fakeComment{inlineComments})
				return string(encoded), "", nil
			}
			if strings.Contains(call, "/issues/42/comments") {
				if issueComments == nil {
					issueComments = []fakeComment{}
				}
				encoded, _ := json.Marshal([][]fakeComment{issueComments})
				return string(encoded), "", nil
			}
		}
		return "{}", "", nil
	}
}

func TestPublishPullRequestReview(t *testing.T) {
	t.Run("replaces old inline comments, posts new ones and updates the summary", func(t *testing.T) {
		calls := withMockedExec(t, routeGithub(
			[]fakeComment{
				{ID: 55, Body: "old\n\n" + InlineMarker, CreatedAt: "2026-01-01T00:00:00Z", User: map[string]json.RawMessage{"login": json.RawMessage(`"tester"`)}},
				{ID: 56, Body: "someone else's comment"},
			},
			[]fakeComment{
				{ID: 77, Body: SummaryMarker + "\nold summary", CreatedAt: "2026-01-01T00:00:00Z", User: map[string]json.RawMessage{"login": json.RawMessage(`"tester"`)}},
			},
		))

		outcome, err := PublishPullRequestReview(PublishInput{
			Meta:      testMeta,
			Results:   publishResults(),
			DiffIndex: IndexDiffLines(publishDiff),
		})
		if err != nil {
			t.Fatal(err)
		}
		if outcome != (PublishOutcome{InlineComments: 1, SummaryUpdated: true, Issues: true}) {
			t.Fatalf("outcome = %#v", outcome)
		}

		written := *calls
		hasDelete55 := false
		for _, c := range written {
			if containsAll(c.args, "DELETE", "repos/acme/app/pulls/comments/55") {
				hasDelete55 = true
			}
			for _, arg := range c.args {
				if strings.Contains(arg, "pulls/comments/56") {
					t.Fatalf("touched someone else's comment: %#v", c.args)
				}
			}
		}
		if !hasDelete55 {
			t.Fatal("expected DELETE pulls/comments/55")
		}

		var inlinePost *recordedCall
		for i := range written {
			if containsAll(written[i].args, "POST") && hasArgContaining(written[i].args, "/pulls/42/comments") {
				inlinePost = &written[i]
				break
			}
		}
		if inlinePost == nil {
			t.Fatal("expected inline comment POST")
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(inlinePost.input), &payload); err != nil {
			t.Fatal(err)
		}
		if payload["commit_id"] != testMeta.HeadRefOid || payload["path"] != "src/pay.ts" || payload["line"] != float64(11) || payload["side"] != "RIGHT" {
			t.Fatalf("inline payload = %#v", payload)
		}
		if body, _ := payload["body"].(string); !strings.Contains(body, InlineMarker) {
			t.Fatalf("inline body = %q", body)
		}

		var summaryPatch *recordedCall
		for i := range written {
			if containsAll(written[i].args, "PATCH", "repos/acme/app/issues/comments/77") {
				summaryPatch = &written[i]
				break
			}
		}
		if summaryPatch == nil {
			t.Fatal("expected summary PATCH")
		}
		var summary map[string]any
		if err := json.Unmarshal([]byte(summaryPatch.input), &summary); err != nil {
			t.Fatal(err)
		}
		body, _ := summary["body"].(string)
		if !strings.Contains(body, SummaryMarker) || !strings.Contains(body, "src/other.ts:3") {
			t.Fatalf("summary body = %q", body)
		}
	})

	t.Run("creates a summary comment when the pull request has none yet", func(t *testing.T) {
		calls := withMockedExec(t, routeGithub(nil, nil))
		outcome, err := PublishPullRequestReview(PublishInput{
			Meta:      testMeta,
			Results:   publishResults(),
			DiffIndex: IndexDiffLines(publishDiff),
		})
		if err != nil {
			t.Fatal(err)
		}
		if outcome.SummaryUpdated {
			t.Fatal("expected summaryUpdated=false")
		}
		var summaryPost *recordedCall
		for i := range *calls {
			c := (*calls)[i]
			if containsAll(c.args, "POST") && hasArgContaining(c.args, "/issues/42/comments") {
				summaryPost = &(*calls)[i]
				break
			}
		}
		if summaryPost == nil {
			t.Fatal("expected summary POST")
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(summaryPost.input), &payload); err != nil {
			t.Fatal(err)
		}
		if body, _ := payload["body"].(string); !strings.Contains(body, SummaryMarker) {
			t.Fatalf("summary body = %q", body)
		}
	})

	t.Run("keeps a finding in the summary when GitHub rejects its inline comment", func(t *testing.T) {
		calls := withMockedExec(t, func(args []string, opts execOptions) (string, string, error) {
			call := strings.Join(args, " ")
			if strings.Contains(call, "--paginate") {
				return "[[]]", "", nil
			}
			if strings.Contains(call, "POST") && strings.Contains(call, "/pulls/42/comments") {
				return "", "", errors.New("Unprocessable Entity")
			}
			return "{}", "", nil
		})
		outcome, err := PublishPullRequestReview(PublishInput{
			Meta:      testMeta,
			Results:   publishResults(),
			DiffIndex: IndexDiffLines(publishDiff),
		})
		if err != nil {
			t.Fatal(err)
		}
		if outcome.InlineComments != 0 {
			t.Fatalf("inlineComments = %d", outcome.InlineComments)
		}
		var summaryPost *recordedCall
		for i := range *calls {
			c := (*calls)[i]
			if containsAll(c.args, "POST") && hasArgContaining(c.args, "/issues/42/comments") {
				summaryPost = &(*calls)[i]
				break
			}
		}
		if summaryPost == nil {
			t.Fatal("expected summary POST")
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(summaryPost.input), &payload); err != nil {
			t.Fatal(err)
		}
		if body, _ := payload["body"].(string); !strings.Contains(body, "src/pay.ts:11") {
			t.Fatalf("summary body = %q", body)
		}
	})

	t.Run("posts a failing check run when issues were found", func(t *testing.T) {
		calls := withMockedExec(t, routeGithub(nil, nil))
		err := PostReviewCheckRun(CheckRunInput{
			Meta:    testMeta,
			Results: publishResults(),
			Findings: []ReviewFinding{{
				ReviewName: "review",
				Finding: Finding{
					Severity: SeverityHigh,
					File:     "src/pay.ts",
					Line:     intPtr(11),
					Message:  "amount can be negative",
				},
			}},
		})
		if err != nil {
			t.Fatal(err)
		}
		var post *recordedCall
		for i := range *calls {
			if hasArgContaining((*calls)[i].args, "/check-runs") {
				post = &(*calls)[i]
				break
			}
		}
		if post == nil {
			t.Fatal("expected check-runs POST")
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(post.input), &payload); err != nil {
			t.Fatal(err)
		}
		if payload["name"] != "tnt review" || payload["conclusion"] != "failure" {
			t.Fatalf("payload = %#v", payload)
		}
	})
}

func containsAll(values []string, wanted ...string) bool {
	for _, want := range wanted {
		found := false
		for _, value := range values {
			if value == want {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func hasArgContaining(values []string, fragment string) bool {
	for _, value := range values {
		if strings.Contains(value, fragment) {
			return true
		}
	}
	return false
}
