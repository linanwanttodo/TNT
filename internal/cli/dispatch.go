// 命令行解析与子命令分发：对应 TS 入口用 commander 注册的全部子命令与根选项。
// 来源：extensions/cli/src/index.ts
package cli

import (
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/acp"
	"github.com/linanwanttodo/TNT/internal/cli/commands"
	"github.com/linanwanttodo/TNT/internal/cli/config"
	"github.com/linanwanttodo/TNT/internal/cli/output"
	"github.com/linanwanttodo/TNT/internal/cli/startup"
	"github.com/linanwanttodo/TNT/internal/cli/utils"
	corecommands "github.com/linanwanttodo/TNT/internal/core/commands"
	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// rootInvocation 是根命令（默认会话）解析后的参数。
type rootInvocation struct {
	requestTimeout   *string
	fork             *string
	maxSteps         *string
	prompt           string
	format           string
	outputSchema     string
	sessionID        string
	sessionCwd       string
	config           string
	org              string
	mode             string
	permissionMode   string
	agent            string
	rule             []string
	mcp              []string
	model            []string
	promptFlags      []string
	allow            []string
	ask              []string
	exclude          []string
	hasPrompt        bool
	print            bool
	silent           bool
	eventsJSONL      bool
	failOnUnverified bool
	resume           bool
	acp              bool
	acpWorker        bool
	remote           bool
	readonly         bool
	auto             bool
	dangerous        bool
	trustProject     bool
	verbose          bool
	betaStatusTool   bool
	fullMode         bool
	hasPipedInput    bool
}

// parseIntPrefix 模拟 JS Number.parseInt(value, 10)：取前导整数，失败返回 NaN。
func parseIntPrefix(value string) float64 {
	trimmed := strings.TrimSpace(value)
	sign := 1.0
	index := 0
	if index < len(trimmed) && (trimmed[index] == '+' || trimmed[index] == '-') {
		if trimmed[index] == '-' {
			sign = -1
		}
		index++
	}
	start := index
	for index < len(trimmed) && trimmed[index] >= '0' && trimmed[index] <= '9' {
		index++
	}
	if index == start {
		return math.NaN()
	}
	parsed, err := strconv.ParseFloat(trimmed[start:index], 64)
	if err != nil {
		return math.NaN()
	}
	return sign * parsed
}

// parseRootArgs 解析根命令的 argv。返回错误意味着参数本身无法解析（未知选项、缺值）。
func parseRootArgs(args []string) (*rootInvocation, error) {
	out := &rootInvocation{}
	valueFlags := map[string]func(string){
		"--format":          func(v string) { out.format = v },
		"--output-schema":   func(v string) { out.outputSchema = v },
		"--request-timeout": func(v string) { out.requestTimeout = &v },
		"--fork":            func(v string) { out.fork = &v },
		"--max-steps":       func(v string) { out.maxSteps = &v },
		"--session-id":      func(v string) { out.sessionID = v },
		"--session-cwd":     func(v string) { out.sessionCwd = v },
		"--config":          func(v string) { out.config = v },
		"--org":             func(v string) { out.org = v },
		"--mode":            func(v string) { out.mode = v },
		"--permission-mode": func(v string) { out.permissionMode = v },
		"--agent":           func(v string) { out.agent = v },
		"--rule":            func(v string) { out.rule = append(out.rule, v) },
		"--mcp":             func(v string) { out.mcp = append(out.mcp, v) },
		"--model":           func(v string) { out.model = append(out.model, v) },
		"--prompt":          func(v string) { out.promptFlags = append(out.promptFlags, v) },
		"--allow":           func(v string) { out.allow = append(out.allow, v) },
		"--ask":             func(v string) { out.ask = append(out.ask, v) },
		"--exclude":         func(v string) { out.exclude = append(out.exclude, v) },
	}
	boolFlags := map[string]*bool{
		"-p":                             &out.print,
		"--print":                        &out.print,
		"--silent":                       &out.silent,
		"--events-jsonl":                 &out.eventsJSONL,
		"--fail-on-unverified":           &out.failOnUnverified,
		"--resume":                       &out.resume,
		"--acp":                          &out.acp,
		"--acp-worker":                   &out.acpWorker,
		"--remote":                       &out.remote,
		"--readonly":                     &out.readonly,
		"--auto":                         &out.auto,
		"--dangerously-skip-permissions": &out.dangerous,
		"--trust-project":                &out.trustProject,
		"--verbose":                      &out.verbose,
		"--beta-status-tool":             &out.betaStatusTool,
		"--full":                         &out.fullMode,
	}

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			for _, rest := range args[i+1:] {
				if !out.hasPrompt {
					out.prompt = rest
					out.hasPrompt = true
				}
			}
			break
		}
		if strings.HasPrefix(arg, "--") {
			name := arg
			inline := ""
			hasInline := false
			if eq := strings.Index(arg, "="); eq != -1 {
				name = arg[:eq]
				inline = arg[eq+1:]
				hasInline = true
			}
			if target, ok := boolFlags[name]; ok {
				if hasInline {
					return nil, fmt.Errorf("error: option '%s' does not take a value", name)
				}
				*target = true
				continue
			}
			if setter, ok := valueFlags[name]; ok {
				if hasInline {
					setter(inline)
					continue
				}
				if i+1 >= len(args) {
					return nil, fmt.Errorf("error: option '%s' argument missing", name)
				}
				i++
				setter(args[i])
				continue
			}
			return nil, fmt.Errorf("error: unknown option '%s'", name)
		}
		if strings.HasPrefix(arg, "-") && len(arg) > 1 {
			// commander 支持 -p 这类短选项；其余短选项未注册。
			if target, ok := boolFlags[arg]; ok {
				*target = true
				continue
			}
			return nil, fmt.Errorf("error: unknown option '%s'", arg)
		}
		if !out.hasPrompt {
			out.prompt = arg
			out.hasPrompt = true
		}
	}
	return out, nil
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func parseTimeout(raw *string) *int {
	if raw == nil {
		return nil
	}
	parsed := parseIntPrefix(*raw)
	if math.IsNaN(parsed) || math.IsInf(parsed, 0) || parsed < 0 {
		return nil
	}
	value := int(parsed)
	return &value
}

