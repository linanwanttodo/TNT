// 静态上下文服务：从光标处的“洞”出发，借助 LSP 类型定义与 tree-sitter 收集
// 相关类型片段和相关头文件，生成静态上下文补全片段。
//
// 来源：core/autocomplete/context/static-context/StaticContextService.ts
package static_context

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete/snippets"
	autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// StaticContextService 依赖 IDE 的类型定义/签名帮助与文件读取能力。
type StaticContextService struct {
	ide core.IDE
}

// NewStaticContextService 创建静态上下文服务。
func NewStaticContextService(ide core.IDE) *StaticContextService {
	return &StaticContextService{ide: ide}
}

// LogAutocompleteStaticSnippet 把静态上下文打印到日志（调试用）。
func (s *StaticContextService) LogAutocompleteStaticSnippet(ctx StaticContext, label string) {
	if label == "" {
		label = "Static Snippet"
	}
	fmt.Printf("=== %s ===\n", label)
	fmt.Println("Hole Type:", ctx.HoleType)

	fmt.Printf("\nRelevant Types (%d files):\n", len(ctx.RelevantTypes))
	for filepath, types := range ctx.RelevantTypes {
		fmt.Printf("  📁 %s\n", filepath)
		for _, typ := range types {
			fmt.Printf("    • %s\n", typ)
		}
	}

	fmt.Printf("\nRelevant Headers (%d files):\n", len(ctx.RelevantHeaders))
	for filepath, headers := range ctx.RelevantHeaders {
		fmt.Printf("  📁 %s\n", filepath)
		for _, header := range headers {
			fmt.Printf("    • %s\n", header)
		}
	}
}

// FormatAutocompleteStaticSnippet 把静态上下文格式化为可读文本。
func FormatAutocompleteStaticSnippet(ctx StaticContext) string {
	var b strings.Builder
	b.WriteString("AutocompleteStaticSnippet:\n")
	b.WriteString("  holeType: " + ctx.HoleType + "\n")

	b.WriteString("  relevantTypes:\n")
	if len(ctx.RelevantTypes) == 0 {
		b.WriteString("    (none)\n")
	} else {
		for filepath, types := range ctx.RelevantTypes {
			b.WriteString("    " + filepath + ": [" + strings.Join(types, ", ") + "]\n")
		}
	}

	b.WriteString("  relevantHeaders:\n")
	if len(ctx.RelevantHeaders) == 0 {
		b.WriteString("    (none)\n")
	} else {
		for filepath, headers := range ctx.RelevantHeaders {
			b.WriteString("    " + filepath + ": [" + strings.Join(headers, ", ") + "]\n")
		}
	}

	return b.String()
}

// GetContext 计算光标处的静态上下文并转换为补全片段。
func (s *StaticContextService) GetContext(ctx context.Context, helper *autocompleteutil.HelperVars) ([]snippets.AutocompleteStaticSnippet, error) {
	tsFiles := s.getTypeScriptFilesFromWorkspaces(ctx, helper.WorkspaceUris)

	holeContext, err := s.getHoleContext(ctx, helper.FileContents, helper.Filepath, helper.Pos)
	if err != nil {
		return nil, err
	}

	relevantTypes, err := s.extractRelevantTypes(ctx, holeContext.FullHoverResult, holeContext.FunctionName, holeContext.Range.Start.Line, holeContext.Source, map[string]string{})
	if err != nil {
		return nil, err
	}

	relevantHeaders, err := s.extractRelevantHeaders(ctx, tsFiles, relevantTypes, holeContext.FunctionTypeSpan, helper.Pos, holeContext.ReturnTypeIsAny)
	if err != nil {
		return nil, err
	}

	relevantTypesToReturn := make(map[string][]string)
	for _, entry := range relevantTypes {
		relevantTypesToReturn[entry.SourceFile] = append(relevantTypesToReturn[entry.SourceFile], entry.TypeSpan)
	}

	relevantHeadersToReturn := make(map[string][]string)
	for _, entry := range relevantHeaders {
		existing := relevantHeadersToReturn[entry.SourceFile]
		found := false
		for _, v := range existing {
			if v == entry.TypeSpan {
				found = true
				break
			}
		}
		if !found {
			relevantHeadersToReturn[entry.SourceFile] = append(existing, entry.TypeSpan)
		}
	}

	contextInfo := StaticContext{
		HoleType:        holeContext.FunctionTypeSpan,
		RelevantTypes:   relevantTypesToReturn,
		RelevantHeaders: relevantHeadersToReturn,
	}

	s.LogAutocompleteStaticSnippet(contextInfo, "")

	result := make([]snippets.AutocompleteStaticSnippet, 0)
	result = append(result, snippets.AutocompleteStaticSnippet{
		Type:     snippets.AutocompleteSnippetTypeStatic,
		Content:  holeContext.FullHoverResult,
		Filepath: fileURLForPath(holeContext.Source),
	})

	for filepath, typs := range contextInfo.RelevantTypes {
		result = append(result, snippets.AutocompleteStaticSnippet{
			Type:     snippets.AutocompleteSnippetTypeStatic,
			Content:  strings.Join(typs, "\n"),
			Filepath: fileURLForPath(filepath),
		})
	}

	for filepath, headers := range contextInfo.RelevantHeaders {
		result = append(result, snippets.AutocompleteStaticSnippet{
			Type:     snippets.AutocompleteSnippetTypeStatic,
			Content:  strings.Join(headers, "\n"),
			Filepath: fileURLForPath(filepath),
		})
	}

	return result, nil
}

