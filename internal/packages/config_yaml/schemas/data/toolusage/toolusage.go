// toolUsage 事件的全部版本字段 schema。
//
// 来源：packages/config-yaml/src/schemas/data/toolUsage/index.ts
package toolusage

import "github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data"

// ToolUsageEventAllSchema 对应 TS 的 toolUsageEventAllSchema。
var ToolUsageEventAllSchema = data.BaseDevDataAllSchema.Extend(data.Schema{
	"toolCallId":     data.Str(),
	"functionName":   data.Str(),
	"functionParams": data.Record(data.Any()).Opt(),
	"toolCallArgs":   data.Str(),
	"accepted":       data.Bool(),
	"succeeded":      data.Bool(),
	"output":         data.Arr(data.Any()).Opt(),
})
