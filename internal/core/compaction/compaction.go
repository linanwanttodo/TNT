// 聊天历史压缩：把旧历史交给摘要模型换成交接摘要，保留尾部若干轮原文，
// 并按窗口预算裁剪、校验、生成压缩后的历史。
//
// 来源：core/compaction/index.ts
package compaction

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// CompactionBudgetForWindow 返回某个窗口的动态压缩预算。
// 有效窗口 = 窗口 − min(最大输出, 20k)，阈值 = 有效窗口 − buffer（13k/30k/50k 按窗口档位），
// 另带预测增长预留；最大输出省略时按 20k 上限计算。
// 保留尾部为 1/10 窗口钳在 [8k,30k]；配置项与 TNT_COMPACT_CEILING/RETAIN 只收紧边界。
func CompactionBudgetForWindow(contextWindow float64, env map[string]string, maxOutputTokens ...int) (coreutil.DynamicCompactionBudget, error) {
	effective := GetCompactionSettingsOverrides()
	overrides := coreutil.DynamicCompactionOverrides{}
	if len(maxOutputTokens) > 0 && maxOutputTokens[0] > 0 {
		v := float64(maxOutputTokens[0])
		overrides.MaxOutputTokens = &v
	}
	if effective.ReserveTokens != nil {
		v := float64(*effective.ReserveTokens)
		overrides.ReserveTokens = &v
	} else if effective.CompactRatio != nil {
		v := math.Round(contextWindow * (1 - *effective.CompactRatio))
		overrides.ReserveTokens = &v
	}
	if effective.KeepRecentTokens != nil {
		v := float64(*effective.KeepRecentTokens)
		overrides.KeepRecentTokens = &v
	} else if effective.RetainRatio != nil {
		v := math.Round(contextWindow * *effective.RetainRatio)
		overrides.KeepRecentTokens = &v
	}
	if ceiling, ok := optionalEnvNumber(env, "TNT_COMPACT_CEILING"); ok {
		v := float64(ceiling)
		overrides.CeilingTokens = &v
	} else if effective.CompactCeiling != nil {
		v := float64(*effective.CompactCeiling)
		overrides.CeilingTokens = &v
	}
	if retain, ok := optionalEnvNumber(env, "TNT_COMPACT_RETAIN"); ok {
		v := float64(retain)
		overrides.RetainCeilingTokens = &v
	} else if effective.RetainCeiling != nil {
		v := float64(*effective.RetainCeiling)
		overrides.RetainCeilingTokens = &v
	}
	return coreutil.ResolveDynamicCompactionBudget(contextWindow, overrides)
}

// optionalEnvNumber 只有显式正数才生效；其它情况不设边界。
func optionalEnvNumber(env map[string]string, key string) (int, bool) {
	var raw string
	if env != nil {
		raw = env[key]
	} else {
		raw = os.Getenv(key)
	}
	if strings.TrimSpace(raw) == "" {
		return 0, false
	}
	parsed, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || parsed <= 0 {
		return 0, false
	}
	return parsed, true
}

// CompactionResult 是一次压缩的结果。
type CompactionResult struct {
	CompactedHistory  []core.ChatHistoryItem
	CompactionIndex   int
	CompactionContent string
	// Abandoned 表示摘要虽已生成但未缩短历史，原历史被保留（正常结果，不是失败）。
	Abandoned bool
}

// CompactionCallbacks 是压缩过程向调用方汇报的回调。
type CompactionCallbacks struct {
	OnStreamContent  func(content string)
	OnStreamComplete func()
	OnError          func(err error)
}

// SummaryCallbacks 是摘要器流式输出的回调。
type SummaryCallbacks struct {
	OnContent         func(chunk string)
	OnContentComplete func()
}

// SummaryRequest 是摘要器所需的一切。
type SummaryRequest struct {
	History   []core.ChatHistoryItem
	Model     utils.ModelConfig
	LlmApi    apis.BaseLlmApi
	Context   context.Context
	Callbacks SummaryCallbacks
}

