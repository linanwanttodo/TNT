// Myers 行/字符差异：把两段文本转换成 DiffLine / DiffChar 流。
//
// 来源：core/diff/myers.ts
//
// TS 依赖 npm 的 jsdiff（diffLines / diffChars），这里用标准库实现等价的
// Myers 差异，输出分组顺序与 jsdiff 保持一致（同一段差异先产 old 再产 new）。
package diff

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// MyersChange 对应 jsdiff 的 Change，Value 是同一类型的一段值。
type MyersChange struct {
	Value   string
	Added   bool
	Removed bool
}

// ConvertMyersChangeToDiffLines 把一段 jsdiff 变更转成按行拆分的 DiffLine。
func ConvertMyersChangeToDiffLines(change MyersChange) []core.DiffLine {
	diffType := "same"
	if change.Added {
		diffType = "new"
	} else if change.Removed {
		diffType = "old"
	}
	lines := strings.Split(change.Value, "\n")
	// 忽略最后一行末尾的换行符
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	result := make([]core.DiffLine, 0, len(lines))
	for _, line := range lines {
		result = append(result, core.DiffLine{
			DiffObject: core.DiffObject{Type: diffType},
			Line:       line,
		})
	}
	return result
}

// splitDiffLines 按 jsdiff diffLines 的语义拆行：末尾换行不产生额外的空行。
func splitDiffLines(content string) []string {
	if content == "" {
		return nil
	}
	trimmed := content
	if strings.HasSuffix(trimmed, "\n") {
		trimmed = trimmed[:len(trimmed)-1]
	}
	return strings.Split(trimmed, "\n")
}

type myersOpKind int

const (
	myersSame myersOpKind = iota
	myersDelete
	myersInsert
)

type myersOp struct {
	kind myersOpKind
	line string
}

// myersTokens 返回标准 Myers 编辑脚本（O((N+M)D)），差异段内先删后增。
func myersTokens(a, b []string) []myersOp {
	n, m := len(a), len(b)
	maxD := n + m
	offset := maxD
	v := make([]int, 2*maxD+1)
	trace := make([][]int, 0, maxD+1)
	found := false

	for d := 0; d <= maxD; d++ {
		snapshot := make([]int, len(v))
		copy(snapshot, v)
		trace = append(trace, snapshot)
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[offset+k-1] < v[offset+k+1]) {
				x = v[offset+k+1]
			} else {
				x = v[offset+k-1] + 1
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			v[offset+k] = x
			if x >= n && y >= m {
				found = true
				break
			}
		}
		if found {
			break
		}
	}

	ops := make([]myersOp, 0, n+m)
	x, y := n, m
	for d := len(trace) - 1; d > 0; d-- {
		prev := trace[d]
		k := x - y
		var prevK int
		if k == -d || (k != d && prev[offset+k-1] < prev[offset+k+1]) {
			prevK = k + 1
		} else {
			prevK = k - 1
		}
		prevX := prev[offset+prevK]
		prevY := prevX - prevK
		for x > prevX && y > prevY {
			x--
			y--
			ops = append(ops, myersOp{kind: myersSame, line: a[x]})
		}
		if x == prevX {
			y--
			ops = append(ops, myersOp{kind: myersInsert, line: b[y]})
		} else {
			x--
			ops = append(ops, myersOp{kind: myersDelete, line: a[x]})
		}
	}
	for x > 0 && y > 0 {
		x--
		y--
		ops = append(ops, myersOp{kind: myersSame, line: a[x]})
	}
	// 回溯产出是逆序的
	for left, right := 0, len(ops)-1; left < right; left, right = left+1, right-1 {
		ops[left], ops[right] = ops[right], ops[left]
	}
	return ops
}

// groupMyersOps 把连续的非 same 段规范为「先全部 delete，再全部 insert」，匹配 jsdiff 分组。
func groupMyersOps(ops []myersOp) []myersOp {
	result := make([]myersOp, 0, len(ops))
	for i := 0; i < len(ops); {
		if ops[i].kind == myersSame {
			result = append(result, ops[i])
			i++
			continue
		}
		j := i
		for j < len(ops) && ops[j].kind != myersSame {
			j++
		}
		for k := i; k < j; k++ {
			if ops[k].kind == myersDelete {
				result = append(result, ops[k])
			}
		}
		for k := i; k < j; k++ {
			if ops[k].kind == myersInsert {
				result = append(result, ops[k])
			}
		}
		i = j
	}
	return result
}

// MyersDiff 计算两份文本的行级差异；结尾换行差异被忽略，与 jsdiff
// ignoreNewlineAtEof: true 一致。
func MyersDiff(oldContent, newContent string) []core.DiffLine {
	oldLines := splitDiffLines(oldContent)
	newLines := splitDiffLines(newContent)
	ops := groupMyersOps(myersTokens(oldLines, newLines))

	ourFormat := make([]core.DiffLine, 0, len(oldLines)+len(newLines))
	for _, op := range ops {
		diffType := "same"
		switch op.kind {
		case myersDelete:
			diffType = "old"
		case myersInsert:
			diffType = "new"
		}
		ourFormat = append(ourFormat, core.DiffLine{
			DiffObject: core.DiffObject{Type: diffType},
			Line:       op.line,
		})
	}

	// 合并 trim 后相同的相邻 old/new 对
	for i := 0; i < len(ourFormat)-1; i++ {
		if ourFormat[i].Type == "old" &&
			ourFormat[i+1].Type == "new" &&
			strings.TrimSpace(ourFormat[i].Line) == strings.TrimSpace(ourFormat[i+1].Line) {
			ourFormat[i] = core.DiffLine{
				DiffObject: core.DiffObject{Type: "same"},
				Line:       ourFormat[i].Line,
			}
			ourFormat = append(ourFormat[:i+1], ourFormat[i+2:]...)
		}
	}

	// 去掉末尾多余的空 old 行
	for len(ourFormat) > 0 {
		last := ourFormat[len(ourFormat)-1]
		if last.Type != "old" || last.Line != "" {
			break
		}
		ourFormat = ourFormat[:len(ourFormat)-1]
	}

	return ourFormat
}

