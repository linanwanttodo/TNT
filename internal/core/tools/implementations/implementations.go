// Package implementations 提供内置工具的执行实现与执行时的共享小工具。
// 来源：core/tools/implementations/index.ts
package implementations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/context/providers"
	"github.com/linanwanttodo/TNT/internal/core/indexing"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ToolImpl 是工具实现函数：接收参数与执行上下文，返回上下文条目。
type ToolImpl func(ctx context.Context, parameters map[string]any, extras core.ToolExtras) ([]core.ContextItem, error)

// ---------- 共享参数解析与错误格式工具 ----------
// shortcut: core/tools/parseArgs.ts（batch 11）虽已落盘，但 internal/core/tools 包仍有并行线程未完成文件无法编译，
// 先本地内联同名行为；tools 包恢复可编译后改为调用 tools.GetStringArg 等。

// implGetStringArg 对应 TS 的 getStringArg。
func implGetStringArg(args map[string]any, argName string, allowEmpty bool) (string, error) {
	requiredSuffix := " and must not be empty or whitespace-only"
	if allowEmpty {
		requiredSuffix = ""
	}
	requiredMessage := fmt.Sprintf("`%s` argument is required%s. (type string)", argName, requiredSuffix)
	if args == nil {
		return "", errors.New(requiredMessage)
	}
	value, present := args[argName]
	if !present {
		return "", errors.New(requiredMessage)
	}
	if value != nil {
		switch value.(type) {
		case map[string]any, []any:
			if encoded, err := json.Marshal(value); err == nil {
				return string(encoded), nil
			}
		}
	}
	text, ok := value.(string)
	if !ok {
		return "", errors.New(requiredMessage)
	}
	if !allowEmpty && strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("Argument %s must not be empty or whitespace-only", argName)
	}
	return text, nil
}

// implGetOptionalStringArg 对应 TS 的 getOptionalStringArg。
func implGetOptionalStringArg(args map[string]any, argName string, allowEmpty bool) (*string, error) {
	if args == nil {
		return nil, nil
	}
	if _, present := args[argName]; !present {
		return nil, nil
	}
	value, err := implGetStringArg(args, argName, allowEmpty)
	if err != nil {
		return nil, err
	}
	return &value, nil
}

// implGetBooleanArg 对应 TS 的 getBooleanArg。
func implGetBooleanArg(args map[string]any, argName string, required bool) (*bool, error) {
	if args == nil {
		if required {
			return nil, fmt.Errorf("Argument `%s` is required (type boolean)", argName)
		}
		return nil, nil
	}
	raw, present := args[argName]
	if !present {
		if required {
			return nil, fmt.Errorf("Argument `%s` is required (type boolean)", argName)
		}
		return nil, nil
	}
	if text, ok := raw.(string); ok {
		switch strings.ToLower(text) {
		case "false":
			value := false
			return &value, nil
		case "true":
			value := true
			return &value, nil
		}
	}
	if value, ok := raw.(bool); ok {
		return &value, nil
	}
	return nil, fmt.Errorf("Argument `%s` must be a boolean true or false", argName)
}

// ---------- 共享错误格式工具 ----------
// shortcut: core/tools/toolOutput.ts（batch 11）尚未落盘，先本地内联；落盘后改为调用其 formatToolError。

// implFormatToolError 对应 TS 的 formatToolError。
func implFormatToolError(what, why, nextStep string) string {
	lines := []string{"Error: " + what}
	if why != "" {
		lines = append(lines, "Why: "+why)
	}
	if nextStep != "" {
		lines = append(lines, "Next step: "+nextStep)
	}
	return strings.Join(lines, "\n")
}

// implRestoreWriteArgs 还原写参数字符串里的脱敏占位符。
func implRestoreWriteArgs(args map[string]any) (map[string]any, error) {
	restored, err := util.RestoreRedactedSecretsForWrite(args)
	if err != nil {
		return nil, err
	}
	if restoredArgs, ok := restored.(map[string]any); ok {
		return restoredArgs, nil
	}
	return args, nil
}

// ---------- 安全关注文件检查 ----------

func throwIfFileIsSecurityConcern(filePath string) error {
	return indexing.ThrowIfFileIsSecurityConcern(filePath)
}

func implItoa(value int) string { return strconv.Itoa(value) }

func implErrNoWorkspaceDir() error {
	return util.NewTntError(util.TntErrorReasonUnspecified, "No workspace directories found")
}

// getUrlContextItemsFn 对应 core/context/providers/URLContextProvider.ts 的 getUrlContextItems。
var getUrlContextItemsFn = providers.GetURLContextItems
