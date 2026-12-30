// 前缀守卫的语义半边：指纹套件回答“字节动没动”，这里回答
// “提示词是否还在说代码依赖的话，且只说在该说的位置”。所有检查都是对已组装段的
// 纯函数，不读时钟、机器或源文件，失败时指出坏掉的那一条而不是整个前缀摘要。
//
// 匹配从不比较整句：一条断言由锚点（段标题）、无法被改词绕过的关键词集合以及
// 关键词顺序组成。
//
// 来源：extensions/cli/src/agent/promptAudit/assert.ts
package promptaudit

import (
	"regexp"
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core/prompt"
)

// AuditContext 是一次运行可以翻转的开关。
type AuditContext struct {
	MemoryEnabled bool
	Headless      bool
	// Format 为空表示非 JSON 输出；否则为 "json" / "stream-json"。
	Format string
	Mode   string
	// Profile 为空表示未选择；取值 default / plan / debug / review。
	Profile   string
	ToolNames []string
}

// AuditProducts 是审计读到的已组装系统提示词。
type AuditProducts struct {
	Sections []prompt.SystemMessageSection
}

// ClauseAssertion 是一条语义断言，一行对应一个条款。
type ClauseAssertion struct {
	ID          string
	Section     string
	Anchor      string
	Ordered     []string
	Required    []string
	Forbidden   []string
	After       string
	Why         string
	Regressions []string
	Priority    string
}

// CapabilityGate 是一个开关及其拥有的段落。
type CapabilityGate struct {
	ID              string
	When            func(context AuditContext) bool
	Scope           []string
	Require         []string
	Forbid          []string
	RequireSections []string
	ForbidSections  []string
	Why             string
	Regressions     []string
	Priority        string
}

// ConceptGroup 是只能在一处定义的概念。
type ConceptGroup struct {
	ID      string
	Why     string
	Needles []string
}

// RuleSourceCategory 是一条规则来源分类。
type RuleSourceCategory struct {
	ID       string
	Pattern  *regexp.Regexp
	Preamble string
}

// FailureKind 是失败类别。
type FailureKind string

const (
	FailureSectionMissing   FailureKind = "section-missing"
	FailureAnchorMissing    FailureKind = "anchor-missing"
	FailureMissingOrdered   FailureKind = "missing-ordered"
	FailureOutOfOrder       FailureKind = "out-of-order"
	FailureMissingRequired  FailureKind = "missing-required"
	FailureForbiddenPresent FailureKind = "forbidden-present"
	FailureSectionOrder     FailureKind = "section-order"
	FailureGate             FailureKind = "gate"
	FailureSectionID        FailureKind = "section-id"
	FailureMarkerMissing    FailureKind = "marker-missing"
	FailureResidue          FailureKind = "residue"
	FailureLanguage         FailureKind = "language"
	FailureDuplicate        FailureKind = "duplicate"
	FailureSourceOrder      FailureKind = "source-order"
	FailureSourceKind       FailureKind = "source-kind"
	FailurePreambleOrder    FailureKind = "preamble-order"
	FailurePreambleMissing  FailureKind = "preamble-missing"
	FailureTool             FailureKind = "tool"
)

// Failure 是一条审计失败。
type Failure struct {
	ID      string
	Kind    FailureKind
	Section string
	Detail  string
	Excerpt string
	Hint    string
}

const rewriteHint = "If the rewording is intentional, update extensions/cli/src/agent/promptAudit/clauses.ts and the prefix changelog in extensions/cli/ARCHITECTURE-tnt.md in the same change."

var normalizeReplacer = strings.NewReplacer("`", "", "_", "", "*", "")

// Normalize 小写并压平格式，让换行或反引号不会造成失败。
func Normalize(text string) string {
	cleaned := normalizeReplacer.Replace(text)
	cleaned = strings.ToLower(cleaned)
	return strings.Join(strings.Fields(cleaned), " ")
}

const shortNeedle = 6

var (
	shortNeedleMu  sync.Mutex
	shortNeedleRes = map[string]*regexp.Regexp{}
)

func shortNeedleRe(target string) *regexp.Regexp {
	shortNeedleMu.Lock()
	defer shortNeedleMu.Unlock()
	if pattern, ok := shortNeedleRes[target]; ok {
		return pattern
	}
	pattern := regexp.MustCompile(`(?:^|[^a-z0-9])(` + regexp.QuoteMeta(target) + `)(?:$|[^a-z0-9])`)
	shortNeedleRes[target] = pattern
	return pattern
}

// NeedleIndex 从 from 开始查找关键词；短关键词按词边界匹配，
// 避免 "IME" 被 "sometimes" 命中。
func NeedleIndex(haystack, needle string, from ...int) int {
	start := 0
	if len(from) > 0 {
		start = from[0]
	}
	if start < 0 {
		start = 0
	}
	if start > len(haystack) {
		return -1
	}
	target := Normalize(needle)
	if target == "" {
		return -1
	}
	tail := haystack[start:]
	if len(target) >= shortNeedle {
		at := strings.Index(tail, target)
		if at < 0 {
			return -1
		}
		return at + start
	}
	match := shortNeedleRe(target).FindStringSubmatchIndex(tail)
	if match == nil {
		return -1
	}
	return start + match[2]
}

