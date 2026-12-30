// editOutcome 事件 0.2.0 版本的 all/noCode schema。
//
// 来源：packages/config-yaml/src/schemas/data/editOutcome/v0.2.0.ts
package editoutcome

// EditOutcomeEventSchema_0_2_0 对应 TS 的 editOutcomeEventSchema_0_2_0。
var EditOutcomeEventSchema_0_2_0 = EditOutcomeEventAllSchema.Pick(
	// base
	"timestamp",
	"userId",
	"userAgent",
	"selectedProfileId",
	"eventName",
	"schema",

	// other
	"prompt",
	"completion",
	"modelName",
	"modelTitle",
	"modelProvider",
	"accepted",
	"previousCode",
	"newCode",
	"previousCodeLines",
	"newCodeLines",
	"lineChange",
	"filepath",
)

// EditOutcomeEventSchema_0_2_0_NoCode 去掉代码相关字段。
var EditOutcomeEventSchema_0_2_0_NoCode = EditOutcomeEventSchema_0_2_0.Omit(
	"prompt",
	"completion",
	"previousCode",
	"newCode",
)
