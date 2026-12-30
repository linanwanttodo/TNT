// doctor 子命令的参数解析：状态目录健康报告，`--clean` 应用保留策略。
// 实现动态导入在 Go 里没有对应物（全部编译进同一二进制），参数解析保持一致。
//
// 来源：extensions/cli/src/commands/doctorCli.ts
package commands

import (
	"io"
	"strings"
)

const (
	doctorCommandDescription = "Report state directory (~/.tnt) disk usage and retention status"
	doctorCleanOptionHelp    = "Apply the retention policy: move expired sessions to the trash and prune the trash"
	doctorYesOptionHelp      = "Skip the --clean confirmation prompt"
	doctorJSONOptionHelp     = "Output in JSON format"
)

// ParseDoctorArgs 解析 `tnt doctor` 的 argv。
// `--format` 是根选项，这里同样尊重 `tnt doctor --format json`，
// 而不是静默按文本输出（与 TS 的根选项陷阱一致）。
func ParseDoctorArgs(args []string) DoctorOptions {
	options := DoctorOptions{}
	for index := 0; index < len(args); index++ {
		arg := args[index]
		switch {
		case arg == "--clean":
			options.Clean = true
		case arg == "--yes":
			options.Yes = true
		case arg == "--json":
			options.JSON = true
		case arg == "--format" && index+1 < len(args):
			index++
			if args[index] == "json" {
				options.JSON = true
			}
		case strings.HasPrefix(arg, "--format="):
			if strings.TrimPrefix(arg, "--format=") == "json" {
				options.JSON = true
			}
		}
	}
	return options
}

// RunDoctorCLI 是 doctor 子命令的入口处理器。
func RunDoctorCLI(args []string, stdout, stderr io.Writer) int {
	options := ParseDoctorArgs(args)
	options.Write = func(text string) { _, _ = io.WriteString(stdout, text+"\n") }
	if _, err := DoctorCommand(options); err != nil {
		_, _ = io.WriteString(stderr, err.Error()+"\n")
		return 1
	}
	return 0
}
