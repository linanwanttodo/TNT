// 文件级导入关系图：按语言提取 import/require/from 说明符，解析到工作区文件并持久化。
// 来源：core/indexing/importGraph.ts
package indexing

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ImportKind 是导入语法所属语言。
type ImportKind string

const (
	ImportKindTypeScript ImportKind = "typescript"
	ImportKindPython     ImportKind = "python"
	ImportKindGo         ImportKind = "go"
	ImportKindJava       ImportKind = "java"
	ImportKindRust       ImportKind = "rust"
	ImportKindCPP        ImportKind = "cpp"
)

// ImportEdge 是一条解析后的导入边。
type ImportEdge struct {
	Specifier string     `json:"specifier"`
	Kind      ImportKind `json:"kind"`
	// Target 是工作区相对目标；外部或未知时为 nil。
	Target *string `json:"target"`
}

// ImportHit 是依赖/被依赖查询命中项。
type ImportHit struct {
	Path  string `json:"path"`
	Depth int    `json:"depth"`
	Via   string `json:"via,omitempty"`
}

type storedFile struct {
	CacheKey string       `json:"cacheKey"`
	Edges    []ImportEdge `json:"edges"`
}

type storedWorkspace struct {
	Files map[string]*storedFile `json:"files"`
}

type storeShape struct {
	Version    int                         `json:"version"`
	Workspaces map[string]*storedWorkspace `json:"workspaces"`
}

const storeVersion = 1

// MAX_SOURCE_BYTES / MAX_DEPTH 定义单文件上限与遍历深度上限。
const (
	maxSourceBytes = 2 * 1024 * 1024
	maxImportDepth = 5
)

var importExtensions = map[string]ImportKind{
	".ts":   ImportKindTypeScript,
	".tsx":  ImportKindTypeScript,
	".mts":  ImportKindTypeScript,
	".cts":  ImportKindTypeScript,
	".js":   ImportKindTypeScript,
	".jsx":  ImportKindTypeScript,
	".mjs":  ImportKindTypeScript,
	".cjs":  ImportKindTypeScript,
	".py":   ImportKindPython,
	".go":   ImportKindGo,
	".java": ImportKindJava,
	".rs":   ImportKindRust,
	".c":    ImportKindCPP,
	".h":    ImportKindCPP,
	".cc":   ImportKindCPP,
	".cpp":  ImportKindCPP,
	".cxx":  ImportKindCPP,
	".hpp":  ImportKindCPP,
}

var scriptExtensions = []string{".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs"}

var (
	scriptImportFromRe = regexp.MustCompile(`(?m)^\s*import\s+(?:[^;]*?\bfrom\s+)?["']([^"']+)["']`)
	scriptExportFromRe = regexp.MustCompile(`(?m)^\s*export\s+(?:\*|\{[\s\S]*?\})\s+from\s+["']([^"']+)["']`)
	scriptRequireRe    = regexp.MustCompile(`\brequire\(\s*["']([^"']+)["']\s*\)`)
	scriptDynamicRe    = regexp.MustCompile(`\bimport\(\s*["']([^"']+)["']\s*\)`)
	pythonFromRe       = regexp.MustCompile(`(?m)^\s*from\s+([.\w]+)\s+import\b`)
	pythonImportRe     = regexp.MustCompile(`(?m)^\s*import\s+([^#\n]+)`)
	pythonAsRe         = regexp.MustCompile(`\s+as\s+`)
	goSingleImportRe   = regexp.MustCompile(`(?m)^\s*import\s+(?:[\w.]+\s+)?"([^"]+)"`)
	goBlockImportRe    = regexp.MustCompile(`(?m)^\s*import\s*\(([\s\S]*?)\)`)
	goInnerImportRe    = regexp.MustCompile(`(?m)^\s*(?:[._\w]+\s+)?"([^"]+)"`)
	javaImportRe       = regexp.MustCompile(`(?m)^\s*import\s+(?:static\s+)?([\w.]+)\s*;`)
	rustUseRe          = regexp.MustCompile(`(?m)^\s*use\s+([\w:]+)`)
	cppIncludeRe       = regexp.MustCompile(`(?m)^\s*#\s*include\s*[<"]([^>"]+)[>"]`)
)

type rawMatch struct {
	specifier string
	index     int
}

