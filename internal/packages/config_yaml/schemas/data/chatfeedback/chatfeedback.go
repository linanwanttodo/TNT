// chatFeedback 事件的全部版本字段 schema。
//
// 来源：packages/config-yaml/src/schemas/data/chatFeedback/index.ts
package chatfeedback

import "github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data"

// ChatFeedbackEventAllSchema 对应 TS 的 chatFeedbackEventAllSchema。
var ChatFeedbackEventAllSchema = data.BaseDevDataAllSchema.Extend(data.Schema{
	"modelProvider":     data.Str(),
	"modelName":         data.Str(),
	"modelTitle":        data.Str(),
	"completionOptions": data.Obj(data.Schema{}),
	"prompt":            data.Str(),
	"completion":        data.Str(),
	"feedback":          data.Bool().Opt(),
	"sessionId":         data.UUID(),
})
