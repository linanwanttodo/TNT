// 稳定拒绝码：无头机读契约按 code 分类权限拒绝，不依赖措辞。
// 取值按拒绝分类固定：规则、只读、用户拒绝、无人应答等各自一个稳定码。
package permissions

const (
	// RefusalDenyRule 命中排除规则、hook 拒绝或策略判定。
	RefusalDenyRule = "permission.deny_rule"
	// RefusalReadOnly 只读模式拒绝了会修改项目的调用。
	RefusalReadOnly = "permission.read_only"
	// RefusalDeclined 交互式用户回答了拒绝。
	RefusalDeclined = "permission.declined"
	// RefusalUnattended 需要批准而无人可答（headless/自动分类器 fail closed）。
	RefusalUnattended = "permission.unattended"
)
