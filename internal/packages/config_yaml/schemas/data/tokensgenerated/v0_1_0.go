// tokensGenerated 事件 0.1.0 版本的 all/noCode schema（两者相同）。
//
// 来源：packages/config-yaml/src/schemas/data/tokensGenerated/v0.1.0.ts
package tokensgenerated

// TokensGeneratedEventSchema_0_1_0 对应 TS 的 tokensGeneratedEventSchema_0_1_0。
var TokensGeneratedEventSchema_0_1_0 = TokensGeneratedEventAllSchema.Pick(
	"model",
	"provider",
	"promptTokens",
	"generatedTokens",
)

// TokensGeneratedEventSchema_0_1_0_NoCode 与 0_1_0 指向同一 schema。
var TokensGeneratedEventSchema_0_1_0_NoCode = TokensGeneratedEventSchema_0_1_0
