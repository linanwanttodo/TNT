// 图构建：扫描工作区源文件，产出目录/文件/符号节点与 contains/imports/defines/tests/cochange 边。
// 增量更新按文件指纹（mtime+size）只重建变化的文件；所有跨文件边都从源文件侧生成。
package graph

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core/indexing"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const (
	defaultMaxFiles      = 20000
	maxImportableBytes   = 1 << 20
	maxCoChangeCommits   = 120
	maxCoChangeEdges     = 200
	minCoChangeFrequency = 2
)

// Options 控制 Build 行为。
type Options struct {
	// StorePath 是 SQLite 存放路径；为空时不持久化，只在内存里返回图。
	StorePath string
	// Incremental 为 true 时复用 StorePath 里已有的图与文件指纹，只重建变化文件。
	Incremental bool
	// CoChange 开启 git 共改弱边（采样最近若干 commit）。
	CoChange bool
	// MaxFiles 限制扫描文件数，0 用默认值。
	MaxFiles int
}

// FileFingerprint 是增量更新用的文件指纹。
type FileFingerprint struct {
	ModTime int64 `json:"mtime"`
	Size    int64 `json:"size"`
}

var skipDirs = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, "dist": true, "build": true,
	"out": true, "target": true, ".next": true, ".nuxt": true, ".venv": true, "venv": true,
	"__pycache__": true, ".idea": true, ".vscode": true, ".turbo": true, ".cache": true,
	"coverage": true, ".capy": true,
}

func isCodeFile(path string) bool {
	_, ok := util.SupportedLanguages[strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")]
	return ok
}

func importKindForFile(path string) (indexing.ImportKind, bool) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs":
		return indexing.ImportKindTypeScript, true
	case ".py":
		return indexing.ImportKindPython, true
	case ".go":
		return indexing.ImportKindGo, true
	case ".java":
		return indexing.ImportKindJava, true
	case ".rs":
		return indexing.ImportKindRust, true
	case ".c", ".h", ".cc", ".cpp", ".cxx", ".hpp":
		return indexing.ImportKindCPP, true
	}
	return "", false
}

// scanFiles 返回工作区相对路径（斜杠分隔）与指纹。
func scanFiles(ctx context.Context, root string, maxFiles int) (map[string]FileFingerprint, error) {
	files := map[string]FileFingerprint{}
	if maxFiles <= 0 {
		maxFiles = defaultMaxFiles
	}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			// 无权限目录直接跳过，不中断整张图。
			if entry != nil && entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		name := entry.Name()
		if entry.IsDir() {
			if path != root && skipDirs[name] {
				return filepath.SkipDir
			}
			return nil
		}
		if !isCodeFile(name) {
			return nil
		}
		if len(files) >= maxFiles {
			return errors.New("graph: max files reached")
		}
		info, err := entry.Info()
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		files[rel] = FileFingerprint{ModTime: info.ModTime().UnixNano(), Size: info.Size()}
		return nil
	})
	if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		// 超过 MaxFiles 时仍然返回已扫描到的部分，图可用优于失败。
		if !strings.Contains(err.Error(), "max files reached") {
			return files, err
		}
	}
	return files, ctx.Err()
}

