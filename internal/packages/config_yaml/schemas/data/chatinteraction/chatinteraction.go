// chatInteraction 事件的全部版本字段 schema。
//
// 来源：packages/config-yaml/src/schemas/data/chatInteraction/index.ts
package chatinteraction

import "github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data"

// ChatInteractionEventAllSchema 对应 TS 的 chatInteractionEventAllSchema。
var ChatInteractionEventAllSchema = data.BaseDevDataAllSchema.Extend(data.Schema{
	"modelProvider": data.Str(),
	"modelName":     data.Str(),
	"modelTitle":    data.Str(),
	"prompt":        data.Str(),
	"completion":    data.Str(),
	"sessionId":     data.Str(),
	"tools":         data.Arr(data.Str()).Opt(),
	"rules": data.Arr(data.Obj(data.Schema{
		"id":   data.Str(),
		"slug": data.Str().Opt(),
	})).Opt(),
})
