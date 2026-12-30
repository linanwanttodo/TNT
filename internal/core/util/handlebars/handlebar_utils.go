// Handlebars 模板辅助：注册 helper、把 {{filepath}} 占位符替换为字母后读取文件内容、
// 解析 helper 占位结果。Go 侧用最小 mustache 解析器替代 JS handlebars 依赖。
//
// 来源：core/util/handlebars/handlebarUtils.ts
package handlebars

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"

	"github.com/google/uuid"
)

// HelperDelegate 是模板 helper 的实现：接收参数，返回要渲染的文本。
type HelperDelegate func(args ...any) string

// NamedHelper 是 helper 名字与实现的配对（对应 TS 的 [string, HelperDelegate]）。
type NamedHelper struct {
	Name   string
	Helper HelperDelegate
}

var mustachePattern = regexp.MustCompile(`\{\{\s*([^{}]+?)\s*\}\}`)

// convertToLetter 把 1 起始的序号转成 a、b、…、z、aa…（与 TS 一致）。
func convertToLetter(num int) string {
	result := ""
	for num > 0 {
		remainder := (num - 1) % 26
		result = string(rune('a'+remainder)) + result
		num = (num - 1) / 26
	}
	return result
}

// RegisterHelpers 建立 helper 名到实现的映射；渲染时由 RenderTemplatedString 调用。
func RegisterHelpers(helpers []NamedHelper) map[string]HelperDelegate {
	registered := make(map[string]HelperDelegate, len(helpers))
	for _, entry := range helpers {
		registered[entry.Name] = entry.Helper
	}
	return registered
}

// PrepareTemplatedFilepaths 把非 input、非 helper 的 {{name}} 视为相对文件路径，
// 替换成单字母占位符并预读内容放进 templateData；失败的路径写入错误占位文案。
// 返回处理后的模板、模板数据、实际使用到的上下文 provider 名字。
func PrepareTemplatedFilepaths(
	template string,
	inputData map[string]string,
	ctxProviderNames []string,
	readFile func(filepath string) (string, error),
	getUriFromPath func(path string) (string, bool),
) (string, map[string]string, []string) {
	ctxProviderSet := make(map[string]struct{}, len(ctxProviderNames))
	for _, name := range ctxProviderNames {
		ctxProviderSet[name] = struct{}{}
	}

	type entry struct {
		letter   string
		filepath string
	}
	var entries []entry
	var requiredContextProviders []string
	requiredSeen := map[string]struct{}{}
	withLetterKeys := template
	letterIndex := 1

	// 对应 TS 遍历模板 AST 的 MustacheStatement：每个出现都独立分配字母。
	for _, match := range mustachePattern.FindAllStringSubmatch(template, -1) {
		expr := strings.TrimSpace(match[1])
		fields := strings.Fields(expr)
		if len(fields) == 0 {
			continue
		}
		original := fields[0]
		if strings.EqualFold(original, "input") {
			continue
		}
		if _, isProvider := ctxProviderSet[original]; isProvider {
			if _, seen := requiredSeen[original]; !seen {
				requiredSeen[original] = struct{}{}
				requiredContextProviders = append(requiredContextProviders, original)
			}
			continue
		}
		letter := convertToLetter(letterIndex)
		entries = append(entries, entry{letter: letter, filepath: original})
		placeholder := regexp.MustCompile(`\{\{\s*` + regexp.QuoteMeta(original) + `\s*\}\}`)
		withLetterKeys = replaceFirst(withLetterKeys, placeholder, "{{"+letter+"}}")
		letterIndex++
	}

	templateData := make(map[string]string, len(inputData)+len(entries))
	for key, value := range inputData {
		templateData[key] = value
	}

	for _, item := range entries {
		uri, ok := "", false
		if getUriFromPath != nil {
			uri, ok = getUriFromPath(item.filepath)
		}
		if !ok || uri == "" {
			fmt.Fprintf(os.Stderr, "Error reading file in prompt file %s: File not found: %s\n", item.filepath, item.filepath)
			templateData[item.letter] = fmt.Sprintf("[Error reading file %q]", item.filepath)
			continue
		}
		contents, err := readFile(uri)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error reading file in prompt file %s: %v\n", item.filepath, err)
			templateData[item.letter] = fmt.Sprintf("[Error reading file %q]", item.filepath)
			continue
		}
		templateData[item.letter] = contents
	}

	return withLetterKeys, templateData, requiredContextProviders
}

func replaceFirst(source string, pattern *regexp.Regexp, replacement string) string {
	loc := pattern.FindStringIndex(source)
	if loc == nil {
		return source
	}
	return source[:loc[0]] + replacement + source[loc[1]:]
}

// renderMustache 用最小 mustache 语义渲染模板：
//   - {{name}} 查 templateData；
//   - {{helper args...}} 调用已注册 helper，结果存进 pending 并以 __id__ 占位。
func renderMustache(template string, data map[string]string, helpers map[string]HelperDelegate, pending map[string]string) string {
	return mustachePattern.ReplaceAllStringFunc(template, func(match string) string {
		sub := mustachePattern.FindStringSubmatch(match)
		if sub == nil {
			return match
		}
		expr := strings.TrimSpace(sub[1])
		fields := strings.Fields(expr)
		if len(fields) == 0 {
			return ""
		}
		if len(fields) == 1 {
			if value, ok := data[expr]; ok {
				return value
			}
		}
		helper, ok := helpers[fields[0]]
		if !ok || helper == nil {
			return ""
		}
		args := make([]any, 0, len(fields)-1)
		for _, arg := range fields[1:] {
			args = append(args, arg)
		}
		result := helper(args...)
		id := uuid.NewString()
		pending[id] = result
		return "__" + id + "__"
	})
}

// ResolveHelperPromises 把渲染结果中的 __id__ 占位替换为 helper 的实际输出。
func ResolveHelperPromises(renderedString string, results map[string]string) string {
	ids := make([]string, 0, len(results))
	for id := range results {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		renderedString = strings.ReplaceAll(renderedString, "__"+id+"__", results[id])
	}
	return renderedString
}
