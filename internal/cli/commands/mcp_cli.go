// `tnt mcp <verb>`：mcp.json 的配置管理命令（list/get/add/remove/enable/disable/status），
// 与 /mcp 共用 internal/core/mcp 的读写实现；改动在下次会话生效。
package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/output"
	"github.com/linanwanttodo/TNT/internal/core/mcp"
)

// mcpCLIServer 是 list/get/status 输出的服务器描述。
type mcpCLIServer struct {
	Name        string `json:"name"`
	Enabled     bool   `json:"enabled"`
	Transport   string `json:"transport"`
	Target      string `json:"target"`
	Concurrency string `json:"concurrency"`
}

func mcpCLIUsage() string {
	return `Manage MCP servers in mcp.json (changes apply to the next session)

Usage:
  tnt mcp <verb> [name] [options]

Verbs:
  list, ls            List configured MCP servers
  get <name>          Show one MCP server
  add <name> [cmd [args...]]
                      Add a server (command or --url, plus --env/--concurrency)
  remove, rm <name>   Remove a server from writable mcp.json files
  enable <name>       Enable a disabled server
  disable <name>      Disable a server without removing it
  status              Show counts and effective concurrency per server

Options:
  --json                      Machine-readable output
  -q, --quiet                 Print only server names
  --command <cmd>             Stdio server command
  --arg <value>               Stdio server argument (repeatable)
  --env KEY=VALUE             Environment variable (repeatable)
  --url <url>                 Remote server URL
  --type <type>               Remote transport type (sse, streamable-http)
  --cwd <dir>                 Stdio server working directory
  --concurrency serial|parallel
                              Force serial or parallel tool calls for this server

Examples:
  tnt mcp list --json
  tnt mcp add github --command npx --arg -y --arg @modelcontextprotocol/server-github
  tnt mcp remove github
`
}

func mcpCLICwd() string {
	cwd, err := os.Getwd()
	if err != nil {
		return ""
	}
	return cwd
}

func mcpCLIServerFromConfig(entry map[string]any) mcpCLIServer {
	name, _ := entry["name"].(string)
	disabled, _ := entry["disabled"].(bool)
	command, _ := entry["command"].(string)
	rawURL, _ := entry["url"].(string)
	typ, _ := entry["type"].(string)
	concurrency, _ := entry["concurrency"].(string)
	server := mcpCLIServer{
		Name:        name,
		Enabled:     !disabled,
		Concurrency: mcp.EffectiveConcurrency(name, concurrency),
	}
	if rawURL != "" {
		server.Transport = typ
		if server.Transport == "" {
			server.Transport = "http"
		}
		server.Target = rawURL
		return server
	}
	server.Transport = "stdio"
	server.Target = command
	if rawArgs, ok := entry["args"].([]any); ok {
		for _, item := range rawArgs {
			if text, ok := item.(string); ok {
				server.Target = strings.TrimSpace(server.Target + " " + text)
			}
		}
	}
	return server
}

func mcpCLILoadServers(cwd string) []mcpCLIServer {
	entries := mcp.LoadMcpJSONServers(cwd, true)
	servers := make([]mcpCLIServer, 0, len(entries))
	for _, entry := range entries {
		servers = append(servers, mcpCLIServerFromConfig(entry))
	}
	return servers
}

func mcpCLIWriteJSON(stdout io.Writer, value any) error {
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, string(encoded))
	return err
}

func mcpCLIHasJSON(args []string) (bool, string) {
	jsonOut := false
	for _, arg := range args {
		switch arg {
		case "--json":
			jsonOut = true
		default:
			return jsonOut, fmt.Sprintf("unexpected argument %q", arg)
		}
	}
	return jsonOut, ""
}

func mcpCLIList(args []string, stdout, stderr io.Writer, flags output.Flags) int {
	jsonOut, problem := mcpCLIHasJSON(args)
	if problem != "" {
		fmt.Fprintln(stderr, problem)
		return 2
	}
	jsonOut = jsonOut || flags.JSON
	servers := mcpCLILoadServers(mcpCLICwd())
	if flags.Quiet {
		for _, server := range servers {
			fmt.Fprintln(stdout, server.Name)
		}
		return 0
	}
	if jsonOut {
		if err := mcpCLIWriteJSON(stdout, servers); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	}
	if len(servers) == 0 {
		fmt.Fprintln(stdout, "no MCP servers configured")
		return 0
	}
	for _, server := range servers {
		state := ""
		if !server.Enabled {
			state = " [disabled]"
		}
		fmt.Fprintf(stdout, "%-16s (%s, %s)%s  %s\n", server.Name, server.Transport, server.Concurrency, state, server.Target)
	}
	return 0
}

