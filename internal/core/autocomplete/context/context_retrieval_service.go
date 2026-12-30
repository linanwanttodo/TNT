// 上下文检索服务：汇总导入定义片段、根路径上下文片段与静态上下文片段。
//
// 来源：core/autocomplete/context/ContextRetrievalService.ts
package context

import (
	"context"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete/context/ranking"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete/context/root_path_context"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete/context/static_context"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete/snippets"
	autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"
)

// ContextRetrievalService 组合三个上下文服务。
type ContextRetrievalService struct {
	importDefinitionsService *ImportDefinitionsService
	rootPathContextService   *root_path_context.RootPathContextService
	staticContextService     *static_context.StaticContextService
}

// NewContextRetrievalService 创建上下文检索服务。
func NewContextRetrievalService(ide core.IDE) *ContextRetrievalService {
	importDefinitionsService := NewImportDefinitionsService(ide)
	return &ContextRetrievalService{
		importDefinitionsService: importDefinitionsService,
		rootPathContextService: root_path_context.NewRootPathContextService(func(filepath string) {
			_ = importDefinitionsService.Get(filepath)
		}, ide),
		staticContextService: static_context.NewStaticContextService(ide),
	}
}

// GetSnippetsFromImportDefinitions 根据光标附近出现的符号，取出这些导入符号的定义内容。
func (s *ContextRetrievalService) GetSnippetsFromImportDefinitions(helper *autocompleteutil.HelperVars) []autocompleteutil.AutocompleteCodeSnippet {
	if helper.Options.UseImports != nil && !*helper.Options.UseImports {
		return []autocompleteutil.AutocompleteCodeSnippet{}
	}

	importSnippets := make([]autocompleteutil.AutocompleteCodeSnippet, 0)
	fileInfo := s.importDefinitionsService.Get(helper.Filepath)
	if fileInfo == nil {
		return importSnippets
	}

	// 光标前后几行内出现的符号，若当前文件导入过就附上其定义。
	prefixLines := strings.Split(helper.FullPrefix, "\n")
	if len(prefixLines) > 5 {
		prefixLines = prefixLines[len(prefixLines)-5:]
	}
	suffixLines := strings.Split(helper.FullSuffix, "\n")
	if len(suffixLines) > 3 {
		suffixLines = suffixLines[:3]
	}
	textAroundCursor := strings.Join(prefixLines, "\n") + strings.Join(suffixLines, "\n")
	topLevelKeywords := make(map[string]bool, len(helper.Lang.TopLevelKeywords))
	for _, keyword := range helper.Lang.TopLevelKeywords {
		topLevelKeywords[keyword] = true
	}
	for _, symbol := range ranking.GetSymbolsForSnippet(textAroundCursor) {
		if topLevelKeywords[symbol] {
			continue
		}
		rifs, ok := fileInfo.Imports[symbol]
		if !ok {
			continue
		}
		for _, rif := range rifs {
			importSnippets = append(importSnippets, autocompleteutil.AutocompleteCodeSnippet{
				Filepath: rif.Filepath,
				Content:  rif.Contents,
				Type:     autocompleteutil.AutocompleteSnippetTypeCode,
			})
		}
	}

	return importSnippets
}

// GetRootPathSnippets 沿语法路径收集类型定义片段。
func (s *ContextRetrievalService) GetRootPathSnippets(ctx context.Context, helper *autocompleteutil.HelperVars) ([]autocompleteutil.AutocompleteCodeSnippet, error) {
	if helper.TreePath == nil {
		return []autocompleteutil.AutocompleteCodeSnippet{}, nil
	}
	return s.rootPathContextService.GetContextForPath(ctx, helper.Filepath, helper.TreePath)
}

// GetStaticContextSnippets 返回静态上下文片段。
func (s *ContextRetrievalService) GetStaticContextSnippets(ctx context.Context, helper *autocompleteutil.HelperVars) ([]snippets.AutocompleteStaticSnippet, error) {
	return s.staticContextService.GetContext(ctx, helper)
}

// InitializeForFile 手动初始化某文件的导入定义缓存（正常流程由活动编辑器切换触发）。
func (s *ContextRetrievalService) InitializeForFile(filepath string) {
	if err := s.importDefinitionsService.InitKey(filepath); err != nil {
		fmt.Printf("Failed to initialize import definitions cache for %s: %v\n", filepath, err)
	}
}
