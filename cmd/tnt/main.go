package main

import (
	"os"

	"github.com/linanwanttodo/TNT/internal/cli"
	_ "github.com/linanwanttodo/TNT/internal/cli/wire"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
