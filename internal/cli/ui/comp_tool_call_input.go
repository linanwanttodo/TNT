// 工具调用完整输入描述：展开时展示完整参数，标题已包含全部参数时返回空串。
//
// 来源：extensions/cli/src/ui/components/toolCallInput.ts
package ui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode/utf16"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

// DESCRIPTION_KEYS 是按优先级描述调用的参数名。
var DESCRIPTION_KEYS = []string{
	"command",
	"file_path",
	"path",
	"pattern",
	"url",
	"query",
	"prompt",
	"text",
	"name",
}

// FULL_INPUT_STRING_LIMIT 是展开输入里字符串值的截断长度。
const FULL_INPUT_STRING_LIMIT = 4000

// DescribeFullInput 返回展开后展示的完整输入；标题已覆盖全部参数时返回空串。
func DescribeFullInput(shell bool, args any) string {
	record, ok := args.(map[string]any)
	if !ok {
		return ""
	}
	keys := make([]string, 0, len(record))
	for key, value := range record {
		if value == nil {
			continue
		}
		keys = append(keys, key)
	}
	if len(keys) == 0 {
		return ""
	}
	sort.Strings(keys)

	chosenKey := ""
	for _, candidate := range DESCRIPTION_KEYS {
		if _, exists := record[candidate]; exists {
			chosenKey = candidate
			break
		}
	}
	if chosenKey == "" {
		chosenKey = keys[0]
	}
	chosenValue := record[chosenKey]
	chosenText := ""
	if text, isString := chosenValue.(string); isString {
		chosenText = text
	} else {
		chosenText = stringifyValue(chosenValue)
	}
	firstLine := strings.TrimSpace(strings.Split(chosenText, "\n")[0])
	formatted := tools.FormatToolArgument(firstLine)
	titleCarriesIt := len(keys) == 1 && !strings.Contains(chosenText, "\n") &&
		utf16Len(formatted) <= 100
	if titleCarriesIt {
		return ""
	}

	if shell {
		if command, isString := record["command"].(string); isString {
			rest := map[string]any{}
			for _, key := range keys {
				if key != "command" {
					rest[key] = record[key]
				}
			}
			extra := ""
			if len(rest) > 0 {
				extra = " " + jsonStringify(rest)
			}
			return command + extra
		}
	}
	return jsonStringify(clipLongStrings(record))
}

func utf16Len(text string) int {
	return len(utf16.Encode([]rune(text)))
}

func stringifyValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return fmt.Sprint(value)
}

func clipLongStrings(value any) any {
	switch typed := value.(type) {
	case string:
		runes := []rune(typed)
		length := utf16Len(typed)
		if length > FULL_INPUT_STRING_LIMIT {
			// JS 按 UTF-16 截断；这里按字符数近似并保持相同提示文案。
			keep := FULL_INPUT_STRING_LIMIT
			if keep > len(runes) {
				keep = len(runes)
			}
			return i18n.T("ui.moreCharacters", map[string]any{"text": string(runes[:keep]), "count": length - FULL_INPUT_STRING_LIMIT})
		}
		return typed
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			out[key] = clipLongStrings(item)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = clipLongStrings(item)
		}
		return out
	default:
		return value
	}
}

func jsonStringify(value any) string {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return "{}"
	}
	return strings.TrimSuffix(buffer.String(), "\n")
}