// autoHeadlessEnabled 决定未显式给 -p 时是否自动走无头路径：agent 宿主或
// stdin/stdout 非 TTY 都算。TNT_TEST 下保留旧的可交互路径以免影响既有 TUI 守卫测试，
// 但检测到 agent 宿主时仍然无头。
func autoHeadlessEnabled(agentEnv startup.AgentEnvironment) bool {
	return agentEnv.IsAgent || (os.Getenv("TNT_TEST") != "true" && startup.NonInteractive())
}

// runRoot 执行默认的会话命令（TUI 或无头）。
func runRoot(args []string, stdout, stderr io.Writer) int {
	agentEnv := startup.DetectAgentEnv()
	autoHeadlessAllowed := autoHeadlessEnabled(agentEnv)
	inv, err := parseRootArgs(args)
	if err != nil {
		fmt.Fprintln(stderr, startup.AgentPrefix()+err.Error())
		return 1
	}

	// ACP 独占 stdin/stdout，必须在读取管道输入之前分支。
	if inv.acpWorker {
		if err := acp.RunAcpWorker(inv.sessionID, inv.config, inv.sessionCwd); err != nil {
			fmt.Fprintln(stderr, err.Error())
			return 1
		}
		return 0
	}
	if inv.acp {
		if inv.hasPrompt {
			startup.SafeStderr("tnt --acp does not accept a prompt argument\n")
			return 1
		}
		if err := acp.RunAcpSupervisor(acp.SupervisorOptions{
			ConfigPath:   inv.config,
			TrustProject: inv.trustProject,
		}); err != nil {
			fmt.Fprintln(stderr, err.Error())
			return 1
		}
		return 0
	}

	// --remote 独占终端：登录后展示配对二维码，绑定手机后等待远程操作会话。
	if inv.remote {
		return commands.PairRemote(commands.RemotePairOptions{SessionID: inv.sessionID, Stdout: stdout, Stderr: stderr})
	}

	stdinConsumed := false
	if !inv.print && !(autoHeadlessAllowed && inv.hasPrompt) {
		if input, ok := utils.ReadStdinSync(); ok {
			if inv.hasPrompt {
				inv.prompt = input + "\n\n" + inv.prompt
			} else {
				inv.prompt = input
				inv.hasPrompt = true
			}
			inv.hasPipedInput = true
			stdinConsumed = true
		}
	}

	autoHeadless := autoHeadlessAllowed && (inv.hasPrompt || inv.agent != "" || inv.resume || len(inv.promptFlags) > 0)
	headless := inv.print || autoHeadless
	startup.ConfigureConsoleForHeadless(headless)
	util.SessionLog.ConfigureHeadlessMode(headless)

	var maxStepsValue *float64
	if inv.maxSteps != nil {
		parsed := parseIntPrefix(*inv.maxSteps)
		maxStepsValue = &parsed
	}
	var timeoutValue *float64
	if inv.requestTimeout != nil {
		parsed := parseIntPrefix(*inv.requestTimeout)
		timeoutValue = &parsed
	}
	validation := config.ValidateFlags(config.ValidationOptions{
		Print:                      headless,
		Format:                     inv.format,
		Silent:                     inv.silent,
		OutputSchema:               inv.outputSchema,
		MaxSteps:                   maxStepsValue,
		TimeoutSeconds:             timeoutValue,
		Readonly:                   inv.readonly,
		Auto:                       inv.auto,
		PermissionMode:             inv.permissionMode,
		DangerouslySkipPermissions: inv.dangerous,
		Config:                     inv.config,
		Resume:                     inv.resume,
		Fork:                       inv.fork,
		Allow:                      inv.allow,
		Ask:                        inv.ask,
		Exclude:                    inv.exclude,
		Model:                      inv.model,
		MCP:                        inv.mcp,
		Mode:                       inv.mode,
		IsRootCommand:              true,
		CommandName:                "tnt",
	})
	if inv.eventsJSONL && !inv.print {
		fmt.Fprintln(stderr, startup.AgentPrefix()+"--events-jsonl flag can only be used with -p/--print flag")
		return 1
	}
	if inv.eventsJSONL && inv.format != "" {
		fmt.Fprintln(stderr, startup.AgentPrefix()+"--events-jsonl cannot be combined with --format")
		return 1
	}
	if !validation.IsValid {
		for _, validationError := range validation.Errors {
			fmt.Fprintln(stderr, startup.AgentPrefix()+validationError.Message)
		}
		if len(validation.Errors) > 1 {
			fmt.Fprintln(stderr)
			fmt.Fprintln(stderr, i18n.T("cli.foundValidationErrors", map[string]any{"count": len(validation.Errors)}))
		}
		return 1
	}

	if inv.verbose {
		util.SessionLog.SetLevel("debug")
		if !inv.print {
			fmt.Fprintln(stdout, i18n.T("common.verboseLogging", map[string]any{"session": util.SessionLog.GetSessionID()}))
			fmt.Fprintln(stdout, i18n.T("common.logsAt", map[string]any{"path": util.SessionLog.GetLogPath()}))
			fmt.Fprintln(stdout, i18n.T("common.filterSession", map[string]any{"sessionId": util.SessionLog.GetSessionID(), "path": util.SessionLog.GetLogPath()}))
		}
		util.SessionLog.Debug("Verbose logging enabled", nil)
	}

	if inv.print && !stdinConsumed {
		if input, ok := utils.ReadStdinSync(); ok {
			if inv.hasPrompt {
				inv.prompt = "<stdin>\n" + input + "\n</stdin>\n\n" + inv.prompt
			} else {
				inv.prompt = input
				inv.hasPrompt = true
			}
		}
	}

	// 无头模式必须真的有提示词：位置参数、--prompt、agent 文件或 --resume 之一。
	if inv.print && !(inv.hasPrompt && strings.TrimSpace(inv.prompt) != "") &&
		inv.agent == "" && !inv.resume && len(inv.promptFlags) == 0 {
		startup.SafeStderr(i18n.T("cli.promptRequired", nil) + "\n\n")
		startup.SafeStderr(i18n.T("cli.usageExamples", nil) + "\n")
		startup.SafeStderr("  tnt -p \"please review my current git diff\"\n")
		startup.SafeStderr("  echo \"hello\" | tnt -p\n")
		startup.SafeStderr("  tnt -p \"analyze the code in src/\"\n")
		startup.SafeStderr("  tnt -p --agent .tnt/agents/review.md\n")
		startup.SafeStderr("  tnt -p --prompt .tnt/prompts/review.md\n")
		startup.SafeStderr("  tnt -p --resume\n")
		return 1
	}

	commands.ScheduleAutoRetention()

	var maxSteps *int
	if maxStepsValue != nil && !math.IsNaN(*maxStepsValue) {
		value := int(*maxStepsValue)
		maxSteps = &value
	}

	effectiveFormat := startup.ResolveFormat(inv.format, agentEnv)
	options := commands.ChatOptions{
		ExtendedCommandOptions:     coreCommandsExtended(inv),
		Headless:                   headless,
		Resume:                     inv.resume,
		SessionID:                  inv.sessionID,
		Fork:                       derefString(inv.fork),
		Format:                     coreOutputFormat(effectiveFormat),
		Silent:                     inv.silent,
		OutputSchema:               inv.outputSchema,
		MaxSteps:                   maxSteps,
		RequestTimeout:             parseTimeout(inv.requestTimeout),
		PermissionMode:             inv.permissionMode,
		DangerouslySkipPermissions: inv.dangerous,
		HasPipedInput:              inv.hasPipedInput,
		EventsJSONL:                inv.eventsJSONL,
		FailOnUnverified:           inv.failOnUnverified,
		FullMode:                   inv.fullMode,
	}
	var promptPtr *string
	if inv.hasPrompt {
		text := inv.prompt
		promptPtr = &text
	}
	if err := commands.Chat(promptPtr, options); err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	return 0
}

