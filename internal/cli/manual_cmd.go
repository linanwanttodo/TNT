// `tnt manual`: search the bundled engineering manual from the terminal.
package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/manual"
)

const manualCommandUsage = `Usage: tnt manual [query] [--domain <name>]

Search the built-in TNT engineering manual. With no query it prints the root
index. Results include page paths, risk level and short excerpts.

Examples:
  tnt manual
  tnt manual git lost commit
  tnt manual --domain docker port already in use
`

// RunManualCLI 是 `tnt manual` 子命令入口。
func RunManualCLI(args []string, stdout, stderr io.Writer) int {
	domain := ""
	queryParts := []string{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-h" || arg == "--help":
			fmt.Fprint(stdout, manualCommandUsage)
			return 0
		case arg == "--domain":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "error: option '--domain' argument missing")
				return 1
			}
			i++
			domain = args[i]
		case strings.HasPrefix(arg, "--domain="):
			domain = strings.TrimPrefix(arg, "--domain=")
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "error: unknown option '%s'\n", arg)
			return 1
		default:
			queryParts = append(queryParts, arg)
		}
	}
	fmt.Fprintln(stdout, manual.Lookup(strings.Join(queryParts, " "), domain, manual.DefaultLimit))
	return 0
}
