// 代码关系图模型：节点是目录/文件/符号，边是 contains/imports/defines/tests/cochange。
// 设计目标是最小可用：复用 indexing 的 import 解析与 util 的符号提取，不引入新框架。
package graph

// NodeKind 是图节点类型。
type NodeKind string

const (
	KindDir    NodeKind = "dir"
	KindFile   NodeKind = "file"
	KindSymbol NodeKind = "symbol"
)

// EdgeKind 是图边类型。
type EdgeKind string

const (
	EdgeContains   EdgeKind = "contains"   // 目录→文件/目录
	EdgeImports    EdgeKind = "imports"    // 文件→文件
	EdgeDefines    EdgeKind = "defines"    // 文件→符号
	EdgeTests      EdgeKind = "tests"      // 测试文件→被测文件
	EdgeCoChange   EdgeKind = "cochange"   // 常一起改的文件（弱边）
	EdgeReferences EdgeKind = "references" // 符号→符号，当前仅预留
)

// Node 是图里的一个代码实体。
type Node struct {
	ID         string   `json:"id"`
	Kind       NodeKind `json:"kind"`
	Name       string   `json:"name"`
	Path       string   `json:"path"`
	StartLine  int      `json:"startLine,omitempty"`
	EndLine    int      `json:"endLine,omitempty"`
	Language   string   `json:"language,omitempty"`
	Size       int64    `json:"size,omitempty"`
	SymbolKind string   `json:"symbolKind,omitempty"`
}

// Edge 是一条有向关系边。
type Edge struct {
	Source string   `json:"source"`
	Target string   `json:"target"`
	Kind   EdgeKind `json:"kind"`
	Weight float64  `json:"weight,omitempty"`
}

// Graph 是一张构建好的代码关系图。
type Graph struct {
	Root  string  `json:"root,omitempty"`
	Nodes []*Node `json:"nodes"`
	Edges []Edge  `json:"edges"`

	byID   map[string]*Node
	out    map[string][]Edge
	in     map[string][]Edge
	degree map[string]int
}

// NewGraph 创建空图。
func NewGraph(root string) *Graph {
	return &Graph{Root: root, Nodes: []*Node{}, Edges: []Edge{}}
}

// AddNode 追加节点（重复 id 由调用方保证不冲突）；已建索引时同步维护。
func (g *Graph) AddNode(node *Node) {
	g.Nodes = append(g.Nodes, node)
	if g.byID != nil {
		g.byID[node.ID] = node
	}
}

// AddEdge 追加边；已建索引时同步维护邻接表。
func (g *Graph) AddEdge(edge Edge) {
	if edge.Source == edge.Target {
		return
	}
	g.Edges = append(g.Edges, edge)
	if g.byID != nil {
		g.out[edge.Source] = append(g.out[edge.Source], edge)
		g.in[edge.Target] = append(g.in[edge.Target], edge)
		g.degree[edge.Source]++
		g.degree[edge.Target]++
	}
}

// BuildIndexes 重建查询用的邻接索引；任何手工改过 Nodes/Edges 后调用。
func (g *Graph) BuildIndexes() {
	g.byID = make(map[string]*Node, len(g.Nodes))
	g.out = make(map[string][]Edge, len(g.Nodes))
	g.in = make(map[string][]Edge, len(g.Nodes))
	g.degree = make(map[string]int, len(g.Nodes))
	for _, node := range g.Nodes {
		g.byID[node.ID] = node
	}
	for _, edge := range g.Edges {
		g.out[edge.Source] = append(g.out[edge.Source], edge)
		g.in[edge.Target] = append(g.in[edge.Target], edge)
		g.degree[edge.Source]++
		g.degree[edge.Target]++
	}
}

func (g *Graph) ensureIndexes() {
	if g.byID == nil {
		g.BuildIndexes()
	}
}

// Node 按 id 查节点。
func (g *Graph) Node(id string) *Node {
	g.ensureIndexes()
	return g.byID[id]
}

// OutEdges 返回某节点的出边。
func (g *Graph) OutEdges(id string) []Edge {
	g.ensureIndexes()
	return g.out[id]
}

// InEdges 返回某节点的入边。
func (g *Graph) InEdges(id string) []Edge {
	g.ensureIndexes()
	return g.in[id]
}

// Degree 返回节点边数。
func (g *Graph) Degree(id string) int {
	g.ensureIndexes()
	return g.degree[id]
}

// ResolveNode 把文件路径、符号名或节点 id 解析成节点；找不到返回 nil。
func (g *Graph) ResolveNode(id string) *Node {
	if node := g.Node(id); node != nil {
		return node
	}
	g.ensureIndexes()
	// 允许按相对路径查文件节点。
	for _, node := range g.Nodes {
		if node.Kind == KindFile && node.Path == id {
			return node
		}
	}
	// 允许按唯一符号名查符号节点。
	var match *Node
	for _, node := range g.Nodes {
		if node.Kind == KindSymbol && node.Name == id {
			if match != nil {
				return nil
			}
			match = node
		}
	}
	return match
}

// Counts 返回按类型统计的节点/边数量，供 CLI 摘要与测试使用。
func (g *Graph) Counts() (nodes map[NodeKind]int, edges map[EdgeKind]int) {
	nodes = map[NodeKind]int{}
	edges = map[EdgeKind]int{}
	for _, node := range g.Nodes {
		nodes[node.Kind]++
	}
	for _, edge := range g.Edges {
		edges[edge.Kind]++
	}
	return nodes, edges
}
