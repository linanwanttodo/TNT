// 文件用途：llama 分词器类型声明（对应 TS 的 llamaTokenizer.d.ts）。
// 来源：core/llm/llamaTokenizer.d.ts
package llm

// LlamaTokenizer 是 llama 词表分词器的接口形态（Go 侧以近似实现提供，
// 见 async_encoder.go 的 heuristicEncoder / count_tokens.go 的 wordEncoding）。
type LlamaTokenizer interface {
	Encode(prompt string, addBosToken, addPrecedingSpace, logPerformance bool) []int
	Decode(tokenIDs []int, addBosToken, addPrecedingSpace bool) string
}
