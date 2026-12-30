// 发往模型的文本中的凭据脱敏：按格式/环境变量/键值规则替换为占位符，
// 并保存占位符到原值的映射，供工具参数还原使用。
//
// 来源：core/util/secretRedaction.ts
package util

import (
	"crypto/rand"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/dlclark/regexp2/v2"
)

// SecretRedactionHit 是一种规则的命中次数。
type SecretRedactionHit struct {
	Type  string `json:"type"`
	Count int    `json:"count"`
}

// SecretRedactionResult 是脱敏结果。
type SecretRedactionResult struct {
	Text string
	Hits []SecretRedactionHit
}

const (
	vaultLimit               = 1000
	secretPlaceholderPattern = `\[REDACTED:[a-z0-9_]+:[a-z0-9]+\]`
)

var secretPlaceholderRe = regexp.MustCompile(secretPlaceholderPattern)

var (
	vaultMu            sync.Mutex
	secretVault        = make(map[string]string)
	valueToPlaceholder = make(map[string]string)
	vaultOrder         = make([]string, 0)
	placeholderCounter = 0
	vaultNonce         = randomVaultNonce()
)

func randomVaultNonce() string {
	const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		return "000000"
	}
	out := make([]byte, 6)
	for i, b := range buf {
		out[i] = alphabet[int(b)%len(alphabet)]
	}
	return string(out)
}

// ClearSecretRedactionVault 清空占位符映射（测试与会话重置用）。
func ClearSecretRedactionVault() {
	vaultMu.Lock()
	defer vaultMu.Unlock()
	secretVault = make(map[string]string)
	valueToPlaceholder = make(map[string]string)
	vaultOrder = vaultOrder[:0]
	placeholderCounter = 0
}

func processEnvMap() map[string]string {
	env := make(map[string]string)
	for _, entry := range os.Environ() {
		if idx := strings.IndexByte(entry, '='); idx >= 0 {
			env[entry[:idx]] = entry[idx+1:]
		}
	}
	return env
}

func resolveEnv(env map[string]string) map[string]string {
	if env == nil {
		return processEnvMap()
	}
	return env
}

// IsSecretRedactionEnabled 检查 TNT_REDACT_SECRETS 开关（0/false/off 关闭）。
func IsSecretRedactionEnabled(env map[string]string) bool {
	resolved := resolveEnv(env)
	value := strings.ToLower(strings.TrimSpace(resolved["TNT_REDACT_SECRETS"]))
	return value != "0" && value != "false" && value != "off"
}

var extraSecretKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)

func extraSecretKeys(env map[string]string) []string {
	raw := env["TNT_REDACT_SECRET_KEYS"]
	if raw == "" {
		return nil
	}
	keys := make([]string, 0)
	for _, key := range strings.Split(raw, ",") {
		trimmed := strings.TrimSpace(key)
		if trimmed != "" && extraSecretKeyPattern.MatchString(trimmed) {
			keys = append(keys, trimmed)
		}
	}
	return keys
}

func placeholderFor(secretType, secret string) string {
	vaultMu.Lock()
	defer vaultMu.Unlock()
	if existing, ok := valueToPlaceholder[secret]; ok {
		return existing
	}
	placeholderCounter++
	placeholder := fmt.Sprintf("[REDACTED:%s:%s%s]", secretType, vaultNonce, strconv.FormatInt(int64(placeholderCounter), 36))
	if len(vaultOrder) >= vaultLimit {
		oldest := vaultOrder[0]
		vaultOrder = vaultOrder[1:]
		if oldSecret, ok := secretVault[oldest]; ok {
			delete(valueToPlaceholder, oldSecret)
		}
		delete(secretVault, oldest)
	}
	secretVault[placeholder] = secret
	valueToPlaceholder[secret] = placeholder
	vaultOrder = append(vaultOrder, placeholder)
	return placeholder
}

type secretRule struct {
	ruleType string
	start    *regexp2.Regexp
	mid      *regexp2.Regexp
	accept   func(secret string, groups map[string]string, match string, segment []rune, offset int) bool
}

