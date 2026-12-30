// 本地 assistant / agent / config 定义文件的发现与读取，以及配置层共用的
// URI、路径、目录遍历小工具。
// 来源：core/config/loadLocalAssistants.ts
package config

import (
	"bufio"
	"context"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// SupportedAgentFiles 是工作区根目录下可识别的代理指令文件名
// （TS 中定义在 markdown/loadMarkdownRules.ts；为避免 config↔markdown 包循环依赖，
// 这里作为共享源，markdown 包再导出同名变量）。
var SupportedAgentFiles = []string{
	"AGENTS.md",
	"AGENT.md",
	"CLAUDE.md",
	"GEMINI.md",
}

// RulesMarkdownFilename 是代码库就近放置的规则文件名（core/llm/rules/constants.ts）。
const RulesMarkdownFilename = "rules.md"

// BlockTypes 是 config-yaml 中块类型名（packages/config-yaml/src/load/getBlockType.ts）。
var BlockTypes = []string{"models", "context", "data", "mcpServers", "rules", "prompts", "docs"}

// IsTntConfigRelatedUri 判断某个 URI 是否属于需要触发配置重载的文件。
func IsTntConfigRelatedUri(uri string) bool {
	if strings.HasSuffix(uri, ".tntrc.json") || strings.HasSuffix(uri, ".prompt") {
		return true
	}
	for _, file := range SupportedAgentFiles {
		if strings.HasSuffix(uri, "/"+file) {
			return true
		}
	}
	if strings.HasSuffix(uri, SystemPromptDotFile) {
		return true
	}
	if strings.Contains(uri, ".tnt") &&
		(strings.HasSuffix(uri, ".yaml") || strings.HasSuffix(uri, ".yml") || strings.HasSuffix(uri, ".json")) {
		return true
	}
	for _, blockType := range append(append([]string{}, BlockTypes...), "agents", "assistants", "configs") {
		if strings.Contains(uri, ".tnt/"+blockType) {
			return true
		}
	}
	return false
}

// IsTntAgentConfigFile 判断是否为 .tnt/agents、.tnt/assistants 或 .tnt/configs 下的 YAML。
func IsTntAgentConfigFile(uri string) bool {
	isYaml := strings.HasSuffix(uri, ".yaml") || strings.HasSuffix(uri, ".yml")
	if !isYaml {
		return false
	}
	normalized := uriNormalize(uri)
	return strings.Contains(normalized, "/.tnt/agents/") ||
		strings.Contains(normalized, "/.tnt/assistants/") ||
		strings.Contains(normalized, "/.tnt/configs/")
}

// IsColocatedRulesFile 判断是否是就近放置的 rules.md。
func IsColocatedRulesFile(uri string) bool {
	return getUriPathBasename(uri) == RulesMarkdownFilename
}

// DefinitionFile 是读取到的定义文件（路径为 URI）。
type DefinitionFile struct {
	Path    string
	Content string
}

func getDefinitionFilesInDir(ctx context.Context, ide core.IDE, dir, fileExtType string) []DefinitionFile {
	exists, err := ide.FileExists(ctx, dir)
	if err != nil || !exists {
		return []DefinitionFile{}
	}
	uris, err := walkDirHook(ctx, ide, dir, &WalkOptions{Source: "get assistant files"})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return []DefinitionFile{}
	}
	paths := make([]string, 0, len(uris))
	for _, uri := range uris {
		switch fileExtType {
		case "yaml":
			if strings.HasSuffix(uri, ".yaml") || strings.HasSuffix(uri, ".yml") {
				paths = append(paths, uri)
			}
		case "markdown":
			if strings.HasSuffix(uri, ".md") {
				paths = append(paths, uri)
			}
		default:
			if strings.HasSuffix(uri, ".yaml") || strings.HasSuffix(uri, ".yml") || strings.HasSuffix(uri, ".md") {
				paths = append(paths, uri)
			}
		}
	}
	results := make([]DefinitionFile, len(paths))
	errs := make([]error, len(paths))
	var wg sync.WaitGroup
	for i, uri := range paths {
		wg.Add(1)
		go func(idx int, fileURI string) {
			defer wg.Done()
			content, err := ide.ReadFile(ctx, fileURI)
			if err != nil {
				errs[idx] = err
				return
			}
			results[idx] = DefinitionFile{Path: fileURI, Content: content}
		}(i, uri)
	}
	wg.Wait()
	for _, readErr := range errs {
		if readErr != nil {
			fmt.Fprintln(os.Stderr, readErr)
			return []DefinitionFile{}
		}
	}
	return results
}

