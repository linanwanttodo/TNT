// chatFeedback 事件 0.1.0 版本的 all/noCode schema。
//
// 来源：packages/config-yaml/src/schemas/data/chatFeedback/v0.1.0.ts
package chatfeedback

// ChatFeedbackEventSchema_0_1_0 对应 TS 的 chatFeedbackEventSchema_0_1_0。
var ChatFeedbackEventSchema_0_1_0 = ChatFeedbackEventAllSchema.Pick(
	"modelName",
	"completionOptions",
	"prompt",
	"completion",
	"feedback",
	"sessionId",
)

// ChatFeedbackEventSchema_0_1_0_NoCode 去掉代码相关字段。
var ChatFeedbackEventSchema_0_1_0_NoCode = ChatFeedbackEventSchema_0_1_0.Omit(
	"prompt",
	"completion",
)
