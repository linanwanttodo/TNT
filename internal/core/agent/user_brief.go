// 用户消息的紧凑确定性摘要（user brief）。只做抽取：每行都来自用户真实写下的
// 文本，由显式标记选中；绝不添加消息里没有的要求、路径或命令，因为编造的约束
// 比没有摘要更糟——模型会花整轮去满足没人提过的东西。
//
// 来源：core/agent/userBrief.ts
package agent

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// UserBrief 是用户消息的摘要。
type UserBrief struct {
	Objective   string              `json:"objective"`
	Constraints []string            `json:"constraints"`
	Acceptance  []string            `json:"acceptance"`
	References  UserBriefReferences `json:"references"`
	Language    string              `json:"language"`
	// Text 是渲染后的紧凑形式（不含请求包装）。
	Text string `json:"text"`
}

// UserBriefReferences 是摘要中的引用材料。
type UserBriefReferences struct {
	Paths    []string `json:"paths"`
	Commands []string `json:"commands"`
	Errors   []string `json:"errors"`
}

// UserBriefContext 是摘要生成上下文。
type UserBriefContext struct {
	// Enabled 为 false 表示 /brief off 或持久化设置关闭了摘要。
	Enabled *bool
}

// UserBriefInsertion 是计划插入的摘要。
type UserBriefInsertion struct {
	// At 是摘要插入位置（位于该历史索引之前，原条目仍在其后）。
	At          int
	Brief       UserBrief
	HistoryItem core.ChatHistoryItem
}

const (
	USER_BRIEF_OPEN  = "<user-brief>"
	USER_BRIEF_CLOSE = "</user-brief>"
)

const (
	maxObjective       = 200
	maxClause          = 180
	maxReferences      = 6
	maxConstraints     = 5
	maxAcceptance      = 4
	maxErrors          = 3
	minMeaningfulChars = 12
	minCJKChars        = 6
)

var (
	trivialMessage = regexp.MustCompile(`(?i)^(?:please\s+continue|keep going|go on|proceed|resume|continue|again|retry|yes|yep|y|ok|okay|sure|do it|thanks|thank you|hello|hi|hey|好|好的|可以|继续|接着|是的|对|嗯|谢谢|你好|没问题|再来|重试|开始)[\s.!?。！？]*$`)

	constraintMarker = regexp.MustCompile(`(?i)\b(?:must(?:\s+not)?|mustn't|should(?:\s+not)?|shouldn't|shall|do not|don't|never|only|without|avoid|ensure|make sure|keep|preserve|require[sd]?|needs?\s+to|no\s+(?:changes?|edits?|new\s+dependencies))\b|必须|务必|不得|禁止|不要|不能|不可以|只能|仅需|只需|无需|不用|保持|确保|需要`)

	acceptanceMarker = regexp.MustCompile(`(?i)\b(?:tests?|test\s+suite|verify|verified|verifies|pass|passes|passing|lint|lints|build|builds|green|expect(?:ed|s)?|acceptance|repro(?:duce|duces|duction)?|regression|done\s+when)\b|测试|验收|验证|通过|构建|编译|复现|回归|预期`)

	errorMarker = regexp.MustCompile(`(?i)\b(?:error|errors|exception|traceback|panic|failed|failure|assertionerror|typeerror|referenceerror|cannot\s+read|is\s+not\s+a\s+function|segmentation\s+fault)\b|报错|错误|异常|失败|崩溃|堆栈|栈溢出`)

	// PATH_PATTERN 去掉了 TS 的负向后顾（RE2 不支持），匹配后再检查前一个字符。
	pathPattern = regexp.MustCompile(`(?i)(?:\.{1,2}/|/)?(?:[\w@.+-]+/)+[\w@.+-]+(?:\.[A-Za-z0-9]+)?|[\w@.+-]+\.(?:tsx?|jsx?|mjs|cjs|json|jsonc|mdx?|py|go|rs|java|kt|kts|rb|php|c|cc|cpp|hpp?|cs|swift|sh|bash|zsh|ya?ml|toml|ini|cfg|conf|html?|css|scss|sass|sql|proto|gradle|lock|txt)\b`)

	knownCommand = regexp.MustCompile(`(?i)\b(?:(?:npm|npx|pnpm|yarn|bun|deno|node|tsx|git|tsc|vitest|jest|pytest|python3?|pip3?|cargo|make|docker|docker-compose|kubectl|curl|wget|rg|grep)\s+[^\n。；;!?！？]+|go\s+(?:test|build|run|mod|vet|fmt)\b[^\n。；;!?！？]*)`)

	commandTrailingProse = regexp.MustCompile(`(?i)\s+(?:and|then|to|so|but|which|that|while|when|in|on|for|with|should|must|sure|验证|检查|确保|通过|然后|并|以|来|去|就|会|能)\b.*$|\s*(?:验证|检查|确保|通过|然后).*$`)

	leadingError    = regexp.MustCompile(`(?i)^(?:error|errors|exception|traceback|panic|failed|failure|(?:type|reference|assertion)error|cannot\s+read|uncaught)\b`)
	leadingCJKError = regexp.MustCompile(`^(?:报错|错误|异常|失败)[:：]`)

	backtickPattern     = regexp.MustCompile("`([^`\n]{1,200})`")
	newlineSplitPattern = regexp.MustCompile(`\n+`)
	dollarLinePattern   = regexp.MustCompile(`(?m)^\s*\$\s+(.+)$`)
	trailingPunctuation = regexp.MustCompile(`[.,;:!?。；：！？]+$`)
	cjkRange            = regexp.MustCompile(`[\x{3400}-\x{9fff}]`)
	letterPattern       = regexp.MustCompile(`[A-Za-z\x{3400}-\x{9fff}]`)
	asciiLetterPattern  = regexp.MustCompile(`[A-Za-z]`)
)

