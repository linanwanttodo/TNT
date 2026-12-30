// 流式编辑参数解析：容忍被截断的 JSON 参数，实时推出文件目标内容。
//
// 来源：core/edit/liveEdit/partialArguments.ts
package liveedit

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

// PartialStringField 是正在流式到来的 JSON 字符串字段。
type PartialStringField struct {
	Value    string
	Complete bool
	/** 冒号后的开引号已出现。 */
	Started  bool
	EndIndex int
}

// PartialEditOperation 是部分解析出的编辑操作。
type PartialEditOperation struct {
	OldString  *PartialStringField
	NewString  *PartialStringField
	ReplaceAll bool
}

// PartialPatchFile 是部分解析出的补丁文件段。
type PartialPatchFile struct {
	Kind  string // "add" | "update" | "delete"
	Path  string
	Added []string
	Hunks []tools.PatchHunk
}

// PartialEditTarget 是某个工具调用当前能推出的文件目标。
type PartialEditTarget struct {
	Path string
	/** 应用该编辑后的完整文件；不可用时返回 nil（对应 undefined）。 */
	Content func(original string) *string
}

func isWhitespaceByte(ch byte) bool {
	return ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r'
}

// DecodeJSONStringPrefix 从开引号开始解码 JSON 字符串，容许末尾被截断。
func DecodeJSONStringPrefix(raw string, quoteIndex int) PartialStringField {
	var value strings.Builder
	index := quoteIndex + 1
	for index < len(raw) {
		ch := raw[index]
		if ch == '"' {
			return PartialStringField{Value: value.String(), Complete: true, Started: true, EndIndex: index + 1}
		}
		if ch == '\\' {
			if index+1 >= len(raw) {
				break
			}
			escape := raw[index+1]
			if escape == 'u' {
				if index+6 > len(raw) {
					break
				}
				hex := raw[index+2 : index+6]
				if !hex4Re.MatchString(hex) {
					value.WriteString(`\u`)
					index += 2
					continue
				}
				code, _ := strconv.ParseInt(hex, 16, 32)
				value.WriteRune(rune(code))
				index += 6
				continue
			}
			switch escape {
			case '"':
				value.WriteByte('"')
			case '\\':
				value.WriteByte('\\')
			case '/':
				value.WriteByte('/')
			case 'b':
				value.WriteByte('\b')
			case 'f':
				value.WriteByte('\f')
			case 'n':
				value.WriteByte('\n')
			case 'r':
				value.WriteByte('\r')
			case 't':
				value.WriteByte('\t')
			default:
				value.WriteByte(escape)
			}
			index += 2
			continue
		}
		value.WriteByte(ch)
		index++
	}
	return PartialStringField{Value: value.String(), Complete: false, Started: true, EndIndex: len(raw)}
}

var hex4Re = regexp.MustCompile(`^[0-9a-fA-F]{4}$`)

// findFieldValueStart 返回任意对象深度上（字符串外）`"key":` 之后的值起始下标。
func findFieldValueStart(raw string, key string) (int, bool) {
	index := 0
	for index < len(raw) {
		if raw[index] != '"' {
			index++
			continue
		}
		token := DecodeJSONStringPrefix(raw, index)
		if !token.Complete {
			return 0, false
		}
		if token.Value == key {
			cursor := token.EndIndex
			for cursor < len(raw) && isWhitespaceByte(raw[cursor]) {
				cursor++
			}
			if cursor < len(raw) && raw[cursor] == ':' {
				cursor++
				for cursor < len(raw) && isWhitespaceByte(raw[cursor]) {
					cursor++
				}
				return cursor, true
			}
		}
		index = token.EndIndex
	}
	return 0, false
}

// ReadJSONStringField 读取指定字符串字段（不存在返回 nil）。
func ReadJSONStringField(raw string, key string) *PartialStringField {
	valueStart, ok := findFieldValueStart(raw, key)
	if !ok {
		return nil
	}
	if valueStart >= len(raw) || raw[valueStart] != '"' {
		return &PartialStringField{Value: "", Complete: false, Started: false, EndIndex: valueStart}
	}
	field := DecodeJSONStringPrefix(raw, valueStart)
	return &field
}

