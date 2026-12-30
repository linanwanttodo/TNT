// 供模型与用户阅读的路径统一使用正斜杠。
//
// Windows 上的 path.relative 和语言服务器会给出 `\home\lin\.tnt`，
// 同一文件出现两种拼写会导致跨平台断言失败，模型也无法把路径粘进 POSIX shell。
// 只在“路径变成文本”的边界折叠；文件系统调用仍需平台拼写。
//
// 来源：core/util/displayPath.ts
package util

import "strings"

// ToDisplayPath 把路径里的 `\` 和 `/` 统一为 `/`。
// 两种分隔符都处理，因为语言服务器在任意平台都可能返回 Windows 路径。
func ToDisplayPath(value string) string {
	return strings.NewReplacer(`\`, "/").Replace(value)
}