// runSubcommand 分发子命令；第二个返回值表示是否是已知子命令。
func runSubcommand(name string, args []string, stdout, stderr io.Writer) (int, bool) {
	switch name {
	case "ls":
		return runLS(args, stdout, stderr), true
	case "schedule":
		return runSchedule(args, stdout, stderr), true
	case "goals":
		return commands.RunGoalsCLI(args, stdout, stderr), true
	case "remote":
		return commands.RunRemoteCommand(args), true
	case "usage":
		return commands.RunUsageCLI(args, stdout, stderr), true
	case "ssh":
		return runSSH(args, stdout, stderr), true
	case "serve":
		return runServe(args, stdout, stderr), true
	case "acp":
		return acp.RunControlCommand(args, os.Stdin, stdout, stderr), true
	case "checks":
		return runChecks(args, stdout, stderr), true
	case "review":
		return commands.RunReviewCommand(args), true
	case "audit":
		return commands.RunAuditCLI(args, stdout, stderr), true
	case "doctor":
		return commands.RunDoctorCLI(args, stdout, stderr), true
	case "storage":
		return commands.RunStorageCLI(args, stdout, stderr), true
	case "uninstall":
		return commands.RunUninstallCLI(args, stdout, stderr), true
	case "plugin":
		return commands.RunPluginCommand(args), true
	case "mcp":
		return commands.RunMcpCommand(args, stdout, stderr), true
	case "voice":
		return commands.RunVoiceCLI(args, stdout, stderr), true
	case "graph":
		return commands.RunGraphCLI(args, stdout, stderr), true
	case "subagent":
		return commands.RunSubagentCLI(args, stdout, stderr), true
	case "config":
		return commands.RunConfigCLI(args, stdout, stderr), true
	case "trust":
		return commands.RunTrustCLI(args, stdout, stderr), true
	case "session":
		return commands.RunSessionCLI(args, stdout, stderr), true
	case "models":
		return commands.RunModelsCLI(args, stdout, stderr), true
	case "stats":
		return commands.RunUsageCLI(args, stdout, stderr), true
	case "debug":
		return commands.RunDebugCLI(args, stdout, stderr), true
	case "auth":
		return commands.RunAuthCLI(args, stdout, stderr), true
	case "login":
		return commands.RunLoginCLI(args, stdout, stderr), true
	case "skills":
		return RunSkillsCLI(args, stdout, stderr), true
	case "manual":
		return RunManualCLI(args, stdout, stderr), true
	}
	return 0, false
}