func commentedAt(text string, index int) bool {
	lineStart := strings.LastIndex(text[:index], "\n") + 1
	return strings.Contains(text[lineStart:index], "//")
}

func collectMatches(text string, pattern *regexp.Regexp, target []rawMatch) []rawMatch {
	for _, loc := range pattern.FindAllStringSubmatchIndex(text, -1) {
		if len(loc) < 4 || loc[2] < 0 {
			continue
		}
		if commentedAt(text, loc[0]) {
			continue
		}
		specifier := strings.TrimSpace(text[loc[2]:loc[3]])
		target = append(target, rawMatch{specifier: specifier, index: loc[0]})
	}
	return target
}

func scriptSpecifiers(text string) []rawMatch {
	matches := []rawMatch{}
	matches = collectMatches(text, scriptImportFromRe, matches)
	matches = collectMatches(text, scriptExportFromRe, matches)
	matches = collectMatches(text, scriptRequireRe, matches)
	matches = collectMatches(text, scriptDynamicRe, matches)
	return matches
}

func pythonSpecifiers(text string) []rawMatch {
	matches := []rawMatch{}
	matches = collectMatches(text, pythonFromRe, matches)
	for _, loc := range pythonImportRe.FindAllStringSubmatchIndex(text, -1) {
		if len(loc) < 4 || loc[2] < 0 {
			continue
		}
		body := text[loc[2]:loc[3]]
		for _, part := range strings.Split(body, ",") {
			name := pythonAsRe.Split(part, -1)[0]
			name = strings.TrimSpace(name)
			if name != "" {
				matches = append(matches, rawMatch{specifier: name, index: loc[0]})
			}
		}
	}
	return matches
}

func goSpecifiers(text string) []rawMatch {
	matches := []rawMatch{}
	matches = collectMatches(text, goSingleImportRe, matches)
	for _, loc := range goBlockImportRe.FindAllStringSubmatchIndex(text, -1) {
		if len(loc) < 4 || loc[2] < 0 {
			continue
		}
		block := text[loc[2]:loc[3]]
		innerStart := loc[2]
		inner := []rawMatch{}
		inner = collectMatches(block, goInnerImportRe, inner)
		for _, match := range inner {
			matches = append(matches, rawMatch{specifier: match.specifier, index: innerStart + match.index})
		}
	}
	return matches
}

func simpleSpecifiers(text string, pattern *regexp.Regexp, transform func(string) string) []rawMatch {
	matches := []rawMatch{}
	for _, loc := range pattern.FindAllStringSubmatchIndex(text, -1) {
		if len(loc) < 4 || loc[2] < 0 {
			continue
		}
		value := text[loc[2]:loc[3]]
		if transform != nil {
			value = transform(value)
		}
		if value != "" {
			matches = append(matches, rawMatch{specifier: value, index: loc[0]})
		}
	}
	return matches
}

// ExtractSpecifiers 按文件出现顺序返回去重后的模块说明符。
func ExtractSpecifiers(text string, kind ImportKind) []struct {
	Specifier string
	Kind      ImportKind
} {
	var matches []rawMatch
	switch kind {
	case ImportKindPython:
		matches = pythonSpecifiers(text)
	case ImportKindGo:
		matches = goSpecifiers(text)
	case ImportKindJava:
		matches = simpleSpecifiers(text, javaImportRe, nil)
	case ImportKindRust:
		matches = simpleSpecifiers(text, rustUseRe, func(v string) string {
			return strings.TrimRight(v, ":")
		})
	case ImportKindCPP:
		matches = simpleSpecifiers(text, cppIncludeRe, nil)
	default:
		matches = scriptSpecifiers(text)
	}

	sort.SliceStable(matches, func(i, j int) bool { return matches[i].index < matches[j].index })
	seen := map[string]bool{}
	result := []struct {
		Specifier string
		Kind      ImportKind
	}{}
	for _, match := range matches {
		key := string(kind) + ":" + match.specifier
		if match.specifier == "" || seen[key] {
			continue
		}
		seen[key] = true
		result = append(result, struct {
			Specifier string
			Kind      ImportKind
		}{Specifier: match.specifier, Kind: kind})
	}
	return result
}

var jsToTS = []struct {
	jsExtension  string
	tsExtensions []string
}{
	{".js", []string{".ts", ".tsx"}},
	{".jsx", []string{".tsx"}},
	{".mjs", []string{".mts"}},
	{".cjs", []string{".cts"}},
}

