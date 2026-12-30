// core/agent 的 systemMessage 测试替身（对应 __mocks__/systemMessage.ts）。
// 仅测试编译期可用：提供可被测试覆写的 constructSystemMessage 与
// loadMarkdownRulesWithMetadata 桩。
//
// 来源：core/agent/__mocks__/systemMessage.ts
package mocks

// ConstructSystemMessage 默认返回固定的系统提示文本，测试可替换实现。
var ConstructSystemMessage = func(args ...any) (string, error) {
	return "You are an agent in TNT. Given the user's prompt, you should use the tools available to you to answer the user's question.", nil
}

// LoadMarkdownRulesWithMetadata 默认返回空规则集。
var LoadMarkdownRulesWithMetadata = func(args ...any) []any {
	return []any{}
}
