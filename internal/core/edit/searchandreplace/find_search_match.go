// 查找匹配：按精确/去空白/忽略大小写/忽略空白四级策略定位文本，
// 并为查找失败生成最相似行的提示。
//
// 来源：core/edit/searchAndReplace/findSearchMatch.ts
package searchandreplace

import (
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf16"
)

// BasicMatchResult 是匹配到的字符区间（半开区间）。
type BasicMatchResult struct {
	StartIndex int `json:"startIndex"`
	EndIndex   int `json:"endIndex"`
}

// SearchMatchResult 是带策略名的匹配结果。
// 偏移量与 TS 一样按 UTF-16 码元计数（与 JS string.length/slice 一致）。
type SearchMatchResult struct {
	StartIndex   int    `json:"startIndex"`
	EndIndex     int    `json:"endIndex"`
	StrategyName string `json:"strategyName"`
}

func toUTF16(s string) []uint16 {
	return utf16.Encode([]rune(s))
}

func fromUTF16(u []uint16) string {
	return string(utf16.Decode(u))
}

// utf16IndexOf 在 UTF-16 码元切片里查找 needle 第一次出现的位置。
func utf16IndexOf(hay, needle []uint16) int {
	if len(needle) == 0 {
		return 0
	}
	max := len(hay) - len(needle)
	for i := 0; i <= max; i++ {
		if hay[i] != needle[0] {
			continue
		}
		match := true
		for j := 1; j < len(needle); j++ {
			if hay[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

// utf16TrimSpace 对齐 JS String.prototype.trim 的常见空白范围。
func utf16TrimSpace(s string) string {
	return strings.TrimFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || r == '\ufeff'
	})
}

// utf16Len 返回字符串的 UTF-16 码元长度（等价 JS s.length）。
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

// utf16Slice 等价 JS s.slice(start, end)（按 UTF-16 码元）。
func utf16Slice(s string, start, end int) string {
	u := toUTF16(s)
	if start < 0 {
		start = 0
	}
	if end > len(u) {
		end = len(u)
	}
	if start >= end {
		return ""
	}
	return fromUTF16(u[start:end])
}

func exactMatch(hay []uint16, searchContent string) (BasicMatchResult, bool) {
	needle := toUTF16(searchContent)
	idx := utf16IndexOf(hay, needle)
	if idx == -1 {
		return BasicMatchResult{}, false
	}
	return BasicMatchResult{StartIndex: idx, EndIndex: idx + len(needle)}, true
}

func trimmedMatch(hay []uint16, searchContent string) (BasicMatchResult, bool) {
	needle := toUTF16(utf16TrimSpace(searchContent))
	idx := utf16IndexOf(hay, needle)
	if idx == -1 {
		return BasicMatchResult{}, false
	}
	return BasicMatchResult{StartIndex: idx, EndIndex: idx + len(needle)}, true
}

func caseInsensitiveMatch(hay []uint16, searchContent string) (BasicMatchResult, bool) {
	lowerHay := toUTF16(strings.ToLower(fromUTF16(hay)))
	lowerNeedle := toUTF16(strings.ToLower(searchContent))
	idx := utf16IndexOf(lowerHay, lowerNeedle)
	if idx == -1 {
		return BasicMatchResult{}, false
	}
	return BasicMatchResult{StartIndex: idx, EndIndex: idx + utf16Len(searchContent)}, true
}

// stripWhitespaceUTF16 去掉所有空白码元，并记录每个保留码元的原始位置。
func stripWhitespaceUTF16(s string) (stripped []uint16, originalUnits []int) {
	unit := 0
	for _, r := range s {
		units := utf16.Encode([]rune{r})
		if unicode.IsSpace(r) {
			unit += len(units)
			continue
		}
		for _, u := range units {
			stripped = append(stripped, u)
			originalUnits = append(originalUnits, unit)
			unit++
		}
	}
	return stripped, originalUnits
}

func whitespaceIgnoredMatch(hay []uint16, searchContent string) (BasicMatchResult, bool) {
	strippedFile, unitPositions := stripWhitespaceUTF16(fromUTF16(hay))
	strippedSearch, _ := stripWhitespaceUTF16(searchContent)
	if len(strippedSearch) == 0 {
		return BasicMatchResult{}, false
	}
	strippedIdx := utf16IndexOf(strippedFile, strippedSearch)
	if strippedIdx == -1 {
		return BasicMatchResult{}, false
	}
	start := unitPositions[strippedIdx]
	end := unitPositions[strippedIdx+len(strippedSearch)-1] + 1
	return BasicMatchResult{StartIndex: start, EndIndex: end}, true
}

func jaroSimilarity(s1, s2 string) float64 {
	if s1 == s2 {
		return 1.0
	}
	r1 := []rune(s1)
	r2 := []rune(s2)
	if len(r1) == 0 || len(r2) == 0 {
		return 0.0
	}
	matchDistance := int(math.Floor(float64(maxInt(len(r1), len(r2)))/2)) - 1
	if matchDistance < 0 {
		return 0.0
	}
	s1Matches := make([]bool, len(r1))
	s2Matches := make([]bool, len(r2))
	matches := 0
	transpositions := 0

	for i := 0; i < len(r1); i++ {
		start := i - matchDistance
		if start < 0 {
			start = 0
		}
		end := i + matchDistance + 1
		if end > len(r2) {
			end = len(r2)
		}
		for j := start; j < end; j++ {
			if s2Matches[j] || r1[i] != r2[j] {
				continue
			}
			s1Matches[i] = true
			s2Matches[j] = true
			matches++
			break
		}
	}
	if matches == 0 {
		return 0.0
	}
	k := 0
	for i := 0; i < len(r1); i++ {
		if !s1Matches[i] {
			continue
		}
		for !s2Matches[k] {
			k++
		}
		if r1[i] != r2[k] {
			transpositions++
		}
		k++
	}
	return (float64(matches)/float64(len(r1)) +
		float64(matches)/float64(len(r2)) +
		(float64(matches)-float64(transpositions)/2)/float64(matches)) / 3.0
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func jaroWinklerSimilarity(s1, s2 string, prefixScale float64) float64 {
	jaroSim := jaroSimilarity(s1, s2)
	if jaroSim < 0.7 {
		return jaroSim
	}
	prefixLength := 0
	r1 := []rune(s1)
	r2 := []rune(s2)
	maxPrefix := minInt(4, minInt(len(r1), len(r2)))
	for i := 0; i < maxPrefix; i++ {
		if r1[i] == r2[i] {
			prefixLength++
		} else {
			break
		}
	}
	return jaroSim + float64(prefixLength)*prefixScale*(1-jaroSim)
}

// DescribeSearchFailure 在搜索无匹配时给出最相似文件行的定位提示，
// 两侧都做截断，避免提示文案撑大工具结果。
func DescribeSearchFailure(fileContent string, oldString string) string {
	lines := strings.Split(fileContent, "\n")
	firstLine := ""
	for _, line := range strings.Split(oldString, "\n") {
		if strings.TrimSpace(line) != "" {
			firstLine = line
			break
		}
	}
	anchor := strings.TrimSpace(firstLine)
	quoted := anchor
	if utf16Len(anchor) > 120 {
		quoted = utf16Slice(anchor, 0, 120) + "..."
	}

	bestLine := -1
	bestScore := 0.0
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		score := jaroWinklerSimilarity(anchor, trimmed, 0.1)
		if score > bestScore {
			bestScore = score
			bestLine = i
		}
	}

	if bestLine == -1 || bestScore < 0.5 {
		return fmt.Sprintf(`Searched for the line "%s", and nothing in the file's %d lines is close to it. Read the file again and copy the exact text.`, quoted, len(lines))
	}

	from := maxInt(0, bestLine-2)
	to := minInt(len(lines)-1, bestLine+2)
	var b strings.Builder
	for offset, line := range lines[from : to+1] {
		shown := line
		if utf16Len(line) > 160 {
			shown = utf16Slice(line, 0, 160) + "..."
		}
		if offset > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "%4d| %s", from+offset+1, shown)
	}
	return fmt.Sprintf(`Searched for the line "%s". The closest line is %d%% similar, at line %d:\n%s\nRead the file again and copy the exact text, including its indentation.`, quoted, int(math.Round(bestScore*100)), bestLine+1, b.String())
}

// findSearchMatchUTF16 在 UTF-16 码元切片上依次尝试各匹配策略。
func findSearchMatchUTF16(hay []uint16, searchContent string) (SearchMatchResult, bool) {
	if utf16TrimSpace(searchContent) == "" {
		return SearchMatchResult{StartIndex: 0, EndIndex: 0, StrategyName: "emptySearch"}, true
	}
	strategies := []struct {
		name string
		fn   func([]uint16, string) (BasicMatchResult, bool)
	}{
		{"exactMatch", exactMatch},
		{"trimmedMatch", trimmedMatch},
		{"caseInsensitiveMatch", caseInsensitiveMatch},
		{"whitespaceIgnoredMatch", whitespaceIgnoredMatch},
	}
	for _, s := range strategies {
		if result, ok := s.fn(hay, searchContent); ok {
			return SearchMatchResult{StartIndex: result.StartIndex, EndIndex: result.EndIndex, StrategyName: s.name}, true
		}
	}
	return SearchMatchResult{}, false
}

// FindSearchMatch 查找 searchContent 在 fileContent 中的第一处匹配。
func FindSearchMatch(fileContent string, searchContent string) (SearchMatchResult, bool) {
	return findSearchMatchUTF16(toUTF16(fileContent), searchContent)
}

// FindSearchMatches 查找全部匹配；按策略迭代前进，偏移量按 UTF-16 码元累计。
func FindSearchMatches(fileContent string, searchContent string) []SearchMatchResult {
	if utf16TrimSpace(searchContent) == "" {
		return []SearchMatchResult{{StartIndex: 0, EndIndex: 0, StrategyName: "emptySearch"}}
	}

	units := toUTF16(fileContent)
	matches := []SearchMatchResult{}
	currentOffset := 0

	for currentOffset < len(units) {
		match, ok := findSearchMatchUTF16(units[currentOffset:], searchContent)
		if !ok {
			break
		}
		adjusted := SearchMatchResult{
			StartIndex:   match.StartIndex + currentOffset,
			EndIndex:     match.EndIndex + currentOffset,
			StrategyName: match.StrategyName,
		}
		if len(matches) > 0 && adjusted.StartIndex <= matches[len(matches)-1].StartIndex {
			break
		}
		matches = append(matches, adjusted)
		currentOffset = adjusted.EndIndex
	}
	return matches
}