func fileURLForPath(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = p
	}
	return util.LocalPathToUri(abs)
}

func (s *StaticContextService) getHoleContext(ctx context.Context, sketchFileContent, sketchFilePath string, cursorPosition core.Position) (HoleContext, error) {
	sketchFilePath = util.LocalPathOrUriToPath(sketchFilePath)
	// 注入“洞” @ 以触发 tree-sitter 错误节点。
	injectedContent, insertErr := insertAtPosition(sketchFileContent, cursorPosition, "@;")
	if insertErr != nil {
		return HoleContext{}, insertErr
	}

	ast, err := astFor(sketchFilePath, injectedContent)
	if err != nil || ast == nil {
		return HoleContext{}, errors.New("failed to get ast")
	}
	language := util.GetFullLanguageName(sketchFilePath)
	query, ok := util.GetQueryForFile(sketchFilePath, "static-context-queries/hole-queries/"+string(language)+".scm")
	if !ok || query == nil {
		return HoleContext{}, fmt.Errorf("getHoleContext: failed to get query for file %s and language %s", sketchFilePath, language)
	}

	captures := queryCaptures(query, ast.RootNode)
	res := HoleContext{
		Range:  core.Range{Start: core.Position{}, End: core.Position{}},
		Source: "file://" + sketchFilePath,
	}
	paramsTypes := ""
	for _, c := range captures {
		if c.Node == nil {
			continue
		}
		switch c.Name {
		case "function.decl":
			res.FullHoverResult = c.Node.Text
		case "function.name":
			res.FunctionName = c.Node.Text
		case "function.params":
			paramsTypes = c.Node.Text
			res.Range = core.Range{
				Start: core.Position{Line: c.Node.StartPosition.Row, Character: c.Node.StartPosition.Column},
				End:   core.Position{Line: c.Node.EndPosition.Row, Character: c.Node.EndPosition.Column},
			}
		case "function.type":
			res.FunctionTypeSpan = c.Node.Text
			res.Range = core.Range{
				Start: core.Position{Line: c.Node.StartPosition.Row, Character: c.Node.StartPosition.Column},
				End:   core.Position{Line: c.Node.EndPosition.Row, Character: c.Node.EndPosition.Column},
			}
		}
	}

	if res.FunctionTypeSpan == "" {
		res.FunctionTypeSpan = paramsTypes + " => any"
		res.ReturnTypeIsAny = true
	}

	return res, nil
}

func (s *StaticContextService) extractRelevantTypes(ctx context.Context, declText, typeName string, startLine int, currentFile string, foundContents map[string]string) (RelevantTypes, error) {
	foundSoFar := make(RelevantTypes)
	err := s.extractRelevantTypesHelper(ctx, declText, typeName, startLine, foundSoFar, currentFile, foundContents)
	return foundSoFar, err
}

