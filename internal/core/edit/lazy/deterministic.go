// 确定性 lazy apply：在语法树上匹配 lazy 块并重建整文件，再产出 Myers 差异。
//
// 来源：core/edit/lazy/deterministic.ts
package lazy

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/diff"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

type astReplacement struct {
	nodeToReplace    *util.SyntaxNode
	replacementNodes []*util.SyntaxNode
}

var lazyCommentRe = regexp.MustCompile(`\.{3}\s*(.+?)\s*\.{3}`)

// IsLazyText 判断文本里是否包含 ... existing code ... 形式的 lazy 注释。
func IsLazyText(text string) bool {
	return lazyCommentRe.MatchString(text)
}

func offsetFromPosition(source string, pos util.Position) int {
	row := 0
	offset := 0
	for offset < len(source) && row < pos.Row {
		if source[offset] == '\n' {
			row++
		}
		offset++
	}
	column := 0
	for offset < len(source) && column < pos.Column {
		_, size := utf8.DecodeRuneInString(source[offset:])
		if size <= 0 {
			break
		}
		offset += size
		column++
	}
	return offset
}

func nodeStartOffset(node *util.SyntaxNode, source string) int {
	return offsetFromPosition(source, node.StartPosition)
}

func nodeEndOffset(node *util.SyntaxNode, source string) int {
	return offsetFromPosition(source, node.EndPosition)
}

