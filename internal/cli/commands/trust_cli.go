// `tnt trust` 子命令：列出/授予/撤销目录信任，并管理项目程序授权账本。
// 用法：tnt trust [list | trust [path] | untrust [path] | programs [path]] [--yes] [--dir PATH] [--json]
package commands

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/output"
	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const trustCLIUsage = `Usage: tnt trust [action] [path] [options]

Actions:
  list                       List trusted directories (default)
  trust [path]               Trust a directory and approve the programs it declares (default path: cwd)
  untrust [path]             Revoke directory trust and its program approvals
  programs [path]            Show approved and pending programs for a directory

Options:
  --dir <path>               Directory to inspect or trust
  -y, --yes                  Approve without prompting
  --revoke                   Same as untrust
  --json                     Emit machine-readable JSON
  -q, --quiet                Print only project paths (list) or program names (programs)
  -h, --help                 Show this help

Examples:
  tnt trust list --json
  tnt trust --yes
  tnt trust programs --json
`

type trustCLIOptions struct {
	action string
	path   string
	yes    bool
	json   bool
	quiet  bool
	help   bool
}

func parseTrustCLIArgs(args []string) (trustCLIOptions, error) {
	opts := trustCLIOptions{}
	positionals := []string{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--json":
			opts.json = true
		case arg == "--yes" || arg == "-y":
			opts.yes = true
		case arg == "--revoke":
			opts.action = "untrust"
		case arg == "--dir":
			if i+1 >= len(args) {
				return opts, cliFormatError("error: option '--dir' argument missing")
			}
			i++
			opts.path = args[i]
		case strings.HasPrefix(arg, "--dir="):
			opts.path = strings.TrimPrefix(arg, "--dir=")
		case arg == "--help" || arg == "-h":
			opts.help = true
		case strings.HasPrefix(arg, "-"):
			return opts, cliFormatError("error: unknown option '%s'", arg)
		default:
			positionals = append(positionals, arg)
		}
	}
	if len(positionals) > 0 {
		switch positionals[0] {
		case "list", "ls":
			opts.action = "list"
			positionals = positionals[1:]
		case "trust":
			if opts.action == "" {
				opts.action = "trust"
			}
			positionals = positionals[1:]
		case "untrust", "revoke":
			opts.action = "untrust"
			positionals = positionals[1:]
		case "programs":
			opts.action = "programs"
			positionals = positionals[1:]
		default:
			if opts.action == "" {
				opts.action = "trust"
			}
		}
	}
	if len(positionals) > 0 && opts.path == "" {
		opts.path = positionals[0]
		positionals = positionals[1:]
	}
	if len(positionals) > 0 {
		return opts, cliFormatError("unexpected argument %q", positionals[0])
	}
	if opts.action == "" {
		opts.action = "list"
	}
	return opts, nil
}

func trustCLIResolvePath(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		raw = wd
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		abs = raw
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", cliFormatError("%s is not a directory", abs)
	}
	return abs, nil
}

func trustCLIRelativeFiles(cwd string, files []string) []string {
	relative := make([]string, 0, len(files))
	for _, file := range files {
		if rel, err := filepath.Rel(cwd, file); err == nil {
			relative = append(relative, rel)
		} else {
			relative = append(relative, file)
		}
	}
	return relative
}

func trustCLIWriteJSON(stdout io.Writer, value any) int {
	payload, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return 1
	}
	_, _ = fmt.Fprintln(stdout, string(payload))
	return 0
}

type trustProjectView struct {
	coreconfig.TrustedProject
	ApprovedPrograms []coreconfig.ProjectProgram `json:"approvedPrograms,omitempty"`
	PendingPrograms  []coreconfig.ProjectProgram `json:"pendingPrograms,omitempty"`
}

