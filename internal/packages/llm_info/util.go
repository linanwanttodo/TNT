// Package llm_info 提供内置模型元数据（上下文窗口、输出上限、推荐用途、匹配正则）。
// 用途：把模型元数据列表绑定到某个提供商 id。
// 来源：packages/llm-info/src/util.ts
package llm_info

// Llms 给一组模型元数据补上 provider 字段后返回。
func Llms(provider string, infos []LlmInfo) []LlmInfoWithProvider {
	out := make([]LlmInfoWithProvider, 0, len(infos))
	for _, info := range infos {
		out = append(out, LlmInfoWithProvider{LlmInfo: info, Provider: provider})
	}
	return out
}
