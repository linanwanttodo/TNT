// PR 评审汇总/行内评论/check run 载荷构建的 parity 测试。
// 来源：extensions/cli/src/commands/review/prComments.test.ts
package review

import (
	"strings"
	"testing"
)

var testMeta = PullRequestMeta{
	Number:      42,
	URL:         "https://github.com/acme/app/pull/42",
	Title:       "Add payments",
	BaseRefName: "main",
	HeadRefName: "payments",
	HeadRefOid:  "abcdef1234567890",
	Owner:       "acme",
	Repo:        "app",
}

func testReviewResult(overrides ...func(*ReviewResult)) ReviewResult {
	result := ReviewResult{
		Agent:    ".tnt/agents/review.md",
		Name:     "review",
		Status:   "pass",
		Patch:    "",
		Output:   "",
		Duration: 1.2,
	}
	for _, apply := range overrides {
		apply(&result)
	}
	return result
}

const findingsOutput = `Looks mostly fine.

<tnt-findings>
high|src/pay.ts:12|amount can be negative
low|src/pay.ts|rename b
</tnt-findings>`

func TestCollectingFindingsAndVerdict(t *testing.T) {
	t.Run("reads the findings block of every check", func(t *testing.T) {
		found := CollectReviewFindings([]ReviewResult{
			testReviewResult(func(r *ReviewResult) { r.Status = "fail"; r.Output = findingsOutput }),
			testReviewResult(func(r *ReviewResult) { r.Name = "security"; r.Output = "no block here" }),
		})
		got := make([]string, 0, len(found))
		for _, item := range found {
			got = append(got, item.ReviewName+":"+string(item.Finding.Severity))
		}
		if len(got) != 2 || got[0] != "review:high" || got[1] != "review:low" {
			t.Fatalf("found = %#v", got)
		}
	})

	t.Run("treats findings without a patch as issues", func(t *testing.T) {
		results := []ReviewResult{testReviewResult(func(r *ReviewResult) { r.Output = findingsOutput })}
		if !ReviewHasIssues(results, CollectReviewFindings(results)) {
			t.Fatal("expected issues")
		}
	})

	t.Run("passes when every check passed with no findings", func(t *testing.T) {
		results := []ReviewResult{testReviewResult(func(r *ReviewResult) { r.Output = "all good" })}
		if ReviewHasIssues(results, CollectReviewFindings(results)) {
			t.Fatal("expected no issues")
		}
	})

	t.Run("treats an errored check as issues", func(t *testing.T) {
		results := []ReviewResult{testReviewResult(func(r *ReviewResult) {
			r.Status = "error"
			r.Error = "boom"
		})}
		if !ReviewHasIssues(results, CollectReviewFindings(results)) {
			t.Fatal("expected issues")
		}
	})
}

func TestSummaryAndInlineComments(t *testing.T) {
	t.Run("writes one summary with a table, findings and the verdict", func(t *testing.T) {
		results := []ReviewResult{
			testReviewResult(func(r *ReviewResult) {
				r.Status = "fail"
				r.Output = findingsOutput
				r.Duration = 2
			}),
			testReviewResult(func(r *ReviewResult) {
				r.Name = "security"
				r.Duration = 1.5
			}),
		}
		findings := CollectReviewFindings(results)
		body := BuildSummaryMarkdown(SummaryInput{
			Meta:           testMeta,
			Results:        results,
			Findings:       findings,
			InlineComments: 1,
		})
		for _, want := range []string{
			"## TNT review: issues found",
			"| review | 2 findings | 2.0s |",
			"| security | passed | 1.5s |",
			"**high** `src/pay.ts:12`",
			"`src/pay.ts`",
			"1 inline comment posted on the diff.",
		} {
			if !strings.Contains(body, want) {
				t.Fatalf("summary missing %q:\n%s", want, body)
			}
		}
		if strings.Contains(body, SummaryMarker) {
			t.Fatal("summary body must not carry the marker itself")
		}
	})

	t.Run("says passed when nothing was found", func(t *testing.T) {
		body := BuildSummaryMarkdown(SummaryInput{
			Meta:           testMeta,
			Results:        []ReviewResult{testReviewResult()},
			Findings:       []ReviewFinding{},
			InlineComments: 0,
		})
		if !strings.Contains(body, "## TNT review: passed") {
			t.Fatalf("summary:\n%s", body)
		}
		if !strings.Contains(body, "No issues found in the changed lines.") {
			t.Fatalf("summary:\n%s", body)
		}
	})

	t.Run("marks each inline comment so a re-run can find it", func(t *testing.T) {
		body := BuildInlineBody(ReviewFinding{
			ReviewName: "review",
			Finding: Finding{
				Severity: SeverityHigh,
				File:     "src/pay.ts",
				Line:     intPtr(12),
				Message:  "amount can be negative",
			},
		})
		if !strings.Contains(body, "**high** (review): amount can be negative") {
			t.Fatalf("inline body = %q", body)
		}
		if !strings.Contains(body, InlineMarker) {
			t.Fatalf("inline body missing marker: %q", body)
		}
	})
}

func TestCheckRunPayload(t *testing.T) {
	t.Run("fails the check when issues were found", func(t *testing.T) {
		results := []ReviewResult{testReviewResult(func(r *ReviewResult) {
			r.Status = "fail"
			r.Output = findingsOutput
		})}
		payload := BuildCheckRunPayload(CheckRunInput{
			Meta:     testMeta,
			Results:  results,
			Findings: CollectReviewFindings(results),
		})
		if payload.Name != "tnt review" || payload.HeadSHA != testMeta.HeadRefOid || payload.Status != "completed" || payload.Conclusion != "failure" {
			t.Fatalf("payload = %#v", payload)
		}
	})

	t.Run("succeeds the check when the review passed", func(t *testing.T) {
		payload := BuildCheckRunPayload(CheckRunInput{
			Meta:     testMeta,
			Results:  []ReviewResult{testReviewResult()},
			Findings: []ReviewFinding{},
		})
		if payload.Conclusion != "success" {
			t.Fatalf("conclusion = %q", payload.Conclusion)
		}
	})
}