func trustCLIList(opts trustCLIOptions, stdout io.Writer) int {
	globalDir := util.GlobalDir("")
	projects := coreconfig.ListTrustedProjects(globalDir)
	if opts.quiet {
		for _, project := range projects {
			_, _ = fmt.Fprintln(stdout, project.Path)
		}
		return 0
	}
	views := make([]trustProjectView, 0, len(projects))
	for _, project := range projects {
		view := trustProjectView{
			TrustedProject:   project,
			ApprovedPrograms: coreconfig.ListApprovedProjectPrograms(project.Path, globalDir),
			PendingPrograms:  coreconfig.PendingProjectPrograms(project.Path, globalDir),
		}
		views = append(views, view)
		if opts.json {
			continue
		}
		_, _ = fmt.Fprintf(stdout, "%s  [%s]\n", project.Path, project.Status)
		for _, file := range project.ConfigFiles {
			_, _ = fmt.Fprintf(stdout, "  config: %s\n", file)
		}
		for _, program := range view.ApprovedPrograms {
			_, _ = fmt.Fprintf(stdout, "  approved %s %s  %s\n", program.Kind, program.Name, program.Detail)
		}
		for _, program := range view.PendingPrograms {
			_, _ = fmt.Fprintf(stdout, "  pending %s %s  %s\n", program.Kind, program.Name, program.Detail)
		}
	}
	if opts.json {
		return trustCLIWriteJSON(stdout, map[string]any{"globalDir": globalDir, "projects": views})
	}
	if len(views) == 0 {
		_, _ = fmt.Fprintln(stdout, "No trusted directories.")
	}
	return 0
}

func trustCLIConfirm(prompt string) bool {
	if !(stdStreamIsTTY(os.Stdin) && stdStreamIsTTY(os.Stdout)) {
		return false
	}
	fmt.Print(prompt + " [y/N] ")
	scanner := bufio.NewScanner(os.Stdin)
	if !scanner.Scan() {
		return false
	}
	answer := strings.ToLower(strings.TrimSpace(scanner.Text()))
	return answer == "y" || answer == "yes"
}

func trustCLITrust(opts trustCLIOptions, stdout, stderr io.Writer) int {
	cwd, err := trustCLIResolvePath(opts.path)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err.Error())
		return 1
	}
	globalDir := util.GlobalDir("")
	configFiles := trustCLIRelativeFiles(cwd, coreconfig.ProjectConfigFiles(cwd))
	programs := coreconfig.ProjectPrograms(cwd)
	if len(configFiles) == 0 && len(programs) == 0 {
		message := fmt.Sprintf("No project config files found in %s; nothing to trust.", cwd)
		if opts.json {
			return trustCLIWriteJSON(stdout, map[string]any{"path": cwd, "trusted": false, "configFiles": []string{}, "programs": []coreconfig.ProjectProgram{}})
		}
		_, _ = fmt.Fprintln(stdout, message)
		return 0
	}
	if !opts.yes {
		if opts.json {
			_, _ = fmt.Fprintln(stderr, "confirmation required: pass --yes to approve non-interactively")
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "Trusting %s lets project settings, hooks and MCP servers run.\n", cwd)
		for _, file := range configFiles {
			_, _ = fmt.Fprintf(stdout, "  config: %s\n", file)
		}
		for _, program := range programs {
			_, _ = fmt.Fprintf(stdout, "  program: [%s] %s  %s\n", program.Kind, program.Name, program.Detail)
		}
		if !trustCLIConfirm("Trust this folder and approve what it declares, as it is now?") {
			if !(stdStreamIsTTY(os.Stdin) && stdStreamIsTTY(os.Stdout)) {
				_, _ = fmt.Fprintln(stdout, "Nothing approved. Run `tnt trust --yes` here to approve.")
			} else {
				_, _ = fmt.Fprintln(stdout, "Nothing approved.")
			}
			return 1
		}
	}
	if err := coreconfig.TrustProjectIn(cwd, globalDir); err != nil {
		_, _ = fmt.Fprintln(stderr, err.Error())
		return 1
	}
	approved, err := coreconfig.ApproveProjectPrograms(cwd, globalDir)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err.Error())
		return 1
	}
	if opts.json {
		return trustCLIWriteJSON(stdout, map[string]any{
			"path": cwd, "trusted": true, "configFiles": configFiles, "programs": approved,
		})
	}
	_, _ = fmt.Fprintf(stdout, "Trusted %s (%d config files, %d programs approved).\n", cwd, len(configFiles), len(approved))
	return 0
}