// Build 构建代码关系图；Incremental 且 store 已有图时按文件增量更新。
func Build(ctx context.Context, root string, options Options) (*Graph, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	files, err := scanFiles(ctx, absRoot, options.MaxFiles)
	if err != nil {
		return nil, err
	}

	var store *Store
	if options.StorePath != "" {
		store, err = OpenStore(options.StorePath)
		if err != nil {
			return nil, err
		}
		defer store.Close()
	}

	existingFingerprints := map[string]FileFingerprint{}
	var graph *Graph
	reuse := false
	if store != nil && options.Incremental {
		if loaded, err := store.LoadGraph(); err == nil && loaded != nil && len(loaded.Nodes) > 0 {
			graph = loaded
			reuse = true
			existingFingerprints, _ = store.LoadFingerprints()
		}
	}
	if graph == nil {
		graph = NewGraph(absRoot)
	} else {
		graph.Root = absRoot
	}
	graph.BuildIndexes()

	// 需要重建的文件：新增或指纹变化；删除的文件要移除贡献。
	changed := []string{}
	deleted := []string{}
	for rel, fp := range files {
		if reuse {
			if old, ok := existingFingerprints[rel]; ok && old == fp {
				continue
			}
		}
		changed = append(changed, rel)
	}
	if reuse {
		for rel := range existingFingerprints {
			if _, ok := files[rel]; !ok {
				deleted = append(deleted, rel)
			}
		}
	}
	sort.Strings(changed)
	sort.Strings(deleted)

	exists := func(rel string) bool {
		_, ok := files[rel]
		return ok
	}
	// 先批量移除旧节点再统一重建索引，避免每文件一次全图 BuildIndexes（O(n^2)）。
	removedAny := false
	if len(graph.Nodes) > 0 {
		present := map[string]bool{}
		for _, node := range graph.Nodes {
			if node.Kind == KindFile {
				present[node.Path] = true
			}
		}
		for _, rel := range deleted {
			if present[rel] {
				removeFile(graph, rel, true)
				removedAny = true
			}
		}
		for _, rel := range changed {
			if present[rel] {
				removeFile(graph, rel, false)
				removedAny = true
			}
		}
		if removedAny {
			graph.BuildIndexes()
		}
	}
	parsed, err := parseFiles(ctx, absRoot, changed, files, exists)
	if err != nil {
		return nil, err
	}
	for _, item := range parsed {
		addFile(graph, item, files[item.rel], exists)
	}
	if reuse {
		cleanOrphanDirs(graph)
	}

	if options.CoChange {
		hasCoChange := false
		for _, edge := range graph.Edges {
			if edge.Kind == EdgeCoChange {
				hasCoChange = true
				break
			}
		}
		if !hasCoChange {
			addCoChangeEdges(ctx, graph, absRoot)
		}
	}

	graph.BuildIndexes()
	if store != nil {
		if err := store.SaveGraph(graph); err != nil {
			return nil, err
		}
		if err := store.SaveFingerprints(files); err != nil {
			return nil, err
		}
	}
	return graph, nil
}

func fileNodeID(rel string) string { return rel }
func dirNodeID(rel string) string  { return "dir:" + rel }

func removeFile(g *Graph, rel string, deleted bool) {
	removed := map[string]bool{}
	symbolIDs := map[string]bool{}
	kept := g.Nodes[:0]
	for _, node := range g.Nodes {
		if node.Path == rel && node.Kind != KindDir {
			removed[node.ID] = true
			if node.Kind == KindSymbol {
				symbolIDs[node.ID] = true
			}
			continue
		}
		kept = append(kept, node)
	}
	g.Nodes = kept
	edges := g.Edges[:0]
	for _, edge := range g.Edges {
		if removed[edge.Source] {
			continue
		}
		if symbolIDs[edge.Target] || (deleted && removed[edge.Target]) {
			continue
		}
		edges = append(edges, edge)
	}
	g.Edges = edges
	g.byID = nil
}

// cleanOrphanDirs 去掉已经没有任何子节点的目录节点与 contains 边。
func cleanOrphanDirs(g *Graph) {
	hasChild := map[string]bool{}
	for _, edge := range g.Edges {
		if edge.Kind == EdgeContains {
			hasChild[edge.Source] = true
		}
	}
	kept := g.Nodes[:0]
	alive := map[string]bool{}
	for _, node := range g.Nodes {
		if node.Kind == KindDir && !hasChild[node.ID] {
			continue
		}
		kept = append(kept, node)
		alive[node.ID] = true
	}
	g.Nodes = kept
	edges := g.Edges[:0]
	for _, edge := range g.Edges {
		if edge.Kind == EdgeContains && !alive[edge.Source] {
			continue
		}
		edges = append(edges, edge)
	}
	g.Edges = edges
	g.byID = nil
}

// parsedFile 是单个文件解析结果，供并发解析后顺序写图。
type parsedFile struct {
	rel           string
	symbols       []extractedSymbol
	importTargets []string
	testTarget    string
}

