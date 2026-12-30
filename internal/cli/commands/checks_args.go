// `tnt checks` 的位置参数分类：可选 action 后跟可选 PR URL，第一个位置不是三个
// 已实现 action 时就当作 PR URL（默认 action 为 list）。
//
// 来源：extensions/cli/src/commands/checksArgs.ts
package commands

// ChecksAction 是 `tnt checks` 实现的三个动作。
type ChecksAction string

const (
	ChecksActionList   ChecksAction = "list"
	ChecksActionAccept ChecksAction = "accept"
	ChecksActionReject ChecksAction = "reject"
)

// ChecksArguments 是分类后的动作与 PR URL。
type ChecksArguments struct {
	Action ChecksAction
	PrURL  *string
}

// ClassifyChecksArgument 把第一个位置参数归为 action 或 PR URL。
// action 必须属于 list/accept/reject 三者之一——连 list 也算，因为 switch 处理它，
// 但过去没有任何输入能走到这里。其它内容一律视作 PR URL。
func ClassifyChecksArgument(actionOrURL, prURLArg *string) ChecksArguments {
	if actionOrURL != nil {
		switch ChecksAction(*actionOrURL) {
		case ChecksActionList, ChecksActionAccept, ChecksActionReject:
			return ChecksArguments{Action: ChecksAction(*actionOrURL), PrURL: prURLArg}
		}
		if *actionOrURL != "" {
			return ChecksArguments{Action: ChecksActionList, PrURL: actionOrURL}
		}
	}
	return ChecksArguments{Action: ChecksActionList, PrURL: prURLArg}
}
