// 把一次评审写回 pull request：落在 diff 行上的 finding 发行内评论，
// 结果写成一条 sticky 汇总评论（旧评论替换，重复运行只留一份），并可写入 check run。
//
// 来源：extensions/cli/src/commands/review/prComments.ts
package review

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// 标记让本工具发的评论在重跑时能被认出来：汇总评论原地更新，行内评论删旧发新。
const (
	SummaryMarker = "<!-- tnt-review-summary -->"
	InlineMarker  = "<!-- tnt-review-inline -->"
)

// ReviewFinding 是带评审名的 finding。
type ReviewFinding struct {
	ReviewName string  `json:"reviewName"`
	Finding    Finding `json:"finding"`
}

// PublishOutcome 是发布结果。
type PublishOutcome struct {
	InlineComments int  `json:"inlineComments"`
	SummaryUpdated bool `json:"summaryUpdated"`
	Issues         bool `json:"issues"`
}

// SummaryInput 是构建汇总评论的入参。
type SummaryInput struct {
	Meta           PullRequestMeta
	Results        []ReviewResult
	Findings       []ReviewFinding
	InlineComments int
}

// CheckRunInput 是构建/提交 check run 的入参。
type CheckRunInput struct {
	Meta     PullRequestMeta
	Results  []ReviewResult
	Findings []ReviewFinding
}

// PublishInput 是发布评审的入参。
type PublishInput struct {
	Meta      PullRequestMeta
	Results   []ReviewResult
	DiffIndex *DiffLineIndex
}

func ghApi(args []string, input any) (string, error) {
	opts := execOptions{MaxBuffer: 50 * 1024 * 1024}
	if input != nil {
		encoded, err := json.Marshal(input)
		if err != nil {
			return "", err
		}
		text := string(encoded)
		opts.Input = &text
	}
	stdout, stderr, err := execFileSync("gh", append([]string{"api"}, args...), opts)
	if err != nil {
		detail := strings.TrimSpace(stderr)
		if detail != "" {
			return "", errors.New(detail)
		}
		if err.Error() != "" {
			return "", err
		}
		return "", fmt.Errorf("%v", err)
	}
	return stdout, nil
}

type reviewComment struct {
	ID        int                `json:"id"`
	Body      string             `json:"body"`
	CreatedAt string             `json:"created_at"`
	User      *reviewCommentUser `json:"user"`
}

type reviewCommentUser struct {
	Login string `json:"login"`
}

func ghApiList(endpoint string) ([]reviewComment, error) {
	raw, err := ghApi([]string{"--paginate", "--slurp", endpoint}, nil)
	if err != nil {
		return nil, err
	}
	var pages [][]reviewComment
	if err := json.Unmarshal([]byte(raw), &pages); err != nil {
		return nil, err
	}
	flat := make([]reviewComment, 0)
	for _, page := range pages {
		flat = append(flat, page...)
	}
	return flat, nil
}

// CollectReviewFindings 汇总每个评审输出里的 findings（按严重度排序）。
func CollectReviewFindings(results []ReviewResult) []ReviewFinding {
	all := make([]ReviewFinding, 0)
	for _, result := range results {
		parsed := ParseFindings(result.Output)
		if parsed == nil {
			continue
		}
		for _, finding := range OrderFindings(parsed.Findings) {
			all = append(all, ReviewFinding{ReviewName: result.Name, Finding: finding})
		}
	}
	return all
}

// ReviewHasIssues 判定这次评审是否发现问题：有非 pass 的检查或有 finding。
func ReviewHasIssues(results []ReviewResult, findings []ReviewFinding) bool {
	for _, result := range results {
		if result.Status != "pass" {
			return true
		}
	}
	return len(findings) > 0
}

func findingWhere(finding Finding) string {
	path := finding.File
	if strings.HasPrefix(path, "./") {
		path = path[2:]
	}
	if finding.Line != nil && *finding.Line != 0 {
		return fmt.Sprintf("%s:%d", path, *finding.Line)
	}
	return path
}

// BuildInlineBody 生成一条行内评论正文。
func BuildInlineBody(item ReviewFinding) string {
	return fmt.Sprintf("**%s** (%s): %s\n\n%s", item.Finding.Severity, item.ReviewName, item.Finding.Message, InlineMarker)
}

func plural(count int, singular, pluralForm string) string {
	if count == 1 {
		return singular
	}
	return pluralForm
}