// scheduleHelpExamples 是 `tnt schedule --help` 末尾的可复制示例。
const scheduleHelpExamples = `
Examples:
  tnt schedule list -q
  tnt schedule add --name nightly --task-prompt "run tests" --every 1h
  tnt schedule history <task-id> --json
`

func runLS(args []string, stdout, stderr io.Writer) int {
	_, flags := output.Split(args)
	format := ""
	switch flags.Effective() {
	case output.JSON:
		format = "json"
	case output.Quiet:
		format = "quiet"
	}
	if err := commands.ListSessionsCommand(commands.ListSessionsOptions{Format: format}); err != nil {
		fmt.Fprintln(stderr, err.Error())
		output.Hintf(stderr, "tnt ls --json  # machine-readable session list")
		return 1
	}
	return 0
}

func runSchedule(args []string, stdout, stderr io.Writer) int {
	args, outFlags := output.Split(args)
	options := commands.ScheduleOptions{}
	switch outFlags.Effective() {
	case output.JSON:
		options.JSON = true
	case output.Quiet:
		options.Quiet = true
	}
	positional := []string{}
	valueFlags := map[string]*string{
		"--name":        &options.Name,
		"--task-prompt": &options.TaskPrompt,
		"--workspace":   &options.Workspace,
		"--model":       &options.Model,
		"--mode":        &options.Mode,
		"--cron":        &options.Cron,
		"--every":       &options.Every,
		"--event":       &options.Event,
		"--tz":          &options.Tz,
		"--missed":      &options.Missed,
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--json":
			options.JSON = true
		case arg == "--disabled":
			options.Disabled = true
		case arg == "--code-mode":
			options.CodeMode = true
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, i18n.T("schedule.usage", nil)+scheduleHelpExamples)
			return 0
		case strings.HasPrefix(arg, "--"):
			name := arg
			inline := ""
			hasInline := false
			if eq := strings.Index(arg, "="); eq != -1 {
				name = arg[:eq]
				inline = arg[eq+1:]
				hasInline = true
			}
			if target, ok := valueFlags[name]; ok {
				if hasInline {
					*target = inline
					continue
				}
				if i+1 >= len(args) {
					fmt.Fprintf(stderr, "error: option '%s' argument missing\n", name)
					return 1
				}
				i++
				*target = args[i]
				continue
			}
			fmt.Fprintf(stderr, "error: unknown option '%s'\n", name)
			output.Hintf(stderr, "tnt schedule --help  # actions, flags and examples")
			return 1
		default:
			positional = append(positional, arg)
		}
	}
	if len(positional) == 0 {
		fmt.Fprintln(stderr, i18n.T("schedule.usage", nil)+scheduleHelpExamples)
		return 1
	}
	return commands.RunScheduleCommand(positional[0], positional[1:], options)
}

