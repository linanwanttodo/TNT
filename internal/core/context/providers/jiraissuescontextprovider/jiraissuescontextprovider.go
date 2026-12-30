// Jira Issues 上下文提供者：按 issue key 取详情与评论，并在子菜单列出分配给我的 issue。
//
// 来源：core/context/providers/JiraIssuesContextProvider/index.ts
package jiraissuescontextprovider

import (
	"context"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	ctxpkg "github.com/linanwanttodo/TNT/internal/core/context"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// JiraIssuesContextProvider 提供 Jira issue 内容。
type JiraIssuesContextProvider struct {
	*ctxpkg.BaseContextProvider
}

// Description 是 jira 提供者的静态描述。
var Description = core.ContextProviderDescription{
	Title:        "jira",
	DisplayTitle: "Jira Issues",
	Description:  "Reference Jira issues",
	Type:         core.ContextProviderTypeSubmenu,
}

// NewJiraIssuesContextProvider 创建 jira 提供者。
func NewJiraIssuesContextProvider(options map[string]any) *JiraIssuesContextProvider {
	return &JiraIssuesContextProvider{
		BaseContextProvider: ctxpkg.NewBaseContextProvider(options, Description),
	}
}

// DeprecationMessage 返回弃用提示。
func (p *JiraIssuesContextProvider) DeprecationMessage() *string {
	message := "The Jira issues context provider is now deprecated and will be removed in a later version. Please consider using the official Atlassian MCP server atlassian.com/platform/remote-mcp-server."
	return &message
}

func optionString(options map[string]any, key string) string {
	if options == nil {
		return ""
	}
	value, _ := options[key].(string)
	return value
}

func (p *JiraIssuesContextProvider) getAPI() *JiraClient {
	return NewJiraClient(JiraClientOptions{
		Domain:     optionString(p.Options, "domain"),
		Username:   optionString(p.Options, "email"),
		Password:   optionString(p.Options, "token"),
		IssueQuery: optionString(p.Options, "issueQuery"),
		APIVersion: optionString(p.Options, "apiVersion"),
		MaxResults: optionString(p.Options, "maxResults"),
	})
}

// GetContextItems 读取单个 issue 并拼成 markdown。
func (p *JiraIssuesContextProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	api := p.getAPI()
	issue, err := api.Issue(query, jiraFetchFunc(extras.Fetch))
	if err != nil {
		return nil, err
	}

	description := "No description"
	if issue.Description != nil {
		description = *issue.Description
	}
	parts := []string{
		"# Jira Issue " + issue.Key + ": " + issue.Summary,
		"## Description",
		description,
	}
	if len(issue.Comments) > 0 {
		parts = append(parts, "## Comments")
		for _, comment := range issue.Comments {
			parts = append(parts, "### "+comment.Author.DisplayName+" on "+comment.Created+"\n\n"+comment.Body)
		}
	}

	return []core.ContextItem{{
		Name:        issue.Key + ": " + issue.Summary,
		Content:     strings.Join(parts, "\n\n"),
		Description: issue.Key,
	}}, nil
}

// LoadSubmenuItems 列出 issue；出错时记录日志并返回空列表。
func (p *JiraIssuesContextProvider) LoadSubmenuItems(ctx context.Context, args core.LoadSubmenuItemsArgs) ([]core.ContextSubmenuItem, error) {
	api := p.getAPI()
	issues, err := api.ListIssues(jiraFetchFunc(args.Fetch))
	if err != nil {
		util.Logger.Error(err, "Unable to get jira tickets:")
		return []core.ContextSubmenuItem{}, nil
	}
	items := make([]core.ContextSubmenuItem, 0, len(issues))
	for _, issue := range issues {
		items = append(items, core.ContextSubmenuItem{
			ID:          issue.ID,
			Title:       issue.Key + ": " + issue.Summary,
			Description: "",
		})
	}
	return items, nil
}
