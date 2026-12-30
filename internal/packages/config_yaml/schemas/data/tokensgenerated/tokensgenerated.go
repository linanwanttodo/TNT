// tokensGenerated 事件的全部版本字段 schema。
//
// 来源：packages/config-yaml/src/schemas/data/tokensGenerated/index.ts
package tokensgenerated

import "github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data"

// TokensGeneratedEventAllSchema 对应 TS 的 tokensGeneratedEventAllSchema。
var TokensGeneratedEventAllSchema = data.BaseDevDataAllSchema.Extend(data.Schema{
	"model":           data.Str(),
	"provider":        data.Str(),
	"promptTokens":    data.Num(),
	"generatedTokens": data.Num(),
})
