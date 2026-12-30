// 密钥引用解析（$env/$secret）与 .env 文本解析。
//
// 来源：core/settings/secrets.ts
package settings

import (
	"regexp"
	"strings"
)

// SecretStorePort 是 $secret 后端端口；Go 侧（共享密钥存储）为同步接口。
type SecretStorePort interface {
	Get(name string) (string, bool)
}

var dotEnvKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
var dotEnvLineSplit = regexp.MustCompile(`\r?\n`)

// ParseDotEnv 解析 .env 文本：KEY=value 行，支持 export、引号与注释。
func ParseDotEnv(text string) map[string]string {
	out := map[string]string{}
	for _, rawLine := range dotEnvLineSplit.Split(text, -1) {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		withoutExport := line
		if strings.HasPrefix(line, "export ") {
			withoutExport = strings.TrimLeft(line[len("export "):], " \t")
		}
		eq := strings.Index(withoutExport, "=")
		if eq <= 0 {
			continue
		}
		key := strings.TrimSpace(withoutExport[:eq])
		if !dotEnvKeyPattern.MatchString(key) {
			continue
		}
		value := strings.TrimSpace(withoutExport[eq+1:])
		if len(value) >= 2 && ((strings.HasPrefix(value, `"`) && strings.HasSuffix(value, `"`)) ||
			(strings.HasPrefix(value, `'`) && strings.HasSuffix(value, `'`))) {
			value = value[1 : len(value)-1]
		} else if comment := strings.Index(value, " #"); comment >= 0 {
			value = strings.TrimRight(value[:comment], " \t")
		}
		out[key] = value
	}
	return out
}

func envRefName(value any) (string, bool) {
	record, ok := asRecord(value)
	if !ok {
		return "", false
	}
	name, ok := record["$env"].(string)
	return name, ok
}

func secretRefName(value any) (string, bool) {
	record, ok := asRecord(value)
	if !ok {
		return "", false
	}
	name, ok := record["$secret"].(string)
	return name, ok
}

// ResolveAPIKeyValue 解析 apiKey：明文直接返回，$env 查环境端口，$secret 查密钥存储端口。
func ResolveAPIKeyValue(value any, env map[string]string, store SecretStorePort) (string, bool) {
	if value == nil {
		return "", false
	}
	if text, ok := value.(string); ok {
		return text, text != ""
	}
	if name, ok := envRefName(value); ok {
		resolved := env[name]
		return resolved, resolved != ""
	}
	if name, ok := secretRefName(value); ok {
		if store == nil {
			return "", false
		}
		resolved, ok := store.Get(name)
		return resolved, ok && resolved != ""
	}
	return "", false
}

// ResolveAPIKeyValueSync 同步解析；$secret 在同步路径下不可用。
func ResolveAPIKeyValueSync(value any, env map[string]string) (string, bool) {
	return ResolveAPIKeyValue(value, env, nil)
}

// ApplySettingsEnv 把设置里的 env 注入目标环境，不覆盖已存在的值；返回实际注入的 key。
func ApplySettingsEnv(env map[string]string, target map[string]string) []string {
	injected := []string{}
	if env == nil {
		return injected
	}
	for key, value := range env {
		if _, exists := target[key]; exists {
			continue
		}
		target[key] = value
		injected = append(injected, key)
	}
	return injected
}
