// 会话记忆整合：把一次结束的会话变成候选记忆（纯函数，无模型）。
// 只识别显式请求（“记住……”）与明确规则（“always……”“不要……”），宁可漏掉也不可预测地乱抽。
//
// 来源：core/memory/consolidate.ts
package memory

import (
	"encoding/json"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// SessionMessage 是整合输入的一条会话消息。
type SessionMessage struct {
	Role string
	Text string
}

// MemoryCandidate 是一条候选记忆。
type MemoryCandidate struct {
	Description string
	Body        string
	Type        MemoryType
	Tags        []string
}

const (
	MaxCandidateDescriptionChars = 160
	MinCandidateChars            = 12
	MaxCandidateChars            = 400
	MaxCandidatesPerSession      = 8
	MaxTagsPerCandidate          = 3
)

var (
	explicitEnRe  = regexp.MustCompile(`(?i)\b(?:please\s+)?(?:remember|keep in mind|make a note(?:\s+that)?|note that|don't forget(?:\s+that)?|do not forget(?:\s+that)?)\b(?:\s+(?:that|this|to))?[\s:,-]+(.+)$`)
	explicitZhRe  = regexp.MustCompile(`(?:请)?(?:帮我)?(?:记住|记一下|记下|记着|别忘了)[：:，,\s]*(.+)$`)
	ruleEnRe      = regexp.MustCompile(`(?i)^(?:please\s+)?(?:always|never|must|mustn't|do not|don't|avoid|prefer)\b`)
	ruleZhRe      = regexp.MustCompile(`^(?:以后|之后|今后|总是|永远|一律|必须|务必|不要|别|禁止|尽量|请一直)`)
	preferenceRe  = regexp.MustCompile(`(?i)\b(?:prefer|prefers|favorite|favourite|i like|i want|my)\b|我(?:更)?(?:喜欢|偏好|习惯|希望)|偏好|习惯`)
	constraintRe  = regexp.MustCompile(`(?i)\b(?:always|never|must|mustn't|do not|don't|avoid)\b|必须|不要|禁止|一律|总是|永远|务必`)
	fencedBlockRe = regexp.MustCompile("(?s)```.*?```")
	lineBreakRe   = regexp.MustCompile(`\r?\n`)
	listMarkerRe  = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)])\s+`)
	sentenceRe    = regexp.MustCompile(`[^.!?。！？]+[.!?。！？]*`)
	questionRe    = regexp.MustCompile(`[?？]\s*$`)
)

// SentencesOf 把一段散文拆成句子；先丢弃 fenced 代码块，避免代码样例被当成规则。
func SentencesOf(text string) []string {
	stripped := fencedBlockRe.ReplaceAllString(text, "\n")
	sentences := make([]string, 0)
	for _, rawLine := range lineBreakRe.Split(stripped, -1) {
		line := strings.TrimSpace(listMarkerRe.ReplaceAllString(rawLine, ""))
		if line == "" || strings.ContainsRune("/$#>|", rune(line[0])) {
			continue
		}
		for _, match := range sentenceRe.FindAllString(line, -1) {
			sentence := strings.TrimSpace(match)
			if sentence != "" {
				sentences = append(sentences, sentence)
			}
		}
	}
	return sentences
}

func isQuestion(sentence string) bool {
	return questionRe.MatchString(sentence)
}

func truncateDescription(text string) string {
	clean := strings.TrimSpace(whitespaceRe.ReplaceAllString(text, " "))
	if utf8.RuneCountInString(clean) <= MaxCandidateDescriptionChars {
		return clean
	}
	runes := []rune(clean)
	cut := string(runes[:MaxCandidateDescriptionChars])
	boundary := strings.LastIndex(cut, " ")
	if boundary > 60 {
		return cut[:boundary]
	}
	return cut
}

func classifyType(text string) MemoryType {
	if preferenceRe.MatchString(text) {
		return MemoryTypeUser
	}
	if constraintRe.MatchString(text) {
		return MemoryTypeFeedback
	}
	return MemoryTypeProject
}

func tagsOf(text string) []string {
	picked := make([]string, 0, MaxTagsPerCandidate)
	for _, token := range NormalizeTokens(text, 16) {
		if utf8.RuneCountInString(token) < 3 {
			continue
		}
		picked = append(picked, token)
		if len(picked) >= MaxTagsPerCandidate {
			break
		}
	}
	return picked
}

// phraseOf 返回句子陈述的事实；句子不是提示词时返回空串。
func phraseOf(sentence string) (string, bool) {
	if match := explicitEnRe.FindStringSubmatch(sentence); match != nil && match[1] != "" {
		return strings.TrimSpace(match[1]), true
	}
	if match := explicitZhRe.FindStringSubmatch(sentence); match != nil && match[1] != "" {
		return strings.TrimSpace(match[1]), true
	}
	if ruleEnRe.MatchString(sentence) || ruleZhRe.MatchString(sentence) {
		return sentence, true
	}
	return "", false
}

func candidateOf(phrase string) (MemoryCandidate, bool) {
	text := strings.TrimSpace(whitespaceRe.ReplaceAllString(phrase, " "))
	length := utf8.RuneCountInString(text)
	if length < MinCandidateChars || length > MaxCandidateChars {
		return MemoryCandidate{}, false
	}
	if length > MaxMemoryBodyChars {
		return MemoryCandidate{}, false
	}
	description := truncateDescription(text)
	if description == "" {
		return MemoryCandidate{}, false
	}
	return MemoryCandidate{
		Description: description,
		Body:        text,
		Type:        classifyType(text),
		Tags:        tagsOf(description),
	}, true
}

// ExtractRuleCandidates 提取会话中用户明确陈述的记忆候选。
func ExtractRuleCandidates(messages []SessionMessage) []MemoryCandidate {
	seen := make(map[string]struct{})
	candidates := make([]MemoryCandidate, 0)
	for _, message := range messages {
		if message.Role != "user" {
			continue
		}
		for _, sentence := range SentencesOf(message.Text) {
			if isQuestion(sentence) {
				continue
			}
			phrase, ok := phraseOf(sentence)
			if !ok {
				continue
			}
			candidate, ok := candidateOf(phrase)
			if !ok {
				continue
			}
			key := normalizedKey(candidate.Description)
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			candidates = append(candidates, candidate)
			if len(candidates) >= MaxCandidatesPerSession {
				return candidates
			}
		}
	}
	return candidates
}

func normalizedKey(text string) string {
	tokens := NormalizeTokens(text, 96)
	sort.Strings(tokens)
	return strings.Join(tokens, "|")
}

func tokenSet(text string) map[string]struct{} {
	set := make(map[string]struct{})
	for _, token := range NormalizeTokens(text, 96) {
		set[token] = struct{}{}
	}
	return set
}

// SimilarityThreshold 是判定两条描述“说同一件事”的相似度阈值。
const SimilarityThreshold = 0.8

// DescriptionSimilarity 计算两条描述的重合度；按较小集合归一，
// 并要求至少共享两个 token，避免单字（pnpm/npm）误合并。
func DescriptionSimilarity(a, b string) float64 {
	left := tokenSet(a)
	right := tokenSet(b)
	if len(left) == 0 || len(right) == 0 {
		return 0
	}
	shared := 0
	for token := range left {
		if _, ok := right[token]; ok {
			shared++
		}
	}
	if shared < 2 {
		return 0
	}
	smaller := len(left)
	if len(right) < smaller {
		smaller = len(right)
	}
	return float64(shared) / float64(smaller)
}

// PlannedAction 是整合计划里的写动作。
type PlannedAction string

const (
	PlannedActionAdd       PlannedAction = "add"
	PlannedActionUpdate    PlannedAction = "update"
	PlannedActionSupersede PlannedAction = "supersede"
)

// PlannedWrite 是一次计划写入。
type PlannedWrite struct {
	Action    PlannedAction
	Slug      string
	Candidate MemoryCandidate
	// Supersedes 只在 action 为 supersede 时非空。
	Supersedes string
}

// SkippedCandidate 是被跳过的候选（与已有记忆重复）。
type SkippedCandidate struct {
	Candidate MemoryCandidate
	Slug      string
}

// ConsolidationPlan 是整合计划结果。
type ConsolidationPlan struct {
	Writes  []PlannedWrite
	Skipped []SkippedCandidate
}

type knownMemory struct {
	slug        string
	description string
	superseded  bool
}

func matchingKnown(known []*knownMemory, accept func(*knownMemory) bool) *knownMemory {
	for _, entry := range known {
		if !entry.superseded && accept(entry) {
			return entry
		}
	}
	return nil
}

func uniqueSlug(base string, taken map[string]struct{}) string {
	if _, ok := taken[base]; !ok {
		return base
	}
	for suffix := 2; ; suffix++ {
		candidate := base + "-" + strconv.Itoa(suffix)
		if _, ok := taken[candidate]; !ok {
			return candidate
		}
	}
}

// PlanConsolidation 决定一组候选相对已有活跃记忆要写什么：
// 重复则跳过；近似重复则替代旧条目；slug 已被占用则原地更新。
func PlanConsolidation(candidates []MemoryCandidate, existing []MemoryHeader) ConsolidationPlan {
	known := make([]*knownMemory, 0, len(existing)+len(candidates))
	taken := make(map[string]struct{}, len(existing))
	for _, header := range existing {
		known = append(known, &knownMemory{slug: header.Slug, description: header.Description})
		taken[header.Slug] = struct{}{}
	}
	writes := make([]PlannedWrite, 0)
	skipped := make([]SkippedCandidate, 0)

	for _, candidate := range candidates {
		exact := matchingKnown(known, func(entry *knownMemory) bool {
			return normalizedKey(entry.description) == normalizedKey(candidate.Description)
		})
		if exact != nil {
			skipped = append(skipped, SkippedCandidate{Candidate: candidate, Slug: exact.slug})
			continue
		}

		sameSlug := matchingKnown(known, func(entry *knownMemory) bool {
			return entry.slug == Slugify(candidate.Description)
		})
		if sameSlug != nil {
			writes = append(writes, PlannedWrite{Action: PlannedActionUpdate, Slug: sameSlug.slug, Candidate: candidate})
			sameSlug.description = candidate.Description
			continue
		}

		var closest *knownMemory
		best := 0.0
		candidateTokens := tokenSet(candidate.Description)
		for _, entry := range known {
			if entry.superseded {
				continue
			}
			entryTokens := tokenSet(entry.description)
			// 只重述更丰富记忆的子集不能替代它，否则更完整的措辞会被归档丢失。
			if len(candidateTokens) < len(entryTokens) && isSubset(candidateTokens, entryTokens) {
				continue
			}
			similarity := DescriptionSimilarity(entry.description, candidate.Description)
			if similarity >= SimilarityThreshold && similarity > best {
				best = similarity
				closest = entry
			}
		}

		slug := uniqueSlug(Slugify(candidate.Description), taken)
		taken[slug] = struct{}{}
		if closest != nil {
			closest.superseded = true
			known = append(known, &knownMemory{slug: slug, description: candidate.Description})
			writes = append(writes, PlannedWrite{
				Action:     PlannedActionSupersede,
				Slug:       slug,
				Candidate:  candidate,
				Supersedes: closest.slug,
			})
		} else {
			known = append(known, &knownMemory{slug: slug, description: candidate.Description})
			writes = append(writes, PlannedWrite{Action: PlannedActionAdd, Slug: slug, Candidate: candidate})
		}
	}

	return ConsolidationPlan{Writes: writes, Skipped: skipped}
}

func isSubset(small, large map[string]struct{}) bool {
	for token := range small {
		if _, ok := large[token]; !ok {
			return false
		}
	}
	return true
}

// ---------------------------------------------------------------------------
// 可选的小模型蒸馏
// ---------------------------------------------------------------------------

const (
	MaxDistillTranscriptChars = 6000
	MaxDistillMessageChars    = 700
	MaxDistillExisting        = 60
	MaxDistilledMemories      = 8
)

// TranscriptDigestOptions 是 TranscriptDigest 的选项（零值使用默认预算）。
type TranscriptDigestOptions struct {
	MaxChars        int
	MaxMessageChars int
}

// TranscriptDigest 生成有界会话摘要：只保留用户消息与助手散文，最新优先。
// 工具输出不进入摘要：它是会话里量最大、最不像记忆素材的部分。
func TranscriptDigest(messages []SessionMessage, options TranscriptDigestOptions) string {
	maxChars := options.MaxChars
	if maxChars <= 0 {
		maxChars = MaxDistillTranscriptChars
	}
	maxMessageChars := options.MaxMessageChars
	if maxMessageChars <= 0 {
		maxMessageChars = MaxDistillMessageChars
	}
	lines := make([]string, 0)
	chars := 0
	for index := len(messages) - 1; index >= 0; index-- {
		message := messages[index]
		text := strings.TrimSpace(whitespaceRe.ReplaceAllString(message.Text, " "))
		if text == "" {
			continue
		}
		clipped := text
		if utf8.RuneCountInString(text) > maxMessageChars {
			clipped = string([]rune(text)[:maxMessageChars]) + "..."
		}
		role := "Assistant"
		if message.Role == "user" {
			role = "User"
		}
		line := role + ": " + clipped
		if chars+utf8.RuneCountInString(line)+1 > maxChars {
			break
		}
		lines = append(lines, line)
		chars += utf8.RuneCountInString(line) + 1
	}
	for i, j := 0, len(lines)-1; i < j; i, j = i+1, j-1 {
		lines[i], lines[j] = lines[j], lines[i]
	}
	return strings.Join(lines, "\n")
}

// DistillPromptInput 是 BuildDistillPrompt 的输入。
type DistillPromptInput struct {
	Transcript string
	Existing   []MemoryHeader
}

// BuildDistillPrompt 构造小模型蒸馏的系统提示与用户提示。
func BuildDistillPrompt(input DistillPromptInput) (system string, user string) {
	limit := len(input.Existing)
	if limit > MaxDistillExisting {
		limit = MaxDistillExisting
	}
	existing := make([]string, 0, limit)
	for _, header := range input.Existing[:limit] {
		existing = append(existing, "- "+header.Slug+": "+header.Description)
	}
	system = strings.Join([]string{
		"You extract durable memories from a coding session.",
		"Reply with a JSON array ONLY, no prose and no code fence. Each item is",
		`{"description": string, "body": string, "type": "user" | "feedback" | "project" | "reference", "tags": string[]}.`,
		"Keep only facts that will matter in a future session: a preference the user stated, a constraint on how work must be done, a conclusion from a failed attempt, a project convention the code does not make obvious.",
		"Never record what the code or git history already shows, routine steps, or secrets, tokens, passwords or credentials.",
		"Write each description for retrieval: one line, at most 160 characters. If nothing qualifies, reply [].",
	}, " ")
	lines := []string{
		"Existing memories (do not repeat one of these unless the session changed it):",
	}
	if len(existing) > 0 {
		lines = append(lines, existing...)
	} else {
		lines = append(lines, "- (none)")
	}
	lines = append(lines, "", "Session transcript (oldest first):", input.Transcript)
	user = strings.Join(lines, "\n")
	return system, user
}

// ParseDistilledMemories 解析模型回答；任何异常条目直接丢弃而不是猜。
func ParseDistilledMemories(text string) []MemoryCandidate {
	start := strings.Index(text, "[")
	end := strings.LastIndex(text, "]")
	if start < 0 || end <= start {
		return []MemoryCandidate{}
	}
	var parsed any
	if err := json.Unmarshal([]byte(text[start:end+1]), &parsed); err != nil {
		return []MemoryCandidate{}
	}
	items, ok := parsed.([]any)
	if !ok {
		return []MemoryCandidate{}
	}
	candidates := make([]MemoryCandidate, 0)
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		descriptionRaw, ok := record["description"].(string)
		if !ok {
			continue
		}
		description := truncateDescription(descriptionRaw)
		if utf8.RuneCountInString(description) < MinCandidateChars {
			continue
		}
		body := description
		if bodyRaw, ok := record["body"].(string); ok && strings.TrimSpace(bodyRaw) != "" {
			body = strings.TrimSpace(bodyRaw)
		}
		if utf8.RuneCountInString(body) > MaxMemoryBodyChars {
			continue
		}
		tags := make([]string, 0)
		if rawTags, ok := record["tags"].([]any); ok {
			for _, rawTag := range rawTags {
				if tag, ok := rawTag.(string); ok {
					tags = append(tags, tag)
					if len(tags) >= MaxTagsPerCandidate {
						break
					}
				}
			}
		}
		memoryType := MemoryTypeProject
		if t, ok := isMemoryTypeValue(record["type"]); ok {
			memoryType = t
		}
		if len(tags) == 0 {
			tags = tagsOf(description)
		}
		candidates = append(candidates, MemoryCandidate{
			Description: description,
			Body:        body,
			Type:        memoryType,
			Tags:        tags,
		})
		if len(candidates) >= MaxDistilledMemories {
			break
		}
	}
	return candidates
}