func intPtr(v int) *int { return &v }

// MyersCharDiff 计算两份文本的字符级差异，并记录新旧行号/列内偏移。
// TS 里按 UTF-16 code unit 计长；Go 侧按 rune 计数（ASCII 完全一致）。
func MyersCharDiff(oldContent, newContent string) []core.DiffChar {
	oldRunes := []rune(oldContent)
	newRunes := []rune(newContent)
	oldTokens := make([]string, len(oldRunes))
	for i, r := range oldRunes {
		oldTokens[i] = string(r)
	}
	newTokens := make([]string, len(newRunes))
	for i, r := range newRunes {
		newTokens[i] = string(r)
	}
	ops := groupMyersOps(myersTokens(oldTokens, newTokens))

	// 将 ops 合并成连续同类变更段（与 jsdiff diffChars 的分组结果一致）
	changes := make([]MyersChange, 0, len(ops))
	for _, op := range ops {
		added := op.kind == myersInsert
		removed := op.kind == myersDelete
		if len(changes) > 0 {
			last := &changes[len(changes)-1]
			if last.Added == added && last.Removed == removed {
				last.Value += op.line
				continue
			}
		}
		changes = append(changes, MyersChange{Value: op.line, Added: added, Removed: removed})
	}

	oldIndex := 0
	newIndex := 0
	oldLineIndex := 0
	newLineIndex := 0
	oldCharIndexInLine := 0
	newCharIndexInLine := 0

	result := make([]core.DiffChar, 0)
	runeLen := func(s string) int { return len([]rune(s)) }

	appendPiece := func(change MyersChange, part string) {
		partLen := runeLen(part)
		if part == "\n" {
			switch {
			case change.Added:
				result = append(result, core.DiffChar{
					DiffObject:         core.DiffObject{Type: "new"},
					Char:               part,
					NewIndex:           intPtr(newIndex),
					NewLineIndex:       intPtr(newLineIndex),
					NewCharIndexInLine: intPtr(newCharIndexInLine),
				})
				newIndex += partLen
				newLineIndex++
				newCharIndexInLine = 0
			case change.Removed:
				result = append(result, core.DiffChar{
					DiffObject:         core.DiffObject{Type: "old"},
					Char:               part,
					OldIndex:           intPtr(oldIndex),
					OldLineIndex:       intPtr(oldLineIndex),
					OldCharIndexInLine: intPtr(oldCharIndexInLine),
				})
				oldIndex += partLen
				oldLineIndex++
				oldCharIndexInLine = 0
			default:
				result = append(result, core.DiffChar{
					DiffObject:         core.DiffObject{Type: "same"},
					Char:               part,
					OldIndex:           intPtr(oldIndex),
					NewIndex:           intPtr(newIndex),
					OldLineIndex:       intPtr(oldLineIndex),
					NewLineIndex:       intPtr(newLineIndex),
					OldCharIndexInLine: intPtr(oldCharIndexInLine),
					NewCharIndexInLine: intPtr(newCharIndexInLine),
				})
				oldIndex += partLen
				newIndex += partLen
				oldLineIndex++
				newLineIndex++
				oldCharIndexInLine = 0
				newCharIndexInLine = 0
			}
			return
		}
		switch {
		case change.Added:
			result = append(result, core.DiffChar{
				DiffObject:         core.DiffObject{Type: "new"},
				Char:               part,
				NewIndex:           intPtr(newIndex),
				NewLineIndex:       intPtr(newLineIndex),
				NewCharIndexInLine: intPtr(newCharIndexInLine),
			})
			newIndex += partLen
			newCharIndexInLine += partLen
		case change.Removed:
			result = append(result, core.DiffChar{
				DiffObject:         core.DiffObject{Type: "old"},
				Char:               part,
				OldIndex:           intPtr(oldIndex),
				OldLineIndex:       intPtr(oldLineIndex),
				OldCharIndexInLine: intPtr(oldCharIndexInLine),
			})
			oldIndex += partLen
			oldCharIndexInLine += partLen
		default:
			result = append(result, core.DiffChar{
				DiffObject:         core.DiffObject{Type: "same"},
				Char:               part,
				OldIndex:           intPtr(oldIndex),
				NewIndex:           intPtr(newIndex),
				OldLineIndex:       intPtr(oldLineIndex),
				NewLineIndex:       intPtr(newLineIndex),
				OldCharIndexInLine: intPtr(oldCharIndexInLine),
				NewCharIndexInLine: intPtr(newCharIndexInLine),
			})
			oldIndex += partLen
			newIndex += partLen
			oldCharIndexInLine += partLen
			newCharIndexInLine += partLen
		}
	}

	for _, change := range changes {
		if !strings.Contains(change.Value, "\n") {
			appendPiece(change, change.Value)
			continue
		}
		// 按换行拆开处理，保留换行符本身
		parts := strings.SplitAfter(change.Value, "\n")
		for _, part := range parts {
			if part == "" {
				continue
			}
			if part == "\n" {
				appendPiece(change, part)
				continue
			}
			text := strings.TrimSuffix(part, "\n")
			if text != "" {
				appendPiece(change, text)
			}
			if strings.HasSuffix(part, "\n") {
				appendPiece(change, "\n")
			}
		}
	}

	return result
}
