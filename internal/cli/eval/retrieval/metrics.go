// 检索基准的打分。返回的命中是文件，另加两个以行说话的工具给出的行范围。
//
// 命中规则刻意取严：一个返回块只有在文件相同**且**标注行落在返回范围里时才算命中。
// 只认文件会让“点了对的文件、引了错的代码”也拿分，而这正是检索基准必须看见的失败。
//
// 来源：extensions/cli/eval/retrieval/metrics.ts
package retrieval

import "fmt"

// RankedHit 是一次返回命中。
type RankedHit struct {
	// File 相对语料根，正斜杠。
	File      string `json:"file"`
	StartLine *int   `json:"startLine,omitempty"`
	EndLine   *int   `json:"endLine,omitempty"`
}

// ResolvedExpectation 是解析到行号后的标注。
type ResolvedExpectation struct {
	Expectation
	// Line 是 marker 在运行时被解析到的行。
	Line int `json:"line"`
}

// ExpectationOutcome 是单条标注的命中结果。
type ExpectationOutcome struct {
	File string `json:"file"`
	Line int    `json:"line"`
	// Rank 是返回列表里零基的位置；没出现时为空。
	Rank *int `json:"rank,omitempty"`
	// RangeCovered 表示该位置的命中引用了包含标注行的范围。
	RangeCovered bool `json:"rangeCovered"`
}

// QueryOutcome 是一条查询的结果。
type QueryOutcome struct {
	ID    string   `json:"id"`
	Track Track    `json:"track"`
	Tool  ToolName `json:"tool"`
	// Recalled 表示所有标注都命中（anyOf 查询为任一命中）。
	Recalled bool `json:"recalled"`
	// FirstRank 是任一标注最早出现的位置，取平均值用。
	FirstRank    *int                 `json:"firstRank,omitempty"`
	Expectations []ExpectationOutcome `json:"expectations"`
	// ReturnedFiles 是工具答了几个文件，只记数量与前几个名字。
	ReturnedFiles int      `json:"returnedFiles"`
	Sample        []string `json:"sample"`
}

// hitCovers 判断这条返回命中是否引用了标注行。
func hitCovers(hit RankedHit, expectation ResolvedExpectation) bool {
	if hit.File != expectation.File {
		return false
	}
	if hit.StartLine == nil {
		return true
	}
	last := *hit.StartLine
	if hit.EndLine != nil {
		last = *hit.EndLine
	}
	return *hit.StartLine <= expectation.Line && last >= expectation.Line
}

// ScoreQuery 给一条查询打分。预算按文件计而不是按返回行计：Search 每条匹配一行、
// CodebaseSearch 每块一个，按原始命中数会让两个工具预算不等，地板也会取决于文件匹配的稠密度。
// 同一文件自己的命中保留原顺序，严格的行规则仍然对着工具说的每一条检查。
func ScoreQuery(query EvalQuery, expectations []ResolvedExpectation, hits []RankedHit, recallAt int) QueryOutcome {
	if recallAt <= 0 {
		recallAt = RecallAt
	}
	order := []string{}
	byFile := map[string][]RankedHit{}
	for _, hit := range hits {
		if _, ok := byFile[hit.File]; ok {
			byFile[hit.File] = append(byFile[hit.File], hit)
			continue
		}
		byFile[hit.File] = []RankedHit{hit}
		order = append(order, hit.File)
	}
	window := order
	if len(window) > recallAt {
		window = window[:recallAt]
	}
	windowIndex := make(map[string]int, len(window))
	for index, file := range window {
		if _, seen := windowIndex[file]; !seen {
			windowIndex[file] = index
		}
	}

	outcomes := make([]ExpectationOutcome, 0, len(expectations))
	for _, expectation := range expectations {
		rank, landed := windowIndex[expectation.File]
		covering := false
		for _, hit := range byFile[expectation.File] {
			if hitCovers(hit, expectation) {
				covering = true
				break
			}
		}
		outcome := ExpectationOutcome{
			File:         expectation.File,
			Line:         expectation.Line,
			RangeCovered: landed && covering,
		}
		if landed {
			position := rank
			outcome.Rank = &position
		}
		outcomes = append(outcomes, outcome)
	}

	landedCount := 0
	var firstRank *int
	for _, outcome := range outcomes {
		if outcome.Rank == nil {
			continue
		}
		landedCount++
		if firstRank == nil || *outcome.Rank < *firstRank {
			value := *outcome.Rank
			firstRank = &value
		}
	}
	recalled := landedCount == len(outcomes)
	if query.AnyOf {
		recalled = landedCount > 0
	}

	sample := order
	if len(sample) > 3 {
		sample = sample[:3]
	}
	return QueryOutcome{
		ID:            query.ID,
		Track:         query.Track,
		Tool:          query.Tool,
		Recalled:      recalled,
		FirstRank:     firstRank,
		Expectations:  outcomes,
		ReturnedFiles: len(order),
		Sample:        append([]string{}, sample...),
	}
}

// BucketOf 是报告与地板表共用的桶名。
func BucketOf(outcome QueryOutcome) string {
	return fmt.Sprintf("%s/%s", outcome.Tool, outcome.Track)
}

// BucketScore 是一个桶的汇总分。
type BucketScore struct {
	Queries  int     `json:"queries"`
	RecallAt float64 `json:"recallAt"`
	MRR      float64 `json:"mrr"`
	// LineCoverage 是引用了覆盖范围的已落位标注占比。
	LineCoverage float64 `json:"lineCoverage"`
}

// ScoreBuckets 按 tool/track 汇总结果。
func ScoreBuckets(outcomes []QueryOutcome) map[string]BucketScore {
	groups := map[string][]QueryOutcome{}
	for _, outcome := range outcomes {
		key := BucketOf(outcome)
		groups[key] = append(groups[key], outcome)
	}
	scores := map[string]BucketScore{}
	for key, group := range groups {
		reciprocal := 0.0
		recalled := 0
		expected := 0
		covered := 0
		for _, outcome := range group {
			if outcome.FirstRank != nil {
				reciprocal += 1 / float64(*outcome.FirstRank+1)
			}
			if outcome.Recalled {
				recalled++
			}
			expected += len(outcome.Expectations)
			for _, expectation := range outcome.Expectations {
				if expectation.RangeCovered {
					covered++
				}
			}
		}
		lineCoverage := 1.0
		if expected != 0 {
			lineCoverage = float64(covered) / float64(expected)
		}
		scores[key] = BucketScore{
			Queries:      len(group),
			RecallAt:     float64(recalled) / float64(len(group)),
			MRR:          reciprocal / float64(len(group)),
			LineCoverage: lineCoverage,
		}
	}
	return scores
}
