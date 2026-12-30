// `tnt checks`：列出 PR 的检查状态（含差异），或批量接受/拒绝待处理建议。
//
// 来源：extensions/cli/src/commands/checks.ts
package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// CheckStatus 是单个检查项的状态。
type CheckStatus struct {
	Name             string  `json:"name"`
	State            string  `json:"state"` // pending | success | failure
	Description      string  `json:"description"`
	SessionID        string  `json:"sessionId"`
	CommitMessage    *string `json:"commitMessage"`
	SuggestionStatus *string `json:"suggestionStatus"`
	AgentStatus      string  `json:"agentStatus"`
}

// ChecksStatusResponse 是检查状态接口的响应。
type ChecksStatusResponse struct {
	Checks         []CheckStatus `json:"checks"`
	PullRequestURL string        `json:"pullRequestUrl"`
}

var (
	checksHTTPSRemote = regexp.MustCompile(`github\.com/([^/]+)/([^/.]+?)(?:\.git)?$`)
	checksSSHRemote   = regexp.MustCompile(`github\.com:([^/]+)/([^/.]+?)(?:\.git)?$`)
	ownerRepoSegment  = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

// parseOwnerRepo 从 git remote URL 解析 owner/repo，支持 HTTPS 与 SSH 两种写法。
func parseOwnerRepo(remoteURL string) (owner, repo string, ok bool) {
	if match := checksHTTPSRemote.FindStringSubmatch(remoteURL); match != nil {
		return validOwnerRepo(match[1], match[2])
	}
	if match := checksSSHRemote.FindStringSubmatch(remoteURL); match != nil {
		return validOwnerRepo(match[1], match[2])
	}
	return "", "", false
}

// validOwnerRepo 检查 owner/repo 两段路径的形状，避免把 git remote 里的内容
// 直接插进 API 请求 URL。
func validOwnerRepo(owner, repo string) (string, string, bool) {
	if !ownerRepoSegment.MatchString(owner) || !ownerRepoSegment.MatchString(repo) {
		return "", "", false
	}
	return owner, repo, true
}

// detectPRURL 用 GitHub API 从当前分支自动检测 PR URL。
func detectPRURL() string {
	branch := utils.GetGitBranch()
	if branch == nil || *branch == "" {
		return ""
	}
	remoteURL := utils.GetGitRemoteURL()
	if remoteURL == nil || *remoteURL == "" {
		return ""
	}
	owner, repo, ok := parseOwnerRepo(*remoteURL)
	if !ok {
		return ""
	}
	endpoint := fmt.Sprintf("https://api.github.com/repos/%s/%s/pulls?head=%s:%s&state=open",
		owner, repo, owner, *branch)
	request, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return ""
	}
	request.Header.Set("Accept", "application/vnd.github.v3+json")
	if token := os.Getenv("GITHUB_TOKEN"); token != "" {
		request.Header.Set("Authorization", "token "+token)
	}
	client := &http.Client{Timeout: 10 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		util.SessionLog.Debug(fmt.Sprintf("Failed to detect PR URL: %v", err), nil)
		return ""
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		util.SessionLog.Debug(fmt.Sprintf("GitHub API returned %d", response.StatusCode), nil)
		return ""
	}
	var prs []struct {
		HTMLURL string `json:"html_url"`
	}
	if err := json.NewDecoder(response.Body).Decode(&prs); err != nil {
		return ""
	}
	if len(prs) > 0 {
		return prs[0].HTMLURL
	}
	return ""
}

// resolvePRURL 从参数或 git 自动检测得到 PR URL。
func resolvePRURL(prURLArg *string) (string, error) {
	if prURLArg != nil && *prURLArg != "" {
		return *prURLArg, nil
	}
	fmt.Println(i18n.T("checks.detecting", nil))
	detected := detectPRURL()
	if detected == "" {
		fmt.Fprintln(os.Stderr, i18n.T("checks.noPr", nil))
		utils.GracefulExit(1)
		return "", fmt.Errorf("unreachable")
	}
	fmt.Println(i18n.T("checks.foundPr", map[string]any{"url": detected}))
	return detected, nil
}

var checkStateIcons = map[string]string{
	"success": "\u2714",
	"failure": "\u2716",
	"pending": "\u25CB",
}

// printCheckDiff 拉取检查的差异并缩进打印在检查输出下。
func printCheckDiff(check CheckStatus) {
	response, err := utils.Get[struct {
		Diff string `json:"diff"`
	}](context.Background(), fmt.Sprintf("agents/%s/diff", check.SessionID), nil)
	if err != nil {
		util.SessionLog.Debug(fmt.Sprintf("Failed to fetch diff for %s: %v", check.SessionID, err), nil)
		return
	}
	if response.Data.Diff == "" {
		return
	}
	fmt.Printf("\n%s\n", i18n.T("checks.diff", nil))
	for _, line := range strings.Split(response.Data.Diff, "\n") {
		fmt.Printf("   %s\n", line)
	}
}

func fetchChecksStatus(prURL string) ([]CheckStatus, error) {
	response, err := utils.Get[ChecksStatusResponse](context.Background(),
		"api/checks/status?pullRequestUrl="+url.QueryEscape(prURL), nil)
	if err != nil {
		return nil, err
	}
	return response.Data.Checks, nil
}

