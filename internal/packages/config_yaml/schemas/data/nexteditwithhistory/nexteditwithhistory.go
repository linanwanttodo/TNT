// nextEditWithHistory 事件的全部版本字段 schema。
//
// 来源：packages/config-yaml/src/schemas/data/nextEditWithHistory/index.ts
package nexteditwithhistory

import "github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data"

var cursorPosSchema = data.Schema{
	"line":      data.Num(),
	"character": data.Num(),
}

// NextEditEventAllSchema 对应 TS 的 nextEditEventAllSchema。
var NextEditEventAllSchema = data.BaseDevDataAllSchema.Extend(data.Schema{
	"previousEdits": data.Arr(data.Obj(data.Schema{
		"filename": data.Str(),
		"diff":     data.Str(),
	})),
	"fileURI":         data.Str(),
	"workspaceDirURI": data.Str(),
	"beforeContent":   data.Str(),
	"afterContent":    data.Str(),
	"beforeCursorPos": data.Obj(cursorPosSchema),
	"afterCursorPos":  data.Obj(cursorPosSchema),
	"context":         data.Str(),
	"modelProvider":   data.Str(),
	"modelName":       data.Str(),
	"modelTitle":      data.Str(),
})
