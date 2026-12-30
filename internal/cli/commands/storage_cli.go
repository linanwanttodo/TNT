// `tnt storage` 与 `tnt uninstall` 子命令的参数解析与注册。
//
// 来源：extensions/cli/src/commands/storageCli.ts
package commands

import (
	"io"
	"strings"
)

const (
	storageCommandDescription = "Show state directory (~/.tnt) disk usage by category and delete selected categories"
	storageCleanOptionHelp    = "Delete the selected categories (comma separated, or 'all') after confirmation"
	storageYesOptionHelp      = "Skip the --clean confirmation prompt"
	storageJSONOptionHelp     = "Output in JSON format"
	uninstallCommandDesc      = "Remove the installed TNT CLI (keeps your data; --purge deletes config and all data)"
	uninstallPurgeOptionHelp  = "Also delete configuration and all local data (~/.tnt), with a second confirmation"
	uninstallAllOptionHelp    = "Alias for --purge"
	uninstallYesOptionHelp    = "Skip confirmation prompts"
	uninstallJSONOptionHelp   = "Output in JSON format"
)

// ParseStorageArgs 解析 `tnt storage` 的 argv。
func ParseStorageArgs(args []string) StorageOptions {
	options := StorageOptions{}
	for index := 0; index < len(args); index++ {
		arg := args[index]
		switch {
		case arg == "--yes":
			options.Yes = true
		case arg == "--json":
			options.JSON = true
		case arg == "--clean" && index+1 < len(args):
			index++
			options.Clean = args[index]
		case strings.HasPrefix(arg, "--clean="):
			options.Clean = strings.TrimPrefix(arg, "--clean=")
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

// ParseUninstallArgs 解析 `tnt uninstall` 的 argv。
func ParseUninstallArgs(args []string) UninstallCommandOptions {
	options := UninstallCommandOptions{}
	for index := 0; index < len(args); index++ {
		arg := args[index]
		switch {
		case arg == "--purge":
			options.Purge = true
		case arg == "--all":
			options.All = true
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

// RunStorageCLI 是 storage 子命令的入口处理器。
func RunStorageCLI(args []string, stdout, stderr io.Writer) int {
	options := ParseStorageArgs(args)
	options.Write = func(text string) { _, _ = io.WriteString(stdout, text+"\n") }
	if _, err := StorageCommand(options); err != nil {
		_, _ = io.WriteString(stderr, err.Error()+"\n")
		return 1
	}
	return 0
}

// RunUninstallCLI 是 uninstall 子命令的入口处理器。
func RunUninstallCLI(args []string, stdout, stderr io.Writer) int {
	options := ParseUninstallArgs(args)
	options.Write = func(text string) { _, _ = io.WriteString(stdout, text+"\n") }
	if _, err := UninstallCommand(options); err != nil {
		_, _ = io.WriteString(stderr, err.Error()+"\n")
		return 1
	}
	return 0
}

// RegisterStorageCommands 注册 `tnt storage` 与 `tnt uninstall` 两个子命令，
// 并在启动时异步迁移旧版状态布局（与 TS 的动态 import 行为一致）。
func RegisterStorageCommands(register func(name string, handler func(args []string, stdout, stderr io.Writer) int)) {
	go MigrateStorageLayout()
	register("storage", RunStorageCLI)
	register("uninstall", RunUninstallCLI)
}