// parseFiles 用 worker pool 并发读取并解析文件，结果按输入顺序返回。
func parseFiles(ctx context.Context, root string, rels []string, files map[string]FileFingerprint, exists func(string) bool) ([]*parsedFile, error) {
	out := make([]*parsedFile, len(rels))
	if len(rels) == 0 {
		return out, nil
	}
	workers := runtime.GOMAXPROCS(0)
	if workers < 1 {
		workers = 1
	}
	if workers > len(rels) {
		workers = len(rels)
	}
	jobs := make(chan int)
	var wg sync.WaitGroup
	var firstErr error
	var errOnce sync.Once
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				rel := rels[i]
				parsed, err := parseFile(ctx, root, rel, files[rel], exists)
				if err != nil {
					errOnce.Do(func() { firstErr = err })
					continue
				}
				out[i] = parsed
			}
		}()
	}
	for i := range rels {
		select {
		case <-ctx.Done():
			errOnce.Do(func() { firstErr = ctx.Err() })
			close(jobs)
			wg.Wait()
			return nil, firstErr
		case jobs <- i:
		}
	}
	close(jobs)
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

// parseFile 只读一次文件，同时提取符号、import 目标与测试关联。
func parseFile(ctx context.Context, root, rel string, fp FileFingerprint, exists func(string) bool) (*parsedFile, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}
	contents := ""
	if fp.Size <= maxImportableBytes {
		if data, err := os.ReadFile(filepath.Join(root, rel)); err == nil {
			contents = string(data)
		}
	}
	result := &parsedFile{rel: rel, symbols: extractSymbols(rel, contents)}
	if kind, ok := importKindForFile(rel); ok && contents != "" {
		seenTargets := map[string]bool{}
		for _, spec := range indexing.ExtractSpecifiers(contents, kind) {
			target := indexing.ResolveImportTarget(rel, spec.Specifier, kind, exists)
			if target == nil || *target == rel || seenTargets[*target] {
				continue
			}
			seenTargets[*target] = true
			result.importTargets = append(result.importTargets, *target)
		}
	}
	if target := testTargetFor(rel); target != "" && exists(target) {
		result.testTarget = target
	}
	return result, nil
}

func addFile(g *Graph, parsed *parsedFile, fp FileFingerprint, exists func(string) bool) {
	rel := parsed.rel
	id := fileNodeID(rel)
	language := string(util.GetFullLanguageName(rel))
	base := filepath.Base(rel)
	g.AddNode(&Node{
		ID: id, Kind: KindFile, Name: base, Path: rel,
		Language: language, Size: fp.Size,
	})
	ensureDirChain(g, rel, exists)

	seenSymbols := map[string]bool{}
	for _, sym := range parsed.symbols {
		symID := id + "#" + sym.Name + ":" + strconv.Itoa(sym.Start)
		if seenSymbols[symID] {
			continue
		}
		seenSymbols[symID] = true
		g.AddNode(&Node{
			ID: symID, Kind: KindSymbol, Name: sym.Name, Path: rel,
			StartLine: sym.Start, EndLine: sym.End, Language: language, SymbolKind: sym.Kind,
		})
		g.AddEdge(Edge{Source: id, Target: symID, Kind: EdgeDefines})
	}

	for _, target := range parsed.importTargets {
		g.AddEdge(Edge{Source: id, Target: fileNodeID(target), Kind: EdgeImports})
	}

	if parsed.testTarget != "" {
		g.AddEdge(Edge{Source: id, Target: fileNodeID(parsed.testTarget), Kind: EdgeTests})
	}
}

// ensureDirChain 保证 rel 的所有父目录节点与 contains 边存在。
func ensureDirChain(g *Graph, rel string, exists func(string) bool) {
	g.ensureIndexes()
	dir := filepath.ToSlash(filepath.Dir(rel))
	if dir == "." || dir == "" {
		return
	}
	parts := strings.Split(dir, "/")
	child := ""
	prevDirID := ""
	for _, part := range parts {
		parent := child
		if child == "" {
			child = part
		} else {
			child = child + "/" + part
		}
		dirID := dirNodeID(child)
		if g.Node(dirID) == nil {
			g.AddNode(&Node{ID: dirID, Kind: KindDir, Name: part, Path: child})
			g.ensureIndexes()
		}
		if prevDirID != "" {
			addEdgeOnce(g, Edge{Source: prevDirID, Target: dirID, Kind: EdgeContains})
		}
		prevDirID = dirID
		_ = parent
	}
	addEdgeOnce(g, Edge{Source: prevDirID, Target: fileNodeID(rel), Kind: EdgeContains})
}

