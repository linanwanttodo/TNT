// fleet 依赖图：校验 depends_on 边（未知 id、重复 id、自依赖、环），计算就绪顺序、
// 传递依赖与并发写路径冲突，并收集上游结果传给下游任务。
package subagent

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// FleetTask 是 fleet 调用里的一个任务及其依赖声明。
type FleetTask struct {
	ID         string
	DependsOn  []string
	WritePaths []string
}

// FleetPlan 是校验通过的依赖图。依赖只存在于图上，不写进任务规格。
type FleetPlan struct {
	IDs        []string
	Deps       [][]int
	Dependents [][]int
	// Reachable[i] 是传递依赖 i 的全部下游下标。
	Reachable []map[int]bool
	// Rank[i] 是 i 下游最长依赖链长度，用于优先调度阻塞最多工作的任务。
	Rank []int
}

// NewFleetPlan 在任务开始前校验整个依赖图：任何非法边都让整次调用失败。
func NewFleetPlan(tasks []FleetTask) (FleetPlan, error) {
	n := len(tasks)
	plan := FleetPlan{
		IDs:        make([]string, n),
		Deps:       make([][]int, n),
		Dependents: make([][]int, n),
		Reachable:  make([]map[int]bool, n),
		Rank:       make([]int, n),
	}
	index := make(map[string]int, n)
	for i, task := range tasks {
		id := strings.TrimSpace(task.ID)
		if id == "" {
			id = strconv.Itoa(i + 1)
		}
		if prior, dup := index[id]; dup {
			return FleetPlan{}, fmt.Errorf("task %d: id %q is already used by task %d", i+1, id, prior+1)
		}
		index[id] = i
		plan.IDs[i] = id
	}
	for i, task := range tasks {
		seen := make(map[int]bool, len(task.DependsOn)+1)
		for _, raw := range task.DependsOn {
			dep := strings.TrimSpace(raw)
			target, ok := index[dep]
			if !ok {
				return FleetPlan{}, fmt.Errorf("task %d (%q): depends_on %q matches no task id", i+1, plan.IDs[i], dep)
			}
			if target == i {
				return FleetPlan{}, fmt.Errorf("task %d (%q): depends_on itself", i+1, plan.IDs[i])
			}
			if seen[target] {
				continue
			}
			seen[target] = true
			plan.Deps[i] = append(plan.Deps[i], target)
			plan.Dependents[target] = append(plan.Dependents[target], i)
		}
	}
	if err := plan.rejectCycles(); err != nil {
		return FleetPlan{}, err
	}
	plan.computeReachability()
	plan.computeRanks()
	return plan, nil
}

// rejectCycles 用 Kahn 算法删边，仍留下未访问节点即为环。
func (p FleetPlan) rejectCycles() error {
	pending := p.pendingCounts()
	queue := readyTasks(pending)
	visited := 0
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		visited++
		for _, next := range p.Dependents[current] {
			pending[next]--
			if pending[next] == 0 {
				queue = append(queue, next)
			}
		}
	}
	if visited == len(p.IDs) {
		return nil
	}
	var stuck []string
	for i, count := range pending {
		if count > 0 {
			stuck = append(stuck, p.IDs[i])
		}
	}
	return fmt.Errorf("depends_on forms a cycle through: %s", strings.Join(stuck, ", "))
}

func (p FleetPlan) pendingCounts() []int {
	out := make([]int, len(p.IDs))
	for i := range p.IDs {
		out[i] = len(p.Deps[i])
	}
	return out
}

func readyTasks(pending []int) []int {
	var out []int
	for i, count := range pending {
		if count == 0 {
			out = append(out, i)
		}
	}
	return out
}

// TopologicalOrder 返回稳定（按声明顺序）的拓扑序任务 id 列表。
func (p FleetPlan) TopologicalOrder() []string {
	pending := p.pendingCounts()
	queue := readyTasks(pending)
	out := make([]string, 0, len(p.IDs))
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		out = append(out, p.IDs[current])
		for _, next := range p.Dependents[current] {
			pending[next]--
			if pending[next] == 0 {
				queue = append(queue, next)
			}
		}
	}
	return out
}