func mcpCLIGet(args []string, stdout, stderr io.Writer) int {
	jsonOut := false
	name := ""
	for _, arg := range args {
		switch {
		case arg == "--json":
			jsonOut = true
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "unexpected option %q\n", arg)
			return 2
		case name == "":
			name = arg
		default:
			fmt.Fprintln(stderr, "usage: tnt mcp get <name> [--json]")
			return 2
		}
	}
	if name == "" {
		fmt.Fprintln(stderr, "usage: tnt mcp get <name> [--json]")
		return 2
	}
	for _, server := range mcpCLILoadServers(mcpCLICwd()) {
		if server.Name != name {
			continue
		}
		if jsonOut {
			if err := mcpCLIWriteJSON(stdout, server); err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
			return 0
		}
		fmt.Fprintf(stdout, "name: %s\nenabled: %t\ntransport: %s\nconcurrency: %s\ntarget: %s\n",
			server.Name, server.Enabled, server.Transport, server.Concurrency, server.Target)
		return 0
	}
	fmt.Fprintf(stderr, "no MCP server named %q\n", name)
	return 1
}

func mcpCLIStatus(args []string, stdout, stderr io.Writer) int {
	jsonOut, problem := mcpCLIHasJSON(args)
	if problem != "" {
		fmt.Fprintln(stderr, problem)
		return 2
	}
	servers := mcpCLILoadServers(mcpCLICwd())
	enabled := 0
	for _, server := range servers {
		if server.Enabled {
			enabled++
		}
	}
	if jsonOut {
		payload := map[string]any{
			"total":    len(servers),
			"enabled":  enabled,
			"disabled": len(servers) - enabled,
			"servers":  servers,
		}
		if err := mcpCLIWriteJSON(stdout, payload); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	}
	fmt.Fprintf(stdout, "total: %d\nenabled: %d\ndisabled: %d\n", len(servers), enabled, len(servers)-enabled)
	for _, server := range servers {
		state := "enabled"
		if !server.Enabled {
			state = "disabled"
		}
		fmt.Fprintf(stdout, "  %-16s %s  %s  (%s)\n", server.Name, state, server.Concurrency, server.Transport)
	}
	return 0
}

func mcpCLIEdit(action string, args []string, stdout, stderr io.Writer) int {
	name := ""
	jsonOut := false
	for _, arg := range args {
		switch {
		case arg == "--json":
			jsonOut = true
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "unexpected option %q\n", arg)
			return 2
		case name == "":
			name = arg
		default:
			fmt.Fprintf(stderr, "usage: tnt mcp %s <name> [--json]\n", action)
			return 2
		}
	}
	if strings.TrimSpace(name) == "" {
		fmt.Fprintf(stderr, "usage: tnt mcp %s <name> [--json]\n", action)
		return 2
	}
	var result mcp.McpServerEditResult
	var err error
	switch action {
	case "remove":
		result, err = mcp.RemoveMcpServer(name, mcpCLICwd())
	case "enable":
		result, err = mcp.SetMcpServerDisabled(name, false, mcpCLICwd())
	case "disable":
		result, err = mcp.SetMcpServerDisabled(name, true, mcpCLICwd())
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if result.Status != "done" {
		switch result.Status {
		case "missing":
			fmt.Fprintf(stderr, "no MCP server named %q\n", name)
		case "read-only":
			fmt.Fprintf(stderr, "MCP server %q is declared in read-only %s\n", name, result.Path)
		}
		return 1
	}
	if jsonOut {
		if err := mcpCLIWriteJSON(stdout, map[string]any{
			"ok":     true,
			"action": action,
			"name":   name,
			"path":   result.Path,
		}); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	}
	past := map[string]string{"remove": "removed", "enable": "enabled", "disable": "disabled"}[action]
	fmt.Fprintf(stdout, "%s MCP server %q in %s\n", past, name, result.Path)
	return 0
}

