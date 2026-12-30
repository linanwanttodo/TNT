// quickEdit 事件的全部版本字段 schema。
//
// 来源：packages/config-yaml/src/schemas/data/quickEdit/index.ts
package quickedit

import "github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data"

// QuickEditEventAllSchema 对应 TS 的 quickEditEventAllSchema。
var QuickEditEventAllSchema = data.Schema{
	"prompt": data.Str(),
	"path":   data.Str().Opt(),
	"label":  data.Str(),
	"diffs": data.Arr(data.Obj(data.Schema{
		"type": data.Enum("new", "old", "same"),
		"line": data.Str(),
	})).Opt(),
	"model": data.Str().Opt(),
}