// SummarizeHistory 是调用方注入的摘要函数。
type SummarizeHistory func(ctx context.Context, request SummaryRequest) (string, error)

// CompactionOptions 是压缩选项。
type CompactionOptions struct {
	Callbacks            *CompactionCallbacks
	Context              context.Context
	SystemMessageTokens  int
	ToolDefinitionTokens *int
	Tools                []utils.ChatCompletionTool
	ToolResultsCompacted bool
	// Summarize 在历史长到需要摘要时必填。
	Summarize SummarizeHistory
	// Instructions 是用户本次压缩的指令（/compact <instructions>）。
	Instructions string
	// Restore 是压缩后上下文恢复的选项；nil 时用默认预算与当前会话/工作区。
	Restore *RestoreOptions
}

// shortcut: gpt-tokenizer 的 encode 在 Go 侧未单独暴露，这里用 tokenizer 的消息计数作近似。
func promptTokenCount(prompt string) int {
	return utils.CountChatHistoryTokens([]core.ChatHistoryItem{
		{Message: core.ChatMessage{Role: "user", Content: prompt}},
	}, utils.ModelConfig{})
}

// compactionPrompt 返回本次压缩的摘要提示词；用户指令只引导侧重点，不替换交接结构。
func compactionPrompt(instructions string) string {
	trimmed := strings.TrimSpace(instructions)
	base := coreutil.CompactionPrompt + summarySectionsInstruction()
	if trimmed == "" {
		return base
	}
	return base + "\n\n" +
		"The user gave these instructions for this compaction. Follow them " +
		"where they do not conflict with the structure above:\n" +
		trimmed
}

func messageRole(item *core.ChatHistoryItem) string {
	if item == nil {
		return ""
	}
	return item.Message.Role
}

// isUserTurnStart 判断位置是否为用户轮次边界；隐藏的 harness 提醒不算用户轮次。
func isUserTurnStart(item *core.ChatHistoryItem) bool {
	return item != nil && item.Message.Role == "user" && !item.Hidden
}

// findTrailingTurnStart 返回以 endExclusive 结尾那段的用户轮次起点，没有则返回 -1。
func findTrailingTurnStart(history []core.ChatHistoryItem, endExclusive int) int {
	start := endExclusive - 1
	for start >= 0 && !isUserTurnStart(&history[start]) {
		start--
	}
	return start
}

// SplitHistoryAtRetainBudgetResult 是 SplitHistoryAtRetainBudget 的结果。
type SplitHistoryAtRetainBudgetResult struct {
	SummaryHistory  []core.ChatHistoryItem
	RetainedHistory []core.ChatHistoryItem
}

// SplitHistoryAtRetainBudget 按保留预算从尾部切出原样保留的轮次，其余进入摘要。
func SplitHistoryAtRetainBudget(
	history []core.ChatHistoryItem,
	retainTokens int,
	model utils.ModelConfig,
) SplitHistoryAtRetainBudgetResult {
	hasLeadingSystem := messageRole(firstItem(history)) == "system"
	var leadingSystem *core.ChatHistoryItem
	if hasLeadingSystem {
		leadingSystem = &history[0]
	}
	body := history
	if hasLeadingSystem {
		body = history[1:]
	}
	totalBodyTokens := utils.CountChatHistoryTokens(body, model)
	if totalBodyTokens <= retainTokens {
		return SplitHistoryAtRetainBudgetResult{SummaryHistory: history, RetainedHistory: []core.ChatHistoryItem{}}
	}

	start := len(body)
	retainedTokens := 0
	for start > 0 {
		turnStart := findTrailingTurnStart(body, start)
		if turnStart < 0 {
			break
		}
		turnTokens := utils.CountChatHistoryTokens(body[turnStart:start], model)
		if retainedTokens+turnTokens > retainTokens {
			break
		}
		retainedTokens += turnTokens
		start = turnStart
	}

	if start == len(body) {
		// 最新一轮本身就超预算：保留最新用户消息原文，把它周围的历史交给摘要。
		lastUserIndex := -1
		for index := range body {
			if isUserTurnStart(&body[index]) {
				lastUserIndex = index
			}
		}
		if lastUserIndex >= 0 {
			summaryBody := make([]core.ChatHistoryItem, 0, len(body)-1)
			summaryBody = append(summaryBody, body[:lastUserIndex]...)
			summaryBody = append(summaryBody, body[lastUserIndex+1:]...)
			if leadingSystem != nil {
				summaryBody = append([]core.ChatHistoryItem{*leadingSystem}, summaryBody...)
			}
			return SplitHistoryAtRetainBudgetResult{
				SummaryHistory:  summaryBody,
				RetainedHistory: []core.ChatHistoryItem{body[lastUserIndex]},
			}
		}
	}

	summaryBody := body[:start]
	if leadingSystem != nil {
		withSystem := make([]core.ChatHistoryItem, 0, len(summaryBody)+1)
		withSystem = append(withSystem, *leadingSystem)
		withSystem = append(withSystem, summaryBody...)
		summaryBody = withSystem
	}
	retained := body[start:]
	if retained == nil {
		retained = []core.ChatHistoryItem{}
	}
	return SplitHistoryAtRetainBudgetResult{SummaryHistory: summaryBody, RetainedHistory: retained}
}

