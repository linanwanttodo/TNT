// editInteraction 事件 0.2.0 版本的 all/noCode schema。
//
// 来源：packages/config-yaml/src/schemas/data/editInteraction/v0.2.0.ts
package editinteraction

// EditInteractionEventSchema_0_2_0 对应 TS 的 editInteractionEventSchema_0_2_0。
var EditInteractionEventSchema_0_2_0 = EditInteractionEventAllSchema.Pick(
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
	"filepath",
)

// EditInteractionEventSchema_0_2_0_NoCode 去掉代码相关字段。
var EditInteractionEventSchema_0_2_0_NoCode = EditInteractionEventSchema_0_2_0.Omit(
	"prompt",
	"completion",
)
