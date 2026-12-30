// 文件用途：复审意见的过滤与格式化（去噪、去重复、预算上限、XML 包装）。
// 来源：core/advisor/advisorNotes.ts
package advisor

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// AdvisorSeverityRank 是严重度排序，数值越大越严重。
var AdvisorSeverityRank = map[string]int{
	"nit":     1,
	"concern": 2,
	"blocker": 3,
}

// AdvisorMaxNotesPerReview 是单次复审携带的最大意见数。
const AdvisorMaxNotesPerReview = 8

// noisePhrases 是无信息量的短语（归一化后匹配）。
var noisePhrases = map[string]struct{}{
	"stop": {}, "stop here": {}, "stop now": {}, "halt": {}, "abort": {},
	"done": {}, "task done": {}, "task complete": {}, "complete": {},
	"finished": {}, "ok": {}, "okay": {}, "no issue": {}, "no issues": {},
	"no issue continue": {}, "no concerns": {}, "no concern": {},
	"nothing to add": {}, "nothing to flag": {}, "nothing to report": {},
	"no notes": {}, "no further advice": {}, "no further advice needed": {},
	"lgtm": {}, "looks good": {}, "all good": {}, "on track": {},
	"agent is on track": {}, "agent on track": {}, "continue": {}, "carry on": {},
}

// NormalizeAdvisorNote 把一条意见规整为大小写/全半角/标点无关的键。
func NormalizeAdvisorNote(note string) string {
	s := norm.NFKC.String(strings.ToLower(note))
	var b strings.Builder
	pendingSpace := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			if pendingSpace && b.Len() > 0 {
				b.WriteByte(' ')
			}
			pendingSpace = false
			b.WriteRune(r)
		} else {
			pendingSpace = true
		}
	}
	return b.String()
}

// IsNoiseNote 判断一条意见是否只是无行动价值的口水话。
func IsNoiseNote(note string) bool {
	key := NormalizeAdvisorNote(note)
	if key == "" {
		return true
	}
	_, bad := noisePhrases[key]
	return bad
}

// AdvisorReviewFilterOptions 是过滤参数。
type AdvisorReviewFilterOptions struct {
	MaxNotes  int
	Delivered []AdvisorNote
}

// FilterAdvisorNotes 按提出顺序保留值得展示的意见：先去噪，再去重（同级或更低级），最后按预算截断。
func FilterAdvisorNotes(notes []AdvisorNote, options AdvisorReviewFilterOptions) []AdvisorNote {
	maxNotes := options.MaxNotes
	if maxNotes == 0 {
		maxNotes = AdvisorMaxNotesPerReview
	}
	highestRank := map[string]int{}
	for _, note := range options.Delivered {
		key := NormalizeAdvisorNote(note.Note)
		rank := AdvisorSeverityRank[note.Severity]
		if rank > highestRank[key] {
			highestRank[key] = rank
		}
	}
	kept := make([]AdvisorNote, 0, len(notes))
	for _, note := range notes {
		if IsNoiseNote(note.Note) {
			continue
		}
		key := NormalizeAdvisorNote(note.Note)
		rank := AdvisorSeverityRank[note.Severity]
		if rank <= highestRank[key] {
			continue
		}
		highestRank[key] = rank
		kept = append(kept, note)
		if len(kept) >= maxNotes {
			break
		}
	}
	return kept
}

// FormatAdvisorNotes 把意见渲染成主 agent 阅读的 XML 片段（每条一个元素，严重度为属性）。
func FormatAdvisorNotes(notes []AdvisorNote) string {
	parts := make([]string, 0, len(notes))
	for _, note := range notes {
		parts = append(parts, `<advisory severity="`+note.Severity+`" guidance="weigh, don't blindly obey">`+"\n"+note.Note+"\n</advisory>")
	}
	return strings.Join(parts, "\n")
}