func compileSecretRegex(pattern string, options regexp2.RegexOptions) *regexp2.Regexp {
	return regexp2.MustCompile(pattern, regexp2.RegexOptions(options))
}

// anchoredToMidLine 把行首锚点 ^ 改成真实换行后的 lookbehind。
func anchoredToMidLine(source string) string {
	if strings.Contains(source, "(?<prefix>^") {
		return strings.Replace(source, "(?<prefix>^", "(?<prefix>(?<=\\n)", 1)
	}
	if strings.HasPrefix(source, "^") {
		return "(?<=\\n)" + source[1:]
	}
	return source
}

// isSourceDeclaration 判断匹配位置是否在 `export const UPPER_SNAKE =` 声明行，
// 避免把代码里的常量值误当凭据。
func isSourceDeclaration(segment []rune, offset int, prefix string) bool {
	if offset > len(segment) {
		offset = len(segment)
	}
	lineStart := 0
	for i := offset - 1; i >= 0; i-- {
		if segment[i] == '\n' || segment[i] == '\r' {
			lineStart = i + 1
			break
		}
	}
	before := string(segment[lineStart:offset]) + prefix
	withoutToolPrefix := toolLinePrefixRe.ReplaceAllString(before, "")
	return sourceDeclarationRe.MatchString(withoutToolPrefix)
}

var toolLinePrefixRe = regexp.MustCompile(`^[ \t]*(?:(?:\d+\t)|(?:\S+:\d+:)|(?:\+|-))?[ \t]*`)
var sourceDeclarationRe = regexp.MustCompile(`^(?:export\s+)?(?:const|let|var)\s+[A-Z][A-Z0-9_]*\s*=\s*$`)

const linePrefixPattern = `(?:[ \t]*(?:(?:\d+\t)|(?:\S+:\d+:)|(?:\+|-))?[ \t]*(?:export[ \t]+)?)`