func reconstructNewFile(oldFile, newFile string, lazyBlockReplacements []astReplacement) string {
	// 按起止位置倒序处理，倒序替换时前面的下标保持有效
	sort.SliceStable(lazyBlockReplacements, func(i, j int) bool {
		a := lazyBlockReplacements[i].nodeToReplace.StartPosition
		b := lazyBlockReplacements[j].nodeToReplace.StartPosition
		if a.Row != b.Row {
			return a.Row < b.Row
		}
		return a.Column < b.Column
	})
	for left, right := 0, len(lazyBlockReplacements)-1; left < right; left, right = left+1, right-1 {
		lazyBlockReplacements[left], lazyBlockReplacements[right] = lazyBlockReplacements[right], lazyBlockReplacements[left]
	}

	oldFileLines := strings.Split(oldFile, "\n")
	newFileChars := []rune(newFile)
	for _, replacement := range lazyBlockReplacements {
		lazyBlockNode := replacement.nodeToReplace
		replacementNodes := replacement.replacementNodes
		if len(replacementNodes) > 0 {
			startPosition := replacementNodes[0].StartPosition
			endPosition := replacementNodes[len(replacementNodes)-1].EndPosition
			startRow := startPosition.Row
			endRow := endPosition.Row + 1
			if startRow < 0 {
				startRow = 0
			}
			if endRow > len(oldFileLines) {
				endRow = len(oldFileLines)
			}
			if startRow > endRow {
				startRow = endRow
			}
			replacementLines := append([]string(nil), oldFileLines[startRow:endRow]...)
			if len(replacementLines) > 0 {
				first := []rune(replacementLines[0])
				if startPosition.Column < len(first) {
					first = first[startPosition.Column:]
				} else {
					first = nil
				}
				replacementLines[0] = string(first)
				last := []rune(replacementLines[len(replacementLines)-1])
				if endPosition.Column < len(last) {
					last = last[:endPosition.Column]
				}
				replacementLines[len(replacementLines)-1] = string(last)
				replacementText := strings.Join(replacementLines, "\n")

				start := offsetFromPosition(newFile, lazyBlockNode.StartPosition)
				end := offsetFromPosition(newFile, lazyBlockNode.EndPosition)
				startRune := len([]rune(newFile[:start]))
				endRune := len([]rune(newFile[:end]))
				if startRune > len(newFileChars) {
					startRune = len(newFileChars)
				}
				if endRune > len(newFileChars) {
					endRune = len(newFileChars)
				}
				if endRune < startRune {
					endRune = startRune
				}
				replacementRunes := []rune(replacementText)
				updated := make([]rune, 0, len(newFileChars)-(endRune-startRune)+len(replacementRunes))
				updated = append(updated, newFileChars[:startRune]...)
				updated = append(updated, replacementRunes...)
				updated = append(updated, newFileChars[endRune:]...)
				newFileChars = updated
			}
		} else {
			// 没有替换节点时连带周围空白一起删掉
			lazyBlockStart := len([]rune(newFile[:offsetFromPosition(newFile, lazyBlockNode.StartPosition)]))
			lazyBlockEnd := len([]rune(newFile[:offsetFromPosition(newFile, lazyBlockNode.EndPosition)])) - 1
			if lazyBlockStart > len(newFileChars) {
				lazyBlockStart = len(newFileChars)
			}
			if lazyBlockEnd >= len(newFileChars) {
				lazyBlockEnd = len(newFileChars) - 1
			}

			startIndex := lazyBlockStart
			newLinesFound := 0
			for startIndex > 0 && startIndex-1 < len(newFileChars) &&
				strings.TrimSpace(string(newFileChars[startIndex-1])) == "" &&
				newLinesFound < 2 {
				startIndex--
				if startIndex > 0 && newFileChars[startIndex-1] == '\n' {
					newLinesFound++
				}
			}

			var charAfter, secondCharAfter rune
			hasCharAfter := lazyBlockEnd+1 >= 0 && lazyBlockEnd+1 < len(newFileChars)
			if hasCharAfter {
				charAfter = newFileChars[lazyBlockEnd+1]
			}
			hasSecondCharAfter := lazyBlockEnd+2 >= 0 && lazyBlockEnd+2 < len(newFileChars)
			if hasSecondCharAfter {
				secondCharAfter = newFileChars[lazyBlockEnd+2]
			}
			endIndex := lazyBlockEnd
			if hasCharAfter && charAfter == '\n' {
				endIndex++
				if hasSecondCharAfter && secondCharAfter == '\n' {
					endIndex++
				}
			}

			deleteStart := startIndex
			deleteEnd := endIndex + 1
			if deleteStart < 0 {
				deleteStart = 0
			}
			if deleteStart > len(newFileChars) {
				deleteStart = len(newFileChars)
			}
			if deleteEnd < deleteStart {
				deleteEnd = deleteStart
			}
			if deleteEnd > len(newFileChars) {
				deleteEnd = len(newFileChars)
			}
			updated := make([]rune, 0, len(newFileChars)-(deleteEnd-deleteStart))
			updated = append(updated, newFileChars[:deleteStart]...)
			updated = append(updated, newFileChars[deleteEnd:]...)
			newFileChars = updated
		}
	}

	return string(newFileChars)
}

const removalPercentageThreshold = 0.3

func shouldRejectDiff(diffLines []core.DiffLine) bool {
	if len(diffLines) == 0 {
		return false
	}
	numRemovals := 0
	for _, line := range diffLines {
		if line.Type == "old" {
			numRemovals++
		}
	}
	return float64(numRemovals)/float64(len(diffLines)) > removalPercentageThreshold
}

func nodeSurroundedInLazyBlocks(parser *util.Parser, file, filename string) (*util.Tree, string, bool) {
	ext := strings.TrimPrefix(filepath.Ext(filename), ".")
	language, ok := util.LANGUAGES[ext]
	if !ok {
		return nil, "", false
	}
	newFile := fmt.Sprintf("%s ... existing code ...\n\n%s\n\n%s ... existing code...", language.SingleLineComment, file, language.SingleLineComment)
	newTree, err := parser.Parse(newFile)
	if err != nil {
		return nil, "", false
	}
	return newTree, newFile, true
}

// DeterministicApplyLazyEditOptions 是 DeterministicApplyLazyEdit 的参数。
type DeterministicApplyLazyEditOptions struct {
	OldFile     string
	NewLazyFile string
	Filename    string
	// OnlyFullFileRewrite 为 true 时仅在无 lazy 块时重写整文件，其余情况放弃即时应用。
	OnlyFullFileRewrite bool
}

