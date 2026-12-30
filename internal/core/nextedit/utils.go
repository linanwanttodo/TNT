// 文件用途：next-edit 通用小工具：测试开关、纯空白删除判断、模型名到枚举的映射。
// 来源：core/nextEdit/utils.ts
package nextedit

import (
	"os"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
)

// whitespaceOnlyLineRe 匹配只含空白字符的行（与 TS 的 /^\s+$/ 一致）。
var whitespaceOnlyLineRe = regexp.MustCompile(`^\s+$`)

// IsNextEditTest 读取 NEXT_EDIT_TEST_ENABLED 环境变量；只认 "true"/"false"，其余一律 false。
func IsNextEditTest() bool {
	switch os.Getenv("NEXT_EDIT_TEST_ENABLED") {
	case "false":
		return false
	case "true":
		return true
	}
	return false
}

// IsWhitespaceOnlyDeletion 判断差异是否全部是旧行且这些旧行只含空白（空数组视为 true）。
func IsWhitespaceOnlyDeletion(diffLines []core.DiffLine) bool {
	for _, diff := range diffLines {
		if diff.Type != "old" {
			return false
		}
		if strings.TrimSpace(diff.Line) != "" && !whitespaceOnlyLineRe.MatchString(diff.Line) {
			return false
		}
	}
	return true
}

// ConvertNextEditModelNameToEnum 在模型名里查找 next-edit 模型枚举；按枚举声明顺序返回首个匹配。
func ConvertNextEditModelNameToEnum(modelName string) (llm.NextEditModel, bool) {
	for _, model := range []llm.NextEditModel{llm.NextEditModelMercuryCoder, llm.NextEditModelInstinct} {
		if strings.Contains(modelName, model) {
			return model, true
		}
	}
	return "", false
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