func (s *StaticContextService) extractRelevantTypesHelper(ctx context.Context, declText, typeName string, startLine int, foundSoFar RelevantTypes, currentFile string, foundContents map[string]string) error {
	if _, ok := foundSoFar[typeName]; ok {
		return nil
	}
	ast, err := astFor(currentFile, declText)
	if err != nil || ast == nil {
		return fmt.Errorf("failed to get ast for file %s", currentFile)
	}
	foundSoFar[typeName] = TypeSpanAndSourceFileAndAst{
		TypeSpan:   declText,
		SourceFile: strings.TrimPrefix(currentFile, "file://"),
		Ast:        ast,
	}

	language := util.GetFullLanguageName(currentFile)
	query, ok := util.GetQueryForFile(currentFile, "static-context-queries/relevant-types-queries/"+string(language)+"-extract-identifiers.scm")
	if !ok || query == nil {
		return fmt.Errorf("failed to get query for file %s and language %s", currentFile, language)
	}

	identifiers := queryCaptures(query, ast.RootNode)
	for _, identifier := range identifiers {
		if identifier.Node == nil {
			continue
		}
		if _, ok := foundSoFar[identifier.Node.Text]; ok {
			continue
		}

		typeDefinitions, gotoErr := s.ide.GotoTypeDefinition(ctx, core.Location{
			Filepath: currentFile,
			Position: core.Position{
				Character: identifier.Node.StartPosition.Column,
				Line:      startLine + identifier.Node.StartPosition.Row,
			},
		})
		if gotoErr != nil {
			fmt.Println(gotoErr)
			continue
		}
		if len(typeDefinitions) == 0 {
			continue
		}

		tdLocation := typeDefinitions[0]
		content, hasContent := foundContents[tdLocation.Filepath]
		if !hasContent {
			readContent, readErr := s.ide.ReadFile(ctx, tdLocation.Filepath)
			if readErr != nil {
				fmt.Println(readErr)
				continue
			}
			content = readContent
			foundContents[tdLocation.Filepath] = content
		}

		tdAst, astErr := astFor(tdLocation.Filepath, content)
		if astErr != nil || tdAst == nil {
			fmt.Println(fmt.Errorf("failed to get ast for file %s", tdLocation.Filepath))
			continue
		}
		decl := FindEnclosingTypeDeclaration(content, tdLocation.Range.Start.Line, tdLocation.Range.Start.Character, tdAst)
		if decl == nil {
			fmt.Printf("failed to get decl for file %s\n", tdLocation.Filepath)
			continue
		}
		if err := s.extractRelevantTypesHelper(ctx, decl.FullText, identifier.Node.Text, tdLocation.Range.Start.Line, foundSoFar, tdLocation.Filepath, foundContents); err != nil {
			fmt.Println(err)
		}
	}
	return nil
}

func (s *StaticContextService) extractRelevantHeaders(ctx context.Context, sources []string, relevantTypes RelevantTypes, holeType string, cursorPosition core.Position, returnTypeIsAny bool) (RelevantHeaders, error) {
	relevantContext := make(RelevantHeaders, 0)
	if returnTypeIsAny {
		return relevantContext, nil
	}
	// 用 map 去重：Go 结构体可比，等价于 TS 用 JSON.stringify 做键。
	relevantContextMap := make(map[TypeSpanAndSourceFile]TypeSpanAndSourceFile)
	foundNormalForms := make(map[string]string)

	targetTypes, err := s.generateTargetTypes(relevantTypes, holeType)
	if err != nil {
		return nil, err
	}

	for _, source := range sources {
		topLevelDecls, declErr := extractTopLevelDecls(source, nil)
		if declErr != nil {
			return nil, declErr
		}
		for _, tld := range topLevelDecls {
			// pattern 0 是 let/const，1 是 var，2 是 fun
			originalDeclText := ""
			if tld.PatternIndex == 2 {
				for _, d := range tld.Captures {
					if d.Name == "top.fn.decl" {
						originalDeclText = d.Node.Text
						break
					}
				}
			} else {
				for _, d := range tld.Captures {
					if d.Name == "top.var.decl" {
						originalDeclText = d.Node.Text
						break
					}
				}
			}

			if tld.PatternIndex == 2 {
				funcType, typeErr := ExtractFunctionTypeFromDecl(tld)
				if typeErr != nil {
					// 多半是没有显式返回类型标注，退回签名帮助。
					sigHelp, sigErr := s.ide.GetSignatureHelp(ctx, core.Location{Filepath: source, Position: cursorPosition})
					if sigErr != nil || sigHelp == nil || len(sigHelp.Signatures) == 0 {
						continue
					}
					funcType = convertToArrowType(sigHelp.Signatures[0].Label)
				}
				wrapped := "type __TMP = " + funcType + ";"

				ast, astErr := astFor("file.ts", wrapped)
				if astErr != nil || ast == nil {
					return nil, fmt.Errorf("failed to generate ast for %s", wrapped)
				}

				var alias *util.SyntaxNode
				if len(ast.RootNode.NamedChildren) > 0 {
					alias = ast.RootNode.NamedChildren[0]
				}
				if alias == nil || alias.Type != "type_alias_declaration" {
					return nil, errors.New("extractRelevantHeaders: Failed to parse type alias")
				}
				valueNode := alias.ChildForFieldName("value")
				if valueNode == nil {
					return nil, errors.New("No type value found")
				}
				baseNode := UnwrapToBaseType(valueNode)

				s.extractRelevantHeadersHelper(originalDeclText, baseNode, targetTypes, relevantTypes, &relevantContext, relevantContextMap, foundNormalForms, source)
			} else {
				var varTypNode *util.SyntaxNode
				for _, d := range tld.Captures {
					if d.Name == "top.var.type" {
						varTypNode = d.Node
						break
					}
				}
				if varTypNode == nil {
					continue
				}
				s.extractRelevantHeadersHelper(originalDeclText, varTypNode, targetTypes, relevantTypes, &relevantContext, relevantContextMap, foundNormalForms, source)
			}
		}
	}

	for _, v := range relevantContextMap {
		relevantContext = append(relevantContext, v)
	}
	return relevantContext, nil
}