// listChecks 列出 PR 的检查状态，并为有提交的检查打印差异。
func listChecks(prURL string) error {
	checks, err := fetchChecksStatus(prURL)
	if err != nil {
		return err
	}
	if len(checks) == 0 {
		fmt.Println(i18n.T("checks.none", nil))
		return nil
	}
	fmt.Println(i18n.T("checks.header", map[string]any{"url": prURL}))
	for _, check := range checks {
		icon := checkStateIcons[check.State]
		if icon == "" {
			icon = "?"
		}
		fmt.Printf("%s  %s\n", icon, check.Name)
		fmt.Printf("   %s\n", check.Description)
		if check.CommitMessage != nil && *check.CommitMessage != "" {
			fmt.Println(i18n.T("checks.commit", map[string]any{"message": *check.CommitMessage}))
		}
		if check.SuggestionStatus != nil && *check.SuggestionStatus != "" {
			fmt.Println(i18n.T("checks.suggestion", map[string]any{"status": *check.SuggestionStatus}))
		}
		if check.CommitMessage != nil && *check.CommitMessage != "" {
			printCheckDiff(check)
		}
		fmt.Println()
	}

	pending, failures, successes := 0, 0, 0
	for _, check := range checks {
		switch check.State {
		case "pending":
			pending++
		case "failure":
			failures++
		case "success":
			successes++
		}
	}
	fmt.Println(FormatChecksSummary(ChecksSummaryCounts{
		Successes: successes,
		Failures:  failures,
		Pending:   pending,
	}))
	// 退出码：0=全部通过，1=有失败，2=仍有待处理
	if failures > 0 {
		utils.GracefulExit(1)
	} else if pending > 0 {
		utils.GracefulExit(2)
	}
	return nil
}

func pendingSuggestions(checks []CheckStatus) []CheckStatus {
	pending := []CheckStatus{}
	for _, check := range checks {
		if check.SuggestionStatus != nil && *check.SuggestionStatus == "pending" &&
			check.CommitMessage != nil && *check.CommitMessage != "" {
			pending = append(pending, check)
		}
	}
	return pending
}

// acceptChecks 接受 PR 上所有待处理建议。
func acceptChecks(prURL string) error {
	checks, err := fetchChecksStatus(prURL)
	if err != nil {
		return err
	}
	pending := pendingSuggestions(checks)
	if len(pending) == 0 {
		fmt.Println(i18n.T("checks.noPendingAccept", nil))
		return nil
	}
	fmt.Println(i18n.T("checks.accepting", map[string]any{"count": len(pending)}))
	for _, check := range pending {
		if _, err := utils.Post[any](context.Background(), fmt.Sprintf("agents/%s/accept", check.SessionID), nil, nil); err != nil {
			fmt.Fprintln(os.Stderr, i18n.T("checks.acceptFailed", map[string]any{
				"name":    check.Name,
				"message": err.Error(),
			}))
			continue
		}
		fmt.Println(i18n.T("checks.accepted", map[string]any{"name": check.Name}))
	}
	return nil
}

// rejectChecks 拒绝 PR 上所有待处理建议。
func rejectChecks(prURL string) error {
	checks, err := fetchChecksStatus(prURL)
	if err != nil {
		return err
	}
	pending := pendingSuggestions(checks)
	if len(pending) == 0 {
		fmt.Println(i18n.T("checks.noPendingReject", nil))
		return nil
	}
	fmt.Println(i18n.T("checks.rejecting", map[string]any{"count": len(pending)}))
	for _, check := range pending {
		if _, err := utils.Post[any](context.Background(), fmt.Sprintf("agents/%s/reject", check.SessionID), nil, nil); err != nil {
			fmt.Fprintln(os.Stderr, i18n.T("checks.rejectFailed", map[string]any{
				"name":    check.Name,
				"message": err.Error(),
			}))
			continue
		}
		fmt.Println(i18n.T("checks.rejected", map[string]any{"name": check.Name}))
	}
	return nil
}

// ChecksSummaryCounts 是一次运行里各状态的检查数量。
type ChecksSummaryCounts struct {
	Successes int
	Failures  int
	Pending   int
}

// FormatChecksSummary 渲染一行汇总，只列出出现过的计数；单独成函数便于测试措辞。
func FormatChecksSummary(counts ChecksSummaryCounts) string {
	parts := []string{}
	if counts.Successes > 0 {
		parts = append(parts, i18n.T("checks.summary.passed", map[string]any{"count": counts.Successes}))
	}
	if counts.Failures > 0 {
		parts = append(parts, i18n.T("checks.summary.failing", map[string]any{"count": counts.Failures}))
	}
	if counts.Pending > 0 {
		parts = append(parts, i18n.T("checks.summary.pending", map[string]any{"count": counts.Pending}))
	}
	return strings.Join(parts, ", ")
}

// Checks 是 `tnt checks` 的入口。
func Checks(actionOrURL, prURLArg *string) error {
	classified := ClassifyChecksArgument(actionOrURL, prURLArg)
	prURL, err := resolvePRURL(classified.PrURL)
	if err != nil {
		return err
	}
	var actionErr error
	switch classified.Action {
	case ChecksActionAccept:
		actionErr = acceptChecks(prURL)
	case ChecksActionReject:
		actionErr = rejectChecks(prURL)
	default:
		actionErr = listChecks(prURL)
	}
	if actionErr != nil {
		var authErr *utils.AuthenticationRequiredError
		if asAuthRequiredError(actionErr, &authErr) {
			fmt.Fprintln(os.Stderr, authErr.Message)
			utils.GracefulExit(1)
		}
		return actionErr
	}
	return nil
}

func asAuthRequiredError(err error, target **utils.AuthenticationRequiredError) bool {
	if typed, ok := err.(*utils.AuthenticationRequiredError); ok {
		*target = typed
		return true
	}
	return false
}

var _ = io.Discard
