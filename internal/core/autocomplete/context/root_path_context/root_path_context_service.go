// 根路径上下文服务：沿光标处的语法路径（arrow_function/class/function/...）查询
// 类型/参数定义，产出对应代码片段；结果按“父 key + 节点类型 + 节点 id”哈希缓存。
//
// 来源：core/autocomplete/context/root-path-context/RootPathContextService.ts
package root_path_context

import (
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete/context/ranking"
	autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// RootPathContextService 收集语法路径上的类型定义片段。
type RootPathContextService struct {
	importDefinitionsLookup func(filepath string)
	ide                     core.IDE
	cache                   *rootPathCache
	// GetSnippetsHook 是测试用注入点（对应 TS 测试对 getSnippets 的 spyOn）。
	GetSnippetsHook func(ctx context.Context, filepath string, endPosition util.Position, language util.LanguageName) ([]ranking.AutocompleteSnippetDeprecated, error)
}

// NewRootPathContextService 创建服务。
// importDefinitionsLookup 对应 TS 的 ImportDefinitionsService：Go 中两个包互为父子，
// 直接 import 会形成包循环，因此用回调注入（只用于触发导入定义的缓存读取）。
func NewRootPathContextService(importDefinitionsLookup func(filepath string), ide core.IDE) *RootPathContextService {
	return &RootPathContextService{
		importDefinitionsLookup: importDefinitionsLookup,
		ide:                     ide,
		cache:                   newRootPathCache(100),
	}
}

var typesToUse = map[string]bool{
	"arrow_function":                 true,
	"generator_function_declaration": true,
	"program":                        true,
	"function_declaration":           true,
	"function_definition":            true,
	"method_definition":              true,
	"method_declaration":             true,
	"class_declaration":              true,
	"class_definition":               true,
}

// nodeID 对应 TS 的 `${node.startIndex}`；占位 SyntaxNode 没有 startIndex，用起始位置代替。
func nodeID(node *util.SyntaxNode) string {
	return fmt.Sprintf("%d:%d", node.StartPosition.Row, node.StartPosition.Column)
}

// keyFromNode 由父 key、节点类型与节点 id 计算 sha256 键。
func keyFromNode(parentKey string, astNode *util.SyntaxNode) string {
	hash := sha256.New()
	hash.Write([]byte(parentKey))
	hash.Write([]byte(astNode.Type))
	hash.Write([]byte(nodeID(astNode)))
	return hex.EncodeToString(hash.Sum(nil))
}

func (s *RootPathContextService) getSnippetsForNode(ctx context.Context, filepath string, node *util.SyntaxNode) ([]ranking.AutocompleteSnippetDeprecated, error) {
	snippets := make([]ranking.AutocompleteSnippetDeprecated, 0)
	language := util.GetFullLanguageName(filepath)

	var query *util.Query
	switch node.Type {
	case "program":
		if s.importDefinitionsLookup != nil {
			s.importDefinitionsLookup(filepath)
		}
	default:
		q, ok := util.GetQueryForFile(filepath, "root-path-context-queries/"+string(language)+"/"+node.Type+".scm")
		if ok {
			query = q
		}
	}

	if query == nil {
		return snippets, nil
	}

	// shortcut: 占位 Query 没有匹配后端，captures 为空；接入真 tree-sitter 后按 captures 逐个跳转定义。
	for _, item := range queryCapturesForNode(query, node) {
		if item == nil {
			continue
		}
		endPosition := item.EndPosition
		newSnippets, err := s.getSnippets(ctx, filepath, endPosition, language)
		if err != nil {
			return nil, err
		}
		snippets = append(snippets, newSnippets...)
	}

	return snippets, nil
}

func (s *RootPathContextService) getSnippets(ctx context.Context, filepath string, endPosition util.Position, language util.LanguageName) ([]ranking.AutocompleteSnippetDeprecated, error) {
	if s.GetSnippetsHook != nil {
		return s.GetSnippetsHook(ctx, filepath, endPosition, language)
	}
	definitions, err := s.ide.GotoDefinition(ctx, core.Location{
		Filepath: filepath,
		Position: core.Position{Line: endPosition.Row, Character: endPosition.Column},
	})
	if err != nil {
		return nil, err
	}

	newSnippets := make([]ranking.AutocompleteSnippetDeprecated, 0, len(definitions))
	for _, def := range definitions {
		ignored := false
		for _, pattern := range util.IgnorePathPatterns[language] {
			if pattern.MatchString(def.Filepath) {
				ignored = true
				break
			}
		}
		if ignored {
			continue
		}
		contents, readErr := s.ide.ReadRangeInFile(ctx, def.Filepath, def.Range)
		if readErr != nil {
			return nil, readErr
		}
		newSnippets = append(newSnippets, ranking.AutocompleteSnippetDeprecated{
			RangeInFileWithContents: core.RangeInFileWithContents{
				Filepath: def.Filepath,
				Range:    def.Range,
				Contents: contents,
			},
		})
	}
	return newSnippets, nil
}

// GetContextForPath 沿 astPath 收集类型定义并转成代码片段。
func (s *RootPathContextService) GetContextForPath(ctx context.Context, filepath string, astPath autocompleteutil.AstPath) ([]autocompleteutil.AutocompleteCodeSnippet, error) {
	snippets := make([]autocompleteutil.AutocompleteCodeSnippet, 0)

	parentKey := filepath
	for _, node := range astPath {
		if node == nil || !typesToUse[node.Type] {
			continue
		}
		key := keyFromNode(parentKey, node)

		foundInCache, ok := s.cache.get(key)
		newSnippets := foundInCache
		if !ok {
			var err error
			newSnippets, err = s.getSnippetsForNode(ctx, filepath, node)
			if err != nil {
				return nil, err
			}
		}

		for _, item := range newSnippets {
			snippets = append(snippets, autocompleteutil.AutocompleteCodeSnippet{
				Filepath: item.Filepath,
				Content:  item.Contents,
				Type:     autocompleteutil.AutocompleteSnippetTypeCode,
			})
		}

		if !ok {
			s.cache.set(key, newSnippets)
		}
		parentKey = key
	}

	return snippets, nil
}

// queryCapturesForNode 是占位 Query 的捕获读取；真后端接入后替换。
func queryCapturesForNode(query *util.Query, node *util.SyntaxNode) []*util.SyntaxNode {
	if query == nil || node == nil {
		return nil
	}
	return nil
}

// rootPathCache 是容量固定的字符串 LRU（对应 TS 的 LRUCache max: 100）。
type rootPathCache struct {
	capacity int
	order    *list.List
	entries  map[string]*list.Element
}

type rootPathEntry struct {
	key   string
	value []ranking.AutocompleteSnippetDeprecated
}

func newRootPathCache(capacity int) *rootPathCache {
	return &rootPathCache{capacity: capacity, order: list.New(), entries: map[string]*list.Element{}}
}

func (c *rootPathCache) get(key string) ([]ranking.AutocompleteSnippetDeprecated, bool) {
	element, ok := c.entries[key]
	if !ok {
		return nil, false
	}
	c.order.MoveToBack(element)
	return element.Value.(rootPathEntry).value, true
}

func (c *rootPathCache) set(key string, value []ranking.AutocompleteSnippetDeprecated) {
	if element, ok := c.entries[key]; ok {
		element.Value = rootPathEntry{key: key, value: value}
		c.order.MoveToBack(element)
		return
	}
	c.entries[key] = c.order.PushBack(rootPathEntry{key: key, value: value})
	if c.order.Len() > c.capacity {
		if oldest := c.order.Front(); oldest != nil {
			c.order.Remove(oldest)
			delete(c.entries, oldest.Value.(rootPathEntry).key)
		}
	}
}
