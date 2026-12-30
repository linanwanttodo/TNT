// precedenceResolver 的测试替身：与 TS 的 vi.fn mock 对齐，默认返回空策略表。
//
// 来源：extensions/cli/src/permissions/__mocks__/precedenceResolver.ts
package mocks

// ResolvePermissionPrecedence 默认没有解析出任何策略。
func ResolvePermissionPrecedence(_ any) []any { return []any{} }
