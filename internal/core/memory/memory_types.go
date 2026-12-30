// 记忆（memory）文件的数据模型与 frontmatter 解析。
// 每条记忆是一个带 YAML frontmatter 的 markdown 文件；召回只读 frontmatter，
// 正文只在真正注入时读取。无 frontmatter 或解析失败的文件退化为 legacy 记忆。
//
// 来源：core/memory/memoryTypes.ts
package memory

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/markdown"
)

// MEMORY_TYPES：封闭的类型列表，避免写入方各自发明名字导致无法过滤。
const (
	MemoryTypeUser      MemoryType = "user"
	MemoryTypeFeedback  MemoryType = "feedback"
	MemoryTypeProject   MemoryType = "project"
	MemoryTypeReference MemoryType = "reference"
)

// MemoryTypes 是 MEMORY_TYPES 的切片形式。
var MemoryTypes = []MemoryType{
	MemoryTypeUser,
	MemoryTypeFeedback,
	MemoryTypeProject,
	MemoryTypeReference,
}

// MemoryType 是记忆的封闭类型。
type MemoryType string

// MemoryHeaderType 包含记忆类型加上 legacy（无 frontmatter 的旧文件）。
type MemoryHeaderType string

// MemoryHeaderTypeLegacy 是旧文件的退化类型。
const MemoryHeaderTypeLegacy MemoryHeaderType = "legacy"

const (
	MemoryHeaderTypeUser      MemoryHeaderType = MemoryHeaderType(MemoryTypeUser)
	MemoryHeaderTypeFeedback  MemoryHeaderType = MemoryHeaderType(MemoryTypeFeedback)
	MemoryHeaderTypeProject   MemoryHeaderType = MemoryHeaderType(MemoryTypeProject)
	MemoryHeaderTypeReference MemoryHeaderType = MemoryHeaderType(MemoryTypeReference)
)

// MemoryScope 是记忆来源范围，决定谁可以读它。
type MemoryScope string

const (
	MemoryScopeGlobal  MemoryScope = "global"
	MemoryScopeProject MemoryScope = "project"
	MemoryScopeTeam    MemoryScope = "team"
)

// MaxMemoryBodyChars 是记忆正文写入上限：超过就拒绝而不是截断成半句话。
const MaxMemoryBodyChars = 4000

// MemoryHeader 是记忆的 frontmatter 元数据。
type MemoryHeader struct {
	// Slug 是去掉 .md 的文件名，也是召回行里的 id。
	Slug     string
	FilePath string
	Scope    MemoryScope
	// Team 只在 team 作用域下存在。
	Team        string
	Type        MemoryHeaderType
	Description string
	Tags        []string
	// Updated 是最后修改日期（YYYY-MM-DD）。
	Updated string
	Created string
	// Expires 是记忆过期日期，过期后不再注入。
	Expires string
	// Supersedes 是被本条记忆替代的 slug，它们会被归档而不是召回。
	Supersedes []string
	// Source 是记忆来源，例如 `session:<id>`。
	Source  string
	MtimeMs float64
	Bytes   int64
}

// MemoryEntry 是带正文的完整记忆。
type MemoryEntry struct {
	MemoryHeader
	Body string
}

// MemoryFileInput 是解析一个记忆文件所需的输入。
type MemoryFileInput struct {
	FilePath string
	Scope    MemoryScope
	Team     string
	MtimeMs  float64
	Bytes    int64
}

