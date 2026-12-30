// Jira REST 客户端：读取 issue（含评论）与按 JQL 列出 issue；ADF 正文转换 markdown。
//
// 来源：core/context/providers/JiraIssuesContextProvider/JiraClient.ts
package jiraissuescontextprovider

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// JiraClientOptions 是 Jira 客户端配置。
type JiraClientOptions struct {
	Domain     string
	Username   string
	Password   string
	IssueQuery string
	APIVersion string
	MaxResults string
}

// Comment 是转换后的 issue 评论。
type Comment struct {
	Created string       `json:"created"`
	Updated string       `json:"updated"`
	Author  JiraCommentA `json:"author"`
	Body    string       `json:"body"`
}

// JiraCommentA 是评论/issue 作者信息。
type JiraCommentA struct {
	EmailAddress string `json:"emailAddress"`
	DisplayName  string `json:"displayName"`
}

// Issue 是转换后的 Jira issue。
type Issue struct {
	Key         string    `json:"key"`
	Summary     string    `json:"summary"`
	Description *string   `json:"description,omitempty"`
	Comments    []Comment `json:"comments"`
}

// QueryResult 是列表查询里的 issue 摘要。
type QueryResult struct {
	ID      string `json:"id"`
	Key     string `json:"key"`
	Summary string `json:"summary"`
}

// JiraClient 访问 Jira REST API。
type JiraClient struct {
	options    JiraClientOptions
	baseURL    string
	authHeader map[string]string
}

// NewJiraClient 用默认值填充选项并计算 baseURL 与认证头。
func NewJiraClient(options JiraClientOptions) *JiraClient {
	if options.IssueQuery == "" {
		options.IssueQuery = "assignee = currentUser() AND resolution = Unresolved order by updated DESC"
	}
	if options.APIVersion == "" {
		options.APIVersion = "3"
	}
	if options.MaxResults == "" {
		options.MaxResults = "50"
	}
	client := &JiraClient{
		options: options,
		baseURL: fmt.Sprintf("https://%s/rest/api/%s", options.Domain, options.APIVersion),
	}
	if options.Username != "" {
		encoded := base64.StdEncoding.EncodeToString([]byte(options.Username + ":" + options.Password))
		client.authHeader = map[string]string{"Authorization": "Basic " + encoded}
	} else {
		client.authHeader = map[string]string{"Authorization": "Bearer " + options.Password}
	}
	return client
}

// jiraFetchFunc 是注入的 fetch（与 core.FetchFunction 同签名）。
type jiraFetchFunc func(target string, init any) (any, error)

// jiraResponse 是 fetch 返回值的最小响应视图。
type jiraResponse struct {
	OK         bool
	Status     int
	StatusText string
	Text       string
	JSON       any
}

func (r jiraResponse) decodeJSON(target any) error {
	if r.JSON != nil {
		encoded, err := json.Marshal(r.JSON)
		if err != nil {
			return err
		}
		return json.Unmarshal(encoded, target)
	}
	return json.Unmarshal([]byte(r.Text), target)
}

func normalizeJiraFetchResult(raw any) (jiraResponse, error) {
	switch value := raw.(type) {
	case *http.Response:
		if value == nil {
			return jiraResponse{}, errors.New("empty response")
		}
		defer value.Body.Close()
		payload, err := io.ReadAll(value.Body)
		if err != nil {
			return jiraResponse{}, err
		}
		return jiraResponse{
			OK:         value.StatusCode >= 200 && value.StatusCode < 300,
			Status:     value.StatusCode,
			StatusText: value.Status,
			Text:       string(payload),
		}, nil
	case map[string]any:
		response := jiraResponse{OK: true, Status: 200}
		if ok, exists := value["ok"].(bool); exists {
			response.OK = ok
		}
		if status, ok := value["status"].(float64); ok {
			response.Status = int(status)
		} else if status, ok := value["status"].(int); ok {
			response.Status = status
		}
		if statusText, ok := value["statusText"].(string); ok {
			response.StatusText = statusText
		}
		if text, ok := value["text"].(string); ok {
			response.Text = text
			return response, nil
		}
		if jsonValue, exists := value["json"]; exists {
			response.JSON = jsonValue
			encoded, _ := json.Marshal(jsonValue)
			response.Text = string(encoded)
			return response, nil
		}
		if body, ok := value["body"].(string); ok {
			response.Text = body
			return response, nil
		}
		response.JSON = value
		encoded, _ := json.Marshal(value)
		response.Text = string(encoded)
		return response, nil
	case string:
		return jiraResponse{OK: true, Status: 200, Text: value}, nil
	default:
		encoded, _ := json.Marshal(value)
		return jiraResponse{OK: true, Status: 200, JSON: value, Text: string(encoded)}, nil
	}
}