// LoadAssistantFilesOptions 是定义文件搜索范围的选项。
type LoadAssistantFilesOptions struct {
	IncludeGlobal    bool
	IncludeWorkspace bool
	// FileExtType 为 "yaml"、"markdown" 或空串（不限制）。
	FileExtType string
}

// GetDotTntSubDirs 返回工作区与全局目录下待扫描的 .tnt/<subDirName> 目录列表。
func GetDotTntSubDirs(ide core.IDE, options LoadAssistantFilesOptions, workspaceDirs []string, subDirName string) []string {
	fullDirs := []string{}
	if options.IncludeWorkspace {
		for _, dir := range workspaceDirs {
			fullDirs = append(fullDirs, joinPathsToUri(dir, ".tnt", subDirName))
		}
	}
	if options.IncludeGlobal {
		fullDirs = append(fullDirs, localPathToUri(getGlobalFolderWithName(subDirName)))
	}
	return fullDirs
}

// GetAllDotTntDefinitionFiles 在全局与工作区对应的子目录里搜索所有定义文件
// （例如 .tnt/assistants 或 .tnt/prompts）。
func GetAllDotTntDefinitionFiles(ctx context.Context, ide core.IDE, options LoadAssistantFilesOptions, subDirName string) ([]DefinitionFile, error) {
	workspaceDirs, err := ide.GetWorkspaceDirs(ctx)
	if err != nil {
		return nil, err
	}
	fullDirs := GetDotTntSubDirs(ide, options, workspaceDirs, subDirName)
	perDir := make([][]DefinitionFile, len(fullDirs))
	var wg sync.WaitGroup
	for i, dir := range fullDirs {
		wg.Add(1)
		go func(idx int, targetDir string) {
			defer wg.Done()
			perDir[idx] = getDefinitionFilesInDir(ctx, ide, targetDir, options.FileExtType)
		}(i, dir)
	}
	wg.Wait()
	result := make([]DefinitionFile, 0)
	for _, files := range perDir {
		result = append(result, files...)
	}
	return result, nil
}

// ---------- URI / 路径 / 目录遍历内联工具 ----------
// shortcut: core/util/uri.ts、pathToUri.ts、paths.ts、indexing/walkDir.ts（02.3/12 批次）
// 尚未落盘，先在本文件内联最小实现；落盘后统一改为调用 util / indexing。

// WalkOptions 是目录遍历选项（只覆盖本层用到的字段）。
type WalkOptions struct {
	Source string
}

// walkDirHook 允许测试替换目录遍历（与 TS 测试 mock walkDir 对应）。
var walkDirHook = walkDirDefault

// WalkDir 遍历目录下所有文件，返回文件 URI 列表。
func WalkDir(ctx context.Context, ide core.IDE, dir string, options *WalkOptions) ([]string, error) {
	return walkDirHook(ctx, ide, dir, options)
}

// WalkDirs 遍历工作区内所有文件。
func WalkDirs(ctx context.Context, ide core.IDE) ([]string, error) {
	dirs, err := ide.GetWorkspaceDirs(ctx)
	if err != nil {
		return nil, err
	}
	var all []string
	for _, dir := range dirs {
		uris, err := walkDirHook(ctx, ide, dir, nil)
		if err != nil {
			return nil, err
		}
		all = append(all, uris...)
	}
	return all, nil
}

var defaultIgnoredDirs = map[string]struct{}{
	".git": {}, "node_modules": {}, ".venv": {}, "venv": {}, "dist": {}, "build": {},
	"out": {}, "target": {}, ".next": {}, ".cache": {}, ".vscode": {}, ".idea": {},
	"__pycache__": {}, ".tnt": {},
}

