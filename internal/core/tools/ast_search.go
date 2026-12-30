// 文件用途：AstSearch 工具：按语法树形状（tree-sitter 语法）搜索代码，
// 支持 $NAME / $$$NAME 元变量模式与 kind 节点类型列表。
//
// 来源：core/tools/astSearch.ts
package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/tools/nativesearch"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const (
	astDefaultHeadLimit    = 40
	astMaxHeadLimit        = 200
	astDefaultMaxFiles     = 4000
	astMaxFileBytes        = 1_500_000
	astMaxTotalChars       = 20_000
	astMinTotalChars       = 2000
	astMaxSnippetLines     = 3
	astMaxSnippetLineChars = 200
	astMaxCaptureChars     = 60
	astMaxSubjectChars     = 80
)

var astSearchLanguageNames = []string{
	"typescript", "tsx", "javascript", "python", "go", "rust", "java",
	"c", "cpp", "c_sharp", "ruby", "php", "bash", "lua", "elixir",
}

var astSearchLanguages = func() map[string]struct{} {
	set := make(map[string]struct{}, len(astSearchLanguageNames))
	for _, name := range astSearchLanguageNames {
		set[name] = struct{}{}
	}
	return set
}()

// AstSearchArgs 是 AstSearch 的参数。
type AstSearchArgs struct {
	Pattern     string
	Kind        string
	Path        string
	FilePattern string
	HeadLimit   any
}

type astMatchLine struct {
	file  string
	match util.StructuralMatch
}

type astScanRequest struct {
	root           string
	displayRoot    string
	pattern        string
	filePattern    string
	kinds          []string
	maxMatches     int
	rootIsFile     bool
	patternMode    bool
	hasFilePattern bool
}

type astLanguageProblem struct {
	language string
	problem  string
}

type astScanStats struct {
	matches        []astMatchLine
	reachedLimit   bool
	stopped        bool
	oversized      int
	unreadable     int
	languageIssues []astLanguageProblem
}

func astMaxFiles() int {
	return util.ParseEnvNumber(os.Getenv("TNT_AST_SEARCH_MAX_FILES"), astDefaultMaxFiles)
}

// astTruncate 按字符截断并追加省略号。
func astTruncate(text string, limit int) string {
	runes := []rune(text)
	if len(runes) > limit {
		return string(runes[:limit]) + "…"
	}
	return text
}

func astFileExtension(file string) string {
	base := file
	if index := strings.LastIndex(file, "/"); index != -1 {
		base = file[index+1:]
	}
	if index := strings.LastIndex(file, "\\"); index != -1 {
		base = base[index+1:]
	}
	dot := strings.LastIndex(base, ".")
	if dot <= 0 {
		return ""
	}
	return strings.ToLower(base[dot+1:])
}

func astSnippetOf(match util.StructuralMatch) []string {
	lines := strings.Split(match.Text, "\n")
	if len(lines) > astMaxSnippetLines {
		lines = lines[:astMaxSnippetLines]
	}
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		out = append(out, astTruncate(line, astMaxSnippetLineChars))
	}
	return out
}

var astWhitespaceRe = regexp.MustCompile(`\s+`)

func astCapturesOf(match util.StructuralMatch) string {
	if len(match.Captures) == 0 {
		return ""
	}
	names := make([]string, 0, len(match.Captures))
	for name := range match.Captures {
		names = append(names, name)
	}
	sort.Strings(names)
	parts := make([]string, 0, len(names))
	for _, name := range names {
		text := astWhitespaceRe.ReplaceAllString(match.Captures[name], " ")
		parts = append(parts, fmt.Sprintf("%s=%s", name, astTruncate(strings.TrimSpace(text), astMaxCaptureChars)))
	}
	return strings.Join(parts, ", ")
}

func astFlatten(text string) string {
	return strings.TrimSpace(astWhitespaceRe.ReplaceAllString(text, " "))
}