func trustCLIUntrust(opts trustCLIOptions, stdout, stderr io.Writer) int {
	cwd, err := trustCLIResolvePath(opts.path)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err.Error())
		return 1
	}
	globalDir := util.GlobalDir("")
	removed, err := coreconfig.UntrustProject(cwd, globalDir)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err.Error())
		return 1
	}
	if err := coreconfig.RevokeProjectPrograms(cwd, globalDir); err != nil {
		_, _ = fmt.Fprintln(stderr, err.Error())
		return 1
	}
	if opts.json {
		return trustCLIWriteJSON(stdout, map[string]any{"path": cwd, "untrusted": removed})
	}
	_, _ = fmt.Fprintf(stdout, "Revoked the folder trust and every program approval for %s.\n", cwd)
	return 0
}

func trustCLIPrograms(opts trustCLIOptions, stdout, stderr io.Writer) int {
	cwd, err := trustCLIResolvePath(opts.path)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err.Error())
		return 1
	}
	globalDir := util.GlobalDir("")
	approved := coreconfig.ListApprovedProjectPrograms(cwd, globalDir)
	pending := coreconfig.PendingProjectPrograms(cwd, globalDir)
	if opts.quiet {
		for _, program := range append(append([]coreconfig.ProjectProgram{}, approved...), pending...) {
			_, _ = fmt.Fprintln(stdout, program.Name)
		}
		return 0
	}
	if opts.json {
		return trustCLIWriteJSON(stdout, map[string]any{
			"path": cwd, "approved": approved, "pending": pending,
		})
	}
	_, _ = fmt.Fprintf(stdout, "Programs for %s\n", cwd)
	if len(approved) == 0 && len(pending) == 0 {
		_, _ = fmt.Fprintln(stdout, "  none")
		return 0
	}
	for _, program := range approved {
		_, _ = fmt.Fprintf(stdout, "  approved [%s] %s  %s\n", program.Kind, program.Name, program.Detail)
	}
	for _, program := range pending {
		_, _ = fmt.Fprintf(stdout, "  pending  [%s] %s  %s\n", program.Kind, program.Name, program.Detail)
	}
	return 0
}

// RunTrustCLI 是 `tnt trust` 子命令入口。
func RunTrustCLI(args []string, stdout, stderr io.Writer) int {
	args, outFlags := output.Split(args)
	opts, err := parseTrustCLIArgs(args)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err.Error())
		output.Hintf(stderr, "tnt trust --help  # actions, flags and examples")
		return 2
	}
	if outFlags.Effective() == output.JSON {
		opts.json = true
	}
	if outFlags.Quiet {
		opts.quiet = true
	}
	if opts.help {
		_, _ = fmt.Fprint(stdout, trustCLIUsage)
		return 0
	}
	switch opts.action {
	case "list":
		return trustCLIList(opts, stdout)
	case "trust":
		return trustCLITrust(opts, stdout, stderr)
	case "untrust":
		return trustCLIUntrust(opts, stdout, stderr)
	case "programs":
		return trustCLIPrograms(opts, stdout, stderr)
	case "help":
		_, _ = fmt.Fprint(stdout, trustCLIUsage)
		return 0
	default:
		_, _ = fmt.Fprintf(stderr, "unknown trust action '%s'\n", opts.action)
		_, _ = fmt.Fprint(stderr, trustCLIUsage)
		return 2
	}
}