// walkDirDefault 用 IDE.ListDir 做递归遍历；符号链接不跟随，跳过常见构建/依赖目录。
// shortcut: 不解析 .gitignore/.tntignore；待 12 批次 indexing/walkDir 落盘后替换。
func walkDirDefault(ctx context.Context, ide core.IDE, dir string, _ *WalkOptions) ([]string, error) {
	exists, err := ide.FileExists(ctx, dir)
	if err != nil {
		return nil, err
	}
	if !exists {
		return []string{}, nil
	}
	var out []string
	var visit func(string) error
	visit = func(current string) error {
		entries, err := ide.ListDir(ctx, current)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if len(entry) < 2 {
				continue
			}
			name, ok := entry[0].(string)
			if !ok {
				continue
			}
			entryType := entryFileType(entry[1])
			child := joinPathsToUri(current, name)
			if entryType == int(core.FileTypeDirectory) {
				if _, skip := defaultIgnoredDirs[name]; skip {
					continue
				}
				if err := visit(child); err != nil {
					return err
				}
				continue
			}
			out = append(out, child)
		}
		return nil
	}
	if err := visit(dir); err != nil {
		return nil, err
	}
	return out, nil
}

func entryFileType(value any) int {
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case core.FileType:
		return int(typed)
	case float64:
		return int(typed)
	default:
		return int(core.FileTypeUnkown)
	}
}

