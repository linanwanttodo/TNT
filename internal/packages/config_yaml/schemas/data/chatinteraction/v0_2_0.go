// chatInteraction 事件 0.2.0 版本的 all/noCode schema。
//
// 来源：packages/config-yaml/src/schemas/data/chatInteraction/v0.2.0.ts
package chatinteraction

// ChatInteractionEventSchema_0_2_0 对应 TS 的 chatInteractionEventSchema_0_2_0。
var ChatInteractionEventSchema_0_2_0 = ChatInteractionEventAllSchema.Pick(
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
	"sessionId",
	"tools",
	"rules",
)

// ChatInteractionEventSchema_0_2_0_NoCode 去掉代码相关字段。
var ChatInteractionEventSchema_0_2_0_NoCode = ChatInteractionEventSchema_0_2_0.Omit(
	"prompt",
	"completion",
)
