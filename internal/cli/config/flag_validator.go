// 集中式命令行 flag 校验：为所有命令提供一致的校验规则和错误文案。
//
// 来源：extensions/cli/src/config/flagValidator.ts
package config

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"

	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// ValidationOptions 是根命令与公共 flag 的待校验选项。
// 数值字段用指针区分“未提供”和 0/NaN；Fork 指针区分 undefined 与空串。
type ValidationOptions struct {
	MaxSteps                   *float64
	TimeoutSeconds             *float64
	Fork                       *string
	Format                     string
	OutputSchema               string
	Mode                       string
	PermissionMode             string
	Config                     string
	CommandName                string
	Model                      []string
	MCP                        []string
	Allow                      []string
	Ask                        []string
	Exclude                    []string
	Print                      bool
	Silent                     bool
	Readonly                   bool
	Auto                       bool
	DangerouslySkipPermissions bool
	Resume                     bool
	IsRootCommand              bool
}

// ValidationError 是单条校验失败，带稳定错误码和面向用户的文案。
type ValidationError struct {
	Message string
	Code    string
}

// ValidationResult 是整组校验结果。
type ValidationResult struct {
	IsValid bool
	Errors  []ValidationError
}

// ValidateFormatFlag 校验 --format 只能与 -p/--print 一起使用。
func validateFormatFlag(options ValidationOptions) []ValidationError {
	if options.Format != "" && !options.Print {
		return []ValidationError{{
			Code:    "FORMAT_REQUIRES_PRINT",
			Message: i18n.T("cli.formatRequiresPrint", nil),
		}}
	}
	return nil
}

// validateSilentFlag 校验 --silent 只能与 -p/--print 一起使用。
func validateSilentFlag(options ValidationOptions) []ValidationError {
	if options.Silent && !options.Print {
		return []ValidationError{{
			Code:    "SILENT_REQUIRES_PRINT",
			Message: i18n.T("cli.silentRequiresPrint", nil),
		}}
	}
	return nil
}

// validateOutputSchemaFlag 校验 --output-schema 只能与 -p/--print 一起使用。
func validateOutputSchemaFlag(options ValidationOptions) []ValidationError {
	if options.OutputSchema != "" && !options.Print {
		return []ValidationError{{
			Code:    "OUTPUT_SCHEMA_REQUIRES_PRINT",
			Message: i18n.T("cli.outputSchemaRequiresPrint", nil),
		}}
	}
	return nil
}

// validateFormatValue 校验 format 取值受支持。
func validateFormatValue(options ValidationOptions) []ValidationError {
	if options.Format != "" && !coreconfig.IsOutputFormat(options.Format) {
		formats := make([]string, len(coreconfig.OUTPUT_FORMATS))
		for i, format := range coreconfig.OUTPUT_FORMATS {
			formats[i] = string(format)
		}
		return []ValidationError{{
			Code: "INVALID_FORMAT_VALUE",
			Message: i18n.T("cli.invalidFormat", map[string]any{
				"value":    options.Format,
				"expected": strings.Join(formats, ", "),
			}),
		}}
	}
	return nil
}

// formatNumber 把数值格式化成 JS String() 的可见形式（NaN 保留为 "NaN"）。
func formatNumber(value float64) string {
	if math.IsNaN(value) {
		return "NaN"
	}
	if math.IsInf(value, 1) {
		return "Infinity"
	}
	if math.IsInf(value, -1) {
		return "-Infinity"
	}
	return strconv.FormatFloat(value, 'f', -1, 64)
}

// validateMaxStepsFlag 校验 --max-steps：commander 把非法值转成 NaN，
// 这里明确报错并带上用户输入，避免静默以空错误退出。
func validateMaxStepsFlag(options ValidationOptions) []ValidationError {
	if options.MaxSteps == nil {
		return nil
	}
	value := *options.MaxSteps
	if !math.IsNaN(value) && !math.IsInf(value, 0) && math.Trunc(value) == value && value >= 1 {
		return nil
	}
	return []ValidationError{{
		Code:    "INVALID_MAX_STEPS",
		Message: i18n.T("cli.invalidMaxSteps", map[string]any{"value": formatNumber(value)}),
	}}
}

// validateTimeoutFlag 校验 --request-timeout：仅 headless 有效，0 表示不限时。
func validateTimeoutFlag(options ValidationOptions) []ValidationError {
	if options.TimeoutSeconds == nil {
		return nil
	}
	// 与 --format/--silent/--output-schema 一致，没有 -p 时该限制永远不会生效。
	if !options.Print {
		return []ValidationError{{
			Code:    "REQUEST_TIMEOUT_REQUIRES_PRINT",
			Message: i18n.T("cli.requestTimeoutRequiresPrint", nil),
		}}
	}
	value := *options.TimeoutSeconds
	if !math.IsNaN(value) && !math.IsInf(value, 0) && math.Trunc(value) == value && value >= 0 {
		return nil
	}
	return []ValidationError{{
		Code:    "INVALID_TIMEOUT",
		Message: i18n.T("cli.invalidRequestTimeout", map[string]any{"value": formatNumber(value)}),
	}}
}