// ExcerptOf 返回压平后的有界摘录。
func ExcerptOf(text string) string {
	flat := strings.Join(strings.Fields(text), " ")
	runes := []rune(flat)
	if len(runes) > 260 {
		return string(runes[:257]) + "..."
	}
	return flat
}

// ClosestPhrase 返回最接近缺失关键词的短语，让失败里写出它实际读到了什么。
func ClosestPhrase(block, needle string) string {
	wanted := map[string]struct{}{}
	for _, token := range tokenSplitRe.Split(Normalize(needle), -1) {
		if len(token) > 2 {
			wanted[token] = struct{}{}
		}
	}
	if len(wanted) == 0 {
		return ""
	}
	bestScore := 0
	bestPhrase := ""
	for _, raw := range sentenceSplitRe.Split(Normalize(block), -1) {
		phrase := strings.TrimSpace(raw)
		if phrase == "" {
			continue
		}
		tokens := map[string]struct{}{}
		for _, token := range tokenSplitRe.Split(phrase, -1) {
			tokens[token] = struct{}{}
		}
		score := 0
		for token := range wanted {
			if _, ok := tokens[token]; ok {
				score++
			}
		}
		if score > 0 && score > bestScore {
			bestScore = score
			bestPhrase = phrase
		}
	}
	if bestPhrase == "" {
		return ""
	}
	runes := []rune(bestPhrase)
	if len(runes) > 120 {
		return string(runes[:117]) + "..."
	}
	return bestPhrase
}

var (
	tokenSplitRe    = regexp.MustCompile(`[^a-z0-9']+`)
	sentenceSplitRe = regexp.MustCompile(`[.;]`)
	headingRe       = regexp.MustCompile(`\n#{1,2} `)
)

// SectionText 返回指定名字的段文本。
func SectionText(products AuditProducts, name string) (string, bool) {
	for _, section := range products.Sections {
		if section.Name == name {
			return section.Text, true
		}
	}
	return "", false
}

// AnchorBlock 返回从标题到下一个标题之间的段文本；一个条款的关键词不能被邻居段满足。
func AnchorBlock(section, anchor string) (string, bool) {
	lowered := strings.ToLower(section)
	at := strings.Index(lowered, strings.ToLower(anchor))
	if at < 0 {
		return "", false
	}
	rest := section[at+len(anchor):]
	nextHeading := headingRe.FindStringIndex(rest)
	if nextHeading == nil {
		return anchor + rest, true
	}
	return anchor + rest[:nextHeading[0]], true
}

// FormatFailure 把一条失败格式化成文本。
func FormatFailure(failure Failure) string {
	lines := []string{
		"[" + failure.ID + "] section=" + failure.Section,
		"  " + failure.Detail,
	}
	if failure.Excerpt != "" {
		lines = append(lines, `  section excerpt: "`+failure.Excerpt+`"`)
	}
	if failure.Hint != "" {
		lines = append(lines, "  hint: "+failure.Hint)
	}
	return strings.Join(lines, "\n")
}

// FormatFailures 拼接多条失败。
func FormatFailures(failures []Failure) string {
	parts := make([]string, len(failures))
	for i, failure := range failures {
		parts[i] = FormatFailure(failure)
	}
	return strings.Join(parts, "\n\n")
}

func sliceAround(text string, at, before, after int) string {
	start := at - before
	if start < 0 {
		start = 0
	}
	end := at + after
	if end > len(text) {
		end = len(text)
	}
	if start > len(text) {
		start = len(text)
	}
	if end < start {
		end = start
	}
	return text[start:end]
}

