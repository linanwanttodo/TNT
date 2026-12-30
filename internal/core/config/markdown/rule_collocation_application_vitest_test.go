// 规则就近应用测试。
//
// 来源：core/config/markdown/ruleCollocationApplication.vitest.ts
//
// 被测函数 getApplicableRules 位于 core/llm/rules/getSystemMessageWithRules.ts，
// 属于后续批次（尚未落盘）。为避免引用不存在的包导致本包无法编译，
// 这里保留测试文件并显式跳过；待该模块落盘后按 TS 用例逐条补齐断言。
package markdown

import "testing"

func TestRuleCollocationApplicationPendingDependency(t *testing.T) {
	t.Skip("依赖 core/llm/rules/getSystemMessageWithRules.ts 的 getApplicableRules，尚未落盘")
}
