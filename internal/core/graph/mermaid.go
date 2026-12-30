// Mermaid 输出：给 markdown / PR 描述用。文件少时带符号节点，大了只保留文件级关系并注明截断。
package graph

import (
	"fmt"
	"sort"
	"strings"
)

const (
	mermaidMaxFiles      = 200
	mermaidMaxTotalNodes = 250
	mermaidIncludeSymMax = 40 // 文件数不超过它时才画符号节点，避免图太乱
)

// RenderMermaid 返回 mermaid flowchart 文本。
func RenderMermaid(g *Graph) string {
	files := []*Node{}
	for _, node := range g.Nodes {
		if node.Kind == KindFile {
			files = append(files, node)
		}
	}
	sort.Slice(files, func(i, j int) bool {
		di, dj := g.Degree(files[i].ID), g.Degree(files[j].ID)
		if di != dj {
			return di > dj
		}
		return files[i].Path < files[j].Path
	})
	truncated := false
	if len(files) > mermaidMaxFiles {
		files = files[:mermaidMaxFiles]
		truncated = true
	}
	includeSymbols := len(files) <= mermaidIncludeSymMax && len(files) > 0

	selected := map[string]bool{}
	nodes := []*Node{}
	for _, file := range files {
		selected[file.ID] = true
		nodes = append(nodes, file)
	}
	if includeSymbols {
		for _, node := range g.Nodes {
			if node.Kind != KindSymbol || !selected[node.Path] {
				continue
			}
			if len(nodes) >= mermaidMaxTotalNodes {
				truncated = true
				break
			}
			selected[node.ID] = true
			nodes = append(nodes, node)
		}
	}

	// 稳定顺序：按路径、行号排序，让输出可读可 diff。
	sort.SliceStable(nodes, func(i, j int) bool {
		if nodes[i].Path != nodes[j].Path {
			return nodes[i].Path < nodes[j].Path
		}
		if nodes[i].Kind != nodes[j].Kind {
			return nodes[i].Kind == KindFile
		}
		return nodes[i].StartLine < nodes[j].StartLine
	})
	ids := make(map[string]string, len(nodes))
	for i, node := range nodes {
		ids[node.ID] = fmt.Sprintf("n%d", i)
	}

	var b strings.Builder
	filesSelected := 0
	for _, node := range nodes {
		if node.Kind == KindFile {
			filesSelected++
		}
	}
	b.WriteString("flowchart LR\n")
	fmt.Fprintf(&b, "  %%%% code graph: %d files, %d nodes shown, %d edges total\n", filesSelected, len(nodes), len(g.Edges))
	if truncated {
		fmt.Fprintf(&b, "  %%%% truncated: showing highest-degree %d files (limit %d)\n", filesSelected, mermaidMaxFiles)
	}

	// 按目录分组画 subgraph，根目录文件直接平铺。
	type group struct {
		dir   string
		nodes []*Node
	}
	groups := []group{}
	groupIndex := map[string]int{}
	for _, node := range nodes {
		dir := ""
		if node.Kind == KindFile {
			if idx := strings.LastIndex(node.Path, "/"); idx >= 0 {
				dir = node.Path[:idx]
			}
		}
		if node.Kind == KindSymbol {
			// 符号跟随所属文件所在目录，但为了不重复嵌套，放到目录组的尾部。
			if idx := strings.LastIndex(node.Path, "/"); idx >= 0 {
				dir = node.Path[:idx]
			}
		}
		gi, ok := groupIndex[dir]
		if !ok {
			gi = len(groups)
			groupIndex[dir] = gi
			groups = append(groups, group{dir: dir})
		}
		groups[gi].nodes = append(groups[gi].nodes, node)
	}
	for gi, grp := range groups {
		indent := "  "
		if grp.dir != "" && grp.dir != "." {
			fmt.Fprintf(&b, "  subgraph sg%d[\"%s\"]\n", gi, escapeMermaidLabel(grp.dir))
			indent = "    "
		}
		for _, node := range grp.nodes {
			label := mermaidNodeLabel(node)
			id := ids[node.ID]
			switch node.Kind {
			case KindFile:
				fmt.Fprintf(&b, "%s%s[\"%s\"]\n", indent, id, label)
			case KindSymbol:
				if node.SymbolKind == "func" || node.SymbolKind == "method" {
					fmt.Fprintf(&b, "%s%s((\"%s\"))\n", indent, id, label)
				} else {
					fmt.Fprintf(&b, "%s%s{{\"%s\"}}\n", indent, id, label)
				}
			default:
				fmt.Fprintf(&b, "%s%s[\"%s\"]\n", indent, id, label)
			}
		}
		if indent == "    " {
			b.WriteString("  end\n")
		}
	}

	for _, edge := range g.Edges {
		src, okSrc := ids[edge.Source]
		dst, okDst := ids[edge.Target]
		if !okSrc || !okDst {
			continue
		}
		arrow := "-->"
		if edge.Kind == EdgeTests {
			arrow = "-.->"
		}
		if edge.Kind == EdgeCoChange {
			arrow = "~~~"
		}
		if edge.Kind == EdgeContains || edge.Kind == EdgeDefines && !includeSymbols {
			continue
		}
		fmt.Fprintf(&b, "  %s %s|%s| %s\n", src, arrow, edge.Kind, dst)
	}
	b.WriteString("  classDef file fill:#1f6feb,color:#fff,stroke:#58a6ff\n")
	b.WriteString("  classDef symbol fill:#238636,color:#fff,stroke:#3fb950\n")
	return b.String()
}

func mermaidNodeLabel(node *Node) string {
	if node.Kind == KindSymbol {
		label := escapeMermaidLabel(node.Name)
		if node.StartLine > 0 {
			label += fmt.Sprintf(" :%d", node.StartLine)
		}
		return label
	}
	if node.Path != "" {
		label := node.Path
		if node.Kind == KindFile {
			if idx := strings.LastIndex(label, "/"); idx >= 0 {
				label = label[idx+1:]
			}
		}
		return escapeMermaidLabel(label)
	}
	return escapeMermaidLabel(node.Name)
}

func escapeMermaidLabel(text string) string {
	text = strings.ReplaceAll(text, `"`, `'`)
	text = strings.ReplaceAll(text, "\n", " ")
	// mermaid 里 [ ] { } | 会干扰语法，统一替换为全角避免解析错误。
	replacer := strings.NewReplacer("[", "(", "]", ")", "{", "(", "}", ")", "|", "/", "<", "(", ">", ")")
	return replacer.Replace(text)
}