func fileCandidates(base string) []string {
	candidates := []string{base}
	for _, mapping := range jsToTS {
		if !strings.HasSuffix(base, mapping.jsExtension) {
			continue
		}
		stem := strings.TrimSuffix(base, mapping.jsExtension)
		for _, extension := range mapping.tsExtensions {
			candidates = append(candidates, stem+extension)
		}
	}
	for _, extension := range scriptExtensions {
		candidates = append(candidates, base+extension)
	}
	for _, extension := range scriptExtensions {
		candidates = append(candidates, base+"/index"+extension)
	}
	return candidates
}

func resolveScript(base string, exists func(string) bool) *string {
	for _, candidate := range fileCandidates(base) {
		if exists(candidate) {
			found := candidate
			return &found
		}
	}
	return nil
}

var pythonRelativeRe = regexp.MustCompile(`^(\.+)(.*)$`)

func resolvePython(source, specifier string, exists func(string) bool) *string {
	if relative := pythonRelativeRe.FindStringSubmatch(specifier); relative != nil {
		dots := len(relative[1]) - 1
		if dots < 0 {
			dots = 0
		}
		parts := []string{}
		for _, part := range strings.Split(relative[2], ".") {
			if part != "" {
				parts = append(parts, part)
			}
		}
		dir := path.Dir(source)
		segments := []string{dir}
		for i := 0; i < dots; i++ {
			segments = append(segments, "..")
		}
		segments = append(segments, parts...)
		base := path.Clean(path.Join(segments...))
		for _, candidate := range []string{base + ".py", base + "/__init__.py"} {
			if exists(candidate) {
				found := candidate
				return &found
			}
		}
		return nil
	}
	base := strings.ReplaceAll(specifier, ".", "/")
	for _, candidate := range []string{base + ".py", base + "/__init__.py"} {
		if exists(candidate) {
			found := candidate
			return &found
		}
	}
	return nil
}

// ResolveImportTarget 把说明符解析成工作区相对路径；外部或未知返回 nil。
func ResolveImportTarget(source, specifier string, kind ImportKind, exists func(string) bool) *string {
	if kind == ImportKindPython {
		return resolvePython(source, specifier, exists)
	}
	if kind == ImportKindCPP {
		if strings.HasPrefix(specifier, "<") {
			return nil
		}
		local := path.Clean(path.Join(path.Dir(source), specifier))
		if exists(local) {
			found := local
			return &found
		}
		if exists(specifier) {
			found := specifier
			return &found
		}
		return nil
	}
	if kind != ImportKindTypeScript || !strings.HasPrefix(specifier, ".") {
		return nil
	}
	base := path.Clean(path.Join(path.Dir(source), specifier))
	return resolveScript(base, exists)
}

func defaultImportStorePath() string {
	return filepath.Join(filepath.Dir(util.GetIndexSqlitePath()), "import-graph.json")
}

func emptyStore() storeShape {
	return storeShape{Version: storeVersion, Workspaces: map[string]*storedWorkspace{}}
}

func supportedImportKind(filePath string) (ImportKind, bool) {
	kind, ok := importExtensions[strings.ToLower(path.Ext(filePath))]
	return kind, ok
}

// ImportGraphService 是持久化的文件级导入关系图。
type ImportGraphService struct {
	root      string
	storePath string
}

// NewImportGraphService 创建服务；storePath 为空时用默认索引目录。
func NewImportGraphService(workspaceDir, storePath string) *ImportGraphService {
	root, err := filepath.Abs(workspaceDir)
	if err != nil {
		root = workspaceDir
	}
	if storePath == "" {
		storePath = defaultImportStorePath()
	}
	return &ImportGraphService{root: root, storePath: storePath}
}

func (s *ImportGraphService) load() storeShape {
	raw, err := os.ReadFile(s.storePath)
	if err != nil {
		return emptyStore()
	}
	var parsed storeShape
	if err := json.Unmarshal(raw, &parsed); err != nil || parsed.Version != storeVersion || parsed.Workspaces == nil {
		return emptyStore()
	}
	for _, workspace := range parsed.Workspaces {
		if workspace.Files == nil {
			workspace.Files = map[string]*storedFile{}
		}
	}
	return parsed
}