// parseAstScanRequest 校验参数并构造扫描请求；失败时返回格式化错误文案。
func parseAstScanRequest(args map[string]any) (*astScanRequest, string) {
	pattern, _ := args["pattern"].(string)
	kindRaw, _ := args["kind"].(string)
	kind := strings.TrimSpace(kindRaw)
	if strings.TrimSpace(pattern) == "" && kind == "" {
		return nil, formatToolError(
			"AstSearch needs a pattern (code with $NAME metavariables) or a kind (comma-separated node kinds).",
			"the call named neither a structural pattern nor a node kind to list",
			`pass pattern, such as "console.log($A)", or kind, such as "call_expression"`,
		)
	}
	if strings.TrimSpace(pattern) != "" && kind != "" {
		return nil, formatToolError(
			"AstSearch takes pattern or kind, not both.",
			"pattern matches code structure while kind lists every node of one type",
			"send exactly one of pattern or kind",
		)
	}
	rootArg := workspaceRoot()
	if pathArg, ok := args["path"].(string); ok && strings.TrimSpace(pathArg) != "" {
		rootArg = strings.TrimSpace(pathArg)
	}
	root := rootArg
	if !filepath.IsAbs(root) {
		root = filepath.Join(workspaceRoot(), rootArg)
	}
	root = filepath.Clean(root)
	info, err := os.Stat(root)
	if err != nil {
		return nil, formatToolError(
			"Path does not exist: "+rootArg,
			"there is nothing to scan at that path",
			"check the path with Glob, or omit path to scan the workspace root",
		)
	}
	maxMatches := astDefaultHeadLimit
	if requested, ok := asFloat(args["head_limit"]); ok && requested > 0 {
		value := int(requested)
		if value > astMaxHeadLimit {
			value = astMaxHeadLimit
		}
		maxMatches = value
	}
	kinds := make([]string, 0)
	for _, entry := range strings.Split(kind, ",") {
		trimmed := strings.TrimSpace(entry)
		if trimmed != "" {
			kinds = append(kinds, trimmed)
		}
	}
	filePattern := ""
	hasFilePattern := false
	if raw, ok := args["file_pattern"].(string); ok && strings.TrimSpace(raw) != "" {
		filePattern = strings.TrimSpace(raw)
		hasFilePattern = true
	}
	displayRoot := root
	if info.Mode().IsRegular() {
		displayRoot = filepath.Dir(root)
	}
	return &astScanRequest{
		root:           root,
		displayRoot:    displayRoot,
		rootIsFile:     info.Mode().IsRegular(),
		patternMode:    strings.TrimSpace(pattern) != "",
		pattern:        pattern,
		kinds:          kinds,
		maxMatches:     maxMatches,
		filePattern:    filePattern,
		hasFilePattern: hasFilePattern,
	}, ""
}

func astCandidateFiles(request *astScanRequest, extensionGlobs []string) (files []string, listingTruncated bool, rgMissing bool, err error) {
	if request.rootIsFile {
		return []string{request.root}, false, false, nil
	}
	if os.Getenv("TNT_SEARCH_BACKEND") == "rg" && !CheckIfRipgrepIsInstalled() {
		return nil, false, true, nil
	}
	pattern := request.filePattern
	listed, truncated, listErr := nativesearch.ListCandidateFiles(request.root, extensionGlobs, pattern, astMaxFiles(), workspaceRoot())
	if listErr != nil {
		return nil, false, false, listErr
	}
	files = make([]string, 0, len(listed))
	for _, file := range listed {
		if filepath.IsAbs(file) {
			files = append(files, filepath.Clean(file))
		} else {
			files = append(files, filepath.Clean(filepath.Join(request.root, file)))
		}
	}
	return files, truncated, false, nil
}