func buildSecretRules(env map[string]string) []secretRule {
	extra := extraSecretKeys(env)
	extraAlt := ""
	extraEnvAlt := ""
	if len(extra) > 0 {
		escaped := make([]string, len(extra))
		escapedUpper := make([]string, len(extra))
		for i, key := range extra {
			escaped[i] = regexp.QuoteMeta(key)
			escapedUpper[i] = regexp.QuoteMeta(strings.ToUpper(key))
		}
		extraAlt = "|" + strings.Join(escaped, "|")
		extraEnvAlt = "|" + strings.Join(escapedUpper, "|")
	}
	keyAlt := `api[_-]?key|auth[_-]?token|access[_-]?token|refresh[_-]?token|session[_-]?token|client[_-]?secret|private[_-]?key|secret|password|passwd|token|credential` + extraAlt
	envKeyAlt := `[A-Z0-9_]{0,64}(?:API[_-]?KEY|TOKEN|SECRET|PASSWORD|PASSWD|CREDENTIAL|PRIVATE[_-]?KEY` + extraEnvAlt + `)[A-Z0-9_]{0,64}`

	makeRule := func(secretType, source string, options regexp2.RegexOptions, accept func(string, map[string]string, string, []rune, int) bool) secretRule {
		start := compileSecretRegex(source, options)
		mid := start
		if options&regexp2.Multiline != 0 {
			mid = compileSecretRegex(anchoredToMidLine(source), options)
		}
		return secretRule{ruleType: secretType, start: start, mid: mid, accept: accept}
	}

	rules := []secretRule{
		makeRule("private_key", `(?<secret>-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z0-9 ]*PRIVATE KEY-----)`, 0, nil),
		makeRule("bearer_token", `\b(?<prefix>Bearer[ \t]+)(?<secret>(?=[A-Za-z0-9._~+/=-]*(?:\d|[+/=]))[A-Za-z0-9._~+/=-]{8,})`, regexp2.IgnoreCase, nil),
		makeRule("basic_auth", `\b(?<prefix>(?:Basic|Token)[ \t]+)(?<secret>(?=[A-Za-z0-9._~+/=-]*(?:\d|[+/=]))[A-Za-z0-9._~+/=-]{12,})`, 0, nil),
		makeRule("api_key", `\b(?<secret>(?:sk|rk|pk)-[A-Za-z0-9_-]{8,})\b`, 0, nil),
		makeRule("github_token", `\b(?<secret>(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{20,})\b`, 0, nil),
		makeRule("github_token", `\b(?<secret>github_pat_[A-Za-z0-9_]{20,})\b`, 0, nil),
		makeRule("aws_access_key", `\b(?<secret>(?:AKIA|ASIA)[0-9A-Z]{16})\b`, 0, nil),
		makeRule("google_api_key", `\b(?<secret>AIza[0-9A-Za-z_-]{35})\b`, 0, nil),
		makeRule("slack_token", `\b(?<secret>xox[baprs]-[A-Za-z0-9-]{10,})\b`, 0, nil),
		makeRule("npm_token", `\b(?<secret>npm_[A-Za-z0-9]{30,})\b`, 0, nil),
		makeRule("jwt", `\b(?<secret>eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,})\b`, 0, nil),
		makeRule("url_password", `\b(?<prefix>[a-z][a-z0-9+.-]*:\/\/[^:\s/@]+:)(?<secret>[^@\s/]+)(?<suffix>@)`, regexp2.IgnoreCase, nil),
		makeRule("query_secret", `(?<prefix>[?&](?:api[_-]?key|key|token|access_token|refresh_token|secret|password|auth|signature|sig)=)(?<secret>[^&\s"'#]+)`, regexp2.IgnoreCase, nil),
		makeRule("env_secret",
			`(?<prefix>^`+linePrefixPattern+`(?<key>`+envKeyAlt+`)[ \t]*=[ \t]*)(?<quote>["'])(?<secret>(?!\{|\$|\[REDACTED:)[^"'\r\n]+)(?<suffix>\k<quote>)`,
			regexp2.Multiline, nil),
		makeRule("env_secret",
			`(?<prefix>^`+linePrefixPattern+`(?<key>`+envKeyAlt+`)[ \t]*=[ \t]*)(?<secret>(?!\{|\$|\[REDACTED:|true\b|false\b|null\b|undefined\b)[^\s"'#]+)`,
			regexp2.Multiline, nil),
		makeRule("key_value_secret",
			`(?<![A-Za-z0-9_.-])(?<prefix>["']?(?:[A-Za-z0-9_.-]{0,64}(?:`+keyAlt+`))(?![A-Za-z0-9_])["']?[ \t]*[:=][ \t]*)(?<quote>["'])(?<secret>(?!\{|\$|\[REDACTED:)[^"'\r\n]{4,})(?<suffix>\k<quote>)`,
			regexp2.IgnoreCase, func(secret string, groups map[string]string, _ string, segment []rune, offset int) bool {
				return !isSourceDeclaration(segment, offset, groups["prefix"])
			}),
		makeRule("yaml_secret",
			`(?<prefix>^`+linePrefixPattern+`(?:-[ \t]+)?(?:`+keyAlt+`)(?![A-Za-z0-9_])[ \t]*:[ \t]+)(?<secret>(?!\{|\$|\[REDACTED:|true\b|false\b|null\b|undefined\b)[^\s"'#]+)`,
			regexp2.IgnoreCase|regexp2.Multiline, func(secret string, _ map[string]string, _ string, _ []rune, _ int) bool {
				return !yamlSecretRejectRe.MatchString(secret)
			}),
	}

	sensitiveEnvName := regexp.MustCompile(`(?i)(?:API[_-]?KEY|TOKEN|SECRET|PASSWORD|PASSWD|CREDENTIAL|PRIVATE[_-]?KEY)`)
	extraUpper := make(map[string]struct{}, len(extra))
	for _, key := range extra {
		extraUpper[strings.ToUpper(key)] = struct{}{}
	}
	extraEnvValueRe := regexp.MustCompile(`(?i)^(?:true|false|null|undefined)$`)

	envKeys := make([]string, 0, len(env))
	for key := range env {
		envKeys = append(envKeys, key)
	}
	sort.Strings(envKeys)
	for _, name := range envKeys {
		value := env[name]
		if len(value) < 8 {
			continue
		}
		_, isExtra := extraUpper[strings.ToUpper(name)]
		if !sensitiveEnvName.MatchString(name) && !isExtra {
			continue
		}
		if strings.HasPrefix(name, "TNT_REDACT_") {
			continue
		}
		if strings.HasPrefix(value, "[REDACTED:") || extraEnvValueRe.MatchString(value) {
			continue
		}
		rules = append(rules, makeRule("env_value", `(?<secret>`+regexp.QuoteMeta(value)+`)`, 0, nil))
	}
	return rules
}

