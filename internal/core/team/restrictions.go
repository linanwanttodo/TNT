// 委派代理相对开启它的会话可以收窄到什么程度。
//
// 验证者需要跑构建和测试，因此对它唯一有意义限制是“不写文件”——
// 连 Bash 一起去掉会让它只能读代码、给出猜测，这正是该角色要避免的失败模式。
//
// 该类型独立成模块，是为了让团队名册可以声明同样的取值而不必导入 subagent
// runtime（后者又会反向导入名册）：两组依赖保持单向。
//
// 来源：core/team/restrictions.ts
package team

// SubagentRestriction 是委派代理的工具收窄档位。
type SubagentRestriction string

const (
	// RestrictionReadonly 只读：去掉写工具与 Bash。
	RestrictionReadonly SubagentRestriction = "readonly"
	// RestrictionNoWrites 不写文件：只去掉写工具。
	RestrictionNoWrites SubagentRestriction = "no-writes"
)
