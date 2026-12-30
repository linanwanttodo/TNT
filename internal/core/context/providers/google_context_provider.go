// Google 搜索上下文提供者：通过 Serper API 搜索并把结果注入上下文。
//
// 来源：core/context/providers/GoogleContextProvider.ts
package providers

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	ctxpkg "github.com/linanwanttodo/TNT/internal/core/context"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const googleSearchURL = "https://google.serper.dev/search"

// GoogleContextProvider 提供 Google 搜索结果。
type GoogleContextProvider struct {
	*ctxpkg.BaseContextProvider
	serperAPIKey string
}

var googleDescription = core.ContextProviderDescription{
	Title:        "google",
	DisplayTitle: "Google",
	Description:  "Attach the results of a Google search",
	Type:         core.ContextProviderTypeQuery,
}

// NewGoogleContextProvider 创建 google 提供者。
func NewGoogleContextProvider(options map[string]any) *GoogleContextProvider {
	key, _ := options["serperApiKey"].(string)
	return &GoogleContextProvider{
		BaseContextProvider: ctxpkg.NewBaseContextProvider(options, googleDescription),
		serperAPIKey:        key,
	}
}

// DeprecationMessage 返回弃用提示。
func (p *GoogleContextProvider) DeprecationMessage() *string {
	message := "The Google context provider is now deprecated and will be removed in a later version. Please consider using github.com/jae-jae/g-search-mcp instead."
	return &message
}

type googleSearchResponse struct {
	AnswerBox *struct {
		Title  string `json:"title"`
		Answer string `json:"answer"`
	} `json:"answerBox"`
	Organic []struct {
		Title   string `json:"title"`
		Link    string `json:"link"`
		Snippet string `json:"snippet"`
	} `json:"organic"`
}

// GetContextItems 调用 Serper 搜索并把答案框与自然结果拼成文本。
func (p *GoogleContextProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	payload, _ := json.Marshal(map[string]any{"q": query})
	headers := map[string]string{
		"X-API-KEY":    p.serperAPIKey,
		"Content-Type": "application/json",
	}
	response, err := doFetch(ctx, extras.Fetch, googleSearchURL, "POST", headers, payload)
	if err != nil {
		return nil, err
	}
	if !response.OK {
		return nil, fmt.Errorf("Failed to fetch Google search results: %s", response.StatusText)
	}
	results := response.Text
	parsed, err := util.ParseJSONWithLimits[googleSearchResponse](results, util.JsonParseLimits{})
	if err != nil {
		return nil, fmt.Errorf("Failed to parse Google search results: %s", results)
	}
	content := fmt.Sprintf("Google Search: %s\n\n", query)
	if parsed.AnswerBox != nil {
		content += fmt.Sprintf("Answer Box (%s): %s\n\n", parsed.AnswerBox.Title, parsed.AnswerBox.Answer)
	}
	for _, result := range parsed.Organic {
		content += fmt.Sprintf("%s\n%s\n%s\n\n", result.Title, result.Link, result.Snippet)
	}
	return []core.ContextItem{{
		Content:     content,
		Name:        "Google Search",
		Description: "Google Search",
	}}, nil
}
