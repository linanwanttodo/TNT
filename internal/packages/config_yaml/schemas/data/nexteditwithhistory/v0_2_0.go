// nextEditWithHistory 事件 0.2.0 版本的 all/noCode schema。
//
// 来源：packages/config-yaml/src/schemas/data/nextEditWithHistory/v0.2.0.ts
package nexteditwithhistory

// NextEditEventSchema_0_2_0 对应 TS 的 nextEditEventSchema_0_2_0。
var NextEditEventSchema_0_2_0 = NextEditEventAllSchema.Pick(
	// base
	"timestamp",
	"userId",
	"userAgent",
	"selectedProfileId",
	"eventName",
	"schema",

	// nextedit-specific
	"previousEdits",
	"fileURI",
	"workspaceDirURI",
	"beforeContent",
	"afterContent",
	"beforeCursorPos",
	"afterCursorPos",
	"context",
	"modelProvider",
	"modelName",
	"modelTitle",
)

// NextEditEventSchema_0_2_0_NoCode 去掉代码相关字段。
var NextEditEventSchema_0_2_0_NoCode = NextEditEventSchema_0_2_0.Omit(
	"previousEdits",
	"fileURI",
	"workspaceDirURI",
	"beforeContent",
	"afterContent",
	"context",
)
