// 本地符号索引：给“声明在哪”这类问题一个不需要语言服务器、不发网络请求的本地答案层。
// 它用 CLI 自带的 tree-sitter 语法解析工作区文件，对声明的名字建一份有界、带指纹的索引；
// 调用方先问它，它答不上来再去找更重的工具。
//
// 来源：core/retrieval/symbolIndex.ts
package retrieval

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

const (
	maxIndexedFiles    = 600
	maxFileBytes       = 256 * 1024
	maxSymbolsPerFile  = 200
	symbolStoreVersion = 1
)

// noisyDeclarationTypes 是带 name 字段但并不算读者要找的声明的节点类型：
// 参数、对象键和接口成员会把工作区里的每个标识符都灌进索引。
var noisyDeclarationTypes = map[string]struct{}{
	"required_parameter":        {},
	"optional_parameter":        {},
	"rest_parameter":            {},
	"pair":                      {},
	"property":                  {},
	"property_signature":        {},
	"method_signature":          {},
	"abstract_method_signature": {},
	"public_field_definition":   {},
	"field_declaration":         {},
	"decorator":                 {},
}

// IndexedSymbol 是索引里的一个声明。
type IndexedSymbol struct {
	Name string `json:"name"`
	// Kind 是语法的节点类型，比如 "function_declaration"。
	Kind string `json:"kind"`
	// Line 是声明的行号（1-based）。
	Line int `json:"line"`
}