func scanAstWorkspace(ctx context.Context, request *astScanRequest, candidates []string) astScanStats {
	compiledByLanguage := make(map[string]*util.CompiledStructuralPattern)
	failedLanguages := make(map[string]struct{})
	stats := astScanStats{matches: make([]astMatchLine, 0)}
	for _, file := range candidates {
		if err := ThrowIfAborted(ctx); err != nil {
			stats.stopped = true
			break
		}
		languageID := ""
		if language, ok := util.SupportedLanguages[astFileExtension(file)]; ok {
			languageID = string(language)
		}
		if languageID == "" {
			continue
		}
		if _, ok := astSearchLanguages[languageID]; !ok {
			continue
		}
		compiled := compiledByLanguage[languageID]
		if request.patternMode && compiled == nil {
			if _, failed := failedLanguages[languageID]; !failed {
				attempt := util.CompileStructuralPattern(file, request.pattern)
				if attempt.OK {
					compiledByLanguage[languageID] = attempt.Pattern
					compiled = attempt.Pattern
				} else {
					failedLanguages[languageID] = struct{}{}
					problem := attempt.Reason
					if attempt.Detail != "" {
						problem = fmt.Sprintf("%s (%s)", attempt.Reason, attempt.Detail)
					}
					stats.languageIssues = append(stats.languageIssues, astLanguageProblem{language: languageID, problem: problem})
				}
			}
		}
		if request.patternMode && compiled == nil {
			continue
		}
		info, statErr := os.Stat(file)
		if statErr != nil {
			stats.unreadable++
			continue
		}
		if info.Size() > astMaxFileBytes {
			stats.oversized++
			continue
		}
		data, readErr := os.ReadFile(file)
		if readErr != nil {
			stats.unreadable++
			continue
		}
		contents := string(data)
		remaining := request.maxMatches - len(stats.matches)
		var outcome *util.StructuralSearchOutcome
		if request.patternMode {
			outcome = util.FindStructuralMatches(file, contents, compiled, remaining)
		} else {
			outcome = util.FindNodesOfKinds(file, contents, request.kinds, remaining)
		}
		if outcome == nil {
			continue
		}
		for _, match := range outcome.Matches {
			stats.matches = append(stats.matches, astMatchLine{file: file, match: match})
		}
		if outcome.ReachedLimit {
			stats.reachedLimit = true
			break
		}
	}
	return stats
}

func renderAstScan(request *astScanRequest, stats astScanStats, listingTruncated bool) string {
	lines := make([]string, 0)
	subject := fmt.Sprintf("kinds %s", strings.Join(request.kinds, ", "))
	if request.patternMode {
		subject = fmt.Sprintf("`%s`", astTruncate(astFlatten(request.pattern), astMaxSubjectChars))
	}
	plural := "es"
	if len(stats.matches) == 1 {
		plural = ""
	}
	lines = append(lines, fmt.Sprintf("%d match%s for %s", len(stats.matches), plural, subject))

	budget := astMaxTotalChars
	if budget < astMinTotalChars {
		budget = astMinTotalChars
	}
	budgetCapped := false
	for _, entry := range stats.matches {
		relative, err := filepath.Rel(request.displayRoot, entry.file)
		if err != nil {
			relative = entry.file
		}
		relative = strings.ReplaceAll(relative, string(filepath.Separator), "/")
		where := fmt.Sprintf("%s:%d:%d", relative, entry.match.StartLine, entry.match.StartColumn)
		blockLines := []string{where}
		for _, snippet := range astSnippetOf(entry.match) {
			blockLines = append(blockLines, "  "+snippet)
		}
		if captures := astCapturesOf(entry.match); captures != "" {
			blockLines = append(blockLines, "  "+captures)
		}
		block := strings.Join(blockLines, "\n")
		if len([]rune(block)) > budget {
			budgetCapped = true
			break
		}
		budget -= len([]rune(block))
		lines = append(lines, block)
	}
	if stats.reachedLimit {
		lines = append(lines, fmt.Sprintf("[stopped at the %d-match limit; raise head_limit or narrow the pattern]", request.maxMatches))
	}
	if budgetCapped && !stats.reachedLimit {
		lines = append(lines, "[stopped early: the answer budget ran out]")
	}
	if stats.stopped {
		lines = append(lines, "[stopped early: the run was cancelled]")
	}
	for _, issue := range stats.languageIssues {
		lines = append(lines, fmt.Sprintf("[pattern not usable for %s: %s]", issue.language, issue.problem))
	}
	if stats.oversized > 0 {
		lines = append(lines, fmt.Sprintf("[%d file(s) over %d bytes were not parsed]", stats.oversized, astMaxFileBytes))
	}
	if stats.unreadable > 0 {
		lines = append(lines, fmt.Sprintf("[%d file(s) could not be read]", stats.unreadable))
	}
	if listingTruncated {
		lines = append(lines, fmt.Sprintf("[file listing stopped at %d files; narrow path or file_pattern]", astMaxFiles()))
	}
	return strings.Join(lines, "\n")
}

