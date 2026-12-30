// 工具顺序稳定化：排序只依赖工具名（UTF-16 码元比较），保证提示词缓存前缀稳定。
// 来源：core/tools/stableOrder.ts
package tools

import (
	"encoding/json"
	"sort"
)

// SortToolsByName 返回按 name 排序的新切片，不修改入参。
func SortToolsByName(tools []Tool) []Tool {
	sorted := make([]Tool, len(tools))
	copy(sorted, tools)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].Name < sorted[j].Name
	})
	return sorted
}

// toolComparable 是工具可序列化字段的投影；函数字段在 JS 的 JSON.stringify 里本就被省略。
type toolComparable struct {
	Name          string
	DisplayName   string
	Description   string
	Parameters    ToolParametersSchema
	Interruptible ToolInterruptibility
	Readonly      bool
	IsBuiltIn     bool
}

func toolComparableOf(t Tool) toolComparable {
	return toolComparable{
		Name:          t.Name,
		DisplayName:   t.DisplayName,
		Description:   t.Description,
		Parameters:    t.Parameters,
		Interruptible: t.Interruptible,
		Readonly:      t.Readonly,
		IsBuiltIn:     t.IsBuiltIn,
	}
}

// ToolListsEqual 按顺序比较两个工具列表的 JSON 序列化是否一致。
func ToolListsEqual(a, b []Tool) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		aj, errA := json.Marshal(toolComparableOf(a[i]))
		bj, errB := json.Marshal(toolComparableOf(b[i]))
		if errA != nil || errB != nil || string(aj) != string(bj) {
			return false
		}
	}
	return true
}