func (s *StaticContextService) extractRelevantHeadersHelper(originalDeclText string, node *util.SyntaxNode, targetTypes []*util.SyntaxNode, relevantTypes RelevantTypes, relevantContext *RelevantHeaders, relevantContextMap map[TypeSpanAndSourceFile]TypeSpanAndSourceFile, foundNormalForms map[string]string, source string) {
	if node == nil {
		return
	}
	for _, typ := range targetTypes {
		if s.isTypeEquivalent(node, typ, relevantTypes, foundNormalForms) {
			entry := TypeSpanAndSourceFile{TypeSpan: originalDeclText, SourceFile: source}
			relevantContextMap[entry] = entry
		}

		if node.Type == "function_type" {
			for _, c := range node.NamedChildren {
				if c != nil && c.Type == "return_type" {
					s.extractRelevantHeadersHelper(originalDeclText, c, targetTypes, relevantTypes, relevantContext, relevantContextMap, foundNormalForms, source)
					break
				}
			}
		} else if node.Type == "tuple_type" {
			for _, c := range node.NamedChildren {
				s.extractRelevantHeadersHelper(originalDeclText, c, targetTypes, relevantTypes, relevantContext, relevantContextMap, foundNormalForms, source)
			}
		}
	}
}

func (s *StaticContextService) generateTargetTypes(relevantTypes RelevantTypes, holeType string) ([]*util.SyntaxNode, error) {
	targetTypes := make([]*util.SyntaxNode, 0)
	ast, err := astFor("file.ts", "type T = "+holeType+";")
	if err != nil || ast == nil {
		return nil, fmt.Errorf("failed to generate ast for %s", holeType)
	}
	var alias *util.SyntaxNode
	if len(ast.RootNode.NamedChildren) > 0 {
		alias = ast.RootNode.NamedChildren[0]
	}
	if alias == nil || alias.Type != "type_alias_declaration" {
		return nil, errors.New("generateTargetTypes: Failed to parse type alias")
	}
	valueNode := alias.ChildForFieldName("value")
	if valueNode == nil {
		return nil, errors.New("No type value found")
	}
	baseNode := UnwrapToBaseType(valueNode)
	targetTypes = append(targetTypes, baseNode)
	targetTypes, err = s.generateTargetTypesHelper(relevantTypes, holeType, targetTypes, baseNode)
	if err != nil {
		return nil, err
	}
	return targetTypes, nil
}

func appendUniqueNode(nodes []*util.SyntaxNode, node *util.SyntaxNode) []*util.SyntaxNode {
	for _, existing := range nodes {
		if existing == node {
			return nodes
		}
	}
	return append(nodes, node)
}