func mcpCLIAdd(args []string, stdout, stderr io.Writer) int {
	name := ""
	command := ""
	url := ""
	typ := ""
	cwdFlag := ""
	concurrency := ""
	jsonOut := false
	cmdArgs := []string{}
	envPairs := []string{}
	positional := []string{}
	afterDash := false
	for index := 0; index < len(args); index++ {
		arg := args[index]
		if afterDash {
			positional = append(positional, arg)
			continue
		}
		switch {
		case arg == "--":
			afterDash = true
		case arg == "--json":
			jsonOut = true
		case arg == "--command" || arg == "--url" || arg == "--type" || arg == "--cwd" || arg == "--concurrency" || arg == "--env" || arg == "--arg":
			if index+1 >= len(args) {
				fmt.Fprintf(stderr, "mcp add: %s needs a value\n", arg)
				return 2
			}
			index++
			value := args[index]
			switch arg {
			case "--command":
				command = value
			case "--url":
				url = value
			case "--type":
				typ = value
			case "--cwd":
				cwdFlag = value
			case "--concurrency":
				concurrency = value
			case "--env":
				envPairs = append(envPairs, value)
			case "--arg":
				cmdArgs = append(cmdArgs, value)
			}
		case strings.HasPrefix(arg, "--") && strings.Contains(arg, "="):
			parts := strings.SplitN(arg, "=", 2)
			switch parts[0] {
			case "--command":
				command = parts[1]
			case "--url":
				url = parts[1]
			case "--type":
				typ = parts[1]
			case "--cwd":
				cwdFlag = parts[1]
			case "--concurrency":
				concurrency = parts[1]
			case "--env":
				envPairs = append(envPairs, parts[1])
			case "--arg":
				cmdArgs = append(cmdArgs, parts[1])
			default:
				fmt.Fprintf(stderr, "mcp add: unknown option %q\n", parts[0])
				return 2
			}
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "mcp add: unknown option %q\n", arg)
			return 2
		case name == "":
			name = arg
		default:
			positional = append(positional, arg)
		}
	}
	if strings.TrimSpace(name) == "" {
		fmt.Fprintln(stderr, "usage: tnt mcp add <name> [--command cmd [--arg arg]... | --url url] [options]")
		return 2
	}
	if command == "" && len(positional) > 0 {
		command = positional[0]
		positional = positional[1:]
	}
	cmdArgs = append(cmdArgs, positional...)
	if command == "" && url == "" {
		fmt.Fprintln(stderr, "mcp add: provide a command or --url")
		return 2
	}
	if command != "" && url != "" {
		fmt.Fprintln(stderr, "mcp add: provide either a command or --url, not both")
		return 2
	}
	normalized, ok := mcp.NormalizeConcurrency(concurrency)
	if !ok {
		fmt.Fprintf(stderr, "mcp add: --concurrency must be serial or parallel, got %q\n", concurrency)
		return 2
	}
	entry := map[string]any{}
	if command != "" {
		entry["command"] = command
		if len(cmdArgs) > 0 {
			entry["args"] = cmdArgs
		}
	}
	if url != "" {
		entry["url"] = url
		if typ != "" {
			entry["type"] = typ
		}
	}
	if cwdFlag != "" {
		entry["cwd"] = cwdFlag
	}
	if normalized != "" {
		entry["concurrency"] = normalized
	}
	if len(envPairs) > 0 {
		env := map[string]any{}
		for _, pair := range envPairs {
			key, value, found := strings.Cut(pair, "=")
			if !found || strings.TrimSpace(key) == "" {
				fmt.Fprintf(stderr, "mcp add: --env expects KEY=VALUE, got %q\n", pair)
				return 2
			}
			env[key] = value
		}
		entry["env"] = env
	}
	result, err := mcp.AddMcpServer(name, entry, mcpCLICwd())
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if result.Status == "exists" {
		fmt.Fprintf(stderr, "MCP server %q is already configured; remove it first\n", name)
		return 1
	}
	if jsonOut {
		if err := mcpCLIWriteJSON(stdout, map[string]any{
			"ok":     true,
			"action": "add",
			"name":   name,
			"path":   result.Path,
		}); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	}
	fmt.Fprintf(stdout, "added MCP server %q to %s\n", name, result.Path)
	return 0
}

// RunMcpCommand 解析 `tnt mcp` 参数并返回进程退出码。
func RunMcpCommand(args []string, stdout, stderr io.Writer) int {
	args, outFlags := output.Split(args)
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		fmt.Fprint(stdout, mcpCLIUsage())
		return 0
	}
	action := strings.ToLower(strings.TrimSpace(args[0]))
	rest := args[1:]
	if outFlags.JSON {
		// 各动词仍按原样识别 --json，这里还原被 Split 取走的开关。
		rest = append(rest, "--json")
	}
	switch action {
	case "list", "ls":
		return mcpCLIList(rest, stdout, stderr, outFlags)
	case "get":
		return mcpCLIGet(rest, stdout, stderr)
	case "status":
		return mcpCLIStatus(rest, stdout, stderr)
	case "add":
		return mcpCLIAdd(rest, stdout, stderr)
	case "remove", "rm":
		return mcpCLIEdit("remove", rest, stdout, stderr)
	case "enable":
		return mcpCLIEdit("enable", rest, stdout, stderr)
	case "disable":
		return mcpCLIEdit("disable", rest, stdout, stderr)
	}
	fmt.Fprintf(stderr, "unknown mcp subcommand %q\n\n", args[0])
	fmt.Fprint(stderr, mcpCLIUsage())
	return 1
}