// ReadJSONBooleanField 读取指定布尔字段（不存在或无法判断返回 nil）。
func ReadJSONBooleanField(raw string, key string) *bool {
	valueStart, ok := findFieldValueStart(raw, key)
	if !ok {
		return nil
	}
	rest := raw[valueStart:]
	if strings.HasPrefix(rest, "true") {
		v := true
		return &v
	}
	if strings.HasPrefix(rest, "false") {
		v := false
		return &v
	}
	return nil
}

type jsonArrayObject struct {
	text     string
	complete bool
}

func readJSONArrayObjects(raw string, afterBracket int) []jsonArrayObject {
	elements := []jsonArrayObject{}
	index := afterBracket
	elementStart := -1
	depth := 0
	inString := false
	escaped := false
	for index < len(raw) {
		ch := raw[index]
		if inString {
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inString = false
			}
			index++
			continue
		}
		if ch == '"' {
			inString = true
			index++
			continue
		}
		if elementStart == -1 {
			if ch == '{' {
				elementStart = index
				depth = 1
			}
			index++
			continue
		}
		if ch == '{' || ch == '[' {
			depth++
		} else if ch == '}' || ch == ']' {
			depth--
			if depth == 0 {
				elements = append(elements, jsonArrayObject{text: raw[elementStart : index+1], complete: ch == '}'})
				elementStart = -1
			}
		}
		index++
	}
	if elementStart != -1 {
		elements = append(elements, jsonArrayObject{text: raw[elementStart:], complete: false})
	}
	return elements
}

func parseEditElement(element jsonArrayObject) *PartialEditOperation {
	if element.complete {
		var parsed struct {
			OldString  json.RawMessage `json:"old_string"`
			NewString  json.RawMessage `json:"new_string"`
			ReplaceAll json.RawMessage `json:"replace_all"`
		}
		if err := json.Unmarshal([]byte(element.text), &parsed); err != nil {
			return nil
		}
		var oldString, newString *PartialStringField
		if v, ok := rawJSONString(parsed.OldString); ok {
			oldString = &PartialStringField{Value: v, Complete: true, Started: true, EndIndex: len(element.text)}
		}
		if v, ok := rawJSONString(parsed.NewString); ok {
			newString = &PartialStringField{Value: v, Complete: true, Started: true, EndIndex: len(element.text)}
		}
		replaceAll := false
		if v, ok := rawJSONBool(parsed.ReplaceAll); ok {
			replaceAll = v
		}
		return &PartialEditOperation{OldString: oldString, NewString: newString, ReplaceAll: replaceAll}
	}
	return &PartialEditOperation{
		OldString:  ReadJSONStringField(element.text, "old_string"),
		NewString:  ReadJSONStringField(element.text, "new_string"),
		ReplaceAll: boolValueOr(ReadJSONBooleanField(element.text, "replace_all"), false),
	}
}

func rawJSONString(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 {
		return "", false
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", false
	}
	return s, true
}

func rawJSONBool(raw json.RawMessage) (bool, bool) {
	if len(raw) == 0 {
		return false, false
	}
	var b bool
	if err := json.Unmarshal(raw, &b); err != nil {
		return false, false
	}
	return b, true
}

func boolValueOr(v *bool, fallback bool) bool {
	if v == nil {
		return fallback
	}
	return *v
}

// ParsePartialMultiEdits 解析 MultiEdit 参数里的 edits 数组。
func ParsePartialMultiEdits(raw string) []PartialEditOperation {
	arrayStart, ok := findFieldValueStart(raw, "edits")
	if !ok || arrayStart >= len(raw) || raw[arrayStart] != '[' {
		return []PartialEditOperation{}
	}
	operations := []PartialEditOperation{}
	for _, element := range readJSONArrayObjects(raw, arrayStart+1) {
		if op := parseEditElement(element); op != nil {
			operations = append(operations, *op)
		}
	}
	return operations
}

