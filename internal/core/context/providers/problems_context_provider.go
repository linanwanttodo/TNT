// 问题上下文提供者：引用当前文件中的诊断（错误/警告）与相关代码行。
//
// 来源：core/context/providers/ProblemsContextProvider.ts
package providers

import (
	"context"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	ctxpkg "github.com/linanwanttodo/TNT/internal/core/context"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ProblemsContextProvider 提供 IDE 诊断问题。
type ProblemsContextProvider struct {
	*ctxpkg.BaseContextProvider
}

var problemsDescription = core.ContextProviderDescription{
	Title:        "problems",
	DisplayTitle: "Problems",
	Description:  "Reference problems in the current file",
	Type:         core.ContextProviderTypeNormal,
}

// NewProblemsContextProvider 创建 problems 提供者。
func NewProblemsContextProvider(options map[string]any) *ProblemsContextProvider {
	return &ProblemsContextProvider{
		BaseContextProvider: ctxpkg.NewBaseContextProvider(options, problemsDescription),
	}
}

// GetContextItems 返回每个问题的代码片段与消息；没有问题时给出占位条目。
func (p *ProblemsContextProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	problems, err := extras.IDE.GetProblems(ctx, "")
	if err != nil {
		return nil, err
	}
	workspaceDirs, err := extras.IDE.GetWorkspaceDirs(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]core.ContextItem, 0, len(problems))
	for _, problem := range problems {
		description := util.GetURIDescription(problem.Filepath, workspaceDirs)
		baseName := description.BaseName
		if redacted := p.RedactSecurityConcern(problem.Filepath, "Problems in current file", "Warnings in "+baseName); redacted != nil {
			items = append(items, *redacted)
			continue
		}
		content, err := extras.IDE.ReadFile(ctx, problem.Filepath)
		if err != nil {
			return nil, err
		}
		lines := strings.Split(content, "\n")
		start := problem.Range.Start.Line - 2
		if start < 0 {
			start = 0
		}
		end := problem.Range.End.Line + 2
		if start > len(lines) {
			start = len(lines)
		}
		if end > len(lines) {
			end = len(lines)
		}
		if end < start {
			end = start
		}
		rangeContent := strings.Join(lines[start:end], "\n")
		items = append(items, core.ContextItem{
			Description: "Problems in current file",
			Content:     fmt.Sprintf("```%s\n%s\n```\n%s\n\n", description.RelativePathOrBasename, rangeContent, problem.Message),
			Name:        "Warnings in " + baseName,
		})
	}
	if len(items) == 0 {
		return []core.ContextItem{{
			Description: "Problems in current file",
			Content:     "There are no problems found in the open file.",
			Name:        "No problems found",
		}}, nil
	}
	return items, nil
}
