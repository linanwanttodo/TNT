// Package implementations 提供内置工具的执行实现与执行时的共享小工具。
// 来源：core/tools/implementations/index.ts
package implementations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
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
// shortcut: core/indexing/ignore.ts（batch 12）尚未落盘，先按 TS 的 DEFAULT_SECURITY_IGNORE_* 规则本地内联最小实现；
// 落盘后改为调用 indexing.ThrowIfFileIsSecurityConcern。

var securityIgnoreFilePatterns = []string{
	"*.env", "*.env.*", ".env*", "config.json", "config.yaml", "config.yml", "settings.json", "appsettings.json", "appsettings.*.json",
	"*.key", "*.pem", "*.p12", "*.pfx", "*.crt", "*.cer", "*.jks", "*.keystore", "*.truststore",
	"*.db", "*.sqlite", "*.sqlite3", "*.mdb", "*.accdb",
	"*.secret", "*.secrets", "auth.json", "*.token",
	"*.bak", "*.backup", "*.old", "*.orig",
	"docker-compose.override.yml", "docker-compose.override.yaml",
	"id_rsa", "id_dsa", "id_ecdsa", "id_ed25519", "*.ppk", "*.gpg",
}

var securityIgnoreDirPatterns = []string{
	".env", "env", ".aws", ".gcp", ".azure", ".kube", ".docker",
	"secrets", ".secrets", "private", ".private", "certs", "certificates", "keys", ".ssh", ".gnupg", ".gpg",
	"tmp/secrets", "temp/secrets", ".tmp",
}

// isSecurityConcern 判断路径是否命中安全关注的文件名或目录。
func isSecurityConcern(filePathOrURI string) bool {
	if filePathOrURI == "" {
		return false
	}
	filepathLike := util.LocalPathOrUriToPath(filePathOrURI)
	normalized := strings.ReplaceAll(filepathLike, "\\", "/")
	segments := strings.Split(normalized, "/")
	if len(segments) == 0 {
		return false
	}
	basename := segments[len(segments)-1]
	for _, pattern := range securityIgnoreFilePatterns {
		if matched, err := path.Match(pattern, basename); err == nil && matched {
			return true
		}
	}
	for _, pattern := range securityIgnoreDirPatterns {
		patternSegments := strings.Split(pattern, "/")
		for start := 0; start+len(patternSegments) <= len(segments); start++ {
			match := true
			for offset, patternSegment := range patternSegments {
				if segments[start+offset] != patternSegment {
					match = false
					break
				}
			}
			if match {
				return true
			}
		}
	}
	return false
}

func throwIfFileIsSecurityConcern(filePath string) error {
	if isSecurityConcern(filePath) {
		return util.NewTntError(
			util.TntErrorReasonFileIsSecurityConcern,
			fmt.Sprintf("Reading or Editing %s is not allowed because it is a security concern. Do not attempt to read or edit this file in any way.", filePath),
		)
	}
	return nil
}

// throwIfFileExceedsHalfOfContext 在内容超过模型一半上下文时拒绝读取。
// shortcut: core/tools/implementations/readFileLimit.ts（batch 10 其他子批次）尚未落盘，先本地内联；落盘后改为调用其实现。
func throwIfFileExceedsHalfOfContext(filepath, content string, model core.ILLM) error {
	if model == nil {
		return nil
	}
	contextLength := 0
	if withLength, ok := model.(interface{ ContextLength() int }); ok {
		contextLength = withLength.ContextLength()
	}
	if contextLength <= 0 {
		return nil
	}
	tokens := model.CountTokens(content)
	tokenLimit := contextLength / 2
	if tokens > tokenLimit {
		return util.NewTntError(
			util.TntErrorReasonFileTooLarge,
			implFormatToolError(
				fmt.Sprintf("File %s is too large (%d tokens vs %d token limit).", filepath, tokens, tokenLimit),
				"reading the whole file would exceed half of the context window",
				"read a range with offset/limit or start_line/end_line, or search the file with Search for the part you need",
			),
		)
	}
	return nil
}

func implItoa(value int) string { return strconv.Itoa(value) }

func implErrNoWorkspaceDir() error {
	return util.NewTntError(util.TntErrorReasonUnspecified, "No workspace directories found")
}

// getUrlContextItemsFn 对应 core/context/providers/URLContextProvider.ts 的 getUrlContextItems。
// shortcut: URLContextProvider（batch 07）尚未落盘，先以钩子占位；落盘后改为调用 providers.GetUrlContextItems。
var getUrlContextItemsFn = func(ctx context.Context, query string, fetchFn core.FetchFunction) ([]core.ContextItem, error) {
	return nil, errors.New("URL context provider is unavailable until context/providers/URLContextProvider is ported")
}