// DeterministicApplyLazyEdit 尝试确定性应用 lazy 编辑；返回 nil 表示回退到 LLM 流程。
func DeterministicApplyLazyEdit(ctx context.Context, options DeterministicApplyLazyEditOptions) ([]core.DiffLine, error) {
	_ = ctx
	oldFile := options.OldFile
	newLazyFile := options.NewLazyFile
	filename := options.Filename
	onlyFullFileRewrite := options.OnlyFullFileRewrite

	parser, err := util.GetParserForFile(filename)
	if err != nil || parser == nil {
		return nil, nil
	}
	oldTree, parseErr := parser.Parse(oldFile)
	if parseErr != nil || oldTree == nil {
		// tree-sitter 后端未接入时无法解析语法树，回退到 LLM 流程
		return nil, nil
	}
	newTree, parseErr := parser.Parse(newLazyFile)
	if parseErr != nil || newTree == nil {
		return nil, nil
	}
	var reconstructedNewFile string

	if onlyFullFileRewrite {
		if !IsLazyText(newTree.RootNode.Text) {
			diffLines := diff.MyersDiff(oldFile, newLazyFile)
			if shouldRejectDiff(diffLines) {
				return nil, nil
			}
			return diffLines, nil
		}
		return nil, nil
	}

	if FindInAst(newTree.RootNode, isLazyBlock, nil) == nil {
		firstSimilarNode := FindInAst(oldTree.RootNode, func(node *util.SyntaxNode) bool {
			if len(newTree.RootNode.Children) == 0 {
				return false
			}
			return nodesAreSimilar(node, newTree.RootNode.Children[0])
		}, nil)
		if firstSimilarNode != nil && parentOf(oldTree.RootNode, firstSimilarNode) == oldTree.RootNode {
			if surroundedTree, surroundedFile, ok := nodeSurroundedInLazyBlocks(parser, newLazyFile, filename); ok {
				newLazyFile = surroundedFile
				newTree = surroundedTree
			}
		} else {
			newCodeNumLines := len(strings.Split(newTree.RootNode.Text, "\n"))
			matchingNode := FindInAst(oldTree.RootNode,
				func(node *util.SyntaxNode) bool {
					return programNodeIsSimilar(newTree.RootNode, node)
				},
				func(node *util.SyntaxNode) bool {
					return len(strings.Split(node.Text, "\n")) >= newCodeNumLines
				},
			)
			if matchingNode != nil {
				startIndex := nodeStartOffset(matchingNode, oldFile)
				endIndex := nodeEndOffset(matchingNode, oldFile)
				oldText := oldTree.RootNode.Text
				if startIndex > len(oldText) {
					startIndex = len(oldText)
				}
				if endIndex < startIndex {
					endIndex = startIndex
				}
				if endIndex > len(oldText) {
					endIndex = len(oldText)
				}
				reconstructedNewFile = oldText[:startIndex] + newTree.RootNode.Text + oldText[endIndex:]
			} else {
				fmt.Fprintln(os.Stderr, "No matching node found for lazy block")
				return nil, nil
			}
		}
	}

	if reconstructedNewFile == "" {
		replacements := make([]astReplacement, 0)
		findLazyBlockReplacements(oldTree.RootNode, newTree.RootNode, &replacements)
		reconstructedNewFile = reconstructNewFile(oldFile, newLazyFile, replacements)
	}

	diffLines := diff.MyersDiff(oldFile, reconstructedNewFile)
	if shouldRejectDiff(diffLines) {
		return nil, nil
	}
	return diffLines, nil
}

func parentOf(root, target *util.SyntaxNode) *util.SyntaxNode {
	if root == nil || target == nil {
		return nil
	}
	if root == target {
		return nil
	}
	stack := []*util.SyntaxNode{root}
	for len(stack) > 0 {
		current := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, child := range current.Children {
			if child == target {
				return current
			}
			stack = append(stack, child)
		}
	}
	return nil
}

