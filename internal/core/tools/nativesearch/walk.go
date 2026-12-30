// 原生目录遍历：按 ripgrep 风格应用 include/exclude/denied glob 与
// .gitignore/.ignore 规则，不依赖外部搜索程序。
// 来源：core/tools/nativeSearch/walk.ts
package nativesearch

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// WalkOptions 是遍历选项。
type WalkOptions struct {
	// Root 是开始列出的目录（或文件）。
	Root string
	// WorkspaceRoot 是忽略规则链的起点，默认等于 Root。
	WorkspaceRoot string
	// IncludeGlobs 是要包含的文件 glob；为空表示全部。
	IncludeGlobs []string
	// ExcludeGlobs 是要排除的 ripgrep 风格 glob。
	ExcludeGlobs []string
	// DeniedGlobs 是权限策略 glob，命中文件永不返回。
	DeniedGlobs        []string
	IncludeHiddenFiles bool
	IncludeHiddenDirs  bool
	// RespectIgnoreFiles 为 nil 时按 TS 默认 true 处理。
	RespectIgnoreFiles *bool
	// MaxFiles 为 0 表示不限制。
	MaxFiles int
	// Signal 对应 TS 的 AbortSignal；nil 表示不可取消。
	Signal context.Context
}

// WalkedFile 是一个命中的文件。
type WalkedFile struct {
	// Path 是磁盘上的绝对路径。
	Path string
	// Relative 是相对遍历根的文件路径，使用正斜杠。
	Relative string
}

type ignoreRule struct {
	regex   *regexp.Regexp
	negated bool
	dirOnly bool
}

type ignoreLayer struct {
	// dir 是该层规则锚定的绝对目录。
	dir string
	// prefix 是遍历根到 dir 的路径；nil 表示祖先层。
	prefix *string
	rules  []ignoreRule
}

func toPosix(value string) string {
	return filepath.ToSlash(value)
}

func normalizeGlob(glob string) string {
	glob = strings.ReplaceAll(glob, "\\", "/")
	return strings.TrimPrefix(glob, "./")
}

func expandBraces(pattern string) []string {
	open := strings.Index(pattern, "{")
	if open == -1 {
		return []string{pattern}
	}
	close := strings.Index(pattern[open:], "}")
	if close == -1 {
		return []string{pattern}
	}
	close += open
	before := pattern[:open]
	options := strings.Split(pattern[open+1:close], ",")
	after := pattern[close+1:]
	var out []string
	for _, option := range options {
		out = append(out, expandBraces(before+option+after)...)
	}
	return out
}

func globBodyToRegExp(pattern string) string {
	var source strings.Builder
	for index := 0; index < len(pattern); index++ {
		char := pattern[index]
		if char == '*' {
			if index+1 < len(pattern) && pattern[index+1] == '*' {
				next := index + 2
				for next < len(pattern) && pattern[next] == '*' {
					next++
				}
				if next < len(pattern) && pattern[next] == '/' {
					source.WriteString("(?:.*/)?")
					index = next
				} else {
					source.WriteString(".*")
					index = next - 1
				}
				continue
			}
			source.WriteString("[^/]*")
			continue
		}
		if char == '?' {
			source.WriteString("[^/]")
			continue
		}
		if char == '[' {
			closeIndex := strings.Index(pattern[index+1:], "]")
			if closeIndex == -1 {
				source.WriteString("\\[")
				continue
			}
			closeIndex += index + 1
			body := pattern[index+1 : closeIndex]
			if strings.HasPrefix(body, "!") {
				body = "^" + body[1:]
			}
			source.WriteString("[" + strings.ReplaceAll(body, "\\", "\\\\") + "]")
			index = closeIndex
			continue
		}
		if strings.ContainsRune(".+^$|()\\", rune(char)) {
			source.WriteString("\\")
			source.WriteByte(char)
			continue
		}
		source.WriteByte(char)
	}
	return source.String()
}

type compiledGlob struct {
	matcher      *regexp.Regexp
	basenameOnly bool
}

func compileGlob(glob string) compiledGlob {
	normalized := normalizeGlob(glob)
	pattern := strings.TrimPrefix(normalized, "/")
	alternatives := make([]string, 0)
	for _, alternative := range expandBraces(pattern) {
		alternatives = append(alternatives, globBodyToRegExp(alternative))
	}
	matcher := regexp.MustCompile("^(?:" + strings.Join(alternatives, "|") + ")$")
	return compiledGlob{
		matcher:      matcher,
		basenameOnly: !strings.Contains(pattern, "/"),
	}
}

