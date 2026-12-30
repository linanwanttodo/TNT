// core 已保存 workflow 存储（core/workflow/saved.go，与 IDE 宿主共用）的
// CLI 绑定：提供 CLI 的目录根——项目 `.tnt/workflows/`、全局
// `<globalDir>/workflows/`（遵守 TNT_GLOBAL_DIR）——并按键把 core 报出的校验
// 错误本地化。所有文件行为都在 core；本模块不另起第二套实现。
//
// 来源：core/workflow/savedDefaults.ts
package workflow

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// DefaultSavedWorkflowDirs 返回 CLI 的项目 / 全局 workflow 目录根。
func DefaultSavedWorkflowDirs() SavedWorkflowDirs {
	return SavedWorkflowDirs{
		ProjectDir:    filepath.Join(util.WorkspaceRoot(nil), ".tnt", "workflows"),
		GlobalDirPath: filepath.Join(util.GlobalDir(""), "workflows"),
	}
}

// LocalizedText 优先取 i18n 字典里的 key；字典缺 key（workflow.* 尚未补进
// Go 字典）时保留 TS 的英文原文并做 {name} 插值。
// 待补 key：workflow.invalidName / workflow.metaNameMismatch 等 workflow.* 全部 key。
func LocalizedText(key string, english string, params map[string]any) string {
	if i18n.HasKey(key) {
		return i18n.T(key, params)
	}
	text := english
	for name, value := range params {
		text = strings.ReplaceAll(text, "{"+name+"}", fmt.Sprint(value))
	}
	return text
}

// localize 把 core 的校验错误按 CLI 的 locale 重新抛出。
func localize[T any](run func() (T, error)) (T, error) {
	value, err := run()
	if err != nil {
		var savedErr *SavedWorkflowError
		if errors.As(err, &savedErr) {
			switch savedErr.Code {
			case SavedErrInvalidName:
				return value, errors.New(LocalizedText(
					"workflow.invalidName",
					`Invalid workflow name "{name}": use letters, digits, ".", "_" or "-", starting with a letter or digit.`,
					map[string]any{"name": savedErr.WorkflowName},
				))
			case SavedErrMetaNameMismatch:
				return value, errors.New(LocalizedText(
					"workflow.metaNameMismatch",
					`Workflow meta.name "{metaName}" does not match the file name "{name}.ts"; rename one of them.`,
					map[string]any{"metaName": savedErr.MetaName, "name": savedErr.WorkflowName},
				))
			}
		}
	}
	return value, err
}

// WorkflowRunsDir 返回运行账本目录（与全局已保存脚本并列，每次运行一个
// JSONL）。无参时用全局目录。
func WorkflowRunsDir(globalDirPath ...string) string {
	if len(globalDirPath) > 0 {
		return WorkflowRunsDirFor(globalDirPath[0])
	}
	return WorkflowRunsDirFor(util.GlobalDir(""))
}

// AssertWorkflowName 校验名称，错误按 CLI locale 本地化。
func AssertWorkflowNameLocalized(name string) (string, error) {
	return localize(func() (string, error) { return AssertWorkflowName(name) })
}

// ListSavedWorkflowsDefault 列出默认目录下的已保存 workflow。
func ListSavedWorkflowsDefault(dirs ...SavedWorkflowDirs) []SavedWorkflow {
	return ListSavedWorkflows(resolveDirs(dirs))
}

// ReadSavedWorkflowDefault 读取默认目录下的已保存 workflow。
func ReadSavedWorkflowDefault(name string, dirs ...SavedWorkflowDirs) (*SavedWorkflowWithScript, error) {
	return localize(func() (*SavedWorkflowWithScript, error) {
		return ReadSavedWorkflow(name, resolveDirs(dirs))
	})
}

// SaveWorkflowDefault 保存到默认目录。
func SaveWorkflowDefault(name string, script string, scope SavedWorkflowScope, options SaveWorkflowOptions, dirs ...SavedWorkflowDirs) (*SavedWorkflow, error) {
	return localize(func() (*SavedWorkflow, error) {
		return SaveWorkflow(name, script, scope, resolveDirs(dirs), options)
	})
}

func resolveDirs(dirs []SavedWorkflowDirs) SavedWorkflowDirs {
	if len(dirs) > 0 {
		return dirs[0]
	}
	return DefaultSavedWorkflowDirs()
}