func (s *ImportGraphService) save(store storeShape) error {
	if err := os.MkdirAll(filepath.Dir(s.storePath), 0o755); err != nil {
		return err
	}
	encoded, err := json.Marshal(store)
	if err != nil {
		return err
	}
	temporary := s.storePath + ".tmp"
	if err := os.WriteFile(temporary, encoded, 0o644); err != nil {
		return err
	}
	return os.Rename(temporary, s.storePath)
}

func (s *ImportGraphService) files(ctx context.Context) ([]string, error) {
	uri := util.LocalPathToUri(s.root)
	ide := util.NewFileSystemIde(uri, "cli")
	found, err := WalkDir(ctx, uri, ide, &WalkerOptions{Include: "files"})
	if err != nil {
		return nil, err
	}
	relativeFiles := []string{}
	for _, entry := range found {
		relative := s.relativeToRoot(util.LocalPathOrUriToPath(entry))
		if strings.HasPrefix(relative, "..") {
			continue
		}
		if _, ok := supportedImportKind(relative); !ok {
			continue
		}
		relativeFiles = append(relativeFiles, relative)
	}
	return relativeFiles, nil
}

func (s *ImportGraphService) edgeFor(relative string, raw struct {
	Specifier string
	Kind      ImportKind
}) ImportEdge {
	target := ResolveImportTarget(relative, raw.Specifier, raw.Kind, func(rel string) bool {
		_, err := os.Stat(filepath.Join(s.root, filepath.FromSlash(rel)))
		return err == nil
	})
	return ImportEdge{Specifier: raw.Specifier, Kind: raw.Kind, Target: target}
}

// RefreshResult 是刷新统计。
type RefreshResult struct {
	Files  int `json:"files"`
	Parsed int `json:"parsed"`
}

// Refresh 遍历工作区，重读变更文件并持久化结果。
func (s *ImportGraphService) Refresh(ctx context.Context) (RefreshResult, error) {
	store := s.load()
	workspace, ok := store.Workspaces[s.root]
	if !ok || workspace == nil {
		workspace = &storedWorkspace{Files: map[string]*storedFile{}}
		store.Workspaces[s.root] = workspace
	}
	found, err := s.files(ctx)
	if err != nil {
		return RefreshResult{}, err
	}
	seen := map[string]bool{}
	for _, relative := range found {
		seen[relative] = true
	}
	parsed := 0
	for _, relative := range found {
		absolute := filepath.Join(s.root, filepath.FromSlash(relative))
		info, err := os.Stat(absolute)
		if err != nil || info.Size() > maxSourceBytes {
			continue
		}
		data, err := os.ReadFile(absolute)
		if err != nil {
			continue
		}
		text := string(data)
		sum := sha1.Sum([]byte(text))
		cacheKey := hex.EncodeToString(sum[:])
		if existing, ok := workspace.Files[relative]; ok && existing != nil && existing.CacheKey == cacheKey {
			continue
		}
		kind, ok := supportedImportKind(relative)
		if !ok {
			continue
		}
		raws := ExtractSpecifiers(text, kind)
		edges := make([]ImportEdge, 0, len(raws))
		for _, raw := range raws {
			edges = append(edges, s.edgeFor(relative, raw))
		}
		workspace.Files[relative] = &storedFile{CacheKey: cacheKey, Edges: edges}
		parsed++
	}

	for relative := range workspace.Files {
		if !seen[relative] {
			delete(workspace.Files, relative)
		}
	}

	exists := func(rel string) bool {
		_, err := os.Stat(filepath.Join(s.root, filepath.FromSlash(rel)))
		return err == nil
	}
	for relative, stored := range workspace.Files {
		for i := range stored.Edges {
			edge := stored.Edges[i]
			edge.Target = ResolveImportTarget(relative, edge.Specifier, edge.Kind, exists)
			stored.Edges[i] = edge
		}
	}

	if err := s.save(store); err != nil {
		return RefreshResult{}, err
	}
	return RefreshResult{Files: len(found), Parsed: parsed}, nil
}

func (s *ImportGraphService) relativeToRoot(file string) string {
	absolute := file
	if !filepath.IsAbs(file) {
		absolute = filepath.Join(s.root, file)
	}
	if resolved, err := filepath.Abs(absolute); err == nil {
		absolute = resolved
	}
	relative, err := filepath.Rel(s.root, absolute)
	if err != nil {
		return filepath.ToSlash(file)
	}
	return filepath.ToSlash(relative)
}

