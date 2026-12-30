// Grep 内容搜索实现：校验正则、调用 ripgrep 结果并格式化/截断/按文件拆分。
// 来源：core/tools/implementations/grepSearch.ts
package implementations

import (
	"context"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const (
	defaultGrepSearchResultsLimit = 100
	// 约 1500 tokens，保持简单截断。
	defaultGrepSearchCharLimit = 7500
)

var grepFileHeadingPattern = regexp.MustCompile(`(?m)^\./([^\n]+)$`)
var grepLeadingFileLinePattern = regexp.MustCompile(`^\./[^\n]+\n`)

// splitGrepResultsByFile 把按文件分组的格式化结果拆成每个文件一个上下文条目。
func splitGrepResultsByFile(content string) []core.ContextItem {
	matchIndexes := grepFileHeadingPattern.FindAllStringSubmatchIndex(content, -1)
	contextItems := make([]core.ContextItem, 0, len(matchIndexes))
	for i, match := range matchIndexes {
		filepath := content[match[2]:match[3]]
		startIndex := match[0]
		endIndex := len(content)
		if i < len(matchIndexes)-1 {
			endIndex = matchIndexes[i+1][0]
		}
		fileContent := content[startIndex:endIndex]
		fileContent = grepLeadingFileLinePattern.ReplaceAllString(fileContent, "")
		fileContent = strings.TrimSpace(fileContent)
		if fileContent != "" {
			contextItems = append(contextItems, core.ContextItem{
				Name:        "Search results in " + filepath,
				Description: "Grep search results from " + filepath,
				Content:     fileContent,
				URI: &core.ContextItemUri{
					Type:  "file",
					Value: filepath,
				},
			})
		}
	}
	return contextItems
}

// GrepSearchImpl 对应 TS 的 grepSearchImpl。
func GrepSearchImpl(ctx context.Context, args map[string]any, extras core.ToolExtras) ([]core.ContextItem, error) {
	rawQuery, err := implGetStringArg(args, "query", false)
	if err != nil {
		return nil, err
	}

	prepared := util.PrepareQueryForRipgrep(rawQuery)
	query, warning := prepared.Query, prepared.Warning

	results, searchErr := extras.IDE.GetSearchResults(ctx, query, defaultGrepSearchResultsLimit)
	if searchErr != nil {
		errorMessage := searchErr.Error()
		// 常见 ripgrep 退出码 2（正则无效）给出可自查的错误提示。
		if strings.Contains(errorMessage, "Process exited with code 2") {
			return []core.ContextItem{{
				Name:        "Search error",
				Description: "The search query could not be processed",
				Content:     "The search failed due to an invalid regex pattern.\n\nOriginal query: " + rawQuery + "\nProcessed query: " + query + "\n\nError: " + errorMessage + "\n\nTip: If you're searching for literal text with special characters, the query was automatically escaped. If you need regex patterns, ensure they use proper regex syntax.",
			}}, nil
		}
		return nil, util.NewTntError(util.TntErrorReasonSearchExecutionFailed, errorMessage)
	}

	formattedResult := util.FormatGrepSearchResults(results, defaultGrepSearchCharLimit)
	formatted, numResults, truncated := formattedResult.Formatted, formattedResult.NumResults, formattedResult.Truncated

	if numResults == 0 {
		return []core.ContextItem{{
			Name:        "Search results",
			Description: "Results from grep search",
			Content:     "The search returned no results.",
		}}, nil
	}

	truncationReasons := []string{}
	if numResults == defaultGrepSearchResultsLimit {
		truncationReasons = append(truncationReasons, "the number of results exceeded "+implItoa(defaultGrepSearchResultsLimit))
	}
	if truncated {
		truncationReasons = append(truncationReasons, "the number of characters exceeded "+implItoa(defaultGrepSearchCharLimit))
	}

	var contextItems []core.ContextItem
	splitByFile, _ := args["splitByFile"].(bool)
	if splitByFile {
		contextItems = splitGrepResultsByFile(formatted)
	} else {
		contextItems = []core.ContextItem{{
			Name:        "Search results",
			Description: "Results from grep search",
			Content:     formatted,
		}}
	}

	warnings := []string{}
	if warning != "" {
		warnings = append(warnings, warning)
	}
	if len(truncationReasons) > 0 {
		warnings = append(warnings, "Results were truncated because "+strings.Join(truncationReasons, " and "))
	}

	if len(truncationReasons) > 0 {
		contextItems = append(contextItems, core.ContextItem{
			Name:        "Truncation warning",
			Description: "",
			Content:     "The above search results were truncated because " + strings.Join(truncationReasons, " and ") + ". If the results are not satisfactory, try refining your search query.",
		})
	}
	if len(warnings) > 0 {
		contextItems = append(contextItems, core.ContextItem{
			Name:        "Search warning",
			Description: "",
			Content:     strings.Join(warnings, " "),
		})
	}
	return contextItems, nil
}
