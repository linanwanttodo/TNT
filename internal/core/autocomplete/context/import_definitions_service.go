// 导入定义服务：解析当前文件的 import 语句，跳到定义处缓存导入符号的内容。
//
// 来源：core/autocomplete/context/ImportDefinitionsService.ts
package context

import (
	"context"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// FileInfo 是一个文件里各导入符号对应的定义内容。
type FileInfo struct {
	Imports map[string][]core.RangeInFileWithContents
}

// N 是导入定义缓存的容量（对应 TS 的 static N）。
const importDefinitionsCacheSize = 10

// ImportDefinitionsService 维护打开文件的导入定义 LRU 缓存。
type ImportDefinitionsService struct {
	ide   core.IDE
	cache *util.PrecalculatedLruCache[FileInfo]
}

// NewImportDefinitionsService 创建服务并监听活动编辑器变化以预计算缓存。
func NewImportDefinitionsService(ide core.IDE) *ImportDefinitionsService {
	service := &ImportDefinitionsService{ide: ide}
	service.cache = util.NewPrecalculatedLruCache(func(key string) (*FileInfo, error) {
		return service.getFileInfo(context.Background(), key)
	}, importDefinitionsCacheSize)

	ide.OnDidChangeActiveTextEditor(func(filepath string) {
		if err := service.cache.InitKey(filepath); err != nil {
			fmt.Printf("Failed to initialize ImportDefinitionService: %v\n", err)
		}
	})

	return service
}

// Get 返回已缓存的文件导入信息；未缓存返回 nil（不触发计算）。
func (s *ImportDefinitionsService) Get(filepath string) *FileInfo {
	info, ok := s.cache.Get(filepath)
	if !ok {
		return nil
	}
	return &info
}

// InitKey 预计算指定文件的导入信息（供 ContextRetrievalService 手动初始化用）。
func (s *ImportDefinitionsService) InitKey(filepath string) error {
	return s.cache.InitKey(filepath)
}

func (s *ImportDefinitionsService) getFileInfo(ctx context.Context, filepath string) (*FileInfo, error) {
	if strings.HasSuffix(filepath, ".ipynb") {
		// https://github.com/continuedev/continue/issues/1463：notebook 跳过导入解析。
		return nil, nil
	}

	parser, err := util.GetParserForFile(filepath)
	if err != nil || parser == nil {
		return &FileInfo{Imports: map[string][]core.RangeInFileWithContents{}}, nil
	}

	workspaceDirs, err := s.ide.GetWorkspaceDirs(ctx)
	if err != nil {
		return nil, nil
	}
	uriResult, err := util.FindURIInDirs(filepath, workspaceDirs)
	if err != nil || uriResult.FoundInDir == nil {
		return nil, nil
	}
	fileContents, err := s.ide.ReadFile(ctx, filepath)
	if err != nil {
		// 文件已被删除
		return nil, nil
	}

	// TS 只解析前 10,000 字符；Go 的 Parse 没有 includedRanges 选项，直接解析全文。
	ast, err := parser.Parse(fileContents)
	if err != nil || ast == nil {
		return nil, nil
	}
	language := util.GetFullLanguageName(filepath)
	query, ok := util.GetQueryForFile(filepath, "import-queries/"+string(language)+".scm")
	if !ok || query == nil {
		return &FileInfo{Imports: map[string][]core.RangeInFileWithContents{}}, nil
	}

	// shortcut: 占位 Query 没有匹配后端；接入真 tree-sitter 后改为 query.Matches(ast.RootNode)。
	_ = query
	_ = ast
	fileInfo := &FileInfo{Imports: map[string][]core.RangeInFileWithContents{}}
	return fileInfo, nil
}