func isLazyBlock(node *util.SyntaxNode) bool {
	if node == nil {
		return false
	}
	// 特殊处理 "{/* ... existing code ... */}"
	if node.Type == "jsx_expression" && len(node.NamedChildren) == 1 && isLazyBlock(node.NamedChildren[0]) {
		return true
	}
	return strings.Contains(node.Type, "comment") && IsLazyText(node.Text)
}

func levenshteinForThreshold(a, b string) int {
	ar := []rune(a)
	br := []rune(b)
	if len(ar) == 0 {
		return len(br)
	}
	if len(br) == 0 {
		return len(ar)
	}
	prev := make([]int, len(br)+1)
	cur := make([]int, len(br)+1)
	for j := 0; j <= len(br); j++ {
		prev[j] = j
	}
	for i := 1; i <= len(ar); i++ {
		cur[0] = i
		for j := 1; j <= len(br); j++ {
			cost := 1
			if ar[i-1] == br[j-1] {
				cost = 0
			}
			best := prev[j] + 1
			if cur[j-1]+1 < best {
				best = cur[j-1] + 1
			}
			if prev[j-1]+cost < best {
				best = prev[j-1] + cost
			}
			cur[j] = best
		}
		prev, cur = cur, prev
	}
	return prev[len(br)]
}

func stringsWithinLevDistThreshold(a, b string, threshold float64) bool {
	dist := levenshteinForThreshold(a, b)
	minLen := len([]rune(a))
	if len([]rune(b)) < minLen {
		minLen = len([]rune(b))
	}
	if minLen == 0 {
		return a == b
	}
	return float64(dist)/float64(minLen) <= threshold
}

func programNodeIsSimilar(programNode, otherNode *util.SyntaxNode) bool {
	newLines := strings.Split(programNode.Text, "\n")
	oldLines := strings.Split(otherNode.Text, "\n")
	if len(newLines) == 0 || len(oldLines) == 0 {
		return false
	}

	oldFirstLine := strings.TrimSpace(oldLines[0])
	matchForOldFirstLine := -1
	for i, line := range newLines {
		if strings.TrimSpace(line) == oldFirstLine {
			matchForOldFirstLine = i
			break
		}
	}
	if matchForOldFirstLine < 0 {
		return false
	}

	if strings.TrimSpace(oldLines[len(oldLines)-1]) != strings.TrimSpace(newLines[len(newLines)-1]) {
		return false
	}

	shorter := len(newLines)
	if len(oldLines) < shorter {
		shorter = len(oldLines)
	}
	matchingLines := 0
	for i := 0; i < shorter; i++ {
		newIdx := matchForOldFirstLine + i
		if newIdx >= len(newLines) {
			break
		}
		if strings.TrimSpace(oldLines[i]) == strings.TrimSpace(newLines[newIdx]) {
			matchingLines++
		}
	}
	longer := len(newLines)
	if len(oldLines) > longer {
		longer = len(oldLines)
	}
	return float64(matchingLines) >= float64(longer)/2
}

func optionalChildText(children []*util.SyntaxNode, index int) (string, bool) {
	if index < 0 || index >= len(children) || children[index] == nil {
		return "", false
	}
	return children[index].Text, true
}

func optionalTextEqual(a []*util.SyntaxNode, aIdx int, b []*util.SyntaxNode, bIdx int) bool {
	at, aok := optionalChildText(a, aIdx)
	bt, bok := optionalChildText(b, bIdx)
	if !aok && !bok {
		return true
	}
	return aok && bok && at == bt
}

