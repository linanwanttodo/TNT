// nextEditOutcome 事件 0.2.0 版本的 all/noCode schema。
//
// 来源：packages/config-yaml/src/schemas/data/nextEditOutcome/v0.2.0.ts
package nexteditoutcome

// NextEditOutcomeEventSchema_0_2_0 对应 TS 的 nextEditOutcomeEventSchema_0_2_0。
var NextEditOutcomeEventSchema_0_2_0 = NextEditOutcomeEventAllSchema.Pick(
	// base
	"timestamp",
	"userId",
	"userAgent",
	"selectedProfileId",
	"eventName",
	"schema",

	// nextEditOutcome-specific
	"elapsed",
	"completionOptions",
	"completionId",
	"requestId",
	"gitRepo",
	"uniqueId",
	"fileUri",
	"workspaceDirUri",
	"prompt",
	"userEdits",
	"userExcerpts",
	"originalEditableRange",
	"completion",
	"cursorPosition",
	"accepted",
	"aborted",
	"modelProvider",
	"modelName",
)

// NextEditOutcomeEventSchema_0_2_0_NoCode 去掉代码相关字段。
var NextEditOutcomeEventSchema_0_2_0_NoCode = NextEditOutcomeEventSchema_0_2_0.Omit(
	"fileUri",
	"workspaceDirUri",
	"prompt",
	"userEdits",
	"userExcerpts",
	"originalEditableRange",
	"completion",
)