// AssertClause 检查一条语义断言，返回失败列表。
func AssertClause(clause ClauseAssertion, products AuditProducts) []Failure {
	failures := []Failure{}
	text, found := SectionText(products, clause.Section)
	if !found {
		return []Failure{{
			ID:      clause.ID,
			Kind:    FailureSectionMissing,
			Section: clause.Section,
			Detail:  "the " + clause.Section + ` section is missing, so "` + clause.Anchor + `" cannot be checked`,
			Hint:    rewriteHint,
		}}
	}

	block, ok := AnchorBlock(text, clause.Anchor)
	if !ok {
		return []Failure{{
			ID:      clause.ID,
			Kind:    FailureAnchorMissing,
			Section: clause.Section,
			Detail:  `missing anchor: "` + clause.Anchor + `"`,
			Excerpt: ExcerptOf(text),
			Hint:    rewriteHint,
		}}
	}
	flat := Normalize(block)

	if clause.After != "" {
		own := -1
		other := -1
		for index, section := range products.Sections {
			if section.Name == clause.Section {
				own = index
			}
			if section.Name == clause.After {
				other = index
			}
		}
		if other < 0 {
			failures = append(failures, Failure{
				ID:      clause.ID,
				Kind:    FailureSectionOrder,
				Section: clause.Section,
				Detail:  "expected a " + clause.After + " section for this clause to follow",
				Hint:    rewriteHint,
			})
		} else if own <= other {
			failures = append(failures, Failure{
				ID:      clause.ID,
				Kind:    FailureSectionOrder,
				Section: clause.Section,
				Detail:  clause.Section + " must come after " + clause.After + "; it came first",
				Hint:    "The later section is what overrides the earlier one; keep that order.",
			})
		}
	}

	cursor := 0
	for _, needle := range clause.Ordered {
		at := NeedleIndex(flat, needle, cursor)
		if at < 0 {
			anywhere := NeedleIndex(flat, needle)
			if anywhere >= 0 {
				failures = append(failures, Failure{
					ID:      clause.ID,
					Kind:    FailureOutOfOrder,
					Section: clause.Section,
					Detail:  `out-of-order keyword: "` + needle + `" appears before an earlier one in the chain`,
					Excerpt: ExcerptOf(block),
					Hint:    "The sentence order is the precedence order; rewriting must keep it.",
				})
				cursor = anywhere + len(needle)
				continue
			}
			instead := ClosestPhrase(block, needle)
			detail := `missing ordered keyword: "` + needle + `"`
			if instead != "" {
				detail += "\n  found instead: \"" + instead + "\""
			}
			failures = append(failures, Failure{
				ID:      clause.ID,
				Kind:    FailureMissingOrdered,
				Section: clause.Section,
				Detail:  detail,
				Excerpt: ExcerptOf(block),
				Hint:    rewriteHint,
			})
			continue
		}
		cursor = at + len(needle)
	}

	for _, needle := range clause.Required {
		if NeedleIndex(flat, needle) < 0 {
			instead := ClosestPhrase(block, needle)
			detail := `missing keyword: "` + needle + `"`
			if instead != "" {
				detail += "\n  found instead: \"" + instead + "\""
			}
			failures = append(failures, Failure{
				ID:      clause.ID,
				Kind:    FailureMissingRequired,
				Section: clause.Section,
				Detail:  detail,
				Excerpt: ExcerptOf(block),
				Hint:    rewriteHint,
			})
		}
	}

	for _, needle := range clause.Forbidden {
		at := NeedleIndex(flat, needle)
		if at >= 0 {
			failures = append(failures, Failure{
				ID:      clause.ID,
				Kind:    FailureForbiddenPresent,
				Section: clause.Section,
				Detail:  `forbidden keyword present: "` + needle + `"`,
				Excerpt: ExcerptOf(sliceAround(block, at, 80, 160)),
				Hint:    clause.Why,
			})
		}
	}

	return failures
}

func fullText(products AuditProducts) string {
	parts := make([]string, len(products.Sections))
	for i, section := range products.Sections {
		parts[i] = section.Text
	}
	return Normalize(strings.Join(parts, ""))
}

// AssertGate 检查一个开关及其拥有的段。
func AssertGate(gate CapabilityGate, products AuditProducts, context AuditContext) []Failure {
	if !gate.When(context) {
		return nil
	}
	failures := []Failure{}
	text := ""
	if len(gate.Scope) == 0 {
		text = fullText(products)
	} else {
		scoped := map[string]struct{}{}
		for _, name := range gate.Scope {
			scoped[name] = struct{}{}
		}
		parts := []string{}
		for _, section := range products.Sections {
			if _, ok := scoped[section.Name]; ok {
				parts = append(parts, section.Text)
			}
		}
		text = Normalize(strings.Join(parts, ""))
	}
	names := make([]string, len(products.Sections))
	for i, section := range products.Sections {
		names[i] = section.Name
	}
	hasName := func(name string) bool {
		for _, candidate := range names {
			if candidate == name {
				return true
			}
		}
		return false
	}

	for _, needle := range gate.Require {
		if NeedleIndex(text, needle) < 0 {
			failures = append(failures, Failure{
				ID:      gate.ID,
				Kind:    FailureGate,
				Section: "all",
				Detail:  `missing keyword while the gate is on: "` + needle + `"`,
				Hint:    gate.Why,
			})
		}
	}
	for _, needle := range gate.Forbid {
		at := NeedleIndex(text, needle)
		if at >= 0 {
			failures = append(failures, Failure{
				ID:      gate.ID,
				Kind:    FailureGate,
				Section: "all",
				Detail:  `forbidden keyword present while the gate is on: "` + needle + `"`,
				Excerpt: ExcerptOf(sliceAround(text, at, 80, 160)),
				Hint:    gate.Why,
			})
		}
	}
	for _, name := range gate.RequireSections {
		if !hasName(name) {
			failures = append(failures, Failure{
				ID:      gate.ID,
				Kind:    FailureGate,
				Section: name,
				Detail:  "required section missing while the gate is on: " + name,
				Hint:    gate.Why,
			})
		}
	}
	for _, name := range gate.ForbidSections {
		if hasName(name) {
			failures = append(failures, Failure{
				ID:      gate.ID,
				Kind:    FailureGate,
				Section: name,
				Detail:  "forbidden section present while the gate is on: " + name,
				Hint:    gate.Why,
			})
		}
	}
	return failures
}