func nodesAreSimilar(a, b *util.SyntaxNode) bool {
	if a.Type != b.Type {
		return false
	}

	if aName := a.ChildForFieldName("name"); aName != nil {
		if bName := b.ChildForFieldName("name"); bName != nil && aName.Text == bName.Text {
			return true
		}
	}

	if optionalTextEqual(a.NamedChildren, 0, b.NamedChildren, 0) &&
		optionalTextEqual(a.Children, 1, b.Children, 1) {
		return true
	}

	// jsx_element 首行信息很少，需要单独比较标签名与整体相似度
	if a.Type == "jsx_element" && b.Type == "jsx_element" {
		if optionalTextEqual(a.NamedChildren, 0, b.NamedChildren, 0) {
			var aTagChildren, bTagChildren []*util.SyntaxNode
			if len(a.NamedChildren) > 0 && a.NamedChildren[0] != nil {
				aTagChildren = a.NamedChildren[0].Children
			}
			if len(b.NamedChildren) > 0 && b.NamedChildren[0] != nil {
				bTagChildren = b.NamedChildren[0].Children
			}
			if optionalTextEqual(aTagChildren, 1, bTagChildren, 1) &&
				stringsWithinLevDistThreshold(a.Text, b.Text, 0.3) {
				return true
			}
		}
	}

	lineOneA := strings.Split(a.Text, "\n")[0]
	lineOneB := strings.Split(b.Text, "\n")[0]
	return stringsWithinLevDistThreshold(lineOneA, lineOneB, 0.2)
}

func nodesAreExact(a, b *util.SyntaxNode) bool {
	return a.Text == b.Text
}

// findLazyBlockReplacements 类似 Myers diff，但 lazy 块会吞掉后续节点直到下一个匹配。
func findLazyBlockReplacements(oldNode, newNode *util.SyntaxNode, replacements *[]astReplacement) {
	if nodesAreExact(oldNode, newNode) {
		return
	}
	if FindInAst(newNode, isLazyBlock, nil) == nil {
		return
	}

	leftChildren := append([]*util.SyntaxNode(nil), oldNode.NamedChildren...)
	rightChildren := append([]*util.SyntaxNode(nil), newNode.NamedChildren...)
	isLazy := false
	var currentLazyBlockNode *util.SyntaxNode
	var currentLazyBlockReplacementNodes []*util.SyntaxNode

	for len(leftChildren) > 0 && len(rightChildren) > 0 {
		left := leftChildren[0]
		right := rightChildren[0]

		if isLazyBlock(right) {
			isLazy = true
			currentLazyBlockNode = right
			rightChildren = rightChildren[1:]
			continue
		}

		index := -1
		for i, node := range rightChildren {
			if nodesAreSimilar(left, node) {
				index = i
				break
			}
		}

		if index == -1 {
			if isLazy {
				currentLazyBlockReplacementNodes = append(currentLazyBlockReplacementNodes, left)
			}
			leftChildren = leftChildren[1:]
		} else {
			rightChildren = rightChildren[index:]
			findLazyBlockReplacements(left, rightChildren[0], replacements)
			leftChildren = leftChildren[1:]
			rightChildren = rightChildren[1:]

			if isLazy {
				replacementNodes := append([]*util.SyntaxNode(nil), currentLazyBlockReplacementNodes...)
				*replacements = append(*replacements, astReplacement{
					nodeToReplace:    currentLazyBlockNode,
					replacementNodes: replacementNodes,
				})
				isLazy = false
				currentLazyBlockReplacementNodes = nil
				currentLazyBlockNode = nil
			}
		}
	}

	if isLazy {
		replacementNodes := append([]*util.SyntaxNode(nil), currentLazyBlockReplacementNodes...)
		replacementNodes = append(replacementNodes, leftChildren...)
		*replacements = append(*replacements, astReplacement{
			nodeToReplace:    currentLazyBlockNode,
			replacementNodes: replacementNodes,
		})
	}

	// 去掉多余的 lazy 块
	for _, right := range rightChildren {
		if isLazyBlock(right) {
			*replacements = append(*replacements, astReplacement{
				nodeToReplace:    right,
				replacementNodes: nil,
			})
		}
	}
}