func (s *ImportGraphService) workspace() *storedWorkspace {
	store := s.load()
	if workspace, ok := store.Workspaces[s.root]; ok && workspace != nil {
		return workspace
	}
	return &storedWorkspace{Files: map[string]*storedFile{}}
}

func clampDepth(depth int) int {
	if depth < 1 {
		return 1
	}
	if depth > maxImportDepth {
		return maxImportDepth
	}
	return depth
}

// Dependencies 返回文件导入的目标（按解析后的边逐层展开）。
func (s *ImportGraphService) Dependencies(file string, depthArgs ...int) []ImportHit {
	depth := 1
	if len(depthArgs) > 0 {
		depth = depthArgs[0]
	}
	workspace := s.workspace()
	start := s.relativeToRoot(file)
	limit := clampDepth(depth)
	hits := []ImportHit{}
	seen := map[string]bool{start: true}
	frontier := []string{start}
	for level := 1; level <= limit && len(frontier) > 0; level++ {
		next := []string{}
		for _, current := range frontier {
			stored, ok := workspace.Files[current]
			if !ok || stored == nil {
				continue
			}
			for _, edge := range stored.Edges {
				if edge.Target == nil || seen[*edge.Target] {
					continue
				}
				seen[*edge.Target] = true
				hits = append(hits, ImportHit{Path: *edge.Target, Depth: level, Via: edge.Specifier})
				next = append(next, *edge.Target)
			}
		}
		frontier = next
	}
	return hits
}

// Dependents 返回导入该文件的源文件（反向边逐层展开）。
func (s *ImportGraphService) Dependents(file string, depthArgs ...int) []ImportHit {
	depth := 1
	if len(depthArgs) > 0 {
		depth = depthArgs[0]
	}
	workspace := s.workspace()
	start := s.relativeToRoot(file)
	type reverseEdge struct {
		source    string
		specifier string
	}
	reverse := map[string][]reverseEdge{}
	sources := make([]string, 0, len(workspace.Files))
	for source := range workspace.Files {
		sources = append(sources, source)
	}
	sort.Strings(sources)
	for _, source := range sources {
		stored := workspace.Files[source]
		if stored == nil {
			continue
		}
		for _, edge := range stored.Edges {
			if edge.Target == nil {
				continue
			}
			reverse[*edge.Target] = append(reverse[*edge.Target], reverseEdge{source: source, specifier: edge.Specifier})
		}
	}

	limit := clampDepth(depth)
	hits := []ImportHit{}
	seen := map[string]bool{start: true}
	frontier := []string{start}
	for level := 1; level <= limit && len(frontier) > 0; level++ {
		next := []string{}
		for _, current := range frontier {
			for _, edge := range reverse[current] {
				if seen[edge.source] {
					continue
				}
				seen[edge.source] = true
				hits = append(hits, ImportHit{Path: edge.source, Depth: level, Via: edge.specifier})
				next = append(next, edge.source)
			}
		}
		frontier = next
	}
	return hits
}

// Unresolved 返回文件导入且未在工作区内解析的说明符。
func (s *ImportGraphService) Unresolved(file string) []string {
	workspace := s.workspace()
	start := s.relativeToRoot(file)
	result := []string{}
	if stored, ok := workspace.Files[start]; ok && stored != nil {
		for _, edge := range stored.Edges {
			if edge.Target == nil {
				result = append(result, edge.Specifier)
			}
		}
	}
	return result
}

var (
	importGraphInstancesMu sync.Mutex
	importGraphInstances   = map[string]*ImportGraphService{}
)

// GetImportGraphService 按工作区根目录复用服务实例。
func GetImportGraphService(workspaceDir string) *ImportGraphService {
	if workspaceDir == "" {
		workspaceDir = util.WorkspaceRoot(nil)
	}
	root, err := filepath.Abs(workspaceDir)
	if err != nil {
		root = workspaceDir
	}
	importGraphInstancesMu.Lock()
	defer importGraphInstancesMu.Unlock()
	if instance, ok := importGraphInstances[root]; ok {
		return instance
	}
	instance := NewImportGraphService(root, "")
	importGraphInstances[root] = instance
	return instance
}