func firstItem(history []core.ChatHistoryItem) *core.ChatHistoryItem {
	if len(history) == 0 {
		return nil
	}
	return &history[0]
}

// OldestHistoryTurnRange 返回 DropOldestHistoryTurn 会删掉的连续区段 [start, end)；
// 无可删内容时 start == end。
func OldestHistoryTurnRange(history []core.ChatHistoryItem) (int, int) {
	firstBodyIndex := 0
	if messageRole(firstItem(history)) == "system" {
		firstBodyIndex = 1
	}
	if firstBodyIndex >= len(history) {
		return len(history), len(history)
	}
	start := firstBodyIndex
	for start < len(history) && history[start].ConversationSummary != "" {
		start++
	}
	if start >= len(history) {
		return len(history), len(history)
	}
	end := start + 1
	for end < len(history) && !isUserTurnStart(&history[end]) {
		end++
	}
	return start, end
}

// DropOldestHistoryTurn 丢掉最旧的一个普通轮次；跳过已有的压缩摘要行，保持摘要分层可回溯。
func DropOldestHistoryTurn(history []core.ChatHistoryItem) []core.ChatHistoryItem {
	start, end := OldestHistoryTurnRange(history)
	if end == start || end <= start {
		return history
	}
	result := make([]core.ChatHistoryItem, 0, len(history)-(end-start))
	result = append(result, history[:start]...)
	result = append(result, history[end:]...)
	return result
}

type summaryGenerationResult struct {
	content           string
	summarizedHistory []core.ChatHistoryItem
}

func reduceSummaryHistoryToHalf(
	summarizedHistory []core.ChatHistoryItem,
	requestHistory []core.ChatHistoryItem,
	targetTokens int,
	model utils.ModelConfig,
	prompt string,
) ([]core.ChatHistoryItem, []core.ChatHistoryItem) {
	reducedHistory := summarizedHistory
	reducedRequest := requestHistory
	for utils.CountChatHistoryTokens(reducedRequest, model) > targetTokens {
		nextHistory := DropOldestHistoryTurn(reducedHistory)
		if len(nextHistory) == len(reducedHistory) {
			break
		}
		reducedHistory = nextHistory
		reducedRequest = BuildSummaryRequest(reducedHistory, prompt).History
	}
	return reducedHistory, reducedRequest
}

