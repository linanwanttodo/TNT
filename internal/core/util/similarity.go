// 字符串相似度辅助（供编辑匹配/工具提示共用）。
package util

import "math"

// JaroSimilarity 计算两个字符串的 Jaro 相似度（0..1）。
func JaroSimilarity(s1, s2 string) float64 {
	if s1 == s2 {
		return 1.0
	}
	r1 := []rune(s1)
	r2 := []rune(s2)
	if len(r1) == 0 || len(r2) == 0 {
		return 0.0
	}
	matchDistance := int(math.Floor(float64(max(len(r1), len(r2)))/2)) - 1
	if matchDistance < 0 {
		return 0.0
	}
	s1Matches := make([]bool, len(r1))
	s2Matches := make([]bool, len(r2))
	matches := 0
	transpositions := 0
	for i := 0; i < len(r1); i++ {
		start := max(0, i-matchDistance)
		end := min(i+matchDistance+1, len(r2))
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