// validateModeFlags 校验 --readonly/--auto/--mode 的互斥与取值。
func validateModeFlags(options ValidationOptions) []ValidationError {
	var errors []ValidationError
	if options.Readonly && options.Auto {
		errors = append(errors, ValidationError{
			Code:    "CONFLICTING_MODE_FLAGS",
			Message: i18n.T("cli.conflictingReadonlyAuto", nil),
		})
	}
	if options.Mode != "" {
		if options.Readonly || options.Auto {
			errors = append(errors, ValidationError{
				Code:    "CONFLICTING_MODE_FLAGS",
				Message: i18n.T("cli.modeConflictsWithReadonlyAuto", nil),
			})
		}
		if options.Mode != "agent" && options.Mode != "plan" && options.Mode != "auto" {
			errors = append(errors, ValidationError{
				Code:    "INVALID_MODE",
				Message: i18n.T("cli.invalidMode", map[string]any{"value": options.Mode}),
			})
		}
	}
	return errors
}

// validateSessionFlags 校验会话相关 flag。
func validateSessionFlags(options ValidationOptions) []ValidationError {
	var errors []ValidationError
	if options.Resume && options.Fork != nil {
		errors = append(errors, ValidationError{
			Code:    "CONFLICTING_SESSION_FLAGS",
			Message: i18n.T("cli.conflictingResumeFork", nil),
		})
	}
	if options.Fork != nil && (*options.Fork == "" || strings.TrimSpace(*options.Fork) == "") {
		errors = append(errors, ValidationError{
			Code:    "FORK_REQUIRES_SESSION_ID",
			Message: i18n.T("cli.forkRequiresSessionId", nil),
		})
	}
	return errors
}

// validateConfigPath 只做基础校验；文件存在性由配置加载器给出更具体的错误。
func validateConfigPath(options ValidationOptions) []ValidationError {
	// Go 字段类型固定为 string，等价于 TS 的 typeof check 永远通过。
	_ = options
	return nil
}

// validatePermissionFlags 校验权限工具列表里的空工具名。
func validatePermissionFlags(options ValidationOptions) []ValidationError {
	var errors []ValidationError
	hasBlank := func(list []string) bool {
		for _, tool := range list {
			if strings.TrimSpace(tool) == "" {
				return true
			}
		}
		return false
	}
	if hasBlank(options.Allow) {
		errors = append(errors, ValidationError{
			Code:    "EMPTY_ALLOW_TOOL",
			Message: i18n.T("cli.allowRequiresTool", nil),
		})
	}
	if hasBlank(options.Ask) {
		errors = append(errors, ValidationError{
			Code:    "EMPTY_ASK_TOOL",
			Message: i18n.T("cli.askRequiresTool", nil),
		})
	}
	if hasBlank(options.Exclude) {
		errors = append(errors, ValidationError{
			Code:    "EMPTY_EXCLUDE_TOOL",
			Message: i18n.T("cli.excludeRequiresTool", nil),
		})
	}
	return errors
}

// validatePermissionModeFlag 校验 --permission-mode 取值、bypass 门禁与互斥组合。
func validatePermissionModeFlag(options ValidationOptions) []ValidationError {
	var errors []ValidationError
	value := options.PermissionMode

	var normalized *PermissionMode
	if value != "" {
		normalized = NormalizePermissionMode(value)
		if normalized == nil {
			errors = append(errors, ValidationError{
				Code:    "INVALID_MODE",
				Message: i18n.T("cli.invalidPermissionMode", map[string]any{"value": value}),
			})
		} else if *normalized == PermissionModeBypassPermissions &&
			!options.DangerouslySkipPermissions &&
			os.Getenv("TNT_PERMISSION_MODE") != "bypassPermissions" &&
			os.Getenv("TNT_PERMISSION_MODE") != "yolo" {
			errors = append(errors, ValidationError{
				Code:    "BYPASS_MODE_REQUIRES_FLAG",
				Message: i18n.T("cli.bypassModeRequiresFlag", nil),
			})
		}
	}

	conflicts := (value != "" && (options.Readonly || options.Auto || options.Mode != "")) ||
		(options.DangerouslySkipPermissions &&
			(options.Readonly || options.Auto || options.Mode != "" ||
				(value != "" && (normalized == nil || *normalized != PermissionModeBypassPermissions))))
	if conflicts {
		errors = append(errors, ValidationError{
			Code:    "CONFLICTING_MODE_FLAGS",
			Message: i18n.T("cli.permissionModeConflicts", nil),
		})
	}
	return errors
}

