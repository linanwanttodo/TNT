// toolUsage 事件 0.2.0 版本的 all/noCode schema。
//
// 来源：packages/config-yaml/src/schemas/data/toolUsage/v0.2.0.ts
package toolusage

// ToolUsageEventSchema_0_2_0 对应 TS 的 toolUsageEventSchema_0_2_0。
var ToolUsageEventSchema_0_2_0 = ToolUsageEventAllSchema.Pick(
	// base
	"timestamp",
	"userId",
	"userAgent",
	"selectedProfileId",
	"eventName",
	"schema",

	// tool-usage-specific
	"toolCallId",
	"functionName",
	"functionParams",
	"toolCallArgs",
	"accepted",
	"succeeded",
	"output",
)

// ToolUsageEventSchema_0_2_0_NoCode 去掉参数/输出等代码相关字段。
var ToolUsageEventSchema_0_2_0_NoCode = ToolUsageEventSchema_0_2_0.Omit(
	"functionParams",
	"toolCallArgs",
	"output",
)