// matchesGlob 用编译好的 include glob 匹配一个文件相对路径。
func matchesGlob(glob compiledGlob, relative string) bool {
	if glob.basenameOnly {
		base := relative
		if idx := strings.LastIndex(relative, "/"); idx != -1 {
			base = relative[idx+1:]
		}
		return glob.matcher.MatchString(base)
	}
	return glob.matcher.MatchString(relative)
}

// compileIgnorePattern 把一行 gitignore 规则翻译为匹配器。
// 含斜杠的模式锚定到所在目录，不含斜杠的在任意深度匹配路径分量；
// 取反由调用方按规则顺序处理。
func compileIgnorePattern(line string) (ignoreRule, bool) {
	pattern := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
	if pattern == "" || strings.HasPrefix(pattern, "#") {
		return ignoreRule{}, false
	}
	negated := false
	if strings.HasPrefix(pattern, "!") {
		negated = true
		pattern = pattern[1:]
	}
	if strings.HasPrefix(pattern, "\\#") || strings.HasPrefix(pattern, "\\!") {
		pattern = pattern[1:]
	}
	dirOnly := false
	if strings.HasSuffix(pattern, "/") {
		dirOnly = true
		pattern = pattern[:len(pattern)-1]
	}
	anchored := false
	if strings.HasPrefix(pattern, "/") {
		anchored = true
		pattern = pattern[1:]
	} else if strings.Contains(pattern, "/") {
		anchored = true
	}
	if pattern == "" {
		return ignoreRule{}, false
	}
	if strings.Contains(pattern, "/") {
		anchored = true
	}
	body := globBodyToRegExp(pattern)
	source := "(?:^|/)(?:" + body + ")$"
	if anchored {
		source = "^(?:" + body + ")$"
	}
	regex, err := regexp.Compile(source)
	if err != nil {
		return ignoreRule{}, false
	}
	return ignoreRule{regex: regex, negated: negated, dirOnly: dirOnly}, true
}

func compileIgnoreFile(patterns []string) []ignoreRule {
	rules := make([]ignoreRule, 0)
	for _, pattern := range patterns {
		if compiled, ok := compileIgnorePattern(pattern); ok {
			rules = append(rules, compiled)
		}
	}
	return rules
}

func excluderMatches(excluders []compiledGlob, relative string, dir bool) bool {
	if len(excluders) == 0 {
		return false
	}
	candidates := []string{relative}
	if dir {
		candidates = append(candidates, relative+"/")
	}
	for _, excluder := range excluders {
		if excluder.basenameOnly {
			if matchesGlob(excluder, relative) {
				return true
			}
		} else {
			for _, candidate := range candidates {
				if excluder.matcher.MatchString(candidate) {
					return true
				}
			}
		}
	}
	return false
}

func readIgnoreFile(dir, name string) []string {
	text, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return nil
	}
	return strings.Split(strings.ReplaceAll(string(text), "\r\n", "\n"), "\n")
}

func layerForDirectory(dir string, respectIgnoreFiles bool, prefix *string) *ignoreLayer {
	if !respectIgnoreFiles {
		return nil
	}
	var patterns []string
	for _, name := range []string{".gitignore", ".ignore"} {
		if found := readIgnoreFile(dir, name); found != nil {
			patterns = append(patterns, found...)
		}
	}
	rules := compileIgnoreFile(patterns)
	if len(rules) == 0 {
		return nil
	}
	return &ignoreLayer{dir: dir, prefix: prefix, rules: rules}
}

func ancestorLayers(root, workspaceRoot string, respectIgnoreFiles bool) []*ignoreLayer {
	if !respectIgnoreFiles {
		return nil
	}
	rootResolved, err := filepath.Abs(root)
	if err != nil {
		return nil
	}
	stop, err := filepath.Abs(workspaceRoot)
	if err != nil {
		return nil
	}
	insideRoot, err := filepath.Rel(stop, rootResolved)
	if err != nil || rootResolved == stop || strings.HasPrefix(insideRoot, "..") || filepath.IsAbs(insideRoot) {
		return nil
	}
	current := filepath.Dir(rootResolved)
	var directories []string
	for {
		directories = append(directories, current)
		if current == stop {
			break
		}
		parent := filepath.Dir(current)
		if parent == current {
			return nil
		}
		current = parent
	}
	layers := make([]*ignoreLayer, 0)
	// 最外层在前，内层忽略文件才能覆盖外层规则。
	for i := len(directories) - 1; i >= 0; i-- {
		if layer := layerForDirectory(directories[i], respectIgnoreFiles, nil); layer != nil {
			layers = append(layers, layer)
		}
	}
	return layers
}

// layerDecision 返回 -1 无规则命中，0 显式保留，1 忽略。
func layerDecision(layer *ignoreLayer, relative string, dir bool) int {
	decision := -1
	for _, rule := range layer.rules {
		if rule.dirOnly && !dir {
			continue
		}
		if !rule.regex.MatchString(relative) {
			continue
		}
		if rule.negated {
			decision = 0
		} else {
			decision = 1
		}
	}
	return decision
}

