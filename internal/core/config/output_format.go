// headless 输出格式常量与类型守卫。
// `stream-json` 在运行过程中逐行输出 JSON 对象；`json` 在回合结束时输出单个 JSON 文档。
//
// 来源：core/config/outputFormat.ts
package config

// OutputFormat 是 --format 接受的值。
type OutputFormat string

const (
	OutputFormatJSON       OutputFormat = "json"
	OutputFormatStreamJSON OutputFormat = "stream-json"
	OutputFormatAgent      OutputFormat = "agent"
)

// OUTPUT_FORMATS 是合法的输出格式列表（保持 TS 的声明顺序，agent 追加在末尾）。
var OUTPUT_FORMATS = []OutputFormat{OutputFormatJSON, OutputFormatStreamJSON, OutputFormatAgent}

// IsOutputFormat 报告 value 是否为受支持的 --format 取值。
func IsOutputFormat(value string) bool {
	for _, format := range OUTPUT_FORMATS {
		if string(format) == value {
			return true
		}
	}
	return false
}