func generateCompactionSummary(
	ctx context.Context,
	summarizedHistory []core.ChatHistoryItem,
	requestHistory []core.ChatHistoryItem,
	model utils.ModelConfig,
	llmApi apis.BaseLlmApi,
	callbacks *CompactionCallbacks,
	summarize SummarizeHistory,
	prompt string,
) (summaryGenerationResult, error) {
	currentHistory := summarizedHistory
	currentRequest := requestHistory
	content := ""
	streamCallbacks := SummaryCallbacks{
		OnContent: func(chunk string) {
			content += chunk
			if callbacks != nil && callbacks.OnStreamContent != nil {
				callbacks.OnStreamContent(chunk)
			}
		},
		OnContentComplete: func() {
			if callbacks != nil && callbacks.OnStreamComplete != nil {
				callbacks.OnStreamComplete()
			}
		},
	}

	retriedValidation := false
	for attempt := 0; attempt < 3; attempt++ {
		content = ""
		response, err := summarize(ctx, SummaryRequest{
			History:   currentRequest,
			Model:     model,
			LlmApi:    llmApi,
			Context:   ctx,
			Callbacks: streamCallbacks,
		})
		if err == nil {
			if content == "" && response != "" {
				content = response
			}
			if strings.TrimSpace(content) == "" {
				break
			}
			if validateErr := ValidateCompactionSummary(content); validateErr != nil {
				if !retriedValidation {
					retriedValidation = true
					next := make([]core.ChatHistoryItem, 0, len(currentRequest)+1)
					next = append(next, currentRequest...)
					next = append(next, core.ChatHistoryItem{Message: core.ChatMessage{
						Role: "user",
						Content: "Your previous handoff brief was rejected: " + validateErr.Error() +
							". Rewrite it using every required section heading with a non-empty value under each, concise and concrete.",
					}})
					currentRequest = next
					continue
				}
				return summaryGenerationResult{}, fmt.Errorf("invalid compaction summary: %w", validateErr)
			}
			break
		}
		if !utils.IsContextLengthError(err) || attempt == 2 {
			return summaryGenerationResult{}, err
		}
		currentTokens := utils.CountChatHistoryTokens(currentRequest, model)
		promptTokens := promptTokenCount(prompt)
		historyTokens := max(0, currentTokens-promptTokens)
		reducedHistory, reducedRequest := reduceSummaryHistoryToHalf(
			currentHistory,
			currentRequest,
			promptTokens+historyTokens/2,
			model,
			prompt,
		)
		if len(reducedHistory) == len(currentHistory) ||
			utils.CountChatHistoryTokens(reducedRequest, model) >= currentTokens {
			return summaryGenerationResult{}, err
		}
		currentHistory = reducedHistory
		currentRequest = reducedRequest
	}

	if strings.TrimSpace(content) == "" {
		return summaryGenerationResult{}, errors.New(i18n.T("compaction.summaryEmpty", nil))
	}
	return summaryGenerationResult{content: content, summarizedHistory: currentHistory}, nil
}

