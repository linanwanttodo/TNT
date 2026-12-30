// 确定性记忆排名：纯函数，不调用模型，可用查表单测。
// 权重表达命中价值：description > tag > name；age 是独立有界项，只能给已命中的记忆排序。
//
// 来源：core/memory/recall.ts
package memory

import (
	"math"
	"regexp"
	"sort"
	"strings"
)

const (
	DescriptionHit      = 2.0
	TagHit              = 1.5
	NameHit             = 1.0
	TypeAffinity        = 0.3
	RecencyWeight       = 1.2
	RecencyHalfLifeDays = 45
	// MaxHitsPerField 防止长描述靠重复刷分压过短描述。
	MaxHitsPerField = 3
	// MinScore 以下只是偶发共享词，不值得占一个位置。
	MinScore = 0.5
)

// MemoryProfile 是会话的工作画像。
type MemoryProfile string

const (
	MemoryProfileDefault MemoryProfile = "default"
	MemoryProfilePlan    MemoryProfile = "plan"
	MemoryProfileDebug   MemoryProfile = "debug"
	MemoryProfileReview  MemoryProfile = "review"
)

// RecallQuery 是召回查询。
type RecallQuery struct {
	// Text 是会话上下文：项目路径、团队、目标等自由文本。
	Text    string
	Profile MemoryProfile
}

// ScoredMemory 是带分数的记忆。
type ScoredMemory struct {
	Header MemoryHeader
	Score  float64
	// Relevance 是 description/tag/name 命中分；0 表示未命中。
	Relevance float64
	Matched   []string
	AgeDays   int
}

var profileTypes = map[MemoryProfile][]string{
	MemoryProfileDefault: {},
	MemoryProfilePlan:    {"project"},
	MemoryProfileDebug:   {"feedback", "project"},
	MemoryProfileReview:  {"reference", "project"},
}

func hitsIn(field []string, tokens map[string]struct{}, matched map[string]struct{}) int {
	hits := 0
	for _, token := range field {
		if _, ok := tokens[token]; !ok {
			continue
		}
		matched[token] = struct{}{}
		hits++
		if hits >= MaxHitsPerField {
			break
		}
	}
	return hits
}

// ScoreMemory 计算一条记忆对给定 token 集合的分数。
func ScoreMemory(header MemoryHeader, tokens map[string]struct{}, today string, profile MemoryProfile, fields *MemoryFieldTokens) ScoredMemory {
	perField := FieldTokens(header)
	if fields != nil {
		perField = *fields
	}
	matched := make(map[string]struct{})
	descriptionHits := hitsIn(perField.Description, tokens, matched)
	tagHits := hitsIn(perField.Tags, tokens, matched)
	nameHits := hitsIn(perField.Name, tokens, matched)

	relevance := DescriptionHit*float64(descriptionHits) + TagHit*float64(tagHits) + NameHit*float64(nameHits)

	ageDays := DaysBetween(header.Updated, today)
	recency := RecencyWeight * math.Pow(0.5, float64(ageDays)/RecencyHalfLifeDays)

	affinity := 0.0
	if profile != "" {
		for _, wanted := range profileTypes[profile] {
			if wanted == string(header.Type) {
				affinity = TypeAffinity
				break
			}
		}
	}

	matchedList := make([]string, 0, len(matched))
	for token := range matched {
		matchedList = append(matchedList, token)
	}
	sort.Strings(matchedList)

	score := 0.0
	if relevance != 0 {
		score = relevance + affinity + recency
	}
	return ScoredMemory{
		Header:    header,
		Relevance: relevance,
		Matched:   matchedList,
		AgeDays:   ageDays,
		Score:     score,
	}
}

// RankMemories 返回该查询的匹配记忆，分数高者在前；同分按更新日期、slug 稳定排序。
func RankMemories(index MemoryIndex, query RecallQuery, today string) []ScoredMemory {
	normalized := NormalizeTokens(query.Text, 96)
	if len(normalized) == 0 {
		return []ScoredMemory{}
	}
	tokens := make(map[string]struct{}, len(normalized))
	for _, token := range normalized {
		tokens[token] = struct{}{}
	}

	scored := make([]ScoredMemory, 0)
	for _, slug := range CandidateSlugs(index, normalized) {
		header, ok := index.BySlug[slug]
		if !ok {
			continue
		}
		var fieldsPtr *MemoryFieldTokens
		if fields, ok := index.Fields[slug]; ok {
			f := fields
			fieldsPtr = &f
		}
		result := ScoreMemory(header, tokens, today, query.Profile, fieldsPtr)
		if result.Relevance <= 0 || result.Score < MinScore {
			continue
		}
		scored = append(scored, result)
	}

	sort.SliceStable(scored, func(i, j int) bool {
		a, b := scored[i], scored[j]
		if b.Score != a.Score {
			return b.Score < a.Score
		}
		if a.Header.Updated != b.Header.Updated {
			return a.Header.Updated > b.Header.Updated
		}
		return a.Header.Slug < b.Header.Slug
	})
	return scored
}

// SelectMemories 返回排名前 limit 的记忆；limit <= 0 时返回空。
func SelectMemories(index MemoryIndex, query RecallQuery, today string, limit int) []ScoredMemory {
	if limit <= 0 {
		return []ScoredMemory{}
	}
	ranked := RankMemories(index, query, today)
	if len(ranked) > limit {
		return ranked[:limit]
	}
	return ranked
}

// BuildQueryText 构造用于搜索的文本：项目路径末两段、团队、会话目标。
// 用户消息在构建前缀时还未知，所以用会话上下文，保持召回段落稳定。
func BuildQueryText(cwd, activeTeam, goal string) string {
	segments := make([]string, 0)
	for _, segment := range substringSplitAny(cwd, "/\\") {
		if segment != "" {
			segments = append(segments, segment)
		}
	}
	if len(segments) > 2 {
		segments = segments[len(segments)-2:]
	}
	cleaned := make([]string, 0, len(segments))
	for _, segment := range segments {
		cleaned = append(cleaned, querySegmentRe.ReplaceAllString(segment, " "))
	}
	parts := []string{
		strings.Join(cleaned, " "),
		activeTeam,
		goal,
	}
	filtered := make([]string, 0, len(parts))
	for _, part := range parts {
		if strings.TrimSpace(part) != "" {
			filtered = append(filtered, part)
		}
	}
	return strings.Join(filtered, " ")
}

var querySegmentRe = regexp.MustCompile(`[-_.]`)

func substringSplitAny(text, seps string) []string {
	return strings.FieldsFunc(text, func(r rune) bool {
		return strings.ContainsRune(seps, r)
	})
}
