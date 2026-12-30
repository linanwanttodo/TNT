// editInteraction 事件的全部版本字段 schema（编辑模式下提交输入并收到完成响应时上报）。
//
// 来源：packages/config-yaml/src/schemas/data/editInteraction/index.ts
package editinteraction

import "github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data"

// EditInteractionEventAllSchema 对应 TS 的 editInteractionEventAllSchema。
var EditInteractionEventAllSchema = data.BaseDevDataAllSchema.Extend(data.Schema{
	"modelProvider": data.Str(),
	"modelName":     data.Str(),
	"modelTitle":    data.Str(),
	"prompt":        data.Str(),
	"completion":    data.Str(),
	"filepath":      data.Str(),
})
