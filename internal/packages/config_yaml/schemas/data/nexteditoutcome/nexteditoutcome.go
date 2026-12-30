// nextEditOutcome 事件的全部版本字段 schema。
//
// 来源：packages/config-yaml/src/schemas/data/nextEditOutcome/index.ts
package nexteditoutcome

import "github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data"

var cursorPositionSchema = data.Schema{
	"line":      data.Num(),
	"character": data.Num(),
}

// NextEditOutcomeEventAllSchema 对应 TS 的 nextEditOutcomeEventAllSchema。
// 注意 timestamp 在此被覆盖为 number（毫秒时间戳），与基础 schema 的 ISO 字符串不同。
var NextEditOutcomeEventAllSchema = data.BaseDevDataAllSchema.Extend(data.Schema{
	"elapsed":               data.Num(),
	"completionOptions":     data.Any(),
	"completionId":          data.Str(),
	"requestId":             data.Str().Opt(),
	"gitRepo":               data.Str().Opt(),
	"uniqueId":              data.Str(),
	"timestamp":             data.Num(),
	"fileUri":               data.Str(),
	"workspaceDirUri":       data.Str(),
	"prompt":                data.Str(),
	"userEdits":             data.Str(),
	"userExcerpts":          data.Str(),
	"originalEditableRange": data.Str(),
	"completion":            data.Str(),
	"cursorPosition":        data.Obj(cursorPositionSchema),
	"accepted":              data.Bool().Opt(),
	"aborted":               data.Bool().Opt(),
	"modelProvider":         data.Str(),
	"modelName":             data.Str(),
})