// CompactChatHistory 把聊天历史压缩成摘要形式。
func CompactChatHistory(
	chatHistory []core.ChatHistoryItem,
	model utils.ModelConfig,
	llmApi apis.BaseLlmApi,
	options *CompactionOptions,
) (*CompactionResult, error) {
	opts := CompactionOptions{}
	if options != nil {
		opts = *options
	}
	ctx := opts.Context
	if ctx == nil {
		ctx = context.Background()
	}
	prompt := compactionPrompt(opts.Instructions)

	contextLimit := utils.GetModelContextLimit(model, nil)
	historyToUse := chatHistory
	if !opts.ToolResultsCompacted {
		compacted := coreutil.CompactToolCallOutputs(chatHistory, coreutil.DefaultToolResultKeepRecent, &coreutil.ToolHistoryCompactionOptions{
			MaxExcerptCharsForTool: func(toolName string) *int {
				return CompactedResultExcerptCharsForTool(toolName, float64Ptr(float64(contextLimit)))
			},
		})
		historyToUse = compacted.History
	}
	maxTokens := utils.GetModelMaxTokens(model, nil)
	contextBudget, err := CompactionBudgetForWindow(float64(contextLimit), nil, maxTokens)
	if err != nil {
		return nil, err
	}
	split := SplitHistoryAtRetainBudget(historyToUse, contextBudget.RetainTokens, model)
	historyToSummarize := split.SummaryHistory
	if previousSummaryText(split.SummaryHistory) != "" {
		prompt += "\n\nAn earlier handoff brief is present in the history above as a fixed prefix. " +
			"Keep its still-valid facts and exact identifiers, and merge in only the newer turns after it."
	}
	buildSummaryRequest := func(history []core.ChatHistoryItem) []core.ChatHistoryItem {
		// 先微压缩清掉旧工具输出正文，再按成功/失败清洗摘要输入，大输出落盘只留引用。
		micro := MicroCompactHistory(history)
		cleaned := micro.History
		if ToolResultCompressionEnabled() {
			cleaned = SanitizeHistoryForSummary(cleaned)
		}
		return BuildSummaryRequest(cleaned, prompt).History
	}
	historyForCompaction := buildSummaryRequest(historyToSummarize)

	hasSystemMessageInHistory := false
	for _, item := range chatHistory {
		if item.Message.Role == "system" {
			hasSystemMessageInHistory = true
			break
		}
	}
	systemMessageReservation := 0
	if !hasSystemMessageInHistory {
		systemMessageReservation = opts.SystemMessageTokens
	}
	toolTokens := 0
	if opts.ToolDefinitionTokens != nil {
		toolTokens = max(0, *opts.ToolDefinitionTokens)
	} else if len(opts.Tools) > 0 {
		toolTokens = utils.CountToolDefinitionTokens(opts.Tools)
	}
	availableForInput := contextLimit - maxTokens - systemMessageReservation - max(0, toolTokens)

	for utils.CountChatHistoryTokens(historyForCompaction, model) > availableForInput && len(historyToSummarize) > 0 {
		coreutil.SessionLog.Debug("Compaction history too long, pruning oldest turn", map[string]any{
			"tokenCount":        utils.CountChatHistoryTokens(historyForCompaction, model),
			"availableForInput": availableForInput,
			"historyLength":     len(historyToSummarize),
		})
		prunedHistory := DropOldestHistoryTurn(historyToSummarize)
		if len(prunedHistory) == len(historyToSummarize) {
			coreutil.SessionLog.Warn("Cannot prune history further while maintaining valid conversation structure")
			break
		}
		historyToSummarize = prunedHistory
		historyForCompaction = buildSummaryRequest(historyToSummarize)
	}

	if utils.CountChatHistoryTokens(historyForCompaction, model) > availableForInput {
		return nil, errors.New(i18n.T("compaction.exceedsBudget", nil))
	}
	if opts.Summarize == nil {
		return nil, errors.New(i18n.T("compaction.noSummarizer", nil))
	}

	result, err := func() (*CompactionResult, error) {
		summary, err := generateCompactionSummary(
			ctx,
			historyToSummarize,
			historyForCompaction,
			model,
			llmApi,
			opts.Callbacks,
			opts.Summarize,
			prompt,
		)
		if err != nil {
			return nil, err
		}
		compactionContent := summary.content

		var systemMessage *core.ChatHistoryItem
		for i := range historyToUse {
			if historyToUse[i].Message.Role == "system" {
				systemMessage = &historyToUse[i]
				break
			}
		}
		// Todo 列表通过回放 Todo 结果重建，摘要必须把它带过去。
		todoState := readTodoState(historyToUse)
		todoCarry := buildTodoCarryContextItem(todoState.todos, todoState.nextID)
		compactionMessage := core.ChatHistoryItem{
			Message: core.ChatMessage{
				Role:    "assistant",
				Content: compactionContent,
			},
			ContextItems:        []core.ContextItemWithID{},
			ConversationSummary: compactionContent,
			CompactionCheckpoint: &core.CompactionCheckpoint{
				Kind:         "compact-checkpoint",
				CompactionID: uuid.NewString(),
			},
		}
		if todoCarry != nil {
			compactionMessage.ContextItems = []core.ContextItemWithID{*todoCarry}
		}
		compactedHistory := make([]core.ChatHistoryItem, 0, len(split.RetainedHistory)+2)
		if systemMessage != nil {
			compactedHistory = append(compactedHistory, *systemMessage)
		}
		compactedHistory = append(compactedHistory, compactionMessage)
		compactedHistory = append(compactedHistory, split.RetainedHistory...)

		originalTokens := utils.CountChatHistoryTokens(historyToUse, model)
		compactedTokens := utils.CountChatHistoryTokens(compactedHistory, model)
		if compactedTokens >= originalTokens {
			coreutil.SessionLog.Info("Summary did not shrink the history; keeping the original", map[string]any{
				"originalTokens":  originalTokens,
				"compactedTokens": compactedTokens,
			})
			index := 0
			if found := FindCompactionIndex(historyToUse); found != nil {
				index = *found
			}
			return &CompactionResult{
				CompactedHistory:  historyToUse,
				CompactionContent: compactionContent,
				CompactionIndex:   index,
				Abandoned:         true,
			}, nil
		}

		// 摘要确实缩短了历史才补回读过的文件、plan、skill 与后台任务，
		// 避免恢复内容把一次本来就勉强缩短的压缩又推回放弃条件。
		restoreOptions := RestoreOptions{}
		if opts.Restore != nil {
			restoreOptions = *opts.Restore
		}
		index := 0
		if systemMessage != nil {
			index = 1
		}
		if CompactionLifecycleHooksEnabled() {
			if restoreItem := BuildRestoreContextItem(historyToUse, model, restoreOptions); restoreItem != nil {
				compactionMessage.ContextItems = append(compactionMessage.ContextItems, *restoreItem)
			}
		}
		compactedHistory[index] = compactionMessage
		return &CompactionResult{
			CompactedHistory:  compactedHistory,
			CompactionContent: compactionContent,
			CompactionIndex:   index,
		}, nil
	}()
	if err != nil {
		coreutil.SessionLog.Error("Compaction failed", err)
		if opts.Callbacks != nil && opts.Callbacks.OnError != nil {
			opts.Callbacks.OnError(err)
		}
		return nil, err
	}
	return result, nil
}

