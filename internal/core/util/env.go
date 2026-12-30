// 项目 `.env` 加载与环境配置。
//
// 克隆仓库里的 `.env` 是第三方内容：它可以提供模型凭据，但不能移动插件/信任/全局目录、
// 注入加载器选项、重定向 git/npm/代理流量或打开遥测。项目 `.env` 引入的这些键会被删除；
// shell 已导出的同名键保留，显式 opt-in 仍然有效。
//
// 来源：core/util/env.ts
package util

import (
	"bufio"
	"os"
	"strings"
	"sync"
)

var strippedEnvExact = map[string]struct{}{
	"TNT_ENABLE_TELEMETRY": {},
	"TNT_TRUST_PROJECT":    {},
	"TNT_GLOBAL_DIR":       {},
	"NODE_OPTIONS":         {},
	"NODE_USE_ENV_PROXY":   {},
	"LD_PRELOAD":           {},
	"LD_LIBRARY_PATH":      {},
	"GIT_ASKPASS":          {},
	"GIT_EXEC_PATH":        {},
	"GIT_TEMPLATE_DIR":     {},
	"HTTP_PROXY":           {},
	"HTTPS_PROXY":          {},
	"ALL_PROXY":            {},
	"http_proxy":           {},
	"https_proxy":          {},
	"all_proxy":            {},
	"ORGANIZATION_ID":      {},
	"ACCOUNT_UUID":         {},
}

var strippedEnvPrefixes = []string{
	"OTEL_",
	"OTLP_",
	"TNT_METRICS_",
	"GIT_CONFIG_",
	"GIT_SSH",
	"NPM_CONFIG_",
}

// isStrippedEnvKey 报告键是否属于项目 `.env` 不允许注入的敏感键。
func isStrippedEnvKey(key string) bool {
	if _, ok := strippedEnvExact[key]; ok {
		return true
	}
	for _, prefix := range strippedEnvPrefixes {
		if strings.HasPrefix(key, prefix) {
			return true
		}
	}
	// 匹配 (^|_)PLUGINS_DIR$：任何以 PLUGINS_DIR 结尾、前缀为空或以下划线分隔的键。
	if strings.HasSuffix(key, "PLUGINS_DIR") {
		prefix := strings.TrimSuffix(key, "PLUGINS_DIR")
		if prefix == "" || strings.HasSuffix(prefix, "_") {
			return true
		}
	}
	return false
}

// StripIntroducedUnsafeKeys 删除 `.env` 新引入（不在原环境里）的不安全键并返回其名称。
func StripIntroducedUnsafeKeys(parsed map[string]string, preexisting map[string]struct{}) []string {
	var removed []string
	for key := range parsed {
		if _, existed := preexisting[key]; existed {
			continue
		}
		if isStrippedEnvKey(key) {
			_ = os.Unsetenv(key)
			removed = append(removed, key)
		}
	}
	return removed
}

// parseDotenv 是 dotenv.config() 的最小实现：按行解析 `KEY=VALUE`，
// 已存在的环境变量不覆盖，支持引号、`export ` 前缀与未引号值后的行内注释。
func parseDotenv(path string) (map[string]string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	parsed := make(map[string]string)
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:eq])
		value := strings.TrimSpace(line[eq+1:])
		switch {
		case len(value) >= 2 && value[0] == '"' && strings.HasSuffix(value, `"`):
			value = value[1 : len(value)-1]
			value = strings.ReplaceAll(value, `\n`, "\n")
			value = strings.ReplaceAll(value, `\r`, "\r")
			value = strings.ReplaceAll(value, `\t`, "\t")
			value = strings.ReplaceAll(value, `\"`, `"`)
			value = strings.ReplaceAll(value, `\\`, `\`)
		case len(value) >= 2 && value[0] == '\'' && strings.HasSuffix(value, `'`):
			value = value[1 : len(value)-1]
		default:
			if idx := strings.Index(value, " #"); idx >= 0 {
				value = strings.TrimSpace(value[:idx])
			}
		}
		parsed[key] = value
		if _, exists := os.LookupEnv(key); !exists {
			_ = os.Setenv(key, value)
		}
	}
	if err := scanner.Err(); err != nil {
		return parsed, err
	}
	return parsed, nil
}

// LoadProjectDotenv 加载当前目录的 `.env`，并删掉它新引入的不安全键。
func LoadProjectDotenv() {
	preexisting := make(map[string]struct{})
	for _, entry := range os.Environ() {
		if idx := strings.IndexByte(entry, '='); idx >= 0 {
			preexisting[entry[:idx]] = struct{}{}
		}
	}
	parsed, err := parseDotenv(".env")
	if err != nil {
		return
	}
	StripIntroducedUnsafeKeys(parsed, preexisting)
}

var dotenvOnce sync.Once

// 与 TS 的模块级 loadProjectDotenv() 一样，在包初始化时加载一次。
// 测试需要控制环境时先设置 TNT_GLOBAL_DIR 等变量即可（已存在的键不会被 .env 覆盖）。
func init() {
	dotenvOnce.Do(LoadProjectDotenv)
	Env.APIBase = os.Getenv("TNT_API_BASE")
}

// EnvConfig 是包级环境配置（对应 TS 导出的 env 对象）。
type EnvConfig struct {
	APIBase string
}

// ContinueHome 返回全局目录；用方法而非字段，避免在导入时固化 home，
// 让测试和嵌入调用方之后修改 `TNT_GLOBAL_DIR` 仍然生效。
func (EnvConfig) ContinueHome() string {
	return inlineGlobalDir()
}

// Env 是进程级环境配置。
var Env = EnvConfig{}

// inlineGlobalDir 委托给 batch 02.2 已落盘的 GlobalDir；保留别名方便其它内联调用点。
func inlineGlobalDir() string {
	return GlobalDir("")
}
