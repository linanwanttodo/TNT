// 按行范围读取文件：校验 1-based 行号、解析路径、做安全与大小检查后读取。
// 来源：core/tools/implementations/readFileRange.ts
package implementations

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// MaxCharPosition 取 Java/Kotlin 的 Int.MAX_VALUE，保证与 IntelliJ 的 Kotlin
// Position 类型（character 为 Int）兼容。
const MaxCharPosition = 2147483647

// ReadFileRangeImpl 是 read_file_range 工具的实现。
func ReadFileRangeImpl(ctx context.Context, args map[string]any, extras core.ToolExtras) ([]core.ContextItem, error) {
	filepath, err := implGetStringArg(args, "filepath", false)
	if err != nil {
		return nil, err
	}
	startLine, err := implNumberArg(args, "startLine")
	if err != nil {
		return nil, err
	}
	endLine, err := implNumberArg(args, "endLine")
	if err != nil {
		return nil, err
	}

	// 行号必须是正整数。
	if startLine < 1 {
		return nil, util.NewTntError(
			util.TntErrorReasonInvalidLineNumber,
			implFormatToolError(
				"startLine must be 1 or greater. Negative line numbers are not supported - use the terminal tool with 'tail' command for reading from file end.",
				fmt.Sprintf("startLine was %d", startLine),
				"pass startLine as a whole number of 1 or more",
			),
		)
	}
	if endLine < 1 {
		return nil, util.NewTntError(
			util.TntErrorReasonInvalidLineNumber,
			implFormatToolError(
				"endLine must be 1 or greater. Negative line numbers are not supported - use the terminal tool with 'tail' command for reading from file end.",
				fmt.Sprintf("endLine was %d", endLine),
				"pass endLine as a whole number of 1 or more",
			),
		)
	}
	if endLine < startLine {
		return nil, util.NewTntError(
			util.TntErrorReasonInvalidLineNumber,
			implFormatToolError(
				fmt.Sprintf("endLine (%d) must be greater than or equal to startLine (%d)", endLine, startLine),
				"a reversed range contains no lines",
				"swap the two values or raise endLine to at least startLine",
			),
		)
	}

	// 先解析路径拿到展示路径，再做安全检查。
	resolvedPath, err := util.ResolveInputPath(ctx, extras.IDE, filepath)
	if err != nil {
		return nil, err
	}
	if resolvedPath == nil {
		return nil, util.NewTntError(
			util.TntErrorReasonFileNotFound,
			implFormatToolError(
				fmt.Sprintf("File \"%s\" does not exist or is not accessible.", filepath),
				"there is nothing to read at that path",
				"find the file with Glob or List and pass the path it returns",
			),
		)
	}

	if err := throwIfFileIsSecurityConcern(resolvedPath.DisplayPath); err != nil {
		return nil, err
	}

	// IDE 内部使用 0-based 范围。
	content, err := extras.IDE.ReadRangeInFile(ctx, resolvedPath.URI, core.Range{
		Start: core.Position{Line: int(startLine - 1), Character: 0},
		End:   core.Position{Line: int(endLine - 1), Character: MaxCharPosition},
	})
	if err != nil {
		return nil, err
	}

	if err := ThrowIfFileExceedsHalfOfContext(ctx, resolvedPath.DisplayPath, content, extras.Config.SelectedModelByRole["chat"]); err != nil {
		return nil, err
	}

	rangeDescription := fmt.Sprintf("%s (lines %d-%d)", resolvedPath.DisplayPath, startLine, endLine)
	return []core.ContextItem{{
		Name:        util.GetURIPathBasename(resolvedPath.URI),
		Description: rangeDescription,
		Content:     content,
		URI: &core.ContextItemUri{
			Type:  "file",
			Value: resolvedPath.URI,
		},
	}}, nil
}

// implNumberArg 对应 TS 的 getNumberArg：字符串按 parseInt 规则解析，数值向下取整。
// shortcut: internal/core/tools 包被并行线程未完成文件拖累无法编译，先本地内联；
// 可编译后改为调用 tools.GetNumberArg。
func implNumberArg(args map[string]any, argName string) (int64, error) {
	if args == nil {
		return 0, fmt.Errorf("Argument `%s` is required (type number)", argName)
	}
	value, present := args[argName]
	if !present {
		return 0, fmt.Errorf("Argument `%s` is required (type number)", argName)
	}
	switch v := value.(type) {
	case string:
		trimmed := strings.TrimSpace(v)
		parsed, ok := parseIntPrefix(trimmed)
		if !ok {
			return 0, fmt.Errorf("Argument `%s` must be a valid number", argName)
		}
		return parsed, nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, fmt.Errorf("Argument `%s` must be a valid number", argName)
		}
		return int64(math.Floor(v)), nil
	case float32:
		f := float64(v)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, fmt.Errorf("Argument `%s` must be a valid number", argName)
		}
		return int64(math.Floor(f)), nil
	case int:
		return int64(v), nil
	case int64:
		return v, nil
	case int32:
		return int64(v), nil
	case json.Number:
		if f, err := v.Float64(); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return int64(math.Floor(f)), nil
		}
		return 0, fmt.Errorf("Argument `%s` must be a valid number", argName)
	default:
		return 0, fmt.Errorf("Argument `%s` must be a valid number", argName)
	}
}

// parseIntPrefix 按 JS parseInt(s, 10) 的规则取最长数字前缀。
func parseIntPrefix(value string) (int64, bool) {
	index := 0
	sign := int64(1)
	if index < len(value) && (value[index] == '-' || value[index] == '+') {
		if value[index] == '-' {
			sign = -1
		}
		index++
	}
	start := index
	var result int64
	for index < len(value) && value[index] >= '0' && value[index] <= '9' {
		digit := int64(value[index] - '0')
		if result > (math.MaxInt64-digit)/10 {
			return sign * math.MaxInt64, true
		}
		result = result*10 + digit
		index++
	}
	if index == start {
		return 0, false
	}
	return sign * result, true
}
