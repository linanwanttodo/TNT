// 用户主题文件：覆盖在内置主题之上。令牌即契约：文件可设置任意令牌，
// 其余继承；无法使用的值会被报告并跳过，而不是把颜色替换成终端无法渲染的东西。
//
// 读取与合并实现由 tokens.go 的未导出函数承载（18.6 先落盘），
// 本文件导出 1:1 的 TS API（ReadThemeOverrides / MergeTheme / ReadThemeFile）。
//
// 来源：extensions/cli/src/ui/theme/externalTheme.ts
package theme

// ThemeFile 是解析后的主题文件：已接受的覆盖项与拒绝路径。
type ThemeFile struct {
	Overrides map[string]any
	// Rejected 是调色板不存在或值不可用的路径。
	Rejected []string
}

// ThemeFileResult 是读取一个主题文件的结果；Problem 非空表示文件不可用。
type ThemeFileResult struct {
	Overrides map[string]any
	Rejected  []string
	Problem   string
}

// ReadThemeOverrides 校验并产出主题覆盖项。
func ReadThemeOverrides(value any) ThemeFile {
	overrides, rejected := readThemeOverrides(value)
	return ThemeFile{Overrides: overrides, Rejected: rejected}
}

// MergeTheme 把可接受的覆盖项深合并到基础配色。
func MergeTheme(base Theme, overrides map[string]any) Theme {
	return mergeTheme(base, overrides)
}

// ReadThemeFile 读取一个主题文件；不是 JSON 时报告而不是抛出。
func ReadThemeFile(file string) ThemeFileResult {
	overrides, rejected, problem := readThemeFile(file)
	return ThemeFileResult{Overrides: overrides, Rejected: rejected, Problem: problem}
}