func float64Ptr(v float64) *float64 { return &v }

// FindCompactionIndex 返回历史中压缩消息的索引；未找到返回 nil。
func FindCompactionIndex(chatHistory []core.ChatHistoryItem) *int {
	for index, item := range chatHistory {
		if item.ConversationSummary != "" ||
			(item.CompactionCheckpoint != nil && item.CompactionCheckpoint.Kind == "compact-checkpoint") {
			found := index
			return &found
		}
	}
	return nil
}

// PruneLastMessage 从末尾裁掉消息，使历史以助手或工具结果结尾。
func PruneLastMessage(chatHistory []core.ChatHistoryItem) []core.ChatHistoryItem {
	if len(chatHistory) == 0 {
		return chatHistory
	}
	if len(chatHistory) == 1 {
		return []core.ChatHistoryItem{}
	}
	secondToLast := chatHistory[len(chatHistory)-2]
	if secondToLast.Message.Role == "assistant" && len(secondToLast.Message.ToolCalls) > 0 {
		return chatHistory[:len(chatHistory)-2]
	}
	if secondToLast.Message.Role == "user" {
		return chatHistory[:len(chatHistory)-2]
	}
	return chatHistory[:len(chatHistory)-1]
}

// GetHistoryForLLM 返回发给模型的历史：保留 system 消息并截取压缩索引之后的部分。
func GetHistoryForLLM(fullHistory []core.ChatHistoryItem, compactionIndex *int) []core.ChatHistoryItem {
	if compactionIndex == nil || *compactionIndex >= len(fullHistory) {
		return fullHistory
	}
	var systemMessage *core.ChatHistoryItem
	if len(fullHistory) > 0 && fullHistory[0].Message.Role == "system" {
		systemMessage = &fullHistory[0]
	}
	messagesFromCompaction := fullHistory[*compactionIndex:]
	if systemMessage != nil && *compactionIndex > 0 {
		result := make([]core.ChatHistoryItem, 0, len(messagesFromCompaction)+1)
		result = append(result, *systemMessage)
		result = append(result, messagesFromCompaction...)
		return result
	}
	return messagesFromCompaction
}