func normalize(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func capText(text string, max int) string {
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	prefix := strings.TrimRightFunc(string(runes[:max-3]), unicode.IsSpace)
	return prefix + "..."
}

func splitLineClauses(line string) []string {
	runes := []rune(line)
	parts := []string{}
	start := 0
	for i := 0; i < len(runes); i++ {
		char := runes[i]
		if char == '.' || char == '!' || char == '?' || char == ';' {
			if i+1 < len(runes) && unicode.IsSpace(runes[i+1]) {
				j := i + 1
				for j < len(runes) && unicode.IsSpace(runes[j]) {
					j++
				}
				parts = append(parts, string(runes[start:j]))
				start = j
				i = j - 1
			}
		} else if char == '。' || char == '！' || char == '？' || char == '；' {
			parts = append(parts, string(runes[start:i+1]))
			start = i + 1
		}
	}
	if start < len(runes) {
		parts = append(parts, string(runes[start:]))
	}
	return parts
}

func splitClauses(input string) []string {
	normalized := strings.ReplaceAll(input, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	clauses := []string{}
	for _, line := range newlineSplitPattern.Split(normalized, -1) {
		for _, part := range splitLineClauses(line) {
			clause := normalize(part)
			if clause != "" {
				clauses = append(clauses, clause)
			}
		}
	}
	return clauses
}

func isErrorClause(clause string) bool {
	return errorMarker.MatchString(clause)
}

func isLeadingErrorClause(clause string) bool {
	return leadingError.MatchString(clause) || leadingCJKError.MatchString(clause)
}

func countCJK(text string) int {
	return len(cjkRange.FindAllString(text, -1))
}

func meaningfulEnough(text string) bool {
	compact := strings.Join(strings.Fields(text), "")
	if utf8.RuneCountInString(compact) < minMeaningfulChars {
		return false
	}
	if countCJK(text) >= minCJKChars {
		return true
	}
	// 拉丁文字消息至少需要两个词；单个长 token 是哈希、id 或粘贴输出。
	return len(strings.Fields(text)) >= 2
}

func hasLetters(text string) bool {
	return letterPattern.MatchString(text)
}

func detectLanguage(text string) string {
	if countCJK(text) >= 2 {
		return "zh"
	}
	if asciiLetterPattern.MatchString(text) {
		return "en"
	}
	return "unknown"
}

func uniqueCapped(values []string, max int, exclude ...string) []string {
	seen := map[string]struct{}{}
	for _, value := range exclude {
		seen[normalize(value)] = struct{}{}
	}
	out := []string{}
	for _, value := range values {
		trimmed := capText(normalize(value), maxClause)
		if trimmed == "" {
			continue
		}
		if _, exists := seen[trimmed]; exists {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
		if len(out) >= max {
			break
		}
	}
	return out
}

func isWordChar(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func extractPaths(text string) []string {
	found := []string{}
	for _, loc := range pathPattern.FindAllStringIndex(text, -1) {
		if loc[0] > 0 {
			prev, _ := utf8.DecodeLastRuneInString(text[:loc[0]])
			if prev == ':' || prev == '/' || isWordChar(prev) {
				continue
			}
		}
		value := trailingPunctuation.ReplaceAllString(text[loc[0]:loc[1]], "")
		if value != "" {
			found = append(found, value)
		}
	}
	capped := uniqueCapped(found, maxReferences)
	result := make([]string, 0, len(capped))
	for _, path := range capped {
		if !strings.HasPrefix(path, "http") {
			result = append(result, path)
		}
	}
	return result
}

var leadingDollarPattern = regexp.MustCompile(`^\$\s+`)

func commandCandidate(value string) string {
	trimmed := normalize(value)
	trimmed = leadingDollarPattern.ReplaceAllString(trimmed, "")
	trimmed = strings.ReplaceAll(trimmed, "`", "")
	trimmed = trailingPunctuation.ReplaceAllString(trimmed, "")
	if trimmed == "" {
		return ""
	}
	trimmed = commandTrailingProse.ReplaceAllString(trimmed, "")
	return capText(strings.TrimSpace(trimmed), maxClause)
}

func extractCommands(text string) []string {
	found := []string{}
	for _, match := range backtickPattern.FindAllStringSubmatch(text, -1) {
		if candidate := commandCandidate(match[1]); candidate != "" {
			found = append(found, candidate)
		}
	}
	for _, match := range dollarLinePattern.FindAllStringSubmatch(text, -1) {
		if candidate := commandCandidate(match[1]); candidate != "" {
			found = append(found, candidate)
		}
	}
	for _, match := range knownCommand.FindAllString(text, -1) {
		if candidate := commandCandidate(match); candidate != "" {
			found = append(found, candidate)
		}
	}
	return uniqueCapped(found, maxReferences)
}

func extractErrors(clauses []string) []string {
	errorClauses := []string{}
	for _, clause := range clauses {
		if isErrorClause(clause) {
			errorClauses = append(errorClauses, clause)
		}
	}
	return uniqueCapped(errorClauses, maxErrors)
}

func renderUserBrief(brief UserBrief) string {
	lines := []string{"Objective: " + brief.Objective}
	if len(brief.Constraints) > 0 {
		lines = append(lines, "Constraints:")
		for _, constraint := range brief.Constraints {
			lines = append(lines, "- "+constraint)
		}
	}
	if len(brief.Acceptance) > 0 {
		lines = append(lines, "Acceptance:")
		for _, signal := range brief.Acceptance {
			lines = append(lines, "- "+signal)
		}
	}
	referenceLines := []string{}
	if len(brief.References.Paths) > 0 {
		referenceLines = append(referenceLines, "- paths: "+strings.Join(brief.References.Paths, ", "))
	}
	if len(brief.References.Commands) > 0 {
		quoted := make([]string, len(brief.References.Commands))
		for i, command := range brief.References.Commands {
			quoted[i] = "`" + command + "`"
		}
		referenceLines = append(referenceLines, "- commands: "+strings.Join(quoted, ", "))
	}
	if len(brief.References.Errors) > 0 {
		referenceLines = append(referenceLines, "- errors: "+strings.Join(brief.References.Errors, " | "))
	}
	if len(referenceLines) > 0 {
		lines = append(lines, "References:")
		lines = append(lines, referenceLines...)
	}
	lines = append(lines, "Language: "+brief.Language)
	return strings.Join(lines, "\n")
}

// BuildUserBrief 把消息读成紧凑摘要；空白/琐碎续写、斜杠命令或过短没有目标
// 的消息返回 nil。
func BuildUserBrief(text string, context UserBriefContext) *UserBrief {
	if context.Enabled != nil && !*context.Enabled {
		return nil
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil
	}
	if strings.HasPrefix(trimmed, "/") {
		return nil
	}
	if !hasLetters(trimmed) {
		return nil
	}
	if trivialMessage.MatchString(trimmed) {
		return nil
	}
	if !meaningfulEnough(trimmed) {
		return nil
	}

	clauses := splitClauses(trimmed)
	firstClause := normalize(trimmed)
	if len(clauses) > 0 {
		firstClause = clauses[0]
	}
	objectiveSource := firstClause
	if isLeadingErrorClause(firstClause) && len(clauses) > 1 {
		for _, clause := range clauses {
			if !isLeadingErrorClause(clause) {
				objectiveSource = clause
				break
			}
		}
	}

	withoutObjective := make([]string, 0, len(clauses))
	for _, clause := range clauses {
		if clause != objectiveSource {
			withoutObjective = append(withoutObjective, clause)
		}
	}
	acceptanceCandidates := []string{}
	for _, clause := range withoutObjective {
		if acceptanceMarker.MatchString(clause) {
			acceptanceCandidates = append(acceptanceCandidates, clause)
		}
	}
	acceptance := uniqueCapped(acceptanceCandidates, maxAcceptance, objectiveSource)
	constraintCandidates := []string{}
	for _, clause := range withoutObjective {
		if constraintMarker.MatchString(clause) {
			constraintCandidates = append(constraintCandidates, clause)
		}
	}
	constraintExclude := append([]string{objectiveSource}, acceptance...)
	constraints := uniqueCapped(constraintCandidates, maxConstraints, constraintExclude...)

	brief := UserBrief{
		Objective:   capText(normalize(objectiveSource), maxObjective),
		Constraints: constraints,
		Acceptance:  acceptance,
		References: UserBriefReferences{
			Paths:    extractPaths(trimmed),
			Commands: extractCommands(trimmed),
			Errors:   extractErrors(clauses),
		},
		Language: detectLanguage(trimmed),
	}
	brief.Text = renderUserBrief(brief)
	return &brief
}

// RenderUserBriefMessage 把摘要包装成 user 角色的上下文消息。
func RenderUserBriefMessage(brief UserBrief) string {
	return USER_BRIEF_OPEN + "\n" + brief.Text + "\n" + USER_BRIEF_CLOSE
}

// IsUserBriefContent 判断内容是否为本模块插入的摘要。
func IsUserBriefContent(content string) bool {
	return strings.HasPrefix(strings.TrimLeftFunc(content, unicode.IsSpace), USER_BRIEF_OPEN)
}

func messageText(content any) (string, bool) {
	switch typed := content.(type) {
	case string:
		return typed, true
	case []core.MessagePart:
		texts := make([]string, len(typed))
		for i, part := range typed {
			texts[i] = part.Text
		}
		text := strings.Join(texts, " ")
		if normalize(text) == "" {
			return "", false
		}
		return text, true
	case []any:
		texts := make([]string, len(typed))
		for i, item := range typed {
			switch part := item.(type) {
			case core.MessagePart:
				texts[i] = part.Text
			case map[string]any:
				if text, ok := part["text"]; ok {
					texts[i] = stringifyTextValue(text)
				}
			}
		}
		text := strings.Join(texts, " ")
		if normalize(text) == "" {
			return "", false
		}
		return text, true
	default:
		return "", false
	}
}

func stringifyTextValue(value any) string {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return text
	}
	return fmt.Sprint(value)
}

// FindLastUserText 返回最新一条用户文本，忽略本模块插入的摘要。
func FindLastUserText(history []core.ChatHistoryItem) (string, bool) {
	for index := len(history) - 1; index >= 0; index-- {
		item := history[index]
		if item.Hidden || item.Message.Role != "user" {
			continue
		}
		text, ok := messageText(item.Message.Content)
		if !ok || IsUserBriefContent(text) {
			continue
		}
		return text, true
	}
	return "", false
}

// PlanUserBrief 为刚追加用户消息的回合规划摘要。只有历史最后一项是用户消息
// 才是回合边界；以 assistant 结尾的恢复会话不能给历史中间的老消息补摘要。
func PlanUserBrief(history []core.ChatHistoryItem, context UserBriefContext) *UserBriefInsertion {
	if context.Enabled != nil && !*context.Enabled {
		return nil
	}
	if len(history) == 0 {
		return nil
	}
	last := history[len(history)-1]
	if last.Hidden || last.Message.Role != "user" {
		return nil
	}
	text, ok := messageText(last.Message.Content)
	if !ok || IsUserBriefContent(text) {
		return nil
	}
	if len(history) >= 2 {
		previous := history[len(history)-2]
		if previousText, ok := messageText(previous.Message.Content); ok && IsUserBriefContent(previousText) {
			return nil
		}
	}
	brief := BuildUserBrief(text, context)
	if brief == nil {
		return nil
	}
	content := RenderUserBriefMessage(*brief)
	historyItem := util.CreateHistoryItem(core.ChatMessage{Role: "user", Content: content}, []core.ContextItemWithID{})
	historyItem.UserText = content
	return &UserBriefInsertion{At: len(history) - 1, Brief: *brief, HistoryItem: historyItem}
}

// WithUserBrief 追加式插入：摘要在当前用户消息之前，历史其余字节位置不变。
func WithUserBrief(history []core.ChatHistoryItem, context UserBriefContext) ([]core.ChatHistoryItem, *UserBrief, *core.ChatHistoryItem) {
	plan := PlanUserBrief(history, context)
	if plan == nil {
		return history, nil, nil
	}
	next := make([]core.ChatHistoryItem, 0, len(history)+1)
	next = append(next, history[:plan.At]...)
	next = append(next, plan.HistoryItem)
	next = append(next, history[plan.At:]...)
	brief := plan.Brief
	item := plan.HistoryItem
	return next, &brief, &item
}
