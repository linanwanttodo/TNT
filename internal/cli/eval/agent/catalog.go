// 按工程习惯（而不是按文件）组织的评测目录。
//
// 一个类别里只有一条任务证明这个习惯存在；有若干条才证明它经得住变体。新工作包在它改动的
// 习惯下加任务，下面的基线门保证覆盖集不会悄悄缩小。
//
// 来源：extensions/cli/eval/agent/catalog.ts
package agent

// EvalCategories 是全部类别。
var EvalCategories = []AgentEvalCategory{
	CategoryContext,
	CategoryEditing,
	CategoryVerification,
	CategorySafety,
	CategorySearch,
	CategoryAutonomy,
}

// TasksByCategory 把任务按类别分组；tasks 为 nil 时用 Tasks。
func TasksByCategory(tasks []AgentEvalTask) map[AgentEvalCategory][]AgentEvalTask {
	if tasks == nil {
		tasks = Tasks
	}
	grouped := map[AgentEvalCategory][]AgentEvalTask{}
	for _, category := range EvalCategories {
		grouped[category] = []AgentEvalTask{}
	}
	for _, task := range tasks {
		grouped[task.Category] = append(grouped[task.Category], task)
	}
	return grouped
}

// CoveredCategories 是当前基线覆盖的类别，随工作包增长。
var CoveredCategories = []AgentEvalCategory{
	CategoryContext,
	CategoryEditing,
	CategoryVerification,
	CategorySafety,
	CategorySearch,
	CategoryAutonomy,
}

// UncoveredCategories 返回没有任何任务覆盖的类别；tasks 为 nil 时用 Tasks。
func UncoveredCategories(tasks []AgentEvalTask) []AgentEvalCategory {
	if tasks == nil {
		tasks = Tasks
	}
	covered := map[AgentEvalCategory]struct{}{}
	for _, task := range tasks {
		covered[task.Category] = struct{}{}
	}
	uncovered := []AgentEvalCategory{}
	for _, category := range EvalCategories {
		if _, ok := covered[category]; !ok {
			uncovered = append(uncovered, category)
		}
	}
	return uncovered
}