var yamlSecretRejectRe = regexp.MustCompile(`[.()[\]{}]`)

// replaceOutsidePlaceholders 只在既有占位符之间的片段上执行替换，避免二次扫描占位符。
func replaceOutsidePlaceholders(text string, replace func(segment string, isLineStart bool) string) string {
	var out strings.Builder
	last := 0
	segmentStartsLine := func(start int) bool {
		return start == 0 || text[start-1] == '\n' || text[start-1] == '\r'
	}
	for _, loc := range secretPlaceholderRe.FindAllStringIndex(text, -1) {
		out.WriteString(replace(text[last:loc[0]], segmentStartsLine(last)))
		out.WriteString(text[loc[0]:loc[1]])
		last = loc[1]
	}
	out.WriteString(replace(text[last:], segmentStartsLine(last)))
	return out.String()
}

func groupText(m *regexp2.Match, name string) string {
	group := m.GroupByName(name)
	if group == nil || len(group.Captures) == 0 {
		return ""
	}
	return group.String()
}

func applySecretRule(segment string, rule secretRule, isLineStart bool) (string, int) {
	runes := []rune(segment)
	re := rule.mid
	if isLineStart {
		re = rule.start
	}
	match, err := re.FindStringMatch(segment)
	if err != nil || match == nil {
		return segment, 0
	}
	var out strings.Builder
	last := 0
	count := 0
	for match != nil {
		start := match.RuneIndex
		end := start + match.RuneLength
		if start < last || end > len(runes) {
			break
		}
		out.WriteString(string(runes[last:start]))
		secret := groupText(match, "secret")
		matched := string(runes[start:end])
		groups := map[string]string{
			"prefix": groupText(match, "prefix"),
			"quote":  groupText(match, "quote"),
			"suffix": groupText(match, "suffix"),
		}
		if secret == "" || (rule.accept != nil && !rule.accept(secret, groups, matched, runes, start)) {
			out.WriteString(matched)
		} else {
			placeholder := placeholderFor(rule.ruleType, secret)
			count++
			out.WriteString(groups["prefix"])
			out.WriteString(groups["quote"])
			out.WriteString(placeholder)
			out.WriteString(groups["suffix"])
		}
		last = end
		next, nextErr := re.FindNextMatch(match)
		if nextErr != nil {
			break
		}
		match = next
	}
	out.WriteString(string(runes[last:]))
	return out.String(), count
}

// RedactSecretsForModel 按规则顺序脱敏文本；env 为 nil 时读取当前进程环境。
func RedactSecretsForModel(text string, env map[string]string) SecretRedactionResult {
	if text == "" {
		return SecretRedactionResult{Text: text, Hits: []SecretRedactionHit{}}
	}
	resolvedEnv := resolveEnv(env)
	if !IsSecretRedactionEnabled(resolvedEnv) {
		return SecretRedactionResult{Text: text, Hits: []SecretRedactionHit{}}
	}

	hits := make(map[string]int)
	hitOrder := make([]string, 0)
	redacted := text
	for _, rule := range buildSecretRules(resolvedEnv) {
		count := 0
		redacted = replaceOutsidePlaceholders(redacted, func(segment string, isLineStart bool) string {
			replaced, n := applySecretRule(segment, rule, isLineStart)
			count += n
			return replaced
		})
		if count > 0 {
			if _, seen := hits[rule.ruleType]; !seen {
				hitOrder = append(hitOrder, rule.ruleType)
			}
			hits[rule.ruleType] += count
		}
	}

	resultHits := make([]SecretRedactionHit, 0, len(hitOrder))
	for _, hitType := range hitOrder {
		resultHits = append(resultHits, SecretRedactionHit{Type: hitType, Count: hits[hitType]})
	}
	return SecretRedactionResult{Text: redacted, Hits: resultHits}
}

