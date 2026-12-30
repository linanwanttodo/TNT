package cli

import (
	"fmt"
	"io"

	"github.com/linanwanttodo/tnt/internal/version"
)

const usage = `tnt - coding agent CLI

Usage:
  tnt [flags]
  tnt <command> [args]

Flags:
  -h, --help      Show this help
  -v, --version   Print the version

The Go rewrite is in progress: only the CLI shell exists so far.
Interactive and headless modes arrive in the batches listed in MIGRATION.md.
`

// Run executes the CLI and returns the process exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stdout, usage)
		return 0
	}
	switch args[0] {
	case "-h", "--help", "help":
		fmt.Fprint(stdout, usage)
		return 0
	case "-v", "--version", "version":
		fmt.Fprintf(stdout, "tnt %s\n", version.Version)
		return 0
	default:
		fmt.Fprintf(stderr, "tnt: unknown command %q\n\n", args[0])
		fmt.Fprint(stderr, usage)
		return 1
	}
}