func jiraFetch(customFetch jiraFetchFunc, target string, headers map[string]string) (jiraResponse, error) {
	if customFetch == nil {
		return jiraResponse{}, errors.New("no fetch function available")
	}
	raw, err := customFetch(target, map[string]any{"method": "GET", "headers": headers})
	if err != nil {
		return jiraResponse{}, err
	}
	return normalizeJiraFetchResult(raw)
}

func (c *JiraClient) requestHeaders() map[string]string {
	headers := map[string]string{"Content-Type": "application/json"}
	for key, value := range c.authHeader {
		headers[key] = value
	}
	return headers
}

// Issue 读取单个 issue 并转换成结构化结果。
func (c *JiraClient) Issue(issueID string, customFetch jiraFetchFunc) (Issue, error) {
	result := Issue{}
	response, err := jiraFetch(customFetch, c.baseURL+"/issue/"+issueID+"?fields=description,comment,summary", c.requestHeaders())
	if err != nil {
		return result, err
	}

	var raw struct {
		Key    string `json:"key"`
		Fields struct {
			Summary     string          `json:"summary"`
			Description json.RawMessage `json:"description"`
			Comment     *struct {
				Total    int `json:"total"`
				Comments []struct {
					Created string          `json:"created"`
					Updated string          `json:"updated"`
					Author  JiraCommentA    `json:"author"`
					Body    json.RawMessage `json:"body"`
				} `json:"comments"`
			} `json:"comment"`
		} `json:"fields"`
	}
	if err := response.decodeJSON(&raw); err != nil {
		return result, err
	}

	result.Key = raw.Key
	result.Summary = raw.Fields.Summary

	description := ""
	trimmedDesc := strings.TrimSpace(string(raw.Fields.Description))
	if trimmedDesc != "" && trimmedDesc != "null" {
		var asString string
		if err := json.Unmarshal(raw.Fields.Description, &asString); err == nil {
			description = asString
		} else {
			var asADF any
			if err := json.Unmarshal(raw.Fields.Description, &asADF); err == nil {
				description = ADFToMarkdown(asADF)
			}
		}
	}
	result.Description = &description

	result.Comments = []Comment{}
	if raw.Fields.Comment != nil {
		for _, comment := range raw.Fields.Comment.Comments {
			body := ""
			trimmed := strings.TrimSpace(string(comment.Body))
			if trimmed != "" && trimmed != "null" {
				var asString string
				if err := json.Unmarshal(comment.Body, &asString); err == nil {
					body = asString
				} else {
					var asADF any
					if err := json.Unmarshal(comment.Body, &asADF); err == nil {
						body = ADFToMarkdown(asADF)
					}
				}
			}
			result.Comments = append(result.Comments, Comment{
				Body:    body,
				Author:  comment.Author,
				Created: comment.Created,
				Updated: comment.Updated,
			})
		}
	}
	return result, nil
}

// ListIssues 按 JQL 列出 issue；非 200 时记录告警并返回空列表（与 TS 相同）。
func (c *JiraClient) ListIssues(customFetch jiraFetchFunc) ([]QueryResult, error) {
	query := url.Values{}
	query.Set("fields", "summary")
	query.Set("jql", c.options.IssueQuery)
	query.Set("maxResults", c.options.MaxResults)
	target := c.baseURL + "/search?" + query.Encode()

	response, err := jiraFetch(customFetch, target, c.requestHeaders())
	if err != nil {
		return nil, err
	}
	if response.Status == 500 {
		util.Logger.Warn("Unable to get Jira tickets. You may need to set 'apiVersion': 2 in your config.json. See the configuration reference here: https://github.com/linanwanttodo/TNT/tree/main/docs/cli/configuration.mdx\n\n" + response.Text)
		return []QueryResult{}, nil
	}
	if response.Status != 200 {
		util.Logger.Warn("Unable to get Jira tickets: " + response.Text)
		return []QueryResult{}, nil
	}

	var data struct {
		Issues []struct {
			ID     string `json:"id"`
			Key    string `json:"key"`
			Fields struct {
				Summary string `json:"summary"`
			} `json:"fields"`
		} `json:"issues"`
	}
	if err := response.decodeJSON(&data); err != nil {
		return nil, err
	}
	results := make([]QueryResult, 0, len(data.Issues))
	for _, issue := range data.Issues {
		results = append(results, QueryResult{
			ID:      issue.ID,
			Key:     issue.Key,
			Summary: issue.Fields.Summary,
		})
	}
	return results, nil
}

