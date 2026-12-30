// audit 子命令的参数解析：读取权限决定审计日志。
//
// 来源：extensions/cli/src/commands/auditCli.ts
//
// 移植说明：TS 用 commander 注册；Go 入口是 cli.RegisterCommand 的
// func(args, stdout, stderr) int 形态，这里解析同名 flag 后调用 AuditCommand。
package commands

import (
	"io"
	"strings"
)

// auditCLISpec 与 TS commander 描述保持一致，供 --help 使用。
const (
	auditCommandDescription = "Show the permission decision trail"
	auditSessionOptionHelp  = "Only this session (the running one, or the newest saved session, when no id is given)"
	auditJSONOptionHelp     = "Output in JSON format"
	auditLimitOptionHelp    = "Show only the newest count entries"
	auditSinceOptionHelp    = "Only entries at or after this time"
	auditUntilOptionHelp    = "Only entries at or before this time"
)

// ParseAuditArgs 解析 `tnt audit` 的 argv。
func ParseAuditArgs(args []string) (AuditOptions, error) {
	options := AuditOptions{}
	for index := 0; index < len(args); index++ {
		arg := args[index]
		switch {
		case arg == "--json":
			options.JSON = true
		case arg == "--session":
			options.SessionRequested = true
			// commander 的可选值：下一个 token 不是 flag 时作为显式会话 id。
			if index+1 < len(args) && !strings.HasPrefix(args[index+1], "-") {
				index++
				options.SessionID = args[index]
			}
		case strings.HasPrefix(arg, "--session="):
			options.SessionRequested = true
			options.SessionID = strings.TrimPrefix(arg, "--session=")
		case arg == "--limit" && index+1 < len(args):
			index++
			value := args[index]
			options.Limit = &value
		case strings.HasPrefix(arg, "--limit="):
			value := strings.TrimPrefix(arg, "--limit=")
			options.Limit = &value
		case arg == "--since" && index+1 < len(args):
			index++
			value := args[index]
			options.Since = &value
		case strings.HasPrefix(arg, "--since="):
			value := strings.TrimPrefix(arg, "--since=")
			options.Since = &value
		case arg == "--until" && index+1 < len(args):
			index++
			value := args[index]
			options.Until = &value
		case strings.HasPrefix(arg, "--until="):
			value := strings.TrimPrefix(arg, "--until=")
			options.Until = &value
		}
	}
	return options, nil
}

// RunAuditCLI 是 audit 子命令的入口处理器。
func RunAuditCLI(args []string, _ io.Writer, stderr io.Writer) int {
	options, err := ParseAuditArgs(args)
	if err != nil {
		_, _ = io.WriteString(stderr, err.Error()+"\n")
		return 1
	}
	if err := AuditCommand(options); err != nil {
		_, _ = io.WriteString(stderr, err.Error()+"\n")
		return 1
	}
	return 0
}