func runSSH(args []string, stdout, stderr io.Writer) int {
	options := commands.SshCliOptions{}
	inv := &rootInvocation{}
	positional := []string{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		next := func() (string, bool) {
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "error: option '%s' argument missing\n", arg)
				return "", false
			}
			i++
			return args[i], true
		}
		switch {
		case arg == "--cwd":
			value, ok := next()
			if !ok {
				return 1
			}
			options.Cwd = value
		case strings.HasPrefix(arg, "--cwd="):
			options.Cwd = strings.TrimPrefix(arg, "--cwd=")
		case arg == "-L" || arg == "-R":
			value, ok := next()
			if !ok {
				return 1
			}
			if arg == "-L" {
				options.Local = append(options.Local, value)
			} else {
				options.Remote = append(options.Remote, value)
			}
		case arg == "--no-persist":
			options.NoPersist = true
		case arg == "--control-persist":
			value, ok := next()
			if !ok {
				return 1
			}
			options.ControlPersist = value
		case strings.HasPrefix(arg, "--control-persist="):
			options.ControlPersist = strings.TrimPrefix(arg, "--control-persist=")
		case arg == "--config":
			value, ok := next()
			if !ok {
				return 1
			}
			inv.config = value
		case arg == "--org":
			value, ok := next()
			if !ok {
				return 1
			}
			inv.org = value
		case arg == "--permission-mode":
			value, ok := next()
			if !ok {
				return 1
			}
			inv.permissionMode = value
		case arg == "--mode":
			value, ok := next()
			if !ok {
				return 1
			}
			inv.mode = value
		case arg == "--rule":
			value, ok := next()
			if !ok {
				return 1
			}
			inv.rule = append(inv.rule, value)
		case arg == "--prompt":
			value, ok := next()
			if !ok {
				return 1
			}
			inv.promptFlags = append(inv.promptFlags, value)
		case arg == "--allow":
			value, ok := next()
			if !ok {
				return 1
			}
			inv.allow = append(inv.allow, value)
		case arg == "--ask":
			value, ok := next()
			if !ok {
				return 1
			}
			inv.ask = append(inv.ask, value)
		case arg == "--exclude":
			value, ok := next()
			if !ok {
				return 1
			}
			inv.exclude = append(inv.exclude, value)
		case arg == "--agent":
			value, ok := next()
			if !ok {
				return 1
			}
			inv.agent = value
		case arg == "--verbose":
			inv.verbose = true
		case arg == "--readonly":
			inv.readonly = true
		case arg == "--auto":
			inv.auto = true
		case arg == "--dangerously-skip-permissions":
			inv.dangerous = true
		case arg == "--trust-project":
			inv.trustProject = true
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Usage: tnt ssh <destination> [prompt] [options]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "error: unknown option '%s'\n", arg)
			return 1
		default:
			positional = append(positional, arg)
		}
	}
	if len(positional) == 0 {
		fmt.Fprintln(stderr, "error: missing required argument 'destination'")
		return 1
	}
	var prompt *string
	if len(positional) > 1 {
		value := positional[1]
		prompt = &value
	}
	chatOptions := commands.ChatOptions{
		ExtendedCommandOptions: coreCommandsExtended(inv),
	}
	if err := commands.RunSshCommand(positional[0], prompt, options, chatOptions); err != nil {
		return 1
	}
	return 0
}