// addEdgeOnce 按 (source,target,kind) 去重添加边。
func addEdgeOnce(g *Graph, edge Edge) {
	g.ensureIndexes()
	for _, existing := range g.out[edge.Source] {
		if existing.Target == edge.Target && existing.Kind == edge.Kind {
			return
		}
	}
	g.AddEdge(edge)
}

// testTargetFor 按常见测试命名约定返回被测文件的相对路径。
func testTargetFor(rel string) string {
	dir := filepath.ToSlash(filepath.Dir(rel))
	if dir == "." {
		dir = ""
	}
	join := func(name string) string {
		if dir == "" {
			return name
		}
		return dir + "/" + name
	}
	name := filepath.Base(rel)
	switch {
	case strings.HasSuffix(name, "_test.go"):
		return join(strings.TrimSuffix(name, "_test.go") + ".go")
	case strings.HasPrefix(name, "test_") && strings.HasSuffix(name, ".py"):
		return join(strings.TrimPrefix(name, "test_"))
	case strings.HasSuffix(name, "_test.py"):
		return join(strings.TrimSuffix(name, "_test.py") + ".py")
	}
	for _, ext := range []string{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".mts", ".cts"} {
		for _, marker := range []string{".test", ".spec"} {
			suffix := marker + ext
			if strings.HasSuffix(name, suffix) {
				return join(strings.TrimSuffix(name, suffix) + ext)
			}
		}
	}
	return ""
}

// addCoChangeEdges 采样最近 git 历史，统计经常一起改的文件对作为弱边。
func addCoChangeEdges(ctx context.Context, g *Graph, root string) {
	logCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(logCtx, "git", "-C", root, "log",
		"--no-merges", "--name-only", "--pretty=format:__COMMIT__",
		"-n", strconv.Itoa(maxCoChangeCommits))
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = nil
	if err := cmd.Run(); err != nil {
		return
	}
	fileSet := map[string]bool{}
	for _, node := range g.Nodes {
		if node.Kind == KindFile {
			fileSet[node.Path] = true
		}
	}
	pairCounts := map[[2]string]int{}
	flush := func(commitFiles map[string]bool) {
		list := make([]string, 0, len(commitFiles))
		for file := range commitFiles {
			if fileSet[file] {
				list = append(list, file)
			}
		}
		sort.Strings(list)
		if len(list) < 2 || len(list) > 40 {
			return
		}
		for i := 0; i < len(list); i++ {
			for j := i + 1; j < len(list); j++ {
				pairCounts[[2]string{list[i], list[j]}]++
			}
		}
	}
	current := map[string]bool{}
	for _, line := range strings.Split(out.String(), "\n") {
		line = strings.TrimSpace(line)
		if line == "__COMMIT__" {
			flush(current)
			current = map[string]bool{}
			continue
		}
		if line != "" {
			current[filepath.ToSlash(line)] = true
		}
	}
	flush(current)

	type pairEdge struct {
		pair  [2]string
		count int
	}
	pairs := []pairEdge{}
	for pair, count := range pairCounts {
		if count >= minCoChangeFrequency {
			pairs = append(pairs, pairEdge{pair: pair, count: count})
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].count != pairs[j].count {
			return pairs[i].count > pairs[j].count
		}
		if pairs[i].pair[0] != pairs[j].pair[0] {
			return pairs[i].pair[0] < pairs[j].pair[0]
		}
		return pairs[i].pair[1] < pairs[j].pair[1]
	})
	if len(pairs) > maxCoChangeEdges {
		pairs = pairs[:maxCoChangeEdges]
	}
	for _, item := range pairs {
		addEdgeOnce(g, Edge{
			Source: fileNodeID(item.pair[0]), Target: fileNodeID(item.pair[1]),
			Kind: EdgeCoChange, Weight: float64(item.count),
		})
	}
}
