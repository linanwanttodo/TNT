// quickEdit 事件 0.1.0 版本的 all/noCode schema。
//
// 来源：packages/config-yaml/src/schemas/data/quickEdit/v0.1.0.ts
package quickedit

// QuickEditEventSchema_0_1_0 对应 TS 的 quickEditEventSchema_0_1_0。
var QuickEditEventSchema_0_1_0 = QuickEditEventAllSchema.Pick(
	"prompt",
	"path",
	"label",
	"diffs",
	"model",
)

// QuickEditEventSchema_0_1_0_NoCode 去掉代码相关字段。
var QuickEditEventSchema_0_1_0_NoCode = QuickEditEventSchema_0_1_0.Omit(
	"prompt",
	"path",
	"diffs",
)