// ADFToMarkdown 把 Atlassian Document Format（JSON）粗略转成 markdown 文本。
// shortcut: 第三方库 adf-to-md 无 Go 等价依赖，这里覆盖段落/标题/列表/代码/引用/文本样式；
// 遇到复杂节点（表格、媒体等）按子节点文本拼接，需要完整支持时再换专用库。
func ADFToMarkdown(node any) string {
	switch value := node.(type) {
	case string:
		return value
	case []any:
		parts := make([]string, 0, len(value))
		for _, child := range value {
			parts = append(parts, ADFToMarkdown(child))
		}
		return strings.Join(parts, "\n")
	case map[string]any:
		nodeType, _ := value["type"].(string)
		content := value["content"]
		renderChildren := func() string {
			children, ok := content.([]any)
			if !ok {
				return ""
			}
			parts := make([]string, 0, len(children))
			for _, child := range children {
				parts = append(parts, ADFToMarkdown(child))
			}
			return strings.Join(parts, "\n\n")
		}
		switch nodeType {
		case "doc":
			return renderChildren()
		case "paragraph":
			if children, ok := content.([]any); ok {
				var builder strings.Builder
				for _, child := range children {
					builder.WriteString(ADFToMarkdown(child))
				}
				return builder.String() + "\n"
			}
			return ""
		case "heading":
			level := 1
			if attrs, ok := value["attrs"].(map[string]any); ok {
				if raw, ok := attrs["level"].(float64); ok {
					level = int(raw)
				}
			}
			if level < 1 {
				level = 1
			}
			if level > 6 {
				level = 6
			}
			text := ""
			if children, ok := content.([]any); ok {
				var builder strings.Builder
				for _, child := range children {
					builder.WriteString(ADFToMarkdown(child))
				}
				text = builder.String()
			}
			return strings.Repeat("#", level) + " " + text
		case "text":
			text, _ := value["text"].(string)
			if marks, ok := value["marks"].([]any); ok {
				for _, rawMark := range marks {
					mark, ok := rawMark.(map[string]any)
					if !ok {
						continue
					}
					markType, _ := mark["type"].(string)
					switch markType {
					case "code":
						text = "`" + text + "`"
					case "strong":
						text = "**" + text + "**"
					case "em":
						text = "*" + text + "*"
					case "strike":
						text = "~~" + text + "~~"
					case "link":
						if attrs, ok := mark["attrs"].(map[string]any); ok {
							if href, ok := attrs["href"].(string); ok {
								text = "[" + text + "](" + href + ")"
							}
						}
					}
				}
			}
			return text
		case "hardBreak":
			return "\n"
		case "codeBlock":
			text := ""
			if children, ok := content.([]any); ok {
				var builder strings.Builder
				for _, child := range children {
					builder.WriteString(ADFToMarkdown(child))
				}
				text = builder.String()
			}
			return "```\n" + strings.TrimSuffix(text, "\n") + "\n```"
		case "bulletList":
			children, _ := content.([]any)
			lines := make([]string, 0, len(children))
			for _, child := range children {
				lines = append(lines, "- "+strings.TrimSpace(ADFToMarkdown(child)))
			}
			return strings.Join(lines, "\n")
		case "orderedList":
			children, _ := content.([]any)
			lines := make([]string, 0, len(children))
			for i, child := range children {
				lines = append(lines, fmt.Sprintf("%d. %s", i+1, strings.TrimSpace(ADFToMarkdown(child))))
			}
			return strings.Join(lines, "\n")
		case "listItem":
			return strings.TrimSpace(renderChildren()) + "\n"
		case "blockquote":
			lines := strings.Split(strings.TrimSpace(renderChildren()), "\n")
			for i, line := range lines {
				lines[i] = "> " + line
			}
			return strings.Join(lines, "\n")
		case "rule":
			return "---"
		default:
			return renderChildren()
		}
	default:
		return ""
	}
}
