// 读取 URL 内容实现：抓取网页上下文项，并对超长内容截断后附警告。
// 来源：core/tools/implementations/fetchUrlContent.ts
package implementations

import (
	"context"
	"strings"
	"unicode/utf16"

	"github.com/linanwanttodo/TNT/internal/core"
)

// defaultFetchURLCharLimit 对应 TS 常量 DEFAULT_FETCH_URL_CHAR_LIMIT。
const defaultFetchURLCharLimit = 20000

// FetchUrlContentImpl 对应 TS 的 fetchUrlContentImpl。
func FetchUrlContentImpl(ctx context.Context, args map[string]any, extras core.ToolExtras) ([]core.ContextItem, error) {
	url, err := implGetStringArg(args, "url", false)
	if err != nil {
		return nil, err
	}

	contextItems, err := getUrlContextItemsFn(ctx, url, extras.Fetch)
	if err != nil {
		return nil, err
	}

	truncatedUrls := []string{}
	processedItems := make([]core.ContextItem, 0, len(contextItems))
	for _, item := range contextItems {
		units := utf16.Encode([]rune(item.Content))
		if len(units) > defaultFetchURLCharLimit {
			truncatedUrls = append(truncatedUrls, url)
			item.Content = string(utf16.Decode(units[:defaultFetchURLCharLimit]))
		}
		processedItems = append(processedItems, item)
	}

	if len(truncatedUrls) > 0 {
		processedItems = append(processedItems, core.ContextItem{
			Name:        "Truncation warning",
			Description: "",
			Content:     "The content from " + strings.Join(truncatedUrls, ", ") + " was truncated because it exceeded the " + implItoa(defaultFetchURLCharLimit) + " character limit. If you need more content, consider fetching specific sections or using a more targeted approach.",
		})
	}

	return processedItems, nil
}