func runServe(args []string, stdout, stderr io.Writer) int {
	options := commands.ServeOptions{Timeout: "300"}
	inv := &rootInvocation{}
	positional := []string{}
	valueFlags := map[string]func(string){
		"--timeout":         func(v string) { options.Timeout = v },
		"--port":            func(v string) { options.Port = v },
		"--host":            func(v string) { options.Host = v },
		"--token":           func(v string) { options.Token = v },
		"--id":              func(v string) { options.ID = v },
		"--config":          func(v string) { inv.config = v },
		"--org":             func(v string) { inv.org = v },
		"--mode":            func(v string) { inv.mode = v },
		"--permission-mode": func(v string) { inv.permissionMode = v },
		"--agent":           func(v string) { inv.agent = v },
		"--rule":            func(v string) { inv.rule = append(inv.rule, v) },
		"--prompt":          func(v string) { inv.promptFlags = append(inv.promptFlags, v) },
		"--max-steps":       func(v string) { inv.maxSteps = &v },
		"--allow":           func(v string) { inv.allow = append(inv.allow, v) },
		"--ask":             func(v string) { inv.ask = append(inv.ask, v) },
		"--exclude":         func(v string) { inv.exclude = append(inv.exclude, v) },
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--beta-upload-artifact-tool":
			inv.betaStatusTool = true
		case arg == "--verbose":
			inv.verbose = true
		case arg == "--readonly":
			inv.readonly = true
		case arg == "--auto":
			inv.auto = true
		case arg == "--dangerously-skip-permissions":
			inv.dangerous = true
		case arg == "--trust-project":
			inv.trustProject = true
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Usage: tnt serve [prompt] [options]")
			return 0
		case strings.HasPrefix(arg, "--"):
			name := arg
			inline := ""
			hasInline := false
			if eq := strings.Index(arg, "="); eq != -1 {
				name = arg[:eq]
				inline = arg[eq+1:]
				hasInline = true
			}
			setter, ok := valueFlags[name]
			if !ok {
				fmt.Fprintf(stderr, "error: unknown option '%s'\n", name)
				return 1
			}
			if hasInline {
				setter(inline)
				continue
			}
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "error: option '%s' argument missing\n", name)
				return 1
			}
			i++
			setter(args[i])
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "error: unknown option '%s'\n", arg)
			return 1
		default:
			positional = append(positional, arg)
		}
	}
	// --max-steps 的位置可能在循环里被赋值到局部变量指针，上面用 inv.maxSteps 收集。
	var maxStepsValue *float64
	if inv.maxSteps != nil {
		parsed := parseIntPrefix(*inv.maxSteps)
		maxStepsValue = &parsed
	}
	if inv.verbose {
		util.SessionLog.SetLevel("debug")
		util.SessionLog.Debug("Verbose logging enabled", nil)
	}
	port := &options.Port
	if options.Port == "" {
		port = nil
	}
	timeout := options.Timeout
	validation := config.ValidateServeFlags(config.ServeOptions{Port: port, Timeout: &timeout, MaxSteps: maxStepsValue})
	if !validation.IsValid {
		for _, validationError := range validation.Errors {
			fmt.Fprintln(stderr, validationError.Message)
		}
		if len(validation.Errors) > 1 {
			fmt.Fprintln(stderr)
			fmt.Fprintln(stderr, i18n.T("cli.foundValidationErrors", map[string]any{"count": len(validation.Errors)}))
		}
		return 1
	}
	if maxStepsValue != nil && !math.IsNaN(*maxStepsValue) {
		value := int(*maxStepsValue)
		options.MaxSteps = &value
	}
	options.ExtendedCommandOptions = coreCommandsExtended(inv)
	prompt := ""
	if len(positional) > 0 {
		prompt = positional[0]
	}
	if err := commands.Serve(prompt, options); err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	return 0
}

