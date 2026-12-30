// 词法检索索引：停用词过滤、后缀词干化、倒排表与缓存。
// 语料很小（上限 200 条记忆），倒排索引用微秒级回答且可单测，不需要模型调用。
//
// 来源：core/memory/memoryIndex.ts
package memory

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
)

var memoryStopwords = map[string]struct{}{
	"a": {}, "an": {}, "and": {}, "any": {}, "are": {}, "as": {}, "at": {},
	"be": {}, "but": {}, "by": {}, "can": {}, "do": {}, "does": {}, "for": {},
	"from": {}, "has": {}, "how": {}, "if": {}, "in": {}, "into": {}, "is": {},
	"it": {}, "its": {}, "me": {}, "my": {}, "no": {}, "not": {}, "of": {},
	"on": {}, "or": {}, "our": {}, "should": {}, "so": {}, "than": {}, "that": {},
	"the": {}, "their": {}, "then": {}, "there": {}, "these": {}, "they": {},
	"this": {}, "to": {}, "was": {}, "we": {}, "were": {}, "what": {}, "when": {},
	"where": {}, "which": {}, "who": {}, "why": {}, "will": {}, "with": {},
	"you": {}, "your": {},
}

// 最长后缀优先：`ments` 必须在 `s` 之前尝试，否则 commitments 会逐字母丢失。
var stemSuffixes = []string{
	"ments", "ment", "ings", "ing", "ers", "er", "ied", "ies", "ed", "es", "s", "e",
}

const (
	minStem           = 3
	maxDocumentTokens = 64
	MaxActiveMemories = 200
)

var (
	camelLowerDigitRe = regexp.MustCompile(`([a-z0-9])([A-Z])`)
	camelUpperRe      = regexp.MustCompile(`([A-Z]+)([A-Z][a-z])`)
	nonAlnumRe        = regexp.MustCompile(`[^a-z0-9]+`)
)

// TokenWords 把文本拆成小写单词，camelCase 与字母数字边界都算词界。
func TokenWords(text string) []string {
	spaced := camelLowerDigitRe.ReplaceAllString(text, "$1 $2")
	spaced = camelUpperRe.ReplaceAllString(spaced, "$1 $2")
	lowered := strings.ToLower(spaced)
	parts := nonAlnumRe.Split(lowered, -1)
	words := make([]string, 0, len(parts))
	for _, word := range parts {
		if word != "" {
			words = append(words, word)
		}
	}
	return words
}

// StemToken 只做一次后缀剥离：password 仍是 password，tests 变成 test。
func StemToken(word string) string {
	if len(word) <= minStem {
		return word
	}
	// retries/retried 回到 retry，让复数、过去式与名词形态相遇。
	if strings.HasSuffix(word, "ies") || strings.HasSuffix(word, "ied") {
		stem := word[:len(word)-3]
		if len(stem) >= minStem-1 {
			return stem + "y"
		}
	}
	for _, suffix := range stemSuffixes {
		if !strings.HasSuffix(word, suffix) {
			continue
		}
		stem := word[:len(word)-len(suffix)]
		if len(stem) < minStem {
			continue
		}
		return stem
	}
	return word
}

// NormalizeTokens 提取去重后的词干 token，并按 limit 截断。
func NormalizeTokens(text string, limit int) []string {
	if limit <= 0 {
		limit = maxDocumentTokens
	}
	tokens := make([]string, 0)
	seen := make(map[string]struct{})
	for _, word := range TokenWords(text) {
		if _, stop := memoryStopwords[word]; stop {
			continue
		}
		if len(word) == 1 && word[0] >= '0' && word[0] <= '9' {
			continue
		}
		stem := StemToken(word)
		if _, dup := seen[stem]; dup {
			continue
		}
		seen[stem] = struct{}{}
		tokens = append(tokens, stem)
		if len(tokens) >= limit {
			break
		}
	}
	return tokens
}

// MemoryIndex 是召回用的内存索引。
type MemoryIndex struct {
	// Headers 只包含活跃记忆，按最新优先排序。
	Headers []MemoryHeader
	// Postings 是词干到携带它的 slug 列表的映射。
	Postings map[string][]string
	BySlug   map[string]MemoryHeader
	// Fields 缓存每条记忆各字段的 token，避免排名时重复分词。
	Fields map[string]MemoryFieldTokens
}

// MemoryFieldTokens 是一条记忆 name/description/tags 的 token 列表。
type MemoryFieldTokens struct {
	Name        []string
	Description []string
	Tags        []string
}