func applyOperation(original string, operation PartialEditOperation) *string {
	oldString := operation.OldString
	if oldString == nil || !oldString.Complete || oldString.Value == "" {
		return nil
	}
	newString := operation.NewString
	if newString == nil || !newString.Started {
		return nil
	}
	if operation.ReplaceAll {
		if !strings.Contains(original, oldString.Value) {
			return nil
		}
		result := strings.ReplaceAll(original, oldString.Value, newString.Value)
		return &result
	}
	index := strings.Index(original, oldString.Value)
	if index < 0 {
		return nil
	}
	result := original[:index] + newString.Value + original[index+len(oldString.Value):]
	return &result
}

func splitPatchLines(raw string) []string {
	return strings.Split(raw, "\n")
}

var patchHeaderRe = regexp.MustCompile(`^\*\*\* (Add|Update|Delete) File: (.*)$`)

// ParsePartialApplyPatch 解析流式 apply_patch 文本，容忍被截断的末行。
func ParsePartialApplyPatch(raw string) []PartialPatchFile {
	lines := splitPatchLines(raw)
	files := []PartialPatchFile{}
	current := -1
	var currentHunk *tools.PatchHunk
	endsWithNewline := strings.HasSuffix(raw, "\n")

	flushHunk := func() {
		if current >= 0 && currentHunk != nil && files[current].Kind == "update" {
			files[current].Hunks = append(files[current].Hunks, *currentHunk)
		}
		currentHunk = nil
	}

	for index, line := range lines {
		isPartialLastLine := index == len(lines)-1 && !endsWithNewline

		if header := patchHeaderRe.FindStringSubmatch(line); header != nil {
			if isPartialLastLine {
				// 路径可能还在增长，等换行。
				break
			}
			flushHunk()
			kind := "update"
			switch header[1] {
			case "Add":
				kind = "add"
			case "Delete":
				kind = "delete"
			}
			files = append(files, PartialPatchFile{Kind: kind, Path: strings.TrimSpace(header[2]), Added: []string{}, Hunks: []tools.PatchHunk{}})
			current = len(files) - 1
			continue
		}
		if current < 0 {
			continue
		}
		if strings.HasPrefix(line, "***") {
			flushHunk()
			current = -1
			continue
		}
		if files[current].Kind == "add" {
			if strings.HasPrefix(line, "+") {
				files[current].Added = append(files[current].Added, line[1:])
			}
			continue
		}
		if files[current].Kind != "update" {
			continue
		}
		if strings.HasPrefix(line, "@@") {
			flushHunk()
			context := strings.TrimSpace(line[2:])
			if isPartialLastLine && context == "" {
				context = ""
			}
			currentHunk = &tools.PatchHunk{Context: context, Remove: []string{}, Add: []string{}}
			continue
		}
		if currentHunk == nil {
			if strings.HasPrefix(line, "-") || strings.HasPrefix(line, "+") {
				currentHunk = &tools.PatchHunk{Remove: []string{}, Add: []string{}}
			} else {
				continue
			}
		}
		if strings.HasPrefix(line, "-") {
			currentHunk.Remove = append(currentHunk.Remove, line[1:])
			continue
		}
		if strings.HasPrefix(line, "+") {
			currentHunk.Add = append(currentHunk.Add, line[1:])
			continue
		}
		if strings.TrimSpace(line) != "" && currentHunk.Context == "" {
			currentHunk.Context = line
		}
	}
	flushHunk()
	return files
}

func applyPartialPatchFile(file PartialPatchFile, original string) *string {
	if file.Kind == "add" {
		if len(file.Added) == 0 {
			return nil
		}
		result := strings.Join(file.Added, "\n") + "\n"
		return &result
	}
	if file.Kind != "update" {
		return nil
	}
	if len(file.Hunks) == 0 {
		return nil
	}
	result := strings.Split(original, "\n")
	for _, hunk := range file.Hunks {
		if len(hunk.Remove) == 0 {
			if len(hunk.Add) == 0 {
				continue
			}
			if hunk.Context == "" {
				result = append(result, hunk.Add...)
				continue
			}
			matches := []int{}
			for index, line := range result {
				if strings.Contains(line, hunk.Context) {
					matches = append(matches, index)
				}
			}
			if len(matches) != 1 {
				return nil
			}
			pos := matches[0] + 1
			tail := append([]string{}, result[pos:]...)
			result = append(append(result[:pos], hunk.Add...), tail...)
			continue
		}
		matches := []int{}
		for start := 0; start+len(hunk.Remove) <= len(result); start++ {
			match := true
			for offset, line := range hunk.Remove {
				if result[start+offset] != line {
					match = false
					break
				}
			}
			if match {
				matches = append(matches, start)
			}
		}
		if len(matches) != 1 {
			return nil
		}
		start := matches[0]
		tail := append([]string{}, result[start+len(hunk.Remove):]...)
		result = append(append(result[:start], hunk.Add...), tail...)
	}
	out := strings.Join(result, "\n")
	return &out
}

