// Fetch 工具：读取一个 URL 并返回页面 markdown；支持按字符 offset 分页，最近十分钟内的
// 页面来自进程内缓存，分页重读不再走网络。
//
// 来源：core/tools/fetch.ts
package tools

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// defaultFetchMaxChars 是单次返回的默认字符上限。
const defaultFetchMaxChars = 20000

var guardedFetch = CreateGuardedFetch(nil)

// FetchURLContentImpl 抓取 URL 并产出上下文条目（core/tools/implementations/fetchUrlContent.ts）。
// 该实现属 10 批次；未注入时调用会返回明确错误。
var FetchURLContentImpl func(ctx context.Context, args map[string]any, fetch FetchFunc) ([]core.ContextItem, error)

func getFetchMaxChars(contextWindow *int) int {
	return util.EnvOrScaledOutputChars(os.Getenv("TNT_FETCH_MAX_OUTPUT_LENGTH"), defaultFetchMaxChars, contextWindow)
}

// pageOf 返回页面的一段：调用方要的字符，以及（还有剩余时）读取下文的 offset。
// 缓存保存整页文本，所以长文档分页只走一次抓取而不是每个分块一次请求。
func pageOf(content string, offset, pageSize int) string {
	runes := []rune(content)
	total := len(runes)
	if offset >= total {
		if total == 0 {
			return ""
		}
		return fmt.Sprintf("[no content at offset %d: the page has %d characters]", offset, total)
	}
	end := offset + pageSize
	if end > total {
		end = total
	}
	body := string(runes[offset:end])
	if end < total {
		return fmt.Sprintf("%s\n\n[characters %d-%d of %d; fetch again with offset %d for the rest]", body, offset, end, total, end)
	}
	return body
}

// FetchTool 是 Fetch 工具定义。
var FetchTool = &Tool{
	Name:        "Fetch",
	DisplayName: "Fetch",
	Description: "Read one URL and return the page as markdown. A non-2xx response reports its status. A long page comes back one part at a time: the result ends with the characters it covered and the offset that reads the rest, so pass that offset to continue instead of fetching the URL again - a page read within the last ten minutes is answered from the cache, which is what makes paging cheap. Scripts do not run, so a page that builds itself in the browser can come back nearly empty - that is not evidence that the page has nothing, so try another source or a deeper link rather than concluding. Fetches one URL per call.",
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"url"},
		Properties: map[string]ParameterSchema{
			"url": {
				Type:        "string",
				Description: "The URL to fetch content from",
			},
			"offset": {
				Type:        "integer",
				Description: "Character offset to start reading from, zero or more; use the value the previous result reported",
			},
		},
	},
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySignal,
	Preprocess: func(args map[string]any) (PreprocessToolCallResult, error) {
		url, _ := args["url"].(string)
		return PreprocessToolCallResult{
			Args: args,
			Preview: []ToolCallPreview{
				{Type: "text", Content: "Will fetch: " + url},
			},
		}, nil
	},
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		ctx := context.Background()
		var contextWindow *int
		if runCtx != nil {
			if runCtx.Signal != nil {
				ctx = runCtx.Signal
			}
			contextWindow = runCtx.ContextWindow
		}
		if err := ThrowIfAborted(ctx); err != nil {
			return nil, err
		}
		url, _ := args["url"].(string)
		pageSize := getFetchMaxChars(contextWindow)
		offset := 0
		if requested, ok := integerArgValue(args["offset"]); ok && requested > 0 {
			offset = requested
		}

		refusal := URLRefusal(url)
		if refusal != "" {
			return nil, util.NewTntError(util.TntErrorReasonUnspecified, refusal)
		}

		if cached := CachedFetch(url); cached != "" {
			return pageOf(cached, offset, pageSize), nil
		}

		if FetchURLContentImpl == nil {
			return nil, util.NewTntError(util.TntErrorReasonUnspecified, fmt.Sprintf("Could not fetch content from %s", url))
		}
		contextItems, err := FetchURLContentImpl(ctx, map[string]any{"url": url}, guardedFetch)
		if err != nil {
			if isFetchPassthroughError(err) {
				return nil, err
			}
			return nil, fmt.Errorf("%s", formatToolError(
				errorMessage(err),
				"the URL could not be read",
				"check the URL and try again; if the site blocks direct reads, use WebSearch to find another source",
			))
		}
		if abortErr := ThrowIfAborted(ctx); abortErr != nil {
			return nil, abortErr
		}

		if len(contextItems) == 0 {
			return nil, util.NewTntError(
				util.TntErrorReasonUnspecified,
				formatToolError(
					"Could not fetch content from "+url,
					"the page returned no readable text",
					"check that the URL is reachable, or look for another source with WebSearch",
				),
			)
		}

		// 拼接给 CLI 展示的内容，过滤掉截断警告。
		parts := make([]string, 0, len(contextItems))
		for _, item := range contextItems {
			if item.Name == "Truncation warning" {
				continue
			}
			parts = append(parts, item.Content)
		}
		combinedContent := strings.Join(parts, "\n\n")

		// 缓存保存整页：分页不应依赖本次调用要展示多少。
		RememberFetch(url, combinedContent)
		return pageOf(combinedContent, offset, pageSize), nil
	},
}

// isFetchPassthroughError 判断错误是否应原样上抛（TntError 或 ToolAbortError）。
func isFetchPassthroughError(err error) bool {
	if err == nil {
		return false
	}
	if IsToolAbortError(err) {
		return true
	}
	var tntErr *util.TntError
	return errors.As(err, &tntErr)
}

// errorMessage 取错误消息（对应 TS 的 error instanceof Error ? error.message : String(error)）。
func errorMessage(err error) string {
	if err == nil {
		return "nil"
	}
	return err.Error()
}

// integerArgValue 提取整数值参数（对应 Number.isInteger(args.offset)）。
func integerArgValue(value any) (int, bool) {
	switch v := value.(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Trunc(v) != v {
			return 0, false
		}
		return int(v), true
	}
	return 0, false
}