// RedactToolResultForModel 脱敏工具结果，并在有命中时记录类型与次数。
func RedactToolResultForModel(text string, toolName string) string {
	result := RedactSecretsForModel(text, nil)
	if len(result.Hits) > 0 {
		hitSummaries := make([]string, len(result.Hits))
		for i, hit := range result.Hits {
			hitSummaries[i] = fmt.Sprintf("%s:%d", hit.Type, hit.Count)
		}
		fields := map[string]any{"hits": hitSummaries}
		if toolName != "" {
			fields["toolName"] = toolName
		}
		Logger.Info("Redacted secrets in tool output", fields)
	}
	return result.Text
}

func restoreStringWithVault(value string) string {
	return secretPlaceholderRe.ReplaceAllStringFunc(value, func(placeholder string) string {
		vaultMu.Lock()
		secret, ok := secretVault[placeholder]
		vaultMu.Unlock()
		if !ok {
			return placeholder
		}
		return secret
	})
}

func restoreValue(value any) any {
	switch v := value.(type) {
	case string:
		return restoreStringWithVault(v)
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = restoreValue(item)
		}
		return out
	case []string:
		out := make([]string, len(v))
		for i, item := range v {
			out[i] = restoreStringWithVault(item)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, entry := range v {
			out[key] = restoreValue(entry)
		}
		return out
	case map[string]string:
		out := make(map[string]string, len(v))
		for key, entry := range v {
			out[key] = restoreStringWithVault(entry)
		}
		return out
	default:
		return value
	}
}

// RestoreRedactedSecrets 把文本/嵌套结构里的占位符还原为原值；未知占位符原样保留。
func RestoreRedactedSecrets(value any) any {
	return restoreValue(value)
}

// RestoreRedactedSecretsForWrite 还原写/编辑参数中的占位符；遇到本进程不认识的
// 占位符时拒绝，避免把占位符原样写进文件。
func RestoreRedactedSecretsForWrite(value any) (any, error) {
	if HasUnknownSecretPlaceholder(value) {
		return nil, fmt.Errorf("The edit contains a redacted secret placeholder whose value is not available in this session. Re-read the file so the current value is shown, then repeat the edit without the placeholder.")
	}
	return RestoreRedactedSecrets(value), nil
}

// HasUnknownSecretPlaceholder 判断值中是否存在本进程已不认识的脱敏占位符。
func HasUnknownSecretPlaceholder(value any) bool {
	switch v := value.(type) {
	case string:
		for _, placeholder := range secretPlaceholderRe.FindAllString(v, -1) {
			vaultMu.Lock()
			_, ok := secretVault[placeholder]
			vaultMu.Unlock()
			if !ok {
				return true
			}
		}
		return false
	case []any:
		for _, item := range v {
			if HasUnknownSecretPlaceholder(item) {
				return true
			}
		}
		return false
	case []string:
		for _, item := range v {
			if HasUnknownSecretPlaceholder(item) {
				return true
			}
		}
		return false
	case map[string]any:
		for _, entry := range v {
			if HasUnknownSecretPlaceholder(entry) {
				return true
			}
		}
		return false
	case map[string]string:
		for _, entry := range v {
			if HasUnknownSecretPlaceholder(entry) {
				return true
			}
		}
		return false
	default:
		return false
	}
}
