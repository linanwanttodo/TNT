// editOutcome 事件的全部版本字段 schema。
//
// 来源：packages/config-yaml/src/schemas/data/editOutcome/index.ts
package editoutcome

import "github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data"

// EditOutcomeEventAllSchema 对应 TS 的 editOutcomeEventAllSchema。
var EditOutcomeEventAllSchema = data.BaseDevDataAllSchema.Extend(data.Schema{
	"modelProvider":     data.Str(),
	"modelName":         data.Str(),
	"modelTitle":        data.Str(),
	"prompt":            data.Str(),
	"completion":        data.Str(),
	"previousCode":      data.Str(),
	"newCode":           data.Str(),
	"previousCodeLines": data.Num(),
	"newCodeLines":      data.Num(),
	"lineChange":        data.Num(),
	"accepted":          data.Bool(),
	"filepath":          data.Str(),
})