// validatePermissionOverridesWithMode 拒绝在自带策略表的模式下传入 --allow/--ask/--exclude。
func validatePermissionOverridesWithMode(options ValidationOptions) []ValidationError {
	var mode string
	if options.PermissionMode != "" {
		mode = options.PermissionMode
	} else {
		switch options.Mode {
		case "agent":
			mode = "default"
		case "auto":
			mode = "bypassPermissions"
		case "plan":
			mode = "plan"
		default:
			if options.Readonly {
				mode = "plan"
			} else if options.Auto {
				mode = "bypassPermissions"
			}
		}
	}
	if mode == "" || mode == "default" || mode == "auto" {
		return nil
	}

	flags := []string{}
	if len(options.Allow) > 0 {
		flags = append(flags, "--allow")
	}
	if len(options.Ask) > 0 {
		flags = append(flags, "--ask")
	}
	if len(options.Exclude) > 0 {
		flags = append(flags, "--exclude")
	}
	if len(flags) == 0 {
		return nil
	}
	return []ValidationError{{
		Code: "PERMISSION_FLAGS_IGNORED_BY_MODE",
		Message: i18n.T("cli.permissionFlagsWithMode", map[string]any{
			"flags": strings.Join(flags, ", "),
			"mode":  mode,
		}),
	}}
}

// validateHubFlags 拒绝已移除 hub 加载功能的 --model/--mcp。
func validateHubFlags(options ValidationOptions) []ValidationError {
	var errors []ValidationError
	if len(options.Model) > 0 {
		errors = append(errors, ValidationError{
			Code:    "MODEL_FLAG_REMOVED",
			Message: i18n.T("cli.modelFlagRemoved", nil),
		})
	}
	if len(options.MCP) > 0 {
		errors = append(errors, ValidationError{
			Code:    "MCP_FLAG_REMOVED",
			Message: i18n.T("cli.mcpFlagRemoved", nil),
		})
	}
	return errors
}

// ValidateFlags 对选项运行全部校验。
func ValidateFlags(options ValidationOptions) ValidationResult {
	allErrors := []ValidationError{}
	validators := []func(ValidationOptions) []ValidationError{
		validateFormatFlag,
		validateSilentFlag,
		validateOutputSchemaFlag,
		validateFormatValue,
		validateMaxStepsFlag,
		validateTimeoutFlag,
		validateModeFlags,
		validatePermissionModeFlag,
		validateSessionFlags,
		validateConfigPath,
		validatePermissionFlags,
		validatePermissionOverridesWithMode,
		validateHubFlags,
	}
	for _, validator := range validators {
		allErrors = append(allErrors, validator(options)...)
	}
	return ValidationResult{
		IsValid: len(allErrors) == 0,
		Errors:  allErrors,
	}
}

// ServeOptions 是 serve 子命令自己的数值 flag。
type ServeOptions struct {
	Port     *string
	Timeout  *string
	MaxSteps *float64
}

// ValidateServeFlags 校验 serve 子命令的 --port/--timeout/--max-steps。
func ValidateServeFlags(options ServeOptions) ValidationResult {
	errors := []ValidationError{}
	errors = append(errors, validateMaxStepsFlag(ValidationOptions{MaxSteps: options.MaxSteps})...)
	// serve 的 timeout 是 --timeout 字符串，不是 headless 的 --request-timeout 数值字段；
	// 这里保持 TS 的调用形态，只把数值型 Timeout 透传给 validator（结果为空）。
	errors = append(errors, validateTimeoutFlag(ValidationOptions{})...)

	check := func(name string, raw *string, max, min float64) {
		if raw == nil {
			return
		}
		trimmed := strings.TrimSpace(*raw)
		value := 0.0
		if trimmed != "" {
			parsed, parseErr := strconv.ParseFloat(trimmed, 64)
			if parseErr != nil {
				// 非数字（包括 "5m"）一律拒绝。
				errors = append(errors, ValidationError{
					Code:    "INVALID_SERVE_" + strings.ToUpper(name),
					Message: i18n.T("cli.invalidNumericFlag", map[string]any{"name": name, "max": max, "value": *raw}),
				})
				return
			}
			value = parsed
		}
		if math.IsNaN(value) || math.IsInf(value, 0) || math.Trunc(value) != value || value < min || value > max {
			errors = append(errors, ValidationError{
				Code:    "INVALID_SERVE_" + strings.ToUpper(name),
				Message: i18n.T("cli.invalidNumericFlag", map[string]any{"name": name, "max": max, "value": *raw}),
			})
		}
	}
	check("port", options.Port, 65535, 1)
	check("timeout", options.Timeout, 31536000, 0)

	return ValidationResult{IsValid: len(errors) == 0, Errors: errors}
}

// HandleValidationErrors 打印校验错误并返回退出错误。
// TS 原版在这里异步调用 gracefulExit(1) 并以 never 抛出；Go 侧把退出交给调用方处理。
func HandleValidationErrors(errors []ValidationError) error {
	for _, validationError := range errors {
		fmt.Fprint(os.Stderr, validationError.Message+"\n")
	}
	if len(errors) > 1 {
		fmt.Fprint(os.Stderr, "\n"+i18n.T("cli.foundValidationErrors", map[string]any{"count": len(errors)})+"\n")
	}
	return fmt.Errorf("Exiting due to validation errors")
}
