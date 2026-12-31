// graph 子命令：构建代码关系图并输出 JSON / 自包含 HTML / Mermaid。
// 用法：tnt graph [路径] [--json] [--html [输出路径]] [--mermaid] [--store 路径] [--no-incremental] [--no-cochange]
package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/graph"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// GraphCLIOptions 是 graph 子命令解析后的参数。
type GraphCLIOptions struct {
	Root        string
	HTMLPath    string
	StorePath   string
	MaxFiles    int
	JSON        bool
	Mermaid     bool
	HTML        bool
	Incremental bool
	CoChange    bool
}

func defaultGraphStorePath() string {
	return filepath.Join(filepath.Dir(util.GetIndexSqlitePath()), "code-graph.sqlite")
}

// ParseGraphArgs 解析 tnt graph 的 argv。
func ParseGraphArgs(args []string) (GraphCLIOptions, error) {
	opts := GraphCLIOptions{
		Root:        ".",
		StorePath:   defaultGraphStorePath(),
		Incremental: true,
		CoChange:    true,
	}
	positional := []string{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--json":
			opts.JSON = true
		case arg == "--mermaid":
			opts.Mermaid = true
		case arg == "--html":
			opts.HTML = true
			// 可选输出路径：下一个 token 不是 flag 时视为输出文件。
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				opts.HTMLPath = args[i]
			}
		case strings.HasPrefix(arg, "--html="):
			opts.HTML = true
			opts.HTMLPath = strings.TrimPrefix(arg, "--html=")
		case arg == "--store" && i+1 < len(args):
			i++
			opts.StorePath = args[i]
		case strings.HasPrefix(arg, "--store="):
			opts.StorePath = strings.TrimPrefix(arg, "--store=")
		case arg == "--no-incremental":
			opts.Incremental = false
		case arg == "--no-cochange":
			opts.CoChange = false
		case arg == "--max-files" && i+1 < len(args):
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n <= 0 {
				return opts, fmt.Errorf("%s", i18n.T("graph.invalidMaxFiles", map[string]any{"value": args[i]}))
			}
			opts.MaxFiles = n
		case strings.HasPrefix(arg, "--max-files="):
			value := strings.TrimPrefix(arg, "--max-files=")
			n, err := strconv.Atoi(value)
			if err != nil || n <= 0 {
				return opts, fmt.Errorf("%s", i18n.T("graph.invalidMaxFiles", map[string]any{"value": value}))
			}
			opts.MaxFiles = n
		case arg == "--help" || arg == "-h":
			return opts, nil
		case strings.HasPrefix(arg, "-"):
			return opts, fmt.Errorf("%s", i18n.T("graph.unknownOption", map[string]any{"arg": arg}))
		default:
			positional = append(positional, arg)
		}
	}
	if len(positional) > 0 {
		opts.Root = positional[0]
	}
	return opts, nil
}

// RunGraphCLI 是 graph 子命令入口。
func RunGraphCLI(args []string, stdout, stderr io.Writer) int {
	opts, err := ParseGraphArgs(args)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err.Error())
		return 1
	}
	for _, arg := range args {
		if arg == "--help" || arg == "-h" {
			_, _ = fmt.Fprint(stdout, graphUsageText)
			return 0
		}
	}
	root, err := filepath.Abs(opts.Root)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err.Error())
		return 1
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		_, _ = fmt.Fprintf(stderr, "graph root is not a directory: %s\n", root)
		return 1
	}
	built, err := graph.Build(context.Background(), root, graph.Options{
		StorePath:   opts.StorePath,
		Incremental: opts.Incremental,
		CoChange:    opts.CoChange,
		MaxFiles:    opts.MaxFiles,
	})
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err.Error())
		return 1
	}

	switch {
	case opts.JSON:
		payload, err := json.MarshalIndent(built, "", "  ")
		if err != nil {
			_, _ = fmt.Fprintln(stderr, err.Error())
			return 1
		}
		_, _ = fmt.Fprintln(stdout, string(payload))
	case opts.Mermaid:
		_, _ = fmt.Fprint(stdout, graph.RenderMermaid(built))
	case opts.HTML:
		html := graph.RenderHTML(built)
		target := opts.HTMLPath
		if target == "" {
			target = "code-graph.html"
		}
		if target == "-" {
			_, _ = fmt.Fprint(stdout, html)
			return 0
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(root, target)
		}
		if err := os.WriteFile(target, []byte(html), 0o644); err != nil {
			_, _ = fmt.Fprintln(stderr, err.Error())
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "wrote %s (%d nodes, %d edges)\n", target, len(built.Nodes), len(built.Edges))
	default:
		nodes, edges := built.Counts()
		_, _ = fmt.Fprintf(stdout, "code graph for %s\n", built.Root)
		_, _ = fmt.Fprintf(stdout, "nodes: total=%d dir=%d file=%d symbol=%d\n",
			len(built.Nodes), nodes[graph.KindDir], nodes[graph.KindFile], nodes[graph.KindSymbol])
		_, _ = fmt.Fprintf(stdout, "edges: total=%d contains=%d imports=%d defines=%d tests=%d cochange=%d\n",
			len(built.Edges), edges[graph.EdgeContains], edges[graph.EdgeImports], edges[graph.EdgeDefines], edges[graph.EdgeTests], edges[graph.EdgeCoChange])
		_, _ = fmt.Fprintln(stdout, "use --json, --html [path] or --mermaid for output")
	}
	return 0
}

const graphUsageText = `Usage: tnt graph [path] [options]

Build a code relationship graph (dirs, files, symbols; contains/imports/defines/tests/cochange edges).

Options:
  --json                 Output {nodes, edges} as JSON
  --html [path]          Write a self-contained interactive HTML graph (default code-graph.html, '-' for stdout)
  --mermaid              Output a Mermaid flowchart
  --store <path>         SQLite store path (default under the TNT index folder)
  --no-incremental       Ignore cached graph and rebuild everything
  --no-cochange          Skip git co-change sampling
  --max-files <n>        Cap scanned source files
`