// BuildSummaryMarkdown 生成汇总评论正文。
func BuildSummaryMarkdown(input SummaryInput) string {
	issues := ReviewHasIssues(input.Results, input.Findings)
	lines := make([]string, 0)
	verdictText := "passed"
	if issues {
		verdictText = "issues found"
	}

	head := input.Meta.HeadRefOid
	if len(head) > 7 {
		head = head[:7]
	}
	lines = append(lines,
		"## TNT review: "+verdictText,
		"",
		fmt.Sprintf("Commit `%s` · %d %s", head, len(input.Results), plural(len(input.Results), "check", "checks")),
		"",
		"| Check | Result | Time |",
		"| --- | --- | --- |",
	)

	for _, result := range input.Results {
		var verdict string
		switch result.Status {
		case "error":
			verdict = "error"
		case "pass":
			verdict = "passed"
		default:
			count := len(CollectReviewFindings([]ReviewResult{result}))
			if count > 0 {
				verdict = fmt.Sprintf("%d %s", count, plural(count, "finding", "findings"))
			} else {
				verdict = "changes suggested"
			}
		}
		lines = append(lines, fmt.Sprintf("| %s | %s | %.1fs |", result.Name, verdict, result.Duration))
	}

	if len(input.Findings) > 0 {
		lines = append(lines, "", "### Findings", "")
		for _, item := range input.Findings {
			lines = append(lines, fmt.Sprintf("- **%s** `%s` — %s _(%s)_", item.Finding.Severity, findingWhere(item.Finding), item.Finding.Message, item.ReviewName))
		}
	}

	errorsFound := make([]ReviewResult, 0)
	for _, result := range input.Results {
		if result.Status == "error" {
			errorsFound = append(errorsFound, result)
		}
	}
	if len(errorsFound) > 0 {
		lines = append(lines, "", "### Errors", "")
		for _, item := range errorsFound {
			message := item.Error
			if message == "" {
				message = "unknown error"
			}
			lines = append(lines, fmt.Sprintf("- **%s**: %s", item.Name, message))
		}
	}

	if input.InlineComments > 0 {
		lines = append(lines, "",
			fmt.Sprintf("%d %s posted on the diff.", input.InlineComments, plural(input.InlineComments, "inline comment", "inline comments")))
	} else if !issues {
		lines = append(lines, "", "No issues found in the changed lines.")
	}

	return strings.Join(lines, "\n")
}

var (
	viewerLoginCached bool
	cachedViewerLogin *string
)

// currentViewerLogin 取当前认证的 GitHub 登录名，只动本工具自己的评论。
func currentViewerLogin() *string {
	if !viewerLoginCached {
		raw, err := ghApi([]string{"user"}, nil)
		if err == nil {
			var user struct {
				Login string `json:"login"`
			}
			if json.Unmarshal([]byte(raw), &user) == nil && user.Login != "" {
				login := user.Login
				cachedViewerLogin = &login
			} else {
				cachedViewerLogin = nil
			}
		} else {
			cachedViewerLogin = nil
		}
		viewerLoginCached = true
	}
	return cachedViewerLogin
}

func isOwnComment(comment reviewComment, login string) bool {
	return comment.User != nil && comment.User.Login == login
}

func deleteInlineComments(meta PullRequestMeta) error {
	login := currentViewerLogin()
	if login == nil {
		return nil
	}
	existing, err := ghApiList(fmt.Sprintf("repos/%s/%s/pulls/%d/comments?per_page=100", meta.Owner, meta.Repo, meta.Number))
	if err != nil {
		return err
	}
	for _, comment := range existing {
		if !strings.Contains(comment.Body, InlineMarker) {
			continue
		}
		if !isOwnComment(comment, *login) {
			continue
		}
		if _, err := ghApi([]string{
			"--method", "DELETE",
			fmt.Sprintf("repos/%s/%s/pulls/comments/%d", meta.Owner, meta.Repo, comment.ID),
		}, nil); err != nil {
			return err
		}
	}
	return nil
}

func postInlineComment(meta PullRequestMeta, location InlineLocation, body string) error {
	_, err := ghApi([]string{
		"--method", "POST",
		fmt.Sprintf("repos/%s/%s/pulls/%d/comments", meta.Owner, meta.Repo, meta.Number),
		"--input", "-",
	}, map[string]any{
		"commit_id": meta.HeadRefOid,
		"path":      location.Path,
		"line":      location.Line,
		"side":      location.Side,
		"body":      body,
	})
	return err
}

func parseCommentTime(value string) time.Time {
	if value == "" {
		return time.Unix(0, 0)
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Unix(0, 0)
	}
	return parsed
}