// LIVE_EDIT_TOOLS 是支持实时预览的编辑工具名。
var LIVE_EDIT_TOOLS = []string{"Write", "Edit", "MultiEdit", "ApplyPatch"}

// IsLiveEditTool 判断工具名是否支持实时预览。
func IsLiveEditTool(toolName string) bool {
	for _, name := range LIVE_EDIT_TOOLS {
		if name == toolName {
			return true
		}
	}
	return false
}

// ExtractToolTargets 从部分 JSON 参数里推出各编辑目标。
func ExtractToolTargets(toolName string, argumentsStr string) []PartialEditTarget {
	if toolName == "Write" {
		path := ReadJSONStringField(argumentsStr, "filepath")
		content := ReadJSONStringField(argumentsStr, "content")
		if path == nil || !path.Complete || content == nil || !content.Started {
			return []PartialEditTarget{}
		}
		return []PartialEditTarget{{
			Path: path.Value,
			Content: func(string) *string {
				v := content.Value
				return &v
			},
		}}
	}

	if toolName == "Edit" {
		path := ReadJSONStringField(argumentsStr, "file_path")
		if path == nil {
			path = ReadJSONStringField(argumentsStr, "filepath")
		}
		if path == nil || !path.Complete {
			return []PartialEditTarget{}
		}
		oldString := ReadJSONStringField(argumentsStr, "old_string")
		newString := ReadJSONStringField(argumentsStr, "new_string")
		replaceAll := boolValueOr(ReadJSONBooleanField(argumentsStr, "replace_all"), false)
		if oldString == nil || newString == nil {
			return []PartialEditTarget{}
		}
		return []PartialEditTarget{{
			Path: path.Value,
			Content: func(original string) *string {
				return applyOperation(original, PartialEditOperation{OldString: oldString, NewString: newString, ReplaceAll: replaceAll})
			},
		}}
	}

	if toolName == "MultiEdit" {
		path := ReadJSONStringField(argumentsStr, "file_path")
		if path == nil {
			path = ReadJSONStringField(argumentsStr, "filepath")
		}
		if path == nil || !path.Complete {
			return []PartialEditTarget{}
		}
		edits := ParsePartialMultiEdits(argumentsStr)
		if len(edits) == 0 {
			return []PartialEditTarget{}
		}
		return []PartialEditTarget{{
			Path: path.Value,
			Content: func(original string) *string {
				text := original
				for _, edit := range edits {
					next := applyOperation(text, edit)
					if next == nil {
						// 已完成的编辑套不上说明调用方的旧文本已经变了；保留最后可用文本。
						if text == original && edit.OldString != nil && edit.OldString.Complete {
							return nil
						}
						return &text
					}
					text = *next
				}
				return &text
			},
		}}
	}

	if toolName == "ApplyPatch" {
		patch := ReadJSONStringField(argumentsStr, "patch")
		if patch == nil || !patch.Started {
			return []PartialEditTarget{}
		}
		targets := []PartialEditTarget{}
		for _, file := range ParsePartialApplyPatch(patch.Value) {
			if file.Kind == "delete" {
				continue
			}
			fileCopy := file
			targets = append(targets, PartialEditTarget{
				Path: file.Path,
				Content: func(original string) *string {
					return applyPartialPatchFile(fileCopy, original)
				},
			})
		}
		return targets
	}

	return []PartialEditTarget{}
}