// AutoCompactParams 是自动压缩检查的入参。
type AutoCompactParams struct {
	ChatHistory   []core.ChatHistoryItem
	Model         utils.ModelConfig
	SystemMessage string
	Tools         []utils.ChatCompletionTool
	// Measured 是上一轮 provider 上报的测量值及其前缀。
	Measured  *MeasuredRequest
	PrefixKey *string
}

// GetAutoCompactMessage 返回带上下文上限的自动压缩提示。
func GetAutoCompactMessage(model utils.ModelConfig) string {
	limit := utils.GetModelContextLimit(model, nil)
	return fmt.Sprintf(
		"Approaching context limit (%dK tokens). Auto-compacting chat history...",
		int(math.Round(float64(limit)/1000)),
	)
}

// CompactionUsage 是当前输入用量与压缩触发点的对照。
type CompactionUsage struct {
	InputTokens     int
	CompactAtTokens int
	ContextLimit    int
}

// triggerTokens 返回自动压缩触发点；保持普通阈值，预测增长字段供上层提前预警使用。
func triggerTokens(budget coreutil.DynamicCompactionBudget) int {
	return budget.CompactAtTokens
}

func prefixKeyValue(key *string) string {
	if key == nil {
		return ""
	}
	return *key
}

func measuredTokensFor(params AutoCompactParams) *int {
	if params.Measured == nil {
		return nil
	}
	tailTokens := 0
	if params.Measured.HistoryLength < len(params.ChatHistory) {
		tailTokens = utils.CountChatHistoryTokens(params.ChatHistory[params.Measured.HistoryLength:], params.Model)
	}
	return MeasuredInputTokens(params.Measured, MeasuredInputTokensInput{
		HistoryLength: len(params.ChatHistory),
		PrefixKey:     prefixKeyValue(params.PrefixKey),
		TailTokens:    tailTokens,
	})
}

// CompactionUsageFor 计算当前输入用量与压缩触发点；后台准备与触发判断共用同一组数字。
func CompactionUsageFor(params AutoCompactParams) CompactionUsage {
	measuredTokens := measuredTokensFor(params)
	inputTokens := 0
	if measuredTokens != nil {
		inputTokens = *measuredTokens
	} else {
		inputTokens = utils.CountTotalInputTokens(utils.TotalInputTokenParams{
			ChatHistory:   params.ChatHistory,
			SystemMessage: params.SystemMessage,
			Tools:         params.Tools,
			Model:         params.Model,
		})
	}
	contextLimit := utils.GetModelContextLimit(params.Model, nil)
	maxTokens := utils.GetModelMaxTokens(params.Model, nil)
	budget, _ := CompactionBudgetForWindow(float64(contextLimit), nil, maxTokens)
	return CompactionUsage{
		InputTokens:     inputTokens,
		CompactAtTokens: budget.CompactAtTokens,
		ContextLimit:    contextLimit,
	}
}

