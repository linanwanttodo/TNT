// 关系查询：RelatedFiles 做无向 BFS 找相关文件，ImpactOf 沿反向边找受影响项。
// 两者都有深度上限与结果上限，避免在大图上拖垮调用方。
package graph

import "sort"

const (
	defaultRelatedDepth = 2
	maxRelatedDepth     = 5
	maxRelatedResults   = 200
)

// RelatedHit 是一条关系查询命中。
type RelatedHit struct {
	ID    string   `json:"id"`
	Kind  NodeKind `json:"kind"`
	Name  string   `json:"name,omitempty"`
	Path  string   `json:"path"`
	Depth int      `json:"depth"`
	Via   string   `json:"via,omitempty"`
}

func clampDepth(depth int) int {
	if depth <= 0 {
		return defaultRelatedDepth
	}
	if depth > maxRelatedDepth {
		return maxRelatedDepth
	}
	return depth
}

// RelatedFiles 从文件/符号出发，沿 imports/tests/cochange 等文件级边做无向 BFS。
// 返回按（深度，路径）排序的相关文件，不包含起点自身；起点若为符号先归到所属文件。
func (g *Graph) RelatedFiles(id string, depth int) []RelatedHit {
	g.ensureIndexes()
	start := g.ResolveNode(id)
	if start == nil {
		return nil
	}
	startFileID := ""
	if start.Kind == KindFile {
		startFileID = start.ID
	} else if start.Kind == KindSymbol {
		for _, edge := range g.InEdges(start.ID) {
			if edge.Kind == EdgeDefines {
				startFileID = edge.Source
				break
			}
		}
	}
	if startFileID == "" {
		return nil
	}
	limit := clampDepth(depth)
	type queueItem struct {
		id    string
		depth int
	}
	visited := map[string]bool{startFileID: true}
	queue := []queueItem{{id: startFileID, depth: 0}}
	hits := []RelatedHit{}
	for len(queue) > 0 && len(hits) < maxRelatedResults {
		item := queue[0]
		queue = queue[1:]
		if item.depth >= limit {
			continue
		}
		for _, edge := range g.OutEdges(item.id) {
			neighbor := g.Node(edge.Target)
			if neighbor == nil || neighbor.Kind != KindFile || visited[neighbor.ID] || !isRelatedFileEdge(edge.Kind) {
				continue
			}
			visited[neighbor.ID] = true
			k := item.depth + 1
			hits = append(hits, RelatedHit{
				ID: neighbor.ID, Kind: neighbor.Kind, Name: neighbor.Name,
				Path: neighbor.Path, Depth: k, Via: string(edge.Kind),
			})
			queue = append(queue, queueItem{id: neighbor.ID, depth: k})
		}
		for _, edge := range g.InEdges(item.id) {
			neighbor := g.Node(edge.Source)
			if neighbor == nil || neighbor.Kind != KindFile || visited[neighbor.ID] || !isRelatedFileEdge(edge.Kind) {
				continue
			}
			visited[neighbor.ID] = true
			k := item.depth + 1
			hits = append(hits, RelatedHit{
				ID: neighbor.ID, Kind: neighbor.Kind, Name: neighbor.Name,
				Path: neighbor.Path, Depth: k, Via: string(edge.Kind),
			})
			queue = append(queue, queueItem{id: neighbor.ID, depth: k})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Depth != hits[j].Depth {
			return hits[i].Depth < hits[j].Depth
		}
		return hits[i].Path < hits[j].Path
	})
	return hits
}

// isRelatedFileEdge 是 RelatedFiles 会跟随的弱关系边；contains/defines 只是结构边。
func isRelatedFileEdge(kind EdgeKind) bool {
	switch kind {
	case EdgeImports, EdgeTests, EdgeCoChange, EdgeReferences:
		return true
	}
	return false
}

// ImpactOf 从符号或文件出发沿反向边 BFS：谁定义/引用/导入/测试/共改了它。
// 返回按（深度，路径，行号）排序的受影响节点。
func (g *Graph) ImpactOf(id string, depth int) []RelatedHit {
	g.ensureIndexes()
	start := g.ResolveNode(id)
	if start == nil {
		return nil
	}
	limit := clampDepth(depth)
	type queueItem struct {
		id    string
		depth int
	}
	visited := map[string]bool{start.ID: true}
	queue := []queueItem{{id: start.ID, depth: 0}}
	hits := []RelatedHit{}
	for len(queue) > 0 && len(hits) < maxRelatedResults {
		item := queue[0]
		queue = queue[1:]
		if item.depth >= limit {
			continue
		}
		for _, edge := range g.InEdges(item.id) {
			if edge.Kind == EdgeContains {
				continue
			}
			neighbor := g.Node(edge.Source)
			if neighbor == nil || neighbor.Kind == KindDir || visited[neighbor.ID] {
				continue
			}
			visited[neighbor.ID] = true
			k := item.depth + 1
			hits = append(hits, RelatedHit{
				ID: neighbor.ID, Kind: neighbor.Kind, Name: neighbor.Name,
				Path: neighbor.Path, Depth: k, Via: string(edge.Kind),
			})
			queue = append(queue, queueItem{id: neighbor.ID, depth: k})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Depth != hits[j].Depth {
			return hits[i].Depth < hits[j].Depth
		}
		if hits[i].Path != hits[j].Path {
			return hits[i].Path < hits[j].Path
		}
		return hits[i].ID < hits[j].ID
	})
	return hits
}