// SymbolIndexHit 是符号查找的一条命中。
type SymbolIndexHit struct {
	Path string `json:"path"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	Line int    `json:"line"`
}

type storedWorkspace struct {
	Fingerprint string                     `json:"fingerprint"`
	Files       map[string][]IndexedSymbol `json:"files"`
}

type symbolStore struct {
	Version    int                        `json:"version"`
	Workspaces map[string]storedWorkspace `json:"workspaces"`
}

// shortcut: core/indexing/walkDir（batch 12）尚未落盘，工作区源文件枚举经钩子注入；
// 默认不返回文件，符号索引因此建不出内容。walkDir 落盘后把钩子接到它的实现上。
var WalkSourceFilesHook = func(ctx context.Context, root string) ([]string, error) {
	return []string{}, nil
}

func symbolStorePath() string {
	return filepath.Join(filepath.Dir(util.GetIndexSqlitePath()), "symbol-index.json")
}

func workspaceKey(root string) string {
	return strings.ToLower(root)
}

func readSymbolStore(file string) symbolStore {
	empty := symbolStore{Version: symbolStoreVersion, Workspaces: map[string]storedWorkspace{}}
	raw, err := os.ReadFile(file)
	if err != nil {
		// 存储缺失或读不了就是空索引，不是失败。
		return empty
	}
	var parsed symbolStore
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return empty
	}
	if parsed.Version != symbolStoreVersion || parsed.Workspaces == nil {
		return empty
	}
	return parsed
}

func writeSymbolStore(file string, store symbolStore) {
	payload, err := json.Marshal(store)
	if err != nil {
		return
	}
	temporary := file + ".tmp"
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return
	}
	if err := os.WriteFile(temporary, payload, 0o644); err != nil {
		// 持久化只是优化：只读的 home 仍然能拿到本次的答案，只有下次构建要再付一次代价。
		util.SessionLog.Debug("Symbol index store not written", map[string]any{"error": err.Error()})
		return
	}
	if err := os.Rename(temporary, file); err != nil {
		util.SessionLog.Debug("Symbol index store not written", map[string]any{"error": err.Error()})
	}
}

// IsSymbolIndexDisabled 报告本进程是否关掉了这层索引。
func IsSymbolIndexDisabled() bool {
	value := strings.ToLower(strings.TrimSpace(os.Getenv("TNT_SYMBOL_INDEX")))
	return value == "0" || value == "false" || value == "off"
}

// DeclarationsForFile 抽取一个文件的声明。节点的语法通过 name 字段点了名、且该名字是
// 纯标识符时才计入，这覆盖了 CLI 自带语法所支持的函数、类、方法、变量、类型、接口、
// 枚举、结构体与 trait。深度上限把索引限制在文件作用域与类成员：某个函数体里的局部
// 绑定是名字搜索的问题，不是声明查找的问题。
// 第二个返回值 false 表示这个文件解析不了（TS 的 undefined）。
func DeclarationsForFile(ctx context.Context, filepath, contents string) ([]IndexedSymbol, bool) {
	parser, err := util.GetParserForFile(filepath)
	if err != nil || parser == nil {
		return nil, false
	}
	tree, err := parser.Parse(contents)
	if err != nil || tree == nil || tree.RootNode == nil {
		util.SessionLog.Debug("Symbol index could not parse a file", map[string]any{"filepath": filepath})
		return nil, false
	}
	symbols := []IndexedSymbol{}
	seen := map[string]struct{}{}
	var visit func(node *util.SyntaxNode, depth int)
	visit = func(node *util.SyntaxNode, depth int) {
		if node == nil || depth > 3 || len(symbols) >= maxSymbolsPerFile {
			return
		}
		var nameNode *util.SyntaxNode
		if _, noisy := noisyDeclarationTypes[node.Type]; !noisy && node.ChildCount() > 0 {
			nameNode = node.ChildForFieldName("name")
		}
		if nameNode != nil && nameNode.ChildCount() == 0 && nameNode.Text != "" {
			key := fmt.Sprintf("%s|%d", nameNode.Text, node.StartPosition.Row)
			if _, dup := seen[key]; !dup {
				seen[key] = struct{}{}
				symbols = append(symbols, IndexedSymbol{
					Name: nameNode.Text,
					Kind: node.Type,
					Line: node.StartPosition.Row + 1,
				})
			}
		}
		for _, child := range node.NamedChildren {
			visit(child, depth+1)
		}
	}
	visit(tree.RootNode, 0)
	tree.Delete()
	return symbols, true
}

type workspaceSymbolIndex struct {
	fingerprint string
	files       map[string][]IndexedSymbol
}

var (
	symbolIndexMu    sync.Mutex
	symbolIndexCache = map[string]*workspaceSymbolIndex{}
)

// ForgetSymbolIndex 是测试缝：工作区变了或新起进程都从冷态开始。
func ForgetSymbolIndex(root string) {
	symbolIndexMu.Lock()
	defer symbolIndexMu.Unlock()
	delete(symbolIndexCache, workspaceKey(root))
}

// walkSourceFiles 枚举工作区源文件，按路径排序（与 TS 里显式 sort 一致）。
func walkSourceFiles(ctx context.Context, root string) ([]string, error) {
	found, err := WalkSourceFilesHook(ctx, root)
	if err != nil {
		return nil, err
	}
	files := make([]string, 0, len(found))
	prefix := root + string(filepath.Separator)
	for _, file := range found {
		if strings.HasPrefix(file, prefix) {
			files = append(files, file)
		}
	}
	sort.Strings(files)
	return files, nil
}

func fingerprintOf(root string, files []string) (string, bool) {
	hash := sha256.New()
	for _, file := range files {
		info, err := os.Stat(file)
		if err != nil {
			return "", false
		}
		relative, relErr := filepath.Rel(root, file)
		if relErr != nil {
			relative = file
		}
		fmt.Fprintf(hash, "%s|%d|%d\n", relative, info.Size(), info.ModTime().UnixMilli())
	}
	return hex.EncodeToString(hash.Sum(nil))[:16], true
}

// selectIndexFiles 返回索引覆盖的有界文件集合，以及它在这些文件上的指纹。
func selectIndexFiles(ctx context.Context, root string) ([]string, string, bool) {
	walked, err := walkSourceFiles(ctx, root)
	if err != nil {
		return nil, "", false
	}
	files := []string{}
	for _, file := range walked {
		info, statErr := os.Stat(file)
		if statErr != nil {
			continue
		}
		if info.Size() > maxFileBytes {
			continue
		}
		files = append(files, file)
		if len(files) >= maxIndexedFiles {
			break
		}
	}
	fingerprint, ok := fingerprintOf(root, files)
	if !ok {
		return nil, "", false
	}
	return files, fingerprint, true
}

func parseWorkspaceIndex(ctx context.Context, root string, files []string) map[string][]IndexedSymbol {
	index := map[string][]IndexedSymbol{}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		symbols, ok := DeclarationsForFile(ctx, file, string(raw))
		if !ok || len(symbols) == 0 {
			continue
		}
		relative, relErr := filepath.Rel(root, file)
		if relErr != nil {
			relative = file
		}
		index[filepath.ToSlash(relative)] = symbols
	}
	return index
}

func workspaceIndexFor(ctx context.Context, root string) *workspaceSymbolIndex {
	key := workspaceKey(root)
	symbolIndexMu.Lock()
	cached := symbolIndexCache[key]
	symbolIndexMu.Unlock()
	if cached != nil {
		return cached
	}

	absolute, err := filepath.Abs(root)
	if err != nil {
		absolute = root
	}
	files, fingerprint, ok := selectIndexFiles(ctx, absolute)
	if !ok {
		return nil
	}

	storeFile := symbolStorePath()
	store := readSymbolStore(storeFile)
	stored, hasStored := store.Workspaces[workspaceKey(absolute)]
	if hasStored && stored.Fingerprint == fingerprint {
		index := &workspaceSymbolIndex{fingerprint: stored.Fingerprint, files: stored.Files}
		symbolIndexMu.Lock()
		symbolIndexCache[key] = index
		symbolIndexMu.Unlock()
		return index
	}

	built := &workspaceSymbolIndex{
		fingerprint: fingerprint,
		files:       parseWorkspaceIndex(ctx, absolute, files),
	}
	symbolIndexMu.Lock()
	symbolIndexCache[key] = built
	symbolIndexMu.Unlock()
	store.Workspaces[workspaceKey(absolute)] = storedWorkspace{
		Fingerprint: built.fingerprint,
		Files:       built.files,
	}
	writeSymbolStore(storeFile, store)
	return built
}

// LookupLocalSymbols 返回本地索引里名字精确匹配（忽略大小写）的声明位置。
// 第二个返回值为 false 表示这层索引关着或建不起来（TS 的 undefined）——
// 这是一次未命中，把问题交回调用方自己的工具。limit<=0 时取默认值 5。
func LookupLocalSymbols(ctx context.Context, root, query string, limit int) ([]SymbolIndexHit, bool) {
	if limit <= 0 {
		limit = 5
	}
	if IsSymbolIndexDisabled() {
		return nil, false
	}
	trimmed := strings.TrimSpace(query)
	if trimmed == "" || len(trimmed) < 2 {
		return nil, false
	}
	index := workspaceIndexFor(ctx, root)
	if index == nil {
		return nil, false
	}
	wanted := strings.ToLower(trimmed)
	hits := []SymbolIndexHit{}
	// 按路径排序后再取：Go map 遍历顺序随机，命中数受 limit 截断时会时多时少。
	paths := make([]string, 0, len(index.files))
	for file := range index.files {
		paths = append(paths, file)
	}
	sort.Strings(paths)
	for _, file := range paths {
		for _, symbol := range index.files[file] {
			if strings.ToLower(symbol.Name) != wanted {
				continue
			}
			hits = append(hits, SymbolIndexHit{
				Path: file,
				Name: symbol.Name,
				Kind: symbol.Kind,
				Line: symbol.Line,
			})
			if len(hits) >= limit {
				return hits, true
			}
		}
	}
	return hits, true
}
