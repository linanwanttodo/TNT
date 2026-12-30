// 输入缓冲共享的粘贴折叠阈值与图片大小限制。
//
// 来源：extensions/cli/src/ui/utils/bufferLimits.ts
package utils

import "strings"

const (
	// COLLAPSE_SIZE 是触发粘贴折叠的字符阈值。
	COLLAPSE_SIZE = 500
	// COLLAPSE_LINES 是触发粘贴折叠的行数阈值。
	COLLAPSE_LINES = 8
	// MAX_IMAGE_SIZE 单张图片上限（10MB）。
	MAX_IMAGE_SIZE = 10 * 1024 * 1024
	// MAX_IMAGE_COUNT 图片数量上限。
	MAX_IMAGE_COUNT = 20
	// MAX_TOTAL_IMAGE_MEMORY 图片总内存上限（50MB）。
	MAX_TOTAL_IMAGE_MEMORY = 50 * 1024 * 1024
)

// ShouldCollapsePaste 判断一段粘贴内容是否应折叠为占位符。
func ShouldCollapsePaste(text string) bool {
	if utf16Length(text) >= COLLAPSE_SIZE {
		return true
	}
	return PasteLineCount(text) >= COLLAPSE_LINES
}

// PasteLineCount 统计按任意换行符拆分的行数。
func PasteLineCount(text string) int {
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	return strings.Count(normalized, "\n") + 1
}

// utf16Length 模拟 JS 字符串的 .length（UTF-16 码元数）。
func utf16Length(text string) int {
	length := 0
	for _, r := range text {
		if r > 0xFFFF {
			length += 2
		} else {
			length++
		}
	}
	return length
}
