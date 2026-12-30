// 记忆文件写入：slug 生成、frontmatter 渲染、目录边界与团队名校验。
// frontmatter 由这里生成而不是模型，保证 /memory add 与模型写入的记忆完全一致。
//
// 来源：core/memory/write.ts
package memory

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// MaxSlugTokens 是 slug 最多保留的词数。
const MaxSlugTokens = 6

var (
	slugNonAlnumRe = regexp.MustCompile(`[^a-z0-9]+`)
	slugEdgesRe    = regexp.MustCompile(`^-+|-+$`)
)

// Slugify 取文本开头的若干词生成 slug；没有可用词时返回 "memory"。
func Slugify(text string) string {
	lowered := strings.ToLower(text)
	replaced := slugNonAlnumRe.ReplaceAllString(lowered, "-")
	trimmed := slugEdgesRe.ReplaceAllString(replaced, "")
	words := make([]string, 0)
	for _, word := range strings.Split(trimmed, "-") {
		if word == "" {
			continue
		}
		words = append(words, word)
		if len(words) >= MaxSlugTokens {
			break
		}
	}
	if len(words) == 0 {
		return "memory"
	}
	return strings.Join(words, "-")
}

// NewMemory 是写入一条新记忆的输入。
type NewMemory struct {
	Description string
	Body        string
	Type        MemoryType
	Tags        []string
	// Supersedes 是被本条替代的 slug。
	Supersedes []string
	// Source 是记忆来源，例如 `session:<id>`。
	Source string
	// Created 是首次写入日期；为空时取 now。
	Created string
	Now     time.Time
}

var (
	// 冒号加空格、起始指示符或结尾空格都会改变 YAML 解析结果。
	yamlLeadingIndicatorRe = regexp.MustCompile(`^[\s>|*&!%@` + "`" + `'"#\-?:,\][{}]`)
	yamlNeedsQuoteRe       = regexp.MustCompile(`: |\s$|#`)
	yamlNonStringValueRe   = regexp.MustCompile(`(?i)^(?:true|false|yes|no|on|off|null|~|-?\d+(?:\.\d+)?(?:e[+-]?\d+)?|\.inf|\.nan|\d{4}-\d{2}-\d{2}.*)$`)
)

func yamlScalar(value string) string {
	needsQuotes := value == "" ||
		yamlLeadingIndicatorRe.MatchString(value) ||
		yamlNeedsQuoteRe.MatchString(value) ||
		yamlNonStringValueRe.MatchString(value)
	if !needsQuotes {
		return value
	}
	escaped := strings.ReplaceAll(value, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `"` + escaped + `"`
}

// FormattedMemory 是格式化结果；Content 为 nil 表示存在问题、不能写入。
type FormattedMemory struct {
	Content  *string
	Problems []string
}

// FormatMemoryFile 渲染一个记忆文件。正文超限时拒绝而不是截断。
func FormatMemoryFile(memory NewMemory) FormattedMemory {
	problems := make([]string, 0)
	description := strings.TrimSpace(whitespaceRe.ReplaceAllString(memory.Description, " "))
	if description == "" {
		problems = append(problems, "a memory needs a description")
	}
	if strings.TrimSpace(memory.Body) == "" {
		problems = append(problems, "a memory needs a body")
	}
	bodyLen := utf8.RuneCountInString(memory.Body)
	if bodyLen > MaxMemoryBodyChars {
		problems = append(problems, "the body is "+strconv.Itoa(bodyLen)+" characters, over the "+strconv.Itoa(MaxMemoryBodyChars)+" limit; split it into one memory per fact")
	}
	if len(problems) > 0 {
		return FormattedMemory{Problems: problems}
	}

	now := memory.Now
	if now.IsZero() {
		now = time.Now()
	}
	date := IsoDateOf(now)

	tags := make([]string, 0, len(memory.Tags))
	for _, tag := range memory.Tags {
		if slug := Slugify(tag); slug != "" {
			tags = append(tags, slug)
		}
	}
	supersedes := make([]string, 0, len(memory.Supersedes))
	for _, slug := range memory.Supersedes {
		if cleaned := SlugOf(slug); cleaned != "" {
			supersedes = append(supersedes, cleaned)
		}
	}
	source := strings.TrimSpace(whitespaceRe.ReplaceAllString(memory.Source, " "))

	lines := []string{
		"---",
		"description: " + yamlScalar(description),
		"type: " + string(memory.Type),
		"created: " + valueOr(memory.Created, date),
		"updated: " + date,
	}
	if len(tags) > 0 {
		lines = append(lines, "tags: ["+strings.Join(tags, ", ")+"]")
	}
	if len(supersedes) > 0 {
		lines = append(lines, "supersedes: ["+strings.Join(supersedes, ", ")+"]")
	}
	if source != "" {
		lines = append(lines, "source: "+yamlScalar(source))
	}
	lines = append(lines, "---", strings.TrimSpace(memory.Body), "")
	content := strings.Join(lines, "\n")
	return FormattedMemory{Content: &content, Problems: problems}
}

func valueOr(value, fallback string) string {
	if value != "" {
		return value
	}
	return fallback
}

// FindLocation 按作用域（team 还需匹配团队名）查找记忆目录。
func FindLocation(locations []MemoryLocation, scope MemoryScope, team string) (MemoryLocation, bool) {
	for _, location := range locations {
		if location.Scope == scope && (scope != MemoryScopeTeam || location.Team == team) {
			return location, true
		}
	}
	return MemoryLocation{}, false
}

// MemoryFilePath 返回一条记忆在指定目录下的文件路径。
func MemoryFilePath(location MemoryLocation, slug string) string {
	return filepath.Join(location.Dir, slug+".md")
}

// IsWithinMemoryDir 报告写入路径是否落在指定记忆目录内部（防止路径穿越）。
func IsWithinMemoryDir(dir, candidate string) bool {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	absCandidate, err := filepath.Abs(candidate)
	if err != nil {
		return false
	}
	relative, err := filepath.Rel(absDir, absCandidate)
	if err != nil {
		return false
	}
	return relative != "" && relative != "." && !strings.HasPrefix(relative, "..") && !filepath.IsAbs(relative)
}

var safeTeamNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// IsSafeTeamName 报告团队名是否可以安全地拼进目录路径。
func IsSafeTeamName(team string) bool {
	return safeTeamNameRe.MatchString(team) && !strings.Contains(team, "..")
}