func upsertSummaryComment(meta PullRequestMeta, body string) (bool, error) {
	existing, err := ghApiList(fmt.Sprintf("repos/%s/%s/issues/%d/comments?per_page=100", meta.Owner, meta.Repo, meta.Number))
	if err != nil {
		return false, err
	}
	login := currentViewerLogin()
	owned := make([]reviewComment, 0)
	for _, comment := range existing {
		if !strings.Contains(comment.Body, SummaryMarker) {
			continue
		}
		if login != nil && !isOwnComment(comment, *login) {
			continue
		}
		owned = append(owned, comment)
	}
	sort.SliceStable(owned, func(i, j int) bool {
		return parseCommentTime(owned[j].CreatedAt).Before(parseCommentTime(owned[i].CreatedAt))
	})

	if len(owned) == 0 {
		if _, err := ghApi([]string{
			"--method", "POST",
			fmt.Sprintf("repos/%s/%s/issues/%d/comments", meta.Owner, meta.Repo, meta.Number),
			"--input", "-",
		}, map[string]any{"body": body}); err != nil {
			return false, err
		}
		return false, nil
	}

	keep := owned[0]
	if _, err := ghApi([]string{
		"--method", "PATCH",
		fmt.Sprintf("repos/%s/%s/issues/comments/%d", meta.Owner, meta.Repo, keep.ID),
		"--input", "-",
	}, map[string]any{"body": body}); err != nil {
		return false, err
	}
	for _, extra := range owned[1:] {
		if _, err := ghApi([]string{
			"--method", "DELETE",
			fmt.Sprintf("repos/%s/%s/issues/comments/%d", meta.Owner, meta.Repo, extra.ID),
		}, nil); err != nil {
			return false, err
		}
	}
	return true, nil
}

// PublishPullRequestReview 把一次评审写回 PR：能挂到 diff 行的 finding 发成行内评论，
// 汇总成一条 sticky issue 评论，旧评论替换掉。
func PublishPullRequestReview(input PublishInput) (PublishOutcome, error) {
	findings := CollectReviewFindings(input.Results)

	if err := deleteInlineComments(input.Meta); err != nil {
		return PublishOutcome{}, err
	}

	inlineComments := 0
	for _, item := range findings {
		location := LocateFinding(input.DiffIndex, item.Finding)
		if location == nil {
			continue
		}
		// GitHub 拒绝的行内评论（如过期位置）仍在汇总里，汇总必须完整。
		if err := postInlineComment(input.Meta, *location, BuildInlineBody(item)); err != nil {
			continue
		}
		inlineComments++
	}

	markdown := BuildSummaryMarkdown(SummaryInput{
		Meta:           input.Meta,
		Results:        input.Results,
		Findings:       findings,
		InlineComments: inlineComments,
	})
	summaryUpdated, err := upsertSummaryComment(input.Meta, SummaryMarker+"\n"+markdown)
	if err != nil {
		return PublishOutcome{}, err
	}

	return PublishOutcome{
		InlineComments: inlineComments,
		SummaryUpdated: summaryUpdated,
		Issues:         ReviewHasIssues(input.Results, findings),
	}, nil
}

// CheckRunOutput 是 check run 的输出段。
type CheckRunOutput struct {
	Title   string `json:"title"`
	Summary string `json:"summary"`
}

// CheckRunPayload 是 GitHub check run 的请求体。
type CheckRunPayload struct {
	Name       string         `json:"name"`
	HeadSHA    string         `json:"head_sha"`
	Status     string         `json:"status"`
	Conclusion string         `json:"conclusion"`
	Output     CheckRunOutput `json:"output"`
}

// BuildCheckRunPayload 生成 check run 请求体。
func BuildCheckRunPayload(input CheckRunInput) CheckRunPayload {
	issues := ReviewHasIssues(input.Results, input.Findings)
	summary := BuildSummaryMarkdown(SummaryInput{
		Meta:           input.Meta,
		Results:        input.Results,
		Findings:       input.Findings,
		InlineComments: 0,
	})
	if jsLength(summary) > 60000 {
		summary = jsSlice(summary, 60000)
	}
	conclusion := "success"
	title := "TNT review passed"
	if issues {
		conclusion = "failure"
		title = "TNT review found issues"
	}
	return CheckRunPayload{
		Name:       "tnt review",
		HeadSHA:    input.Meta.HeadRefOid,
		Status:     "completed",
		Conclusion: conclusion,
		Output: CheckRunOutput{
			Title:   title,
			Summary: summary,
		},
	}
}

// PostReviewCheckRun 提交 tnt review 的 check run。
func PostReviewCheckRun(input CheckRunInput) error {
	_, err := ghApi([]string{
		"--method", "POST",
		fmt.Sprintf("repos/%s/%s/check-runs", input.Meta.Owner, input.Meta.Repo),
		"--input", "-",
	}, BuildCheckRunPayload(input))
	return err
}