func (s *StaticContextService) generateTargetTypesHelper(relevantTypes RelevantTypes, currType string, targetTypes []*util.SyntaxNode, node *util.SyntaxNode) ([]*util.SyntaxNode, error) {
	if node == nil {
		return targetTypes, nil
	}

	if node.Type == "function_type" {
		if returnType := node.ChildForFieldName("return_type"); returnType != nil {
			targetTypes = appendUniqueNode(targetTypes, returnType)
			var err error
			targetTypes, err = s.generateTargetTypesHelper(relevantTypes, currType, targetTypes, returnType)
			if err != nil {
				return nil, err
			}
		}
	}

	if node.Type == "tuple_type" {
		for _, child := range node.NamedChildren {
			if child != nil {
				targetTypes = appendUniqueNode(targetTypes, child)
				var err error
				targetTypes, err = s.generateTargetTypesHelper(relevantTypes, currType, targetTypes, child)
				if err != nil {
					return nil, err
				}
			}
		}
	}

	if alias, ok := relevantTypes[node.Text]; ok {
		ast, err := astFor("file.ts", alias.TypeSpan)
		if err != nil || ast == nil {
			return nil, fmt.Errorf("failed to generate ast for %s", alias.TypeSpan)
		}
		var aliasNode *util.SyntaxNode
		if len(ast.RootNode.NamedChildren) > 0 {
			aliasNode = ast.RootNode.NamedChildren[0]
		}
		if aliasNode == nil || aliasNode.Type != "type_alias_declaration" {
			fmt.Println("generateTargetTypesHelper: Failed to parse type alias")
			return targetTypes, nil
		}
		valueNode := aliasNode.ChildForFieldName("value")
		if valueNode == nil {
			return nil, errors.New("No type value found")
		}
		baseNode := UnwrapToBaseType(valueNode)
		return s.generateTargetTypesHelper(relevantTypes, currType, targetTypes, baseNode)
	}

	return targetTypes, nil
}

func (s *StaticContextService) isTypeEquivalent(node, typ *util.SyntaxNode, relevantTypes RelevantTypes, foundNormalForms map[string]string) bool {
	if node == nil || typ == nil {
		return false
	}
	normT1, ok := foundNormalForms[node.Text]
	if !ok {
		normT1 = s.normalize(node, relevantTypes)
		foundNormalForms[node.Text] = normT1
	}
	normT2, ok := foundNormalForms[typ.Text]
	if !ok {
		normT2 = s.normalize(typ, relevantTypes)
		foundNormalForms[typ.Text] = normT2
	}
	return normT1 == normT2
}

func (s *StaticContextService) normalize(node *util.SyntaxNode, relevantTypes RelevantTypes) string {
	if node == nil {
		return ""
	}

	switch node.Type {
	case "function_type":
		var params *util.SyntaxNode
		if len(node.Children) > 0 {
			params = node.Children[0] // formal_parameters
		}
		returnType := node.ChildForFieldName("type")
		if returnType == nil && len(node.NamedChildren) > 1 {
			returnType = node.NamedChildren[1]
		}

		paramTypeParts := make([]string, 0)
		if params != nil {
			for _, param := range params.NamedChildren {
				if param == nil {
					continue
				}
				paramType := param.ChildForFieldName("type")
				if paramType == nil && len(param.NamedChildren) > 0 {
					paramType = param.NamedChildren[len(param.NamedChildren)-1]
				}
				paramTypeParts = append(paramTypeParts, s.normalize(paramType, relevantTypes))
			}
		}
		paramTypes := strings.Join(paramTypeParts, ", ")
		ret := s.normalize(returnType, relevantTypes)
		return "(" + paramTypes + ") => " + ret

	case "tuple_type":
		elements := make([]string, 0, len(node.NamedChildren))
		for _, c := range node.NamedChildren {
			elements = append(elements, s.normalize(c, relevantTypes))
		}
		return "[" + strings.Join(elements, ", ") + "]"

	case "union_type":
		parts := make([]string, 0, len(node.NamedChildren))
		for _, c := range node.NamedChildren {
			parts = append(parts, s.normalize(c, relevantTypes))
		}
		return strings.Join(parts, " | ")

	case "type_identifier":
		alias, ok := relevantTypes[node.Text]
		if !ok {
			return node.Text
		}
		// 把别名类型片段包装成 type alias 再解析；TS 这里直接把结构体拼进模板字符串。
		wrapped := "type __TMP = " + alias.TypeSpan + ";"
		tree, err := astFor("file.ts", wrapped)
		if err != nil || tree == nil {
			return node.Text
		}
		aliases := descendantsOfType(tree.RootNode, "type_alias_declaration")
		if len(aliases) == 0 {
			return node.Text
		}
		valueNode := aliases[0].ChildForFieldName("value")
		return s.normalize(valueNode, relevantTypes)

	case "predefined_type", "number", "string":
		return node.Text

	default:
		return node.Text
	}
}

