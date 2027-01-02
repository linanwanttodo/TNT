// `tnt uninstall`：默认只移除已安装的 CLI 程序并保留用户数据；
// `--purge` / `--all` 额外删除配置与所有本地会话，需要二次确认并列出将删除的内容。
//
// 来源：extensions/cli/src/commands/uninstall.ts
package commands

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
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
			write(i18n.T("uninstall.refuseNonTTY", nil))
			return outcome, nil
		}
		ask := options.Confirm
		if ask == nil {
			ask = promptLine
		}
		write(storage.FormatUninstallPlan(plan))
		firstQuestion := i18n.T("uninstall.confirmProgram", nil)
		if purge {
			firstQuestion = i18n.T("uninstall.confirmPurge", nil)
		}
		first, err := ask(firstQuestion)
		if err != nil {
			return outcome, err
		}
		if !yesAnswerPattern.MatchString(strings.TrimSpace(first)) {
			outcome.NeedsConfirmation = true
			write(i18n.T("uninstall.aborted", nil))
			return outcome, nil
		}
		if purge {
			second, err := ask(i18n.T("uninstall.confirmTypeDelete", map[string]any{"root": plan.DataRoot, "files": plan.DataFileCount, "bytes": plan.DataBytes}))
			if err != nil {
				return outcome, err
			}
			if strings.ToLower(strings.TrimSpace(second)) != "delete" {
				outcome.NeedsConfirmation = true
				write(i18n.T("uninstall.aborted", nil))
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
		write(i18n.T("uninstall.nothing", nil))
	} else {
		for _, removed := range result.Removed {
			write(i18n.T("uninstall.removed", map[string]any{"kind": removed.Kind, "path": removed.Path}))
		}
	}
	for _, uninstallError := range result.Errors {
		write(i18n.T("uninstall.errorLine", map[string]any{"path": uninstallError.Path, "message": uninstallError.Message}))
	}
	if plan.Purge {
		write(i18n.T("uninstall.purged", map[string]any{"root": plan.DataRoot}))
	} else {
		write(i18n.T("uninstall.kept", map[string]any{"root": plan.DataRoot, "files": plan.DataFileCount, "bytes": plan.DataBytes}))
	}
	return outcome, nil
}
