// subagent 子命令：查看、读取与取消子 agent 运行。
// 用法：tnt subagent list [--json] [--parent SESSION] [--status STATUS]
//
//	tnt subagent read <ref> [--offset N] [--limit N] [--json]
//	tnt subagent cancel <ref> [--json]
package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/output"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/subagent"
)

type subagentCLIOptions struct {
	action  string
	ref     string
	parent  string
	status  string
	offset  int
	limit   int
	jsonOut bool
	quiet   bool
	help    bool
}

func subagentCLIError(format string, args ...any) error {
	return fmt.Errorf("%s", fmt.Sprintf(format, args...))
}

func parseSubagentCLIArgs(args []string) (subagentCLIOptions, error) {
	opts := subagentCLIOptions{}
	positional := []string{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--json":
			opts.jsonOut = true
		case arg == "--help" || arg == "-h":
			opts.help = true
		case arg == "--parent" && i+1 < len(args):
			i++
			opts.parent = args[i]
		case strings.HasPrefix(arg, "--parent="):
			opts.parent = strings.TrimPrefix(arg, "--parent=")
		case arg == "--status" && i+1 < len(args):
			i++
			opts.status = args[i]
		case strings.HasPrefix(arg, "--status="):
			opts.status = strings.TrimPrefix(arg, "--status=")
		case arg == "--offset" && i+1 < len(args):
			i++
			value, err := strconv.Atoi(args[i])
			if err != nil || value < 0 {
				return opts, subagentCLIError("%s", i18n.T("subagentCli.invalidOffset", map[string]any{"value": args[i]}))
			}
			opts.offset = value
		case strings.HasPrefix(arg, "--offset="):
			value, err := strconv.Atoi(strings.TrimPrefix(arg, "--offset="))
			if err != nil || value < 0 {
				return opts, subagentCLIError("%s", i18n.T("subagentCli.invalidOffset", map[string]any{"value": strings.TrimPrefix(arg, "--offset=")}))
			}
			opts.offset = value
		case arg == "--limit" && i+1 < len(args):
			i++
			value, err := strconv.Atoi(args[i])
			if err != nil || value < 1 {
				return opts, subagentCLIError("%s", i18n.T("subagentCli.invalidLimit", map[string]any{"value": args[i]}))
			}
			opts.limit = value
		case strings.HasPrefix(arg, "--limit="):
			value, err := strconv.Atoi(strings.TrimPrefix(arg, "--limit="))
			if err != nil || value < 1 {
				return opts, subagentCLIError("%s", i18n.T("subagentCli.invalidLimit", map[string]any{"value": strings.TrimPrefix(arg, "--limit=")}))
			}
			opts.limit = value
		case strings.HasPrefix(arg, "-"):
			return opts, subagentCLIError("%s", i18n.T("subagentCli.unknownOption", map[string]any{"option": arg}))
		default:
			positional = append(positional, arg)
		}
	}
	if len(positional) > 0 {
		opts.action = strings.ToLower(positional[0])
		if len(positional) > 1 {
			opts.ref = positional[1]
		}
		if len(positional) > 2 {
			return opts, subagentCLIError("%s", i18n.T("subagentCli.unexpectedArg", map[string]any{"arg": positional[2]}))
		}
	} else {
		opts.action = "list"
	}
	return opts, nil
}

// RunSubagentCLI 是 `tnt subagent` 的入口处理器。
func RunSubagentCLI(args []string, stdout, stderr io.Writer) int {
	args, outFlags := output.Split(args)
	opts, err := parseSubagentCLIArgs(args)
	if err != nil {
		fmt.Fprintln(stderr, "subagent:", err.Error())
		fmt.Fprint(stderr, i18n.T("subagentCli.usage", nil))
		return 2
	}
	if outFlags.Effective() == output.JSON {
		opts.jsonOut = true
	}
	if outFlags.Quiet {
		opts.quiet = true
	}
	if opts.help {
		fmt.Fprint(stdout, i18n.T("subagentCli.usage", nil))
		return 0
	}
	switch opts.action {
	case "list", "ls":
		return subagentListCommand(opts, stdout, stderr)
	case "read", "show":
		return subagentReadCommand(opts, stdout, stderr)
	case "cancel", "stop":
		return subagentCancelCommand(opts, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "%s\n\n%s", i18n.T("subagentCli.unknownCommand", map[string]any{"command": opts.action}), i18n.T("subagentCli.usage", nil))
		return 2
	}
}

func subagentListCommand(opts subagentCLIOptions, stdout, stderr io.Writer) int {
	records := subagent.ListSubagentResults(opts.parent, opts.status)
	if opts.quiet {
		for _, record := range records {
			fmt.Fprintln(stdout, record.Ref)
		}
		return 0
	}
	if opts.jsonOut {
		data, err := json.MarshalIndent(records, "", "  ")
		if err != nil {
			fmt.Fprintln(stderr, err.Error())
			return 1
		}
		fmt.Fprintln(stdout, string(data))
		return 0
	}
	if len(records) == 0 {
		fmt.Fprintln(stdout, i18n.T("subagentCli.none", nil))
		return 0
	}
	fmt.Fprintf(stdout, "%-36s %-14s %-18s %-20s %8s\n", i18n.T("subagentCli.colRunID", nil), i18n.T("subagentCli.colStatus", nil), i18n.T("subagentCli.colAgent", nil), i18n.T("subagentCli.colUpdated", nil), i18n.T("subagentCli.colBytes", nil))
	for _, record := range records {
		fmt.Fprintf(stdout, "%-36s %-14s %-18s %-20s %8d\n",
			record.Ref, record.Status, record.AgentType,
			time.UnixMilli(record.UpdatedAt).Format(time.RFC3339), record.Bytes)
	}
	return 0
}

func subagentReadCommand(opts subagentCLIOptions, stdout, stderr io.Writer) int {
	if strings.TrimSpace(opts.ref) == "" {
		fmt.Fprintln(stderr, i18n.T("subagentCli.readNeedsRef", nil))
		return 2
	}
	page, record, err := subagent.ReadSubagentResult(opts.ref, opts.offset, opts.limit)
	if err != nil {
		fmt.Fprintln(stderr, i18n.T("subagentCli.readFailed", map[string]any{"message": err.Error()}))
		return 1
	}
	if opts.jsonOut {
		payload := map[string]any{"record": record, "result": page}
		data, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			fmt.Fprintln(stderr, err.Error())
			return 1
		}
		fmt.Fprintln(stdout, string(data))
		return 0
	}
	fmt.Fprintln(stdout, page)
	return 0
}

func subagentCancelCommand(opts subagentCLIOptions, stdout, stderr io.Writer) int {
	if strings.TrimSpace(opts.ref) == "" {
		fmt.Fprintln(stderr, i18n.T("subagentCli.cancelNeedsRef", nil))
		return 2
	}
	changed, err := subagent.CancelSubagentRun(opts.ref)
	if err != nil {
		fmt.Fprintln(stderr, i18n.T("subagentCli.cancelFailed", map[string]any{"message": err.Error()}))
		return 1
	}
	if opts.jsonOut {
		payload := map[string]any{"ref": opts.ref, "cancelled": changed}
		data, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			fmt.Fprintln(stderr, err.Error())
			return 1
		}
		fmt.Fprintln(stdout, string(data))
		return 0
	}
	if changed {
		fmt.Fprintln(stdout, i18n.T("subagentCli.cancelled", map[string]any{"ref": opts.ref}))
	} else {
		fmt.Fprintln(stdout, i18n.T("subagentCli.alreadySettled", map[string]any{"ref": opts.ref}))
	}
	return 0
}
