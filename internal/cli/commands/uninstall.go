// `tnt uninstall`：默认只移除已安装的 CLI 程序并保留用户数据；
// `--purge` / `--all` 额外删除配置与所有本地会话，需要二次确认并列出将删除的内容。
//
// 来源：extensions/cli/src/commands/uninstall.ts
package commands

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/storage"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// UninstallCommandOptions 是 uninstall 命令的入参。
type UninstallCommandOptions struct {
	storage.UninstallOptions
	All     bool
	Yes     bool
	JSON    bool
	Write   func(text string)
	Confirm func(question string) (string, error)
	IsTTY   *bool
}

// UninstallOutcome 是 uninstall 命令的结果。
type UninstallOutcome struct {
	Plan              storage.UninstallPlan    `json:"plan"`
	Executed          bool                     `json:"executed"`
	NeedsConfirmation bool                     `json:"needsConfirmation"`
	Result            *storage.UninstallResult `json:"result,omitempty"`
}

// UninstallCommand 执行卸载流程并返回结果。
func UninstallCommand(options UninstallCommandOptions) (UninstallOutcome, error) {
	write := options.Write
	if write == nil {
		write = func(text string) { fmt.Println(text) }
	}
	purge := options.Purge || options.All
	root := options.Root
	if root == "" {
		root = coreutil.GetTntGlobalPath()
	}
	plan := storage.PlanUninstall(storage.UninstallOptions{
		Root:     root,
		Home:     options.Home,
		Platform: options.Platform,
		Env:      options.Env,
		Purge:    purge,
	})
	outcome := UninstallOutcome{Plan: plan}

	if !options.Yes {
		interactive := false
		if !options.JSON {
			if options.IsTTY != nil {
				interactive = *options.IsTTY
			} else {
				interactive = stdinIsTTY()
			}
		}
		if !interactive {
			outcome.NeedsConfirmation = true
			write(storage.FormatUninstallPlan(plan))
			write("\nRefusing to uninstall without confirmation: stdin is not a TTY. " +
				"Re-run with --yes to apply this plan.")
			return outcome, nil
		}
		ask := options.Confirm
		if ask == nil {
			ask = promptLine
		}
		write(storage.FormatUninstallPlan(plan))
		firstQuestion := "\nUninstall the TNT CLI program (keeping your data)? [y/N] "
		if purge {
			firstQuestion = "\nUninstall TNT and delete all local data? [y/N] "
		}
		first, err := ask(firstQuestion)
		if err != nil {
			return outcome, err
		}
		if !yesAnswerPattern.MatchString(strings.TrimSpace(first)) {
			outcome.NeedsConfirmation = true
			write("Aborted; nothing was changed.")
			return outcome, nil
		}
		if purge {
			second, err := ask(fmt.Sprintf(
				"This permanently deletes %s (%d files, %d bytes), including "+
					"settings, API keys, sessions and the index. Type 'delete' to continue: ",
				plan.DataRoot, plan.DataFileCount, plan.DataBytes,
			))
			if err != nil {
				return outcome, err
			}
			if strings.ToLower(strings.TrimSpace(second)) != "delete" {
				outcome.NeedsConfirmation = true
				write("Aborted; nothing was changed.")
				return outcome, nil
			}
		}
	}

	result := storage.RunUninstall(plan, false)
	outcome.Executed = true
	outcome.Result = &result
	if options.JSON {
		payload := struct {
			Plan   storage.UninstallPlan   `json:"plan"`
			Result storage.UninstallResult `json:"result"`
		}{Plan: plan, Result: result}
		encoded, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			return outcome, err
		}
		write(string(encoded))
		return outcome, nil
	}
	if len(result.Removed) == 0 && len(result.Errors) == 0 {
		write("Nothing to uninstall: no installed CLI program or data was found.")
	} else {
		for _, removed := range result.Removed {
			write("removed " + removed.Kind + ": " + removed.Path)
		}
	}
	for _, uninstallError := range result.Errors {
		write("error: " + uninstallError.Path + ": " + uninstallError.Message)
	}
	if plan.Purge {
		write("Purged all local data under " + plan.DataRoot + ".")
	} else {
		write(fmt.Sprintf(
			"Kept local data under %s (%d files, %d bytes). Run `tnt uninstall --purge` to delete it.",
			plan.DataRoot, plan.DataFileCount, plan.DataBytes,
		))
	}
	return outcome, nil
}