func ignoredByLayers(layers []*ignoreLayer, relativeFromRoot, absolute string, dir bool) bool {
	for index := len(layers) - 1; index >= 0; index-- {
		layer := layers[index]
		var relative string
		if layer.prefix == nil {
			rel, err := filepath.Rel(layer.dir, absolute)
			if err != nil {
				continue
			}
			relative = toPosix(rel)
			if relative == "." {
				relative = ""
			}
			if relative == "" || strings.HasPrefix(relative, "..") || filepath.IsAbs(relative) {
				continue
			}
		} else if *layer.prefix == "" {
			relative = relativeFromRoot
		} else if strings.HasPrefix(relativeFromRoot, *layer.prefix+"/") {
			relative = relativeFromRoot[len(*layer.prefix)+1:]
		} else {
			continue
		}
		decision := layerDecision(layer, relative, dir)
		if decision == 1 {
			return true
		}
		if decision == 0 {
			return false
		}
	}
	return false
}

// WalkFiles 从单一根列出文件而不启动外部搜索程序。
// 忽略文件按目录读取，隐藏目录默认不进入。
func WalkFiles(options WalkOptions) []WalkedFile {
	root, err := filepath.Abs(options.Root)
	if err != nil {
		return nil
	}
	rootStat, err := os.Stat(root)
	if err != nil {
		return nil
	}
	includeGlobs := make([]compiledGlob, 0)
	for _, glob := range options.IncludeGlobs {
		if glob != "" {
			includeGlobs = append(includeGlobs, compileGlob(glob))
		}
	}
	rawExcluders := append([]string{}, options.ExcludeGlobs...)
	rawExcluders = append(rawExcluders, options.DeniedGlobs...)
	excluders := make([]compiledGlob, 0)
	for _, glob := range rawExcluders {
		if glob != "" {
			excluders = append(excluders, compileGlob(glob))
		}
	}
	respect := options.RespectIgnoreFiles == nil || *options.RespectIgnoreFiles
	includeHiddenFiles := options.IncludeHiddenFiles
	includeHiddenDirs := options.IncludeHiddenDirs
	maxFiles := options.MaxFiles
	if maxFiles <= 0 {
		maxFiles = math.MaxInt
	}
	aborted := func() bool {
		return options.Signal != nil && options.Signal.Err() != nil
	}
	matchesInclude := func(relative string) bool {
		if len(includeGlobs) == 0 {
			return true
		}
		for _, glob := range includeGlobs {
			if matchesGlob(glob, relative) {
				return true
			}
		}
		return false
	}

	if !rootStat.IsDir() {
		relative := filepath.Base(root)
		if !matchesInclude(relative) {
			return nil
		}
		if excluderMatches(excluders, relative, false) {
			return nil
		}
		return []WalkedFile{{Path: root, Relative: relative}}
	}

	workspaceRoot := options.WorkspaceRoot
	if workspaceRoot == "" {
		workspaceRoot = root
	}
	layers := ancestorLayers(root, workspaceRoot, respect)
	files := make([]WalkedFile, 0)

	var visit func(dir, relativeDir string)
	visit = func(dir, relativeDir string) {
		if len(files) >= maxFiles || aborted() {
			return
		}
		prefix := relativeDir
		localLayer := layerForDirectory(dir, respect, &prefix)
		if localLayer != nil {
			layers = append(layers, localLayer)
			defer func() { layers = layers[:len(layers)-1] }()
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			if len(files) >= maxFiles || aborted() {
				return
			}
			name := entry.Name()
			absolute := filepath.Join(dir, name)
			if relativeDir == "" {
				absolute = filepath.Join(root, name)
			}
			relative := name
			if relativeDir != "" {
				relative = relativeDir + "/" + name
			}
			if entry.IsDir() {
				if strings.HasPrefix(name, ".") && !includeHiddenDirs {
					continue
				}
				if excluderMatches(excluders, relative, true) {
					continue
				}
				if ignoredByLayers(layers, relative, absolute, true) {
					continue
				}
				visit(absolute, relative)
				continue
			}
			if !entry.Type().IsRegular() {
				continue
			}
			if strings.HasPrefix(name, ".") && !includeHiddenFiles {
				continue
			}
			if excluderMatches(excluders, relative, false) {
				continue
			}
			if ignoredByLayers(layers, relative, absolute, false) {
				continue
			}
			if !matchesInclude(relative) {
				continue
			}
			files = append(files, WalkedFile{Path: absolute, Relative: relative})
		}
	}

	visit(root, "")
	return files
}