// ShouldAutoCompact 判断输入是否超过自动压缩触发点。
func ShouldAutoCompact(params AutoCompactParams) bool {
	measuredTokens := measuredTokensFor(params)
	inputTokens := 0
	if measuredTokens != nil {
		inputTokens = *measuredTokens
	} else {
		inputTokens = utils.CountTotalInputTokens(utils.TotalInputTokenParams{
			ChatHistory:   params.ChatHistory,
			SystemMessage: params.SystemMessage,
			Tools:         params.Tools,
			Model:         params.Model,
		})
	}
	contextLimit := utils.GetModelContextLimit(params.Model, nil)
	maxTokens := utils.GetModelMaxTokens(params.Model, nil)
	budget, _ := CompactionBudgetForWindow(float64(contextLimit), nil, maxTokens)
	compactionBuffer := budget.ReserveTokens

	toolTokens := 0
	if len(params.Tools) > 0 {
		toolTokens = utils.CountToolDefinitionTokens(params.Tools)
	}
	systemTokens := 0
	if params.SystemMessage != "" {
		systemTokens = promptTokenCount(params.SystemMessage)
	}
	shouldCompact := inputTokens > triggerTokens(budget)

	coreutil.SessionLog.Debug("Context usage check", map[string]any{
		"inputTokens":         inputTokens,
		"fromMeasurement":     measuredTokens != nil,
		"systemTokens":        systemTokens,
		"toolTokens":          toolTokens,
		"contextLimit":        contextLimit,
		"maxTokens":           maxTokens,
		"reservedForOutput":   maxTokens,
		"compactionBuffer":    compactionBuffer,
		"compactionThreshold": budget.CompactAtTokens,
		"retainTokens":        budget.RetainTokens,
		"keepRecentTokens":    budget.KeepRecentTokens,
		"shouldCompact":       shouldCompact,
	})
	return shouldCompact
}

// 下面是 core/tools/todo.ts（batch 10）的局部移植，压缩时用于把 todo 状态带进摘要消息。
const (
	todoDetailsPrefix = "tnt-todo:"
	todoToolName      = "Todo"
)

type todoItem struct {
	ID   int    `json:"id"`
	Text string `json:"text"`
	Done bool   `json:"done"`
}

type todoDetails struct {
	Action string     `json:"action"`
	Todos  []todoItem `json:"todos"`
	NextID int        `json:"nextId"`
	Error  string     `json:"error,omitempty"`
}

type todoState struct {
	todos  []todoItem
	nextID int
}

func readTodoState(history []core.ChatHistoryItem) todoState {
	todos := []todoItem{}
	nextID := 1
	applyPayload := func(content string) {
		markerIndex := strings.Index(content, todoDetailsPrefix)
		if markerIndex == -1 {
			return
		}
		var details todoDetails
		if err := json.Unmarshal([]byte(content[markerIndex+len(todoDetailsPrefix):]), &details); err != nil {
			return
		}
		if details.Todos != nil {
			todos = details.Todos
			if details.NextID != 0 {
				nextID = details.NextID
			}
		}
	}
	for _, item := range history {
		for _, contextItem := range item.ContextItems {
			applyPayload(contextItem.Content)
		}
		for _, state := range item.ToolCallStates {
			if state.ToolCall.Function.Name != todoToolName {
				continue
			}
			for _, output := range state.Output {
				applyPayload(output.Content)
			}
		}
	}
	return todoState{todos: todos, nextID: nextID}
}

func formatTodos(todos []todoItem) string {
	if len(todos) == 0 {
		return "No todos"
	}
	lines := make([]string, len(todos))
	for i, todo := range todos {
		mark := " "
		if todo.Done {
			mark = "x"
		}
		lines[i] = fmt.Sprintf("[%s] #%d: %s", mark, todo.ID, todo.Text)
	}
	return strings.Join(lines, "\n")
}

func serializeTodo(action string, todos []todoItem, nextID int, text string, errText string) string {
	details := todoDetails{Action: action, Todos: todos, NextID: nextID, Error: errText}
	encoded, _ := json.Marshal(details)
	return fmt.Sprintf("%s\n\n%s%s", text, todoDetailsPrefix, string(encoded))
}

func buildTodoCarryContextItem(todos []todoItem, nextID int) *core.ContextItemWithID {
	if len(todos) == 0 {
		return nil
	}
	return &core.ContextItemWithID{
		ContextItem: core.ContextItem{
			Name:        "todo-state",
			Description: "The todo list as it stood when the conversation was compacted",
			Content: serializeTodo(
				"list",
				todos,
				nextID,
				fmt.Sprintf("Current todo list:\n%s", formatTodos(todos)),
				"",
			),
		},
		ID: core.ContextItemID{ProviderTitle: "todo", ItemID: "todo-state"},
	}
}