func runChecks(args []string, stdout, stderr io.Writer) int {
	positional := []string{}
	format := ""
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--format" && i+1 < len(args):
			i++
			format = args[i]
		case strings.HasPrefix(arg, "--format="):
			format = strings.TrimPrefix(arg, "--format=")
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "error: unknown option '%s'\n", arg)
			return 1
		default:
			positional = append(positional, arg)
		}
	}
	if format != "" && format != "text" {
		fmt.Fprintln(stderr, i18n.T("cli.unsupportedFormat", map[string]any{
			"value":    format,
			"command":  "checks",
			"expected": "text",
		}))
		return 1
	}
	var action *string
	var prURL *string
	if len(positional) > 0 {
		action = &positional[0]
	}
	if len(positional) > 1 {
		prURL = &positional[1]
	}
	if err := commands.Checks(action, prURL); err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	return 0
}

// coreCommandsExtended 把根选项填进共享的 ExtendedCommandOptions。
func coreCommandsExtended(inv *rootInvocation) corecommands.ExtendedCommandOptions {
	return corecommands.ExtendedCommandOptions{
		BaseCommandOptions: corecommands.BaseCommandOptions{
			Config:                 inv.config,
			Org:                    inv.org,
			Rule:                   inv.rule,
			Mcp:                    inv.mcp,
			Model:                  inv.model,
			Prompt:                 inv.promptFlags,
			Allow:                  inv.allow,
			Ask:                    inv.ask,
			Exclude:                inv.exclude,
			Agent:                  inv.agent,
			TrustProject:           inv.trustProject,
			BetaUploadArtifactTool: inv.betaStatusTool,
		},
		Verbose:  inv.verbose,
		Readonly: inv.readonly,
		Auto:     inv.auto,
		Mode:     inv.mode,
	}
}

// coreOutputFormat 把 --format 文本转成枚举；空串表示默认文本输出。
func coreOutputFormat(value string) coreconfig.OutputFormat {
	return coreconfig.OutputFormat(value)
}
