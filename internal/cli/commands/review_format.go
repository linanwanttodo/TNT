// review --format 支持的取值：text 是默认值而非缺省，json 是另一种输出；
// 其它值被显式拒绝而不是悄悄按文本渲染。
//
// 来源：extensions/cli/src/commands/reviewFormat.ts
package commands

// UnsupportedReviewFormat 返回不受支持的格式值；nil 表示接受（含未提供）。
func UnsupportedReviewFormat(value *string) *string {
	if value == nil || *value == "text" || *value == "json" {
		return nil
	}
	return value
}