// pathToUriPathSegment 把 OS 路径片段规范成 URI 路径片段。
func pathToUriPathSegment(raw string) string {
	clean := strings.ReplaceAll(raw, "\\", "/")
	clean = strings.TrimPrefix(clean, "/")
	clean = strings.TrimSuffix(clean, "/")
	parts := strings.Split(clean, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

// uriResolve 实现 uri-js 的 URI.resolve 在文件路径场景下的语义。
func uriResolve(base, ref string) string {
	if ref == "" {
		return base
	}
	scheme := ""
	rest := base
	if idx := strings.Index(base, "://"); idx >= 0 {
		scheme = base[:idx+3]
		rest = base[idx+3:]
	}
	if strings.HasPrefix(ref, "/") {
		return scheme + path.Clean(ref)
	}
	dir := rest
	if slash := strings.LastIndex(dir, "/"); slash >= 0 {
		dir = dir[:slash+1]
	} else {
		dir = ""
	}
	joined := path.Clean(dir + ref)
	if strings.HasSuffix(ref, "/") && !strings.HasSuffix(joined, "/") {
		joined += "/"
	}
	return scheme + joined
}

// joinPathsToUri 拼接 URI 路径片段（对应 util/uri.ts 的 joinPathsToUri）。
func joinPathsToUri(uri string, segments ...string) string {
	base := uri
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	encoded := make([]string, len(segments))
	for i, segment := range segments {
		encoded[i] = pathToUriPathSegment(segment)
	}
	return uriResolve(base, strings.Join(encoded, "/"))
}

// localPathToUri 把本地路径转换为 file:/// URI；已是 file:// 时只告警。
func localPathToUri(localPath string) string {
	if strings.HasPrefix(localPath, "file://") {
		fmt.Fprintln(os.Stderr, "localPathToUri: path already starts with file://")
		return localPath
	}
	absolute := localPath
	if !filepath.IsAbs(absolute) {
		if resolved, err := filepath.Abs(absolute); err == nil {
			absolute = resolved
		}
	}
	parsed := &url.URL{Scheme: "file", Path: filepath.ToSlash(absolute)}
	return uriNormalize(parsed.String())
}

// localPathOrUriToPath 把 file:// URI 还原成本地路径；不是 URI 时原样返回。
func localPathOrUriToPath(localPathOrURI string) string {
	if !strings.HasPrefix(localPathOrURI, "file://") {
		return localPathOrURI
	}
	parsed, err := url.Parse(localPathOrURI)
	if err != nil {
		return localPathOrURI
	}
	return filepath.FromSlash(parsed.Path)
}

// uriNormalize 去掉 URI 路径中的 . 与 .. 片段，保留 scheme 与 query。
func uriNormalize(rawURI string) string {
	scheme := ""
	rest := rawURI
	if idx := strings.Index(rawURI, "://"); idx >= 0 {
		scheme = rawURI[:idx+3]
		rest = rawURI[idx+3:]
	}
	cleaned := path.Clean(rest)
	if strings.HasSuffix(rest, "/") && !strings.HasSuffix(cleaned, "/") {
		cleaned += "/"
	}
	return scheme + cleaned
}

func getCleanUriPath(rawURI string) string {
	parsed, err := url.Parse(rawURI)
	uriPath := ""
	if err == nil {
		uriPath = parsed.Path
	} else {
		uriPath = rawURI
	}
	clean := strings.TrimPrefix(uriPath, "/")
	clean = strings.TrimSuffix(clean, "/")
	return clean
}

// getUriPathBasename 返回 URI 路径最后一段（已解码）。
func getUriPathBasename(rawURI string) string {
	clean := getCleanUriPath(rawURI)
	parts := strings.Split(clean, "/")
	basename := ""
	if len(parts) > 0 {
		basename = parts[len(parts)-1]
	}
	if decoded, err := url.PathUnescape(basename); err == nil {
		return decoded
	}
	return basename
}

// UriSearchResult 是 findUriInDirs 的返回结构；FoundInDir 为空串表示未找到。
type UriSearchResult struct {
	URI                    string
	RelativePathOrBasename string
	FoundInDir             string
}

// FindUriInDirs 判断 uri 是否位于某个候选目录下，并给出相对路径。
func FindUriInDirs(uri string, dirURICandidates []string) (UriSearchResult, error) {
	uriComps, err := url.Parse(uri)
	if err != nil || uriComps.Scheme == "" {
		return UriSearchResult{}, fmt.Errorf("Invalid uri: %s", uri)
	}
	uriPathParts := strings.Split(getCleanUriPath(uri), "/")
	for _, dir := range dirURICandidates {
		dirComps, err := url.Parse(dir)
		if err != nil || dirComps.Scheme == "" {
			return UriSearchResult{}, fmt.Errorf("Invalid uri: %s", dir)
		}
		if uriComps.Scheme != dirComps.Scheme {
			continue
		}
		dirPathParts := strings.Split(getCleanUriPath(dir), "/")
		if len(uriPathParts) < len(dirPathParts) {
			continue
		}
		matches := true
		for i := range dirPathParts {
			if dirPathParts[i] != uriPathParts[i] {
				matches = false
				break
			}
		}
		if matches {
			decoded := make([]string, 0, len(uriPathParts)-len(dirPathParts))
			for _, part := range uriPathParts[len(dirPathParts):] {
				if unescaped, err := url.PathUnescape(part); err == nil {
					decoded = append(decoded, unescaped)
				} else {
					decoded = append(decoded, part)
				}
			}
			return UriSearchResult{
				URI:                    uri,
				RelativePathOrBasename: strings.Join(decoded, "/"),
				FoundInDir:             dir,
			}, nil
		}
	}
	return UriSearchResult{
		URI:                    uri,
		RelativePathOrBasename: getUriPathBasename(uri),
		FoundInDir:             "",
	}, nil
}

// getTntGlobalPath 返回全局配置目录（必要时创建）。
func getTntGlobalPath() string {
	continuePath := util.GlobalDir("")
	if _, err := os.Stat(continuePath); os.IsNotExist(err) {
		_ = os.MkdirAll(continuePath, 0o755)
	}
	return continuePath
}

func getGlobalFolderWithName(name string) string {
	return filepath.Join(getTntGlobalPath(), name)
}

func getConfigJsonPath() string {
	return filepath.Join(getTntGlobalPath(), "config.json")
}

func getConfigYamlPath() string {
	return filepath.Join(getTntGlobalPath(), "config.yaml")
}

func getConfigTsPath() string {
	return filepath.Join(getTntGlobalPath(), "config.ts")
}

func getConfigJsPath() string {
	return filepath.Join(getTntGlobalPath(), "config.js")
}

func getPrimaryConfigFilePath() string {
	configYamlPath := getConfigYamlPath()
	if _, err := os.Stat(configYamlPath); err == nil {
		return configYamlPath
	}
	return getConfigJsonPath()
}

func getEsbuildBinaryPath() string {
	return filepath.Join(getTntGlobalPath(), "node_modules", ".bin", "esbuild")
}

// getTntDotEnv 解析 ~/.tnt/.env（不存在返回空 map）。
// shortcut: util/paths.ts 的 getTntDotEnv 未落盘；内联同样的 KEY=VALUE 解析。
func getTntDotEnv() map[string]string {
	filePath := filepath.Join(getTntGlobalPath(), ".env")
	result := map[string]string{}
	file, err := os.Open(filePath)
	if err != nil {
		return result
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		if idx := strings.Index(line, "="); idx > 0 {
			key := strings.TrimSpace(line[:idx])
			value := strings.TrimSpace(line[idx+1:])
			value = strings.Trim(value, `"'`)
			result[key] = value
		}
	}
	return result
}