// AstSearchTool 是 AstSearch 工具定义。
var AstSearchTool = &Tool{
	Name:        "AstSearch",
	DisplayName: "AST Search",
	Description: fmt.Sprintf(`Search code by syntax-tree shape instead of text: parses files with the workspace's local tree-sitter grammars and reports every node that matches a structural pattern. Metavariables make the pattern general - $NAME matches one node (repeated names must match equal text), $$$NAME matches any run of nodes, $_ and $$$ are anonymous wildcards - so 'console.log($A)' finds every call regardless of its argument, and formatting or comments never break a match. kind lists every node of the named grammar kinds instead (e.g. 'call_expression'). Give either pattern or kind, not both. Languages: %s. Searches only files ripgrep lists (gitignore honoured), at most %d of them and %dMB each, and says when it stopped early. Use Search for regexes and text, FindSymbol for declarations the language server knows; edits go through Edit or ApplyPatch, never here.`,
		strings.Join(astSearchLanguageNames, ", "), astDefaultMaxFiles, astMaxFileBytes/1000000),
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{},
		Properties: map[string]ParameterSchema{
			"pattern": {
				Type:        "string",
				Description: "Code pattern in the target language, with $NAME / $$$NAME metavariables (e.g. 'console.log($A)' or 'function $F($$$ARGS) { $$$BODY }')",
			},
			"kind": {
				Type:        "string",
				Description: "Comma-separated tree-sitter node kinds to list instead of a pattern (e.g. 'call_expression')",
			},
			"path": {
				Type:        "string",
				Description: "Directory or file to search (defaults to the current working directory)",
			},
			"file_pattern": {
				Type:        "string",
				Description: "Restrict to files matching this glob, e.g. 'src/**/*.ts'",
			},
			"head_limit": {
				Type:        "number",
				Description: fmt.Sprintf("Maximum matches to return (default %d, ceiling %d)", astDefaultHeadLimit, astMaxHeadLimit),
			},
		},
	},
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySignal,
	EvaluateToolCallPolicy: func(basePolicy any, parsedArgs map[string]any) any {
		if basePolicy == "disabled" {
			return basePolicy
		}
		target := workspaceRoot()
		if named, ok := parsedArgs["path"].(string); ok && strings.TrimSpace(named) != "" {
			target = named
		}
		if isWithinWorkspace(target, "") {
			return basePolicy
		}
		return "allowedWithPermission"
	},
	Preprocess: func(args map[string]any) (PreprocessToolCallResult, error) {
		pattern, _ := args["pattern"].(string)
		kind, _ := args["kind"].(string)
		display := pattern
		if display == "" {
			display = kind
		}
		shown := astTruncate(astFlatten(display), astMaxSubjectChars)
		return PreprocessToolCallResult{
			Args:    args,
			Preview: []ToolCallPreview{{Type: "text", Content: fmt.Sprintf(`Will structurally search for: "%s"`, shown)}},
		}, nil
	},
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		ctx := context.Background()
		if runCtx != nil && runCtx.Signal != nil {
			ctx = runCtx.Signal
		}
		if err := ThrowIfAborted(ctx); err != nil {
			return nil, err
		}
		request, errorText := parseAstScanRequest(args)
		if errorText != "" {
			return errorText, nil
		}
		extensionGlobs := make([]string, 0, len(util.SupportedLanguages))
		for extension, language := range util.SupportedLanguages {
			if _, ok := astSearchLanguages[string(language)]; ok {
				extensionGlobs = append(extensionGlobs, "*."+extension)
			}
		}
		sort.Strings(extensionGlobs)
		files, listingTruncated, rgMissing, err := astCandidateFiles(request, extensionGlobs)
		if err != nil {
			return nil, err
		}
		if rgMissing {
			return "AstSearch needs ripgrep (rg) to list files; Search and Glob need it too. Install ripgrep and retry.", nil
		}
		stats := scanAstWorkspace(ctx, request, files)
		return renderAstScan(request, stats, listingTruncated), nil
	},
}
