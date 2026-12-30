// 文件用途：确定“下一次可编辑区域/下一次跳转位置”的多种策略（naive、sliding、rerank、staticRerank、static）及 AST 辅助函数。
// 来源：core/nextEdit/NextEditEditableRegionCalculator.ts
package nextedit

import (
	"context"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// EditableRegionStrategy 是可编辑区域计算策略。
type EditableRegionStrategy string

const (
	// EditableRegionStrategyNaive 把整份文件当作可编辑区。
	EditableRegionStrategyNaive EditableRegionStrategy = "naive"
	// EditableRegionStrategySliding 以滑动窗口切分文件。
	EditableRegionStrategySliding EditableRegionStrategy = "sliding"
	// EditableRegionStrategyRerank 用 rerank 模型选最相关片段。
	EditableRegionStrategyRerank EditableRegionStrategy = "rerank"
	// EditableRegionStrategyStaticRerank 先用静态分析找候选再用 reranker 排序。
	EditableRegionStrategyStaticRerank EditableRegionStrategy = "staticRerank"
	// EditableRegionStrategyStatic 纯静态分析。
	EditableRegionStrategyStatic EditableRegionStrategy = "static"
)

// NaiveJumpContext 是 Naive 策略的输入。
type NaiveJumpContext struct {
	FileLines []string
	Filepath  string
}

// SlidingJumpContext 是 Sliding 策略的输入。
type SlidingJumpContext struct {
	FileLines        []string
	Filepath         string
	ModelName        llm.NextEditModel
	CurrentCursorPos *core.Position
}

// RerankJumpContext 是 Rerank 策略的输入。
type RerankJumpContext struct {
	FileContent string
	Query       string
	Filepath    string
	Reranker    core.ILLM
	ChunkSize   int
}

// StaticRerankJumpContext 是 StaticRerank 策略的输入。
type StaticRerankJumpContext struct {
	OldFileContent  string
	NewFileContent  string
	CompletionRange core.Range
	Filepath        string
	IDE             core.IDE
	Reranker        core.ILLM
	ChunkSize       int
}

// StaticJumpContext 是 Static 策略的输入。
type StaticJumpContext struct {
	CursorPosition *core.Position
	Filepath       string
	IDE            core.IDE
}

// GetNextEditableRegion 按策略计算下一步可编辑区域；未知策略返回 nil。
// ctx 需为下方的对应 *JumpContext 类型。
func GetNextEditableRegion(
	ctx context.Context,
	strategy EditableRegionStrategy,
	params any,
) ([]core.RangeInFile, error) {
	switch strategy {
	case EditableRegionStrategyNaive:
		jumpCtx, _ := params.(*NaiveJumpContext)
		return naiveJump(jumpCtx), nil
	case EditableRegionStrategySliding:
		jumpCtx, _ := params.(*SlidingJumpContext)
		return slidingJump(jumpCtx), nil
	case EditableRegionStrategyRerank:
		jumpCtx, _ := params.(*RerankJumpContext)
		return rerankJump(ctx, jumpCtx)
	case EditableRegionStrategyStaticRerank:
		jumpCtx, _ := params.(*StaticRerankJumpContext)
		return staticRerankJump(ctx, jumpCtx)
	case EditableRegionStrategyStatic:
		jumpCtx, _ := params.(*StaticJumpContext)
		return staticJump(ctx, jumpCtx)
	}
	return nil, nil
}

// naiveJump 假设整份文件都可编辑，由模型自己决定跳到哪里。
func naiveJump(ctx *NaiveJumpContext) []core.RangeInFile {
	if ctx == nil || len(ctx.FileLines) == 0 || ctx.Filepath == "" {
		fmt.Println("Missing required context for naive jump")
		return nil
	}
	lastLine := ctx.FileLines[len(ctx.FileLines)-1]
	return []core.RangeInFile{{
		Filepath: ctx.Filepath,
		Range: core.Range{
			Start: core.Position{Line: 0, Character: 0},
			End:   core.Position{Line: len(ctx.FileLines) - 1, Character: len([]rune(lastLine))},
		},
	}}
}

// slidingJump 用滑动窗口切分文件，先给光标窗口，再交替向下/向上扩展。
func slidingJump(ctx *SlidingJumpContext) []core.RangeInFile {
	if ctx == nil || len(ctx.FileLines) == 0 || ctx.Filepath == "" || ctx.ModelName == "" || ctx.CurrentCursorPos == nil {
		fmt.Println("Missing required context for sliding jump")
		return nil
	}
	fileLines := ctx.FileLines

	window := ModelWindowSizes[ctx.ModelName]
	topMargin := window.TopMargin
	bottomMargin := window.BottomMargin
	windowSize := topMargin + bottomMargin + 1

	if len(fileLines) <= windowSize {
		return []core.RangeInFile{{
			Filepath: ctx.Filepath,
			Range: core.Range{
				Start: core.Position{Line: 0, Character: 0},
				End:   core.Position{Line: len(fileLines) - 1, Character: len([]rune(fileLines[len(fileLines)-1]))},
			},
		}}
	}

	ranges := make([]core.RangeInFile, 0)
	cursorLine := ctx.CurrentCursorPos.Line

	firstWindowStart := maxInt(0, cursorLine-topMargin)
	firstWindowEnd := minInt(len(fileLines)-1, cursorLine+bottomMargin)
	ranges = append(ranges, core.RangeInFile{
		Filepath: ctx.Filepath,
		Range: core.Range{
			Start: core.Position{Line: firstWindowStart, Character: 0},
			End:   core.Position{Line: firstWindowEnd, Character: len([]rune(fileLines[firstWindowEnd]))},
		},
	})

	slidingStep := maxInt(1, windowSize/2)
	currentStartDown := firstWindowEnd + 1
	currentStartUp := firstWindowStart - slidingStep
	for currentStartDown < len(fileLines) || currentStartUp >= 0 {
		if currentStartDown < len(fileLines) {
			windowStart := currentStartDown
			windowEnd := minInt(windowStart+windowSize-1, len(fileLines)-1)
			ranges = append(ranges, core.RangeInFile{
				Filepath: ctx.Filepath,
				Range: core.Range{
					Start: core.Position{Line: windowStart, Character: 0},
					End:   core.Position{Line: windowEnd, Character: len([]rune(fileLines[windowEnd]))},
				},
			})
			currentStartDown += slidingStep
		}
		if currentStartUp >= 0 {
			windowStart := maxInt(0, currentStartUp)
			windowEnd := minInt(windowStart+windowSize-1, len(fileLines)-1)
			ranges = append(ranges, core.RangeInFile{
				Filepath: ctx.Filepath,
				Range: core.Range{
					Start: core.Position{Line: windowStart, Character: 0},
					End:   core.Position{Line: windowEnd, Character: len([]rune(fileLines[windowEnd]))},
				},
			})
			currentStartUp -= slidingStep
		}
	}
	return ranges
}

// rerankJump 把文件切成块并用 reranker 选第三相关的块（第二优先用于“值得改但又不完全一样”的块）。
func rerankJump(ctx context.Context, params *RerankJumpContext) ([]core.RangeInFile, error) {
	if params == nil || params.FileContent == "" || params.Query == "" || params.Filepath == "" || params.Reranker == nil {
		fmt.Println("Missing required context for rerank jump")
		return nil, nil
	}
	chunkSize := params.ChunkSize
	if chunkSize == 0 {
		chunkSize = 5
	}

	lines := strings.Split(params.FileContent, "\n")
	chunks := make([]core.Chunk, 0)
	step := chunkSize / 2
	if step <= 0 {
		step = 1
	}
	for i := 0; i < len(lines); i += step {
		endLine := minInt(i+chunkSize-1, len(lines)-1)
		chunkContent := strings.Join(lines[i:endLine+1], "\n")
		if chunkContent == "" {
			continue
		}
		chunks = append(chunks, core.Chunk{
			ChunkWithoutID: core.ChunkWithoutID{Content: chunkContent, StartLine: i, EndLine: endLine},
			Digest:         fmt.Sprintf("chunk-%d-%d", i, endLine),
			Filepath:       params.Filepath,
			Index:          i,
		})
	}

	scores, err := params.Reranker.Rerank(ctx, params.Query, chunks)
	if err != nil {
		fmt.Printf("Error in rerank jump: %v\n", err)
		return nil, nil
	}

	// 按分数降序稳定排序（与 TS 的 sort 使用原始下标查分等价）。
	order := make([]int, len(chunks))
	for i := range order {
		order[i] = i
	}
	for i := 1; i < len(order); i++ {
		for j := i; j > 0 && scoreOf(scores, order[j]) > scoreOf(scores, order[j-1]); j-- {
			order[j], order[j-1] = order[j-1], order[j]
		}
	}
	sorted := make([]core.Chunk, len(chunks))
	for i, idx := range order {
		sorted[i] = chunks[idx]
	}

	chunkIndex := minInt(2, len(sorted)-1)
	if chunkIndex < 0 {
		return nil, nil
	}
	mostRelevantChunk := sorted[chunkIndex]
	return []core.RangeInFile{{
		Filepath: params.Filepath,
		Range: core.Range{
			Start: core.Position{Line: mostRelevantChunk.StartLine, Character: 0},
			End:   core.Position{Line: mostRelevantChunk.EndLine, Character: len([]rune(lines[mostRelevantChunk.EndLine]))},
		},
	}}, nil
}

func scoreOf(scores []float64, index int) float64 {
	if index < 0 || index >= len(scores) {
		return 0
	}
	return scores[index]
}

// staticRerankJump 用 AST 对比找变更节点，再用文档符号 + reranker 定位相关位置；失败时回退到文本查找。
func staticRerankJump(ctx context.Context, params *StaticRerankJumpContext) ([]core.RangeInFile, error) {
	if params == nil || params.OldFileContent == "" || params.NewFileContent == "" || params.Filepath == "" || params.IDE == nil {
		fmt.Println("Missing required context for static rerank jump")
		return nil, nil
	}

	oldAst := parseAstForCalculator(params.Filepath, params.OldFileContent)
	if oldAst == nil {
		return nil, nil
	}
	newAst := parseAstForCalculator(params.Filepath, params.NewFileContent)
	if newAst == nil {
		return nil, nil
	}

	changedNodes := compareAsts(oldAst, newAst)
	if len(changedNodes) == 0 {
		return nil, nil
	}

	// 按深度升序（TS 注释说降序用于更细粒度，但代码里是 a.depth - b.depth）。
	for i := 1; i < len(changedNodes); i++ {
		for j := i; j > 0 && changedNodes[j].depth < changedNodes[j-1].depth; j-- {
			changedNodes[j], changedNodes[j-1] = changedNodes[j-1], changedNodes[j]
		}
	}

	var targetNode *util.SyntaxNode
	for len(changedNodes) > 0 && targetNode == nil {
		candidate := changedNodes[0]
		changedNodes = changedNodes[1:]
		if candidate.oldNode != nil && candidate.oldNode.Type != "program" {
			targetNode = candidate.oldNode
		}
	}
	if targetNode == nil {
		return nil, nil
	}

	nodeText := targetNode.Text
	if strings.TrimSpace(nodeText) == "" {
		return nil, nil
	}

	references := make([]core.RangeInFile, 0)
	if nodePosition := getNodePosition(targetNode); nodePosition != nil {
		if symbols, err := params.IDE.GetDocumentSymbols(ctx, params.Filepath); err == nil {
			filteredSymbols := make([]core.DocumentSymbol, 0, len(symbols))
			for _, symbol := range symbols {
				if !doRangesOverlap(symbol.Range, params.CompletionRange) {
					filteredSymbols = append(filteredSymbols, symbol)
				}
			}

			if params.Reranker == nil {
				fmt.Println("No reranker available for static jump symbol ranking")
				return nil, nil
			}

			symbolChunks := make([]core.Chunk, 0, len(filteredSymbols))
			for _, symbol := range filteredSymbols {
				symbolChunks = append(symbolChunks, core.Chunk{
					ChunkWithoutID: core.ChunkWithoutID{
						Content:   symbol.Name,
						StartLine: symbol.Range.Start.Line,
						EndLine:   symbol.Range.End.Line,
					},
					Digest:   fmt.Sprintf("symbol-%s-%d", symbol.Name, symbol.Range.Start.Line),
					Filepath: params.Filepath,
					Index:    symbol.Range.Start.Line,
				})
			}
			if len(symbolChunks) == 0 {
				fmt.Println("No symbols found for ranking")
				return nil, nil
			}

			scores, err := params.Reranker.Rerank(ctx, nodeText, symbolChunks)
			if err != nil {
				return nil, nil
			}
			order := make([]int, len(symbolChunks))
			for i := range order {
				order[i] = i
			}
			for i := 1; i < len(order); i++ {
				for j := i; j > 0 && scoreOf(scores, order[j]) > scoreOf(scores, order[j-1]); j-- {
					order[j], order[j-1] = order[j-1], order[j]
				}
			}
			sortedChunks := make([]core.Chunk, len(symbolChunks))
			for i, idx := range order {
				sortedChunks[i] = symbolChunks[idx]
			}

			mostRelevantSymbol := sortedChunks[0]
			for _, symbol := range filteredSymbols {
				if symbol.Range.Start.Line == mostRelevantSymbol.StartLine && symbol.Range.End.Line == mostRelevantSymbol.EndLine {
					references = append(references, core.RangeInFile{Filepath: params.Filepath, Range: symbol.Range})
					break
				}
			}
		}
	}

	if len(references) == 0 {
		for _, r := range findTextOccurrences(params.OldFileContent, nodeText) {
			references = append(references, core.RangeInFile{Filepath: params.Filepath, Range: r})
		}
	}

	currentFileReferences := make([]core.RangeInFile, 0)
	for _, ref := range references {
		if ref.Filepath == params.Filepath {
			currentFileReferences = append(currentFileReferences, ref)
		}
	}
	if len(currentFileReferences) > 0 {
		return []core.RangeInFile{currentFileReferences[0]}, nil
	}
	return nil, nil
}

// staticJump 用 DocumentHistoryTracker 里最近的 AST 找光标处标识符，再通过 IDE 查引用。
func staticJump(ctx context.Context, params *StaticJumpContext) ([]core.RangeInFile, error) {
	if params == nil || params.CursorPosition == nil || params.Filepath == "" || params.IDE == nil {
		fmt.Println("Missing required context for static jump")
		return nil, nil
	}

	tree := GetDocumentHistoryTrackerInstance().GetMostRecentAst(params.Filepath)
	if tree == nil || tree.RootNode == nil {
		return nil, nil
	}

	point := util.Position{Row: params.CursorPosition.Line, Column: params.CursorPosition.Character}
	path := descendantPath(tree.RootNode, point)
	if len(path) == 0 {
		fmt.Println("No node found at cursor position")
		return nil, nil
	}

	identifierNode := findClosestIdentifierNodeOnPath(path)
	if identifierNode == nil {
		fmt.Println("No identifier node found near cursor position")
		return nil, nil
	}

	references, err := params.IDE.GetReferences(ctx, core.Location{
		Filepath: params.Filepath,
		Position: core.Position{
			Line:      identifierNode.StartPosition.Row,
			Character: identifierNode.StartPosition.Column,
		},
	})
	if err != nil || len(references) == 0 {
		fmt.Printf("No references found for identifier: %s\n", identifierNode.Text)
		return nil, nil
	}

	if len(references) > 1 {
		return references[1:], nil
	}
	return nil, nil
}

/* AST 辅助函数 */

// parseAstForCalculator 解析文件内容；解析后端不可用时返回 nil（等价于 TS 的 getAst 返回 undefined）。
func parseAstForCalculator(filepath, content string) *util.Tree {
	parser, err := util.GetParserForFile(filepath)
	if err != nil || parser == nil {
		return nil
	}
	tree, err := parser.Parse(content)
	if err != nil {
		return nil
	}
	return tree
}

// descendantPath 返回从根到包含给定行列的最深节点的节点链。
func descendantPath(root *util.SyntaxNode, point util.Position) []*util.SyntaxNode {
	if root == nil {
		return nil
	}
	path := []*util.SyntaxNode{root}
	for {
		current := path[len(path)-1]
		var next *util.SyntaxNode
		for _, child := range current.Children {
			if child != nil && positionInNode(point, child) {
				next = child
				break
			}
		}
		if next == nil {
			return path
		}
		path = append(path, next)
	}
}

func positionInNode(point util.Position, node *util.SyntaxNode) bool {
	afterStart := point.Row > node.StartPosition.Row ||
		(point.Row == node.StartPosition.Row && point.Column >= node.StartPosition.Column)
	beforeEnd := point.Row < node.EndPosition.Row ||
		(point.Row == node.EndPosition.Row && point.Column <= node.EndPosition.Column)
	return afterStart && beforeEnd
}

// findClosestIdentifierNodeOnPath 按 TS 的 findClosestIdentifierNode 语义，沿 node→parent 链向上找标识符。
func findClosestIdentifierNodeOnPath(path []*util.SyntaxNode) *util.SyntaxNode {
	if len(path) == 0 {
		return nil
	}
	node := path[len(path)-1]
	if isIdentifierNode(node) {
		return node
	}
	if isDeclarationNode(node) {
		return findLeftmostIdentifier(node)
	}

	var parent *util.SyntaxNode
	if len(path) >= 2 {
		parent = path[len(path)-2]
	}
	if parent != nil {
		if isIdentifierNode(parent) {
			return parent
		}
		if isDeclarationNode(parent) {
			return findLeftmostIdentifier(parent)
		}
		for _, sibling := range parent.Children {
			if sibling != nil && isIdentifierNode(sibling) {
				return sibling
			}
		}
		return findClosestIdentifierNodeOnPath(path[:len(path)-1])
	}
	return nil
}

func findLeftmostIdentifier(node *util.SyntaxNode) *util.SyntaxNode {
	if node == nil {
		return nil
	}
	if isIdentifierNode(node) {
		return node
	}
	for _, child := range node.Children {
		if result := findLeftmostIdentifier(child); result != nil {
			return result
		}
	}
	return nil
}

// isIdentifierNode 判断节点类型是否为标识符。
func isIdentifierNode(node *util.SyntaxNode) bool {
	nodeType := node.Type
	if nodeType == "identifier" {
		return true
	}
	if strings.Contains(nodeType, "identifier") {
		return true
	}
	return nodeType == "name" || nodeType == "constant"
}

// isDeclarationNode 判断节点类型是否为声明。
func isDeclarationNode(node *util.SyntaxNode) bool {
	nodeType := node.Type
	if strings.HasSuffix(nodeType, "_declaration") ||
		strings.HasSuffix(nodeType, "_definition") ||
		strings.HasSuffix(nodeType, "_item") {
		return true
	}
	switch nodeType {
	case "function_definition", "class_definition", "async_function_definition", "decorated_definition",
		"method", "class", "module", "singleton_method",
		"variable_declarator", "local_variable_declaration",
		"short_var_declaration", "method_definition":
		return true
	}
	return false
}

type astChangedNode struct {
	oldNode *util.SyntaxNode
	newNode *util.SyntaxNode
	depth   int
}

// compareAsts 并行遍历两棵语法树，收集类型/文本不同的节点。
func compareAsts(oldAst, newAst *util.Tree) []astChangedNode {
	changedNodes := make([]astChangedNode, 0)

	var traverse func(oldNode, newNode *util.SyntaxNode, depth int)
	traverse = func(oldNode, newNode *util.SyntaxNode, depth int) {
		if oldNode == nil && newNode == nil {
			return
		}
		if oldNode == nil || newNode == nil || oldNode.Type != newNode.Type {
			changedNodes = append(changedNodes, astChangedNode{oldNode: oldNode, newNode: newNode, depth: depth})
			return
		}
		if oldNode.Text != newNode.Text {
			changedNodes = append(changedNodes, astChangedNode{oldNode: oldNode, newNode: newNode, depth: depth})
		}

		oldChildCount := len(oldNode.Children)
		newChildCount := len(newNode.Children)
		maxLength := oldChildCount
		if newChildCount > maxLength {
			maxLength = newChildCount
		}
		for i := 0; i < maxLength; i++ {
			var oldChild, newChild *util.SyntaxNode
			if i < oldChildCount {
				oldChild = oldNode.Children[i]
			}
			if i < newChildCount {
				newChild = newNode.Children[i]
			}
			traverse(oldChild, newChild, depth+1)
		}
	}

	traverse(oldAst.RootNode, newAst.RootNode, 0)
	return changedNodes
}

func getNodePosition(node *util.SyntaxNode) *core.Position {
	if node == nil {
		return nil
	}
	return &core.Position{Line: node.StartPosition.Row, Character: node.StartPosition.Column}
}

/* 其他辅助函数 */

// findTextOccurrences 找出 searchText 在文本中的所有出现位置（按行逐行查找，重叠也算）。
func findTextOccurrences(text, searchText string) []core.Range {
	results := make([]core.Range, 0)
	lines := strings.Split(text, "\n")
	searchRunes := []rune(searchText)

	for lineIndex, line := range lines {
		lineRunes := []rune(line)
		charIndex := 0
		for charIndex < len(lineRunes) {
			foundIndex := indexRunes(lineRunes, searchRunes, charIndex)
			if foundIndex == -1 {
				break
			}
			results = append(results, core.Range{
				Start: core.Position{Line: lineIndex, Character: foundIndex},
				End:   core.Position{Line: lineIndex, Character: foundIndex + len(searchRunes)},
			})
			charIndex = foundIndex + 1
		}
	}
	return results
}

func indexRunes(haystack, needle []rune, from int) int {
	if len(needle) == 0 {
		return from
	}
	for i := from; i+len(needle) <= len(haystack); i++ {
		match := true
		for j := range needle {
			if haystack[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

// isRangeWithin 判断 innerRange 是否完全落在 outerRange 内。
func isRangeWithin(innerRange, outerRange core.Range) bool {
	startWithin := innerRange.Start.Line > outerRange.Start.Line ||
		(innerRange.Start.Line == outerRange.Start.Line && innerRange.Start.Character >= outerRange.Start.Character)
	endWithin := innerRange.End.Line < outerRange.End.Line ||
		(innerRange.End.Line == outerRange.End.Line && innerRange.End.Character <= outerRange.End.Character)
	return startWithin && endWithin
}

// doRangesOverlap 判断两个区间是否重叠。
func doRangesOverlap(range1, range2 core.Range) bool {
	range1StartsAfterRange2Ends := range1.Start.Line > range2.End.Line ||
		(range1.Start.Line == range2.End.Line && range1.Start.Character > range2.End.Character)
	range2StartsAfterRange1Ends := range2.Start.Line > range1.End.Line ||
		(range2.Start.Line == range1.End.Line && range2.Start.Character > range1.End.Character)
	return !(range1StartsAfterRange2Ends || range2StartsAfterRange1Ends)
}

// doesUpperPartOverlap 判断 range1 的上半部分是否与 range2 重叠。
func doesUpperPartOverlap(range1, range2 core.Range) bool {
	range1StartsBeforeRange2Ends := range1.Start.Line < range2.End.Line ||
		(range1.Start.Line == range2.End.Line && range1.Start.Character <= range2.End.Character)
	range1StartsBeforeRange2Starts := range1.Start.Line < range2.Start.Line ||
		(range1.Start.Line == range2.Start.Line && range1.Start.Character < range2.Start.Character)
	return range1StartsBeforeRange2Ends && range1StartsBeforeRange2Starts
}

// doesLowerPartOverlap 判断 range1 的下半部分是否与 range2 重叠。
func doesLowerPartOverlap(range1, range2 core.Range) bool {
	range1StartsInsideRange2 := (range1.Start.Line > range2.Start.Line ||
		(range1.Start.Line == range2.Start.Line && range1.Start.Character >= range2.Start.Character)) &&
		(range1.Start.Line < range2.End.Line ||
			(range1.Start.Line == range2.End.Line && range1.Start.Character < range2.End.Character))
	range1EndsAfterRange2 := range1.End.Line > range2.End.Line ||
		(range1.End.Line == range2.End.Line && range1.End.Character > range2.End.Character)
	return range1StartsInsideRange2 && range1EndsAfterRange2
}

// doesRangePartiallyOverlap 判断 range1 是否从任一端与 range2 部分重叠。
func doesRangePartiallyOverlap(range1, range2 core.Range) bool {
	upperPartOverlap := (range1.Start.Line < range2.Start.Line ||
		(range1.Start.Line == range2.Start.Line && range1.Start.Character < range2.Start.Character)) &&
		(range1.End.Line > range2.Start.Line ||
			(range1.End.Line == range2.Start.Line && range1.End.Character > range2.Start.Character)) &&
		(range1.End.Line < range2.End.Line ||
			(range1.End.Line == range2.End.Line && range1.End.Character <= range2.End.Character))
	lowerPartOverlap := (range1.Start.Line > range2.Start.Line ||
		(range1.Start.Line == range2.Start.Line && range1.Start.Character >= range2.Start.Character)) &&
		(range1.Start.Line < range2.End.Line ||
			(range1.Start.Line == range2.End.Line && range1.Start.Character < range2.End.Character)) &&
		(range1.End.Line > range2.End.Line ||
			(range1.End.Line == range2.End.Line && range1.End.Character > range2.End.Character))
	return upperPartOverlap || lowerPartOverlap
}

// printChunks 打印 chunk 摘要（调试用）。
func printChunks(chunks []core.Chunk) {
	for _, chunk := range chunks {
		fmt.Printf("chunk: %q (%d-%d)\n", chunk.Content, chunk.StartLine, chunk.EndLine)
	}
}

// 保证未被使用的辅助函数不会因为静态检查被误删：这些函数与 TS 对应导出/内部工具保持 1:1。
var (
	_ = isRangeWithin
	_ = doesUpperPartOverlap
	_ = doesLowerPartOverlap
	_ = doesRangePartiallyOverlap
	_ = printChunks
)