// insertAtPosition 在指定行列插入文本，保持原有换行风格（支持 LF/CRLF）。
func insertAtPosition(contents string, cursorPosition core.Position, insertText string) (string, error) {
	lines := splitLinesPreserve(contents)
	line := cursorPosition.Line
	character := cursorPosition.Character
	if line < 0 || line >= len(lines) {
		return "", errors.New("Invalid line number")
	}
	targetLine := lines[line]
	if character < 0 || character > len(targetLine) {
		return "", errors.New("Invalid character index")
	}
	lines[line] = targetLine[:character] + insertText + targetLine[character:]
	return strings.Join(lines, "\n"), nil
}

// splitLinesPreserve 复刻 JS 的 contents.split(/\r?\n/)。
var crlfSplitRe = regexp.MustCompile(`\r?\n`)

func splitLinesPreserve(contents string) []string {
	return crlfSplitRe.Split(contents, -1)
}

// convertToArrowType 把 LSP 签名文本尽量转成 "(params) => returnType"。
var (
	sigPatternStandard    = regexp.MustCompile(`^(\w+)\s*\((.*?)\)\s*:\s*(.+)$`)
	sigPatternWithGeneric = regexp.MustCompile(`^(\w+)\s*<[^>]*>\s*\((.*?)\)\s*:\s*(.+)$`)
	sigPatternModified    = regexp.MustCompile(`^(?:export\s+)?(?:function\s+)?(\w+)\s*\((.*?)\)\s*:\s*(.+)$`)
)

func convertToArrowType(signature string) string {
	for _, pattern := range []*regexp.Regexp{sigPatternStandard, sigPatternWithGeneric, sigPatternModified} {
		match := pattern.FindStringSubmatch(signature)
		if match != nil {
			return "(" + match[2] + ") => " + match[3]
		}
	}
	return signature
}

func (s *StaticContextService) getTypeScriptFilesFromWorkspaces(ctx context.Context, workspaceUris []string) []string {
	tsExtensions := []string{".ts"}
	allTsFiles := make([]string, 0)

	for _, workspaceURI := range workspaceUris {
		folderPath := workspaceURI
		if strings.HasPrefix(workspaceURI, "file://") {
			folderPath = util.LocalPathOrUriToPath(workspaceURI)
		}
		tsFiles := s.scanDirectoryForTypeScriptFiles(ctx, folderPath, tsExtensions)
		allTsFiles = append(allTsFiles, tsFiles...)
	}

	return allTsFiles
}

var skipDirs = map[string]bool{
	"node_modules": true,
	".git":         true,
	".vscode":      true,
	"dist":         true,
	"build":        true,
	"out":          true,
	".next":        true,
	"coverage":     true,
	".nyc_output":  true,
	"tmp":          true,
	"temp":         true,
	".cache":       true,
}

func shouldSkipDirectory(dirName string) bool {
	return skipDirs[dirName] || strings.HasPrefix(dirName, ".")
}

func (s *StaticContextService) scanDirectoryForTypeScriptFiles(ctx context.Context, dirPath string, tsExtensions []string) []string {
	tsFiles := make([]string, 0)

	var scanRecursively func(currentPath string)
	scanRecursively = func(currentPath string) {
		currentURI := util.LocalPathToUri(currentPath)
		entries, err := s.ide.ListDir(ctx, currentURI)
		if err != nil {
			fmt.Printf("Error reading directory %s: %v\n", currentPath, err)
			return
		}
		for _, entry := range entries {
			if len(entry) < 2 {
				continue
			}
			name, _ := entry[0].(string)
			fileType, _ := entry[1].(int)
			fullPath := util.LocalPathOrUriToPath(filepath.Join(currentPath, name))

			if fileType == int(core.FileTypeDirectory) {
				if !shouldSkipDirectory(name) {
					scanRecursively(fullPath)
				}
			} else if fileType == int(core.FileTypeFile) {
				extension := strings.ToLower(filepath.Ext(name))
				for _, ext := range tsExtensions {
					if ext == extension {
						tsFiles = append(tsFiles, fullPath)
						break
					}
				}
			}
		}
	}

	scanRecursively(dirPath)
	return tsFiles
}

// queryCaptures 在占位 Query 上返回空捕获；接入真 tree-sitter 后替换。
func queryCaptures(query *util.Query, root *util.SyntaxNode) []QueryCapture {
	if query == nil || root == nil {
		return nil
	}
	return nil
}