var fieldSlugSeparatorRe = regexp.MustCompile(`[-_]`)

// FieldTokens 在索引时对一个 header 分词一次。
func FieldTokens(header MemoryHeader) MemoryFieldTokens {
	return MemoryFieldTokens{
		Name:        NormalizeTokens(fieldSlugSeparatorRe.ReplaceAllString(header.Slug, " "), maxDocumentTokens),
		Description: NormalizeTokens(header.Description, maxDocumentTokens),
		Tags:        NormalizeTokens(strings.Join(header.Tags, " "), maxDocumentTokens),
	}
}

// IndexableText 只包含 frontmatter 字段；正文是散文，索引它会让长记忆匹配一切。
func IndexableText(header MemoryHeader) string {
	return header.Slug + " " + header.Description + " " + strings.Join(header.Tags, " ")
}

// BuildMemoryIndex 按 slug 去重建倒排索引，headers 按最新优先排序。
func BuildMemoryIndex(headers []MemoryHeader) MemoryIndex {
	sorted := make([]MemoryHeader, len(headers))
	copy(sorted, headers)
	sort.SliceStable(sorted, func(i, j int) bool {
		return CompareNewestFirst(sorted[i], sorted[j]) < 0
	})

	postings := make(map[string][]string)
	bySlug := make(map[string]MemoryHeader, len(sorted))
	fields := make(map[string]MemoryFieldTokens, len(sorted))

	for _, header := range sorted {
		bySlug[header.Slug] = header
		fields[header.Slug] = FieldTokens(header)
		for _, token := range NormalizeTokens(IndexableText(header), maxDocumentTokens) {
			slugs := postings[token]
			seen := false
			for _, existing := range slugs {
				if existing == header.Slug {
					seen = true
					break
				}
			}
			if !seen {
				postings[token] = append(slugs, header.Slug)
			}
		}
	}

	return MemoryIndex{Headers: sorted, Postings: postings, BySlug: bySlug, Fields: fields}
}

var (
	cachedIndexMu sync.Mutex
	cachedIndex   *struct {
		key   string
		index MemoryIndex
	}
)

func indexKey(headers []MemoryHeader) string {
	var b strings.Builder
	for i, header := range headers {
		if i > 0 {
			b.WriteByte('|')
		}
		b.WriteString(header.FilePath)
		b.WriteByte(':')
		b.WriteString(strconv.FormatFloat(header.MtimeMs, 'f', -1, 64))
		b.WriteByte(':')
		b.WriteString(strconv.FormatInt(header.Bytes, 10))
		b.WriteByte(':')
		b.WriteString(string(header.Type))
		b.WriteByte(':')
		b.WriteString(strconv.Itoa(len([]rune(header.Description))))
	}
	return b.String()
}

// BuildMemoryIndexCached 对相同 headers 返回同一索引；系统消息每轮重建，
// 缓存让未变化的目录扫描不必重复构建倒排表。
func BuildMemoryIndexCached(headers []MemoryHeader) MemoryIndex {
	key := indexKey(headers)
	cachedIndexMu.Lock()
	if cachedIndex != nil && cachedIndex.key == key {
		index := cachedIndex.index
		cachedIndexMu.Unlock()
		return index
	}
	cachedIndexMu.Unlock()
	index := BuildMemoryIndex(headers)
	cachedIndexMu.Lock()
	cachedIndex = &struct {
		key   string
		index MemoryIndex
	}{key: key, index: index}
	cachedIndexMu.Unlock()
	return index
}

// ClearMemoryIndexCache 清空索引缓存。
func ClearMemoryIndexCache() {
	cachedIndexMu.Lock()
	cachedIndex = nil
	cachedIndexMu.Unlock()
}

// CompareNewestFirst 按 updated 降序、slug 升序比较；返回负数表示 a 在前。
func CompareNewestFirst(a, b MemoryHeader) int {
	if a.Updated != b.Updated {
		if a.Updated < b.Updated {
			return 1
		}
		return -1
	}
	if a.Slug != b.Slug {
		if a.Slug < b.Slug {
			return -1
		}
		return 1
	}
	return 0
}

// CandidateSlugs 返回查询 token 的 postings 并集。
func CandidateSlugs(index MemoryIndex, tokens []string) []string {
	seen := make(map[string]struct{})
	slugs := make([]string, 0)
	for _, token := range tokens {
		for _, slug := range index.Postings[token] {
			if _, ok := seen[slug]; ok {
				continue
			}
			seen[slug] = struct{}{}
			slugs = append(slugs, slug)
		}
	}
	return slugs
}