var isoDateRe = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})`)

// ToISODate 把日期值规范为 YYYY-MM-DD；非法值返回空串（对应 TS 的 undefined）。
// 日期按日历天比较，不按时刻比较，避免时区导致跨天漂移。
func ToISODate(value any) string {
	if t, ok := value.(time.Time); ok {
		if t.IsZero() {
			return ""
		}
		return t.UTC().Format("2006-01-02")
	}
	if ptr, ok := value.(*time.Time); ok && ptr != nil {
		return ptr.UTC().Format("2006-01-02")
	}
	s, ok := value.(string)
	if !ok {
		return ""
	}
	match := isoDateRe.FindStringSubmatch(strings.TrimSpace(s))
	if match == nil {
		return ""
	}
	month := 0
	day := 0
	fmt.Sscanf(match[2], "%d", &month)
	fmt.Sscanf(match[3], "%d", &day)
	if month < 1 || month > 12 || day < 1 || day > 31 {
		return ""
	}
	return match[1] + "-" + match[2] + "-" + match[3]
}

// IsoDateOf 返回时刻对应的 UTC 日历日期。
func IsoDateOf(instant time.Time) string {
	return instant.UTC().Format("2006-01-02")
}

// isoDateOfMillis 是 IsoDateOf 的毫秒时间戳版本（文件 mtime）。
func isoDateOfMillis(mtimeMs float64) string {
	return IsoDateOf(time.UnixMilli(int64(mtimeMs)))
}

// DaysBetween 返回两个 ISO 日期之间的整天数；未来日期按 0 计。
func DaysBetween(from, to string) int {
	start, err := time.Parse("2006-01-02T15:04:05Z", from+"T00:00:00Z")
	if err != nil {
		// 与 JS Date.parse 接受的宽松格式保持兼容：只取日期前缀。
		start, err = time.Parse("2006-01-02", from)
		if err != nil {
			return 0
		}
	}
	end, err := time.Parse("2006-01-02T15:04:05Z", to+"T00:00:00Z")
	if err != nil {
		end, err = time.Parse("2006-01-02", to)
		if err != nil {
			return 0
		}
	}
	days := int(end.Sub(start).Hours() / 24)
	if end.Before(start) && days == 0 {
		return 0
	}
	if days > 0 {
		return days
	}
	return 0
}

func stringList(value any) []string {
	switch v := value.(type) {
	case string:
		parts := strings.Split(v, ",")
		out := make([]string, 0, len(parts))
		for _, part := range parts {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				out = append(out, trimmed)
			}
		}
		return out
	case []string:
		out := make([]string, 0, len(v))
		for _, part := range v {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				out = append(out, trimmed)
			}
		}
		return out
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			switch part := item.(type) {
			case string:
				if trimmed := strings.TrimSpace(part); trimmed != "" {
					out = append(out, trimmed)
				}
			case int, int64, uint64, float64:
				if trimmed := strings.TrimSpace(fmt.Sprint(part)); trimmed != "" {
					out = append(out, trimmed)
				}
			}
		}
		return out
	default:
		return []string{}
	}
}

// IsMemoryType 报告值是否属于封闭的记忆类型列表。
func IsMemoryType(value string) bool {
	for _, t := range MemoryTypes {
		if string(t) == value {
			return true
		}
	}
	return false
}

func isMemoryTypeValue(value any) (MemoryType, bool) {
	s, ok := value.(string)
	if !ok || !IsMemoryType(s) {
		return "", false
	}
	return MemoryType(s), true
}

func firstLine(text string) string {
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		runes := []rune(line)
		if len(runes) > 200 {
			return string(runes[:200])
		}
		return line
	}
	return ""
}

var mdSuffixRe = regexp.MustCompile(`(?i)\.md$`)

// SlugOf 返回文件路径对应的 slug（去掉目录与 .md 后缀）。
func SlugOf(filePath string) string {
	name := filePath
	if idx := strings.LastIndexAny(filePath, `/\`); idx >= 0 {
		name = filePath[idx+1:]
	}
	return mdSuffixRe.ReplaceAllString(name, "")
}

// ParseMemory 解析一个记忆文件。frontmatter 解析失败时按 legacy 处理，
// 用首行作为描述、mtime 作为 age，保证目录里的文件不会静默消失。
func ParseMemory(content string, input MemoryFileInput) MemoryEntry {
	raw, markdownBody := markdown.ParseMarkdownRule(content)
	if raw == nil {
		raw = markdown.RuleFrontmatter{}
	}
	slug := SlugOf(input.FilePath)
	body := strings.TrimSpace(markdownBody)
	fallbackUpdated := isoDateOfMillis(input.MtimeMs)

	headerType := MemoryHeaderTypeLegacy
	if t, ok := isMemoryTypeValue(raw["type"]); ok {
		headerType = MemoryHeaderType(t)
	}

	description := ""
	if rawDesc, ok := raw["description"].(string); ok && strings.TrimSpace(rawDesc) != "" {
		description = strings.TrimSpace(rawDesc)
	} else {
		description = firstLine(body)
	}

	updated := ToISODate(raw["updated"])
	if updated == "" {
		updated = fallbackUpdated
	}

	supersedesRaw := stringList(raw["supersedes"])
	supersedes := make([]string, 0, len(supersedesRaw))
	for _, value := range supersedesRaw {
		supersedes = append(supersedes, SlugOf(value))
	}

	entry := MemoryEntry{
		MemoryHeader: MemoryHeader{
			Slug:        slug,
			FilePath:    input.FilePath,
			Scope:       input.Scope,
			Team:        input.Team,
			Type:        headerType,
			Description: description,
			Tags:        stringList(raw["tags"]),
			Updated:     updated,
			Created:     ToISODate(raw["created"]),
			Expires:     ToISODate(raw["expires"]),
			Supersedes:  supersedes,
			MtimeMs:     input.MtimeMs,
			Bytes:       input.Bytes,
		},
		Body: body,
	}
	if source, ok := raw["source"].(string); ok && strings.TrimSpace(source) != "" {
		entry.Source = strings.TrimSpace(source)
	}
	return entry
}