func (p *FleetPlan) computeReachability() {
	for i := range p.IDs {
		seen := map[int]bool{}
		var walk func(int)
		walk = func(from int) {
			for _, next := range p.Dependents[from] {
				if seen[next] {
					continue
				}
				seen[next] = true
				walk(next)
			}
		}
		walk(i)
		p.Reachable[i] = seen
	}
}

func (p *FleetPlan) computeRanks() {
	done := make([]bool, len(p.IDs))
	var of func(int) int
	of = func(i int) int {
		if done[i] {
			return p.Rank[i]
		}
		done[i] = true
		for _, next := range p.Dependents[i] {
			if candidate := of(next) + 1; candidate > p.Rank[i] {
				p.Rank[i] = candidate
			}
		}
		return p.Rank[i]
	}
	for i := range p.IDs {
		of(i)
	}
}

// IndexOf 按调用方可见 id 找下标；不存在返回 -1。
func (p FleetPlan) IndexOf(id string) int {
	return slices.Index(p.IDs, strings.TrimSpace(id))
}

// Ordered 判断两个任务是否存在任一方向的先后依赖。
func (p FleetPlan) Ordered(a, b int) bool {
	if a < 0 || b < 0 || a >= len(p.Reachable) || b >= len(p.Reachable) {
		return false
	}
	return p.Reachable[a][b] || p.Reachable[b][a]
}

// ValidateConcurrentWriteClaims 只对真正可能同时运行的任务拒绝重叠声明：
// 由依赖串行化的任务可以共享路径。
func (p FleetPlan) ValidateConcurrentWriteClaims(claims []WritePathSet) error {
	for i := range claims {
		if claims[i].Empty() {
			continue
		}
		for j := i + 1; j < len(claims); j++ {
			if claims[j].Empty() || p.Ordered(i, j) {
				continue
			}
			if claims[i].Overlaps(claims[j]) {
				return fmt.Errorf("task %s and task %s can run at the same time and their write claims conflict; add a depends_on between them or give them disjoint write_paths",
					p.IDs[i], p.IDs[j])
			}
		}
	}
	return nil
}

// UpstreamResult 是传给下游任务的一个上游答案。
type UpstreamResult struct {
	ID     string
	Answer string
}

// UpstreamFor 按声明顺序收集 idx 的直接依赖答案；未结算的依赖跳过。
func (p FleetPlan) UpstreamFor(idx int, answers map[string]string) []UpstreamResult {
	if idx < 0 || idx >= len(p.Deps) || len(p.Deps[idx]) == 0 {
		return nil
	}
	out := make([]UpstreamResult, 0, len(p.Deps[idx]))
	for _, dep := range p.Deps[idx] {
		id := p.IDs[dep]
		answer, ok := answers[id]
		if !ok {
			continue
		}
		out = append(out, UpstreamResult{ID: id, Answer: answer})
	}
	return out
}

// FormatUpstreamResults 把上游答案渲染成带字节预算的文本块，超预算时截断并标注。
func FormatUpstreamResults(results []UpstreamResult, budget int) string {
	if len(results) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("<upstream-results>\n")
	remaining := budget
	for _, result := range results {
		header := fmt.Sprintf("<task id=%q>\n", result.ID)
		footer := "\n</task>\n"
		if budget > 0 && remaining < len(header)+len(footer) {
			b.WriteString("... upstream budget exhausted ...\n")
			break
		}
		answer := result.Answer
		if budget > 0 {
			allow := remaining - len(header) - len(footer)
			if len(answer) > allow {
				answer = truncateUTF8Bytes(answer, allow) + "\n... truncated ..."
			}
		}
		b.WriteString(header)
		b.WriteString(answer)
		b.WriteString(footer)
		if budget > 0 {
			remaining -= len(header) + len(footer) + len(answer)
		}
	}
	b.WriteString("</upstream-results>")
	return b.String()
}

func truncateUTF8Bytes(text string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if len(text) <= limit {
		return text
	}
	end := limit
	for end > 0 && !isUTF8RuneStart(text[end]) {
		end--
	}
	return text[:end]
}

func isUTF8RuneStart(b byte) bool {
	return b&0xC0 != 0x80
}
