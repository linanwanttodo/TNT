// 请求前准备：窗口将满时先压缩，再判定本次请求的前缀是否还能命中 provider 缓存；
// 两者都是整次请求级别的决定，在请求产生之前完成。
//
// 来源：core/stream/requestPreparation.ts
package stream

import (
	"context"
	"fmt"
	"math"
	"os"
	"reflect"
	"strings"
	"sync"
	"unicode/utf16"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/cache"
	"github.com/linanwanttodo/TNT/internal/core/compaction"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// CompactionRoundConfig 是请求前压缩所需的模型与摘要参数。
type CompactionRoundConfig struct {
	Model         schemas.ModelConfig
	LlmAPI        apis.BaseLlmApi
	IsHeadless    bool
	Callbacks     *StreamCallbacks
	SystemMessage string
	Tools         []utils.ChatCompletionTool
	// Abort 是轮次的中止信号。
	Abort context.Context
}

// PrepareRoundOptions 是 PrepareRoundRequest 的入参。
type PrepareRoundOptions struct {
	ChatHistory      []core.ChatHistoryItem
	RequestHeader    cache.RequestHeader
	PromptCacheKey   *string
	PrefixScope      string
	IsCompacting     bool
	ColdTurn         bool
	HistoryRewritten bool
	ForceCompaction  bool
	Compaction       CompactionRoundConfig
}

// PreparedRound 是请求前准备的结果。
type PreparedRound struct {
	ChatHistory    []core.ChatHistoryItem
	Compacted      bool
	Summarized     bool
	ReductionRatio *float64
	// PreviousHeader 是同一缓存键下上一次请求发送的头部。
	PreviousHeader *cache.RequestHeader
	// Verdict 是缓存前缀判定；压缩请求自带前缀，返回 nil。
	Verdict *cache.CachePrefixVerdict
}

const toolEvictionReason = "tool_eviction"

// defaultPrefixScope 与 prefixState 在没有会话时使用的回退作用域一致。
const defaultPrefixScope = "__session__"

// PrepareRoundRequest 执行请求前准备：旧工具结果清理 → 请求前压缩 → 缓存前缀判定。
func PrepareRoundRequest(ctx context.Context, options PrepareRoundOptions) (PreparedRound, error) {
	requestHeader := options.RequestHeader
	promptCacheKey := options.PromptCacheKey
	prefixScope := options.PrefixScope
	isCompacting := options.IsCompacting
	coldTurn := options.ColdTurn
	historyRewritten := options.HistoryRewritten
	forceCompaction := options.ForceCompaction
	compactionCfg := options.Compaction
	scopeValue := ""
	if promptCacheKey != nil {
		scopeValue = *promptCacheKey
	}
	if prefixScope != "" {
		scopeValue = prefixScope
	}
	// 没有会话作用域时传 nil，让 prefixState 使用它自己的 "__session__" 回退键。
	var prefixMemoryScope *string
	if scopeValue != "" {
		value := scopeValue
		prefixMemoryScope = &value
	}

	// 在其它任何读取历史之前先清理失效的工具输出字节：压缩检查与请求本身都应看到裁剪后的形式。
	// 压缩请求自己摘要前缀，跳过清理。
	provider := compactionCfg.Model.Provider
	modelName := compactionCfg.Model.Model
	utilsModel := modelConfigToUtils(compactionCfg.Model)
	evictionKey := defaultPrefixScope
	if scopeValue != "" {
		evictionKey = scopeValue
	}
	appliedEvicted := evictionShapesValue(evictionKey)
	var planned EvictionResult
	if isCompacting {
		planned = EvictionResult{History: options.ChatHistory, Evicted: 0}
	} else {
		allowGrowth := true
		contextWindow := utils.GetModelContextLimit(utilsModel, nil)
		var measuredTokens *int
		if promptCacheKey != nil {
			if measured := compaction.MeasuredRequestFor(*promptCacheKey); measured != nil {
				value := measured.PromptTokens
				measuredTokens = &value
			}
		}
		planned = EvictOldToolResults(EvictionOptions{
			History:             options.ChatHistory,
			ContextWindow:       contextWindow,
			MeasuredInputTokens: measuredTokens,
			AppliedEvicted:      appliedEvicted,
			AllowGrowth:         &allowGrowth,
		})
	}
	eviction := planned
	if !isCompacting && planned.Evicted > appliedEvicted {
		// 已清理集合的扩张受缓存温度门控：新吞掉的位置会让缓存前缀后移，
		// 热缓存下等到自然冷窗口再扩张，除非清理掉的字节明显多于重读成本。
		gap := compaction.CacheGapMs(provider, modelName)
		noCache := math.IsInf(gap, 0) || math.IsNaN(gap)
		cold := noCache || compaction.IsCacheCold(nowMs(), provider, modelName)
		if !cold {
			discount := 0.1
			if ratio := coreutil.CacheReadDiscountRatio(modelName); ratio != nil {
				discount = *ratio
			}
			newlyEvictedTokens := float64((planned.NewlyEvictedChars + 3) / 4)
			movingWindowTokens := float64((planned.MovingWindowChars + 3) / 4)
			worthIt := ShouldApplyWarmEviction(newlyEvictedTokens, movingWindowTokens, discount)
			coreutil.SessionLog.Info("Warm-cache eviction gate", map[string]any{
				"appliedEvicted":     appliedEvicted,
				"plannedEvicted":     planned.Evicted,
				"newlyEvictedTokens": int(newlyEvictedTokens),
				"movingWindowTokens": int(movingWindowTokens),
				"discount":           discount,
				"worthIt":            worthIt,
			})
			if !worthIt {
				disallowGrowth := false
				contextWindow := utils.GetModelContextLimit(utilsModel, nil)
				var measuredTokens *int
				if promptCacheKey != nil {
					if measured := compaction.MeasuredRequestFor(*promptCacheKey); measured != nil {
						value := measured.PromptTokens
						measuredTokens = &value
					}
				}
				eviction = EvictOldToolResults(EvictionOptions{
					History:             options.ChatHistory,
					ContextWindow:       contextWindow,
					MeasuredInputTokens: measuredTokens,
					AppliedEvicted:      appliedEvicted,
					AllowGrowth:         &disallowGrowth,
				})
			}
		}
	}
	if eviction.Evicted > appliedEvicted {
		coreutil.SessionLog.Info("Evicted old tool results from the request history", map[string]any{
			"evicted":       eviction.Evicted,
			"newlyEvicted":  eviction.Evicted - appliedEvicted,
			"keepRecentEnv": envValue("TNT_TOOL_EVICTION_KEEP"),
		})
	}

	preCompactionResult, err := HandlePreApiCompaction(ctx, eviction.History, CompactionHelperOptions{
		Model:         compactionCfg.Model,
		LlmAPI:        compactionCfg.LlmAPI,
		IsCompacting:  isCompacting,
		IsHeadless:    compactionCfg.IsHeadless,
		Callbacks:     compactionCfg.Callbacks,
		SystemMessage: compactionCfg.SystemMessage,
		Tools:         compactionCfg.Tools,
		Force:         forceCompaction,
		Abort:         compactionCfg.Abort,
	})
	if err != nil {
		return PreparedRound{}, err
	}

	// 与本次会话上一次请求比较（不只与上一轮）：跨轮移动的前缀代价最大且通常不可见。
	// 压缩请求自带摘要提示词，既不报告也不覆盖会话前缀。
	var previousHeader *cache.RequestHeader
	var verdict *cache.CachePrefixVerdict
	if !isCompacting {
		previousHeader = cache.RecallCachePrefix(prefixMemoryScope)
		verdict = cache.ClassifyCachePrefix(previousHeader, requestHeader, historyRewritten)
	}
	var finalVerdict *cache.CachePrefixVerdict
	if !isCompacting {
		finalVerdict = withEvictionAttribution(prefixMemoryScope, eviction.Evicted, verdict)
	}

	if finalVerdict != nil && finalVerdict.State == cache.CachePrefixInvalidated {
		// 用命名字段而不是哈希：知道工具列表动了才可行动，知道"有东西变了"不行。
		keys := cache.ComputeCachePrefixKeys(requestHeader)
		scenario := "mid_turn"
		if coldTurn {
			scenario = "turn_start"
		}
		meta := map[string]any{
			"reasons":  finalVerdict.Reasons,
			"prefix":   keys.Prefix,
			"system":   keys.System,
			"tools":    keys.Tools,
			"scenario": scenario,
		}
		coreutil.SessionLog.Warn("Request prefix invalidated", meta)
	}
	if !isCompacting {
		cache.RememberCachePrefix(prefixMemoryScope, requestHeader)
	}

	return PreparedRound{
		ChatHistory:    preCompactionResult.ChatHistory,
		Compacted:      preCompactionResult.WasCompacted,
		Summarized:     preCompactionResult.Summarized,
		ReductionRatio: preCompactionResult.ReductionRatio,
		PreviousHeader: previousHeader,
		Verdict:        finalVerdict,
	}, nil
}

func withEvictionAttribution(scope *string, evicted int, verdict *cache.CachePrefixVerdict) *cache.CachePrefixVerdict {
	key := defaultPrefixScope
	if scope != nil && *scope != "" {
		key = *scope
	}
	remembered := evictionShapesValue(key)
	evictionShapesSet(key, evicted)
	if evicted <= remembered {
		return verdict
	}
	var reasons []string
	if verdict != nil {
		reasons = append(reasons, verdict.Reasons...)
	}
	reasons = append(reasons, toolEvictionReason)
	return &cache.CachePrefixVerdict{State: cache.CachePrefixInvalidated, Reasons: reasons}
}

// MinViableOutputTokens 是请求能携带的最小输出预算：低于它回复在说出任何有用内容前就被截断。
const MinViableOutputTokens = 1024

// PruneHistoryToContextLimitOptions 是 PruneHistoryToContextLimit 的入参。
type PruneHistoryToContextLimitOptions struct {
	ChatHistory          []core.ChatHistoryItem
	Model                schemas.ModelConfig
	SystemMessage        string
	SystemMessageUpdates []string
	EnvironmentContext   *string
	Tools                []utils.ChatCompletionTool
}

// PruneHistoryToContextLimitResult 是裁剪结果。
type PruneHistoryToContextLimitResult struct {
	ChatHistory []core.ChatHistoryItem
	MaxTokens   *int
	PrunedTurns int
}

// encodeTextLength 复刻 tokenizer 里 encode(text).length 的估算（UTF-16 code unit / 4 向上取整）。
// shortcut: gpt-tokenizer 的真实 BPE 未接入（见 core/utils/tokenizer.go），与那里保持同一近似。
func encodeTextLength(text string) int {
	if text == "" {
		return 0
	}
	units := len(utf16.Encode([]rune(text)))
	return (units + 3) / 4
}

func envValue(key string) string {
	return strings.TrimSpace(os.Getenv(key))
}

// evictionShapes 按作用域记录上次请求以占位符发送的工具结果数。
var (
	evictionShapesMu sync.Mutex
	evictionShapes   = map[string]int{}
)

func evictionShapesValue(scope string) int {
	evictionShapesMu.Lock()
	defer evictionShapesMu.Unlock()
	return evictionShapes[scope]
}

func evictionShapesSet(scope string, value int) {
	evictionShapesMu.Lock()
	evictionShapes[scope] = value
	evictionShapesMu.Unlock()
}

// PruneHistoryToContextLimit 裁剪最旧的轮次直到请求装进模型上下文窗口。
// 最新用户指令及其工具结果永不裁剪；裁剪后仍装不下则报错而不是把请求发给 provider。
func PruneHistoryToContextLimit(options PruneHistoryToContextLimitOptions) (PruneHistoryToContextLimitResult, error) {
	model := options.Model
	utilsModel := modelConfigToUtils(model)
	history := options.ChatHistory
	const safetyBuffer = 100

	// 固定部分只算一次：裁剪只删历史条目，重复分词 system 与工具列表是浪费。
	systemTokens := 0
	if options.SystemMessage != "" {
		systemTokens = encodeTextLength(options.SystemMessage) + 4
	}
	updateTokens := 0
	for _, content := range options.SystemMessageUpdates {
		updateTokens += encodeTextLength(FormatInHistoryUpdate(content)) + 5
	}
	environmentTokens := 0
	if options.EnvironmentContext != nil {
		environmentTokens = encodeTextLength(*options.EnvironmentContext) + 4
	}
	toolTokens := 0
	if len(options.Tools) > 0 {
		toolTokens = utils.CountToolDefinitionTokens(options.Tools)
	}
	// 每条历史的 token 计数也只算一次：边删边整体重编码会让长会话的裁剪循环变成平方级。
	itemTokens := make([]int, len(history))
	historyTokens := 0
	for i, item := range history {
		itemTokens[i] = utils.CountChatHistoryItemTokens(item, utilsModel) + 3
		historyTokens += itemTokens[i]
	}
	contextLimit := utils.GetModelContextLimit(utilsModel, nil)
	configuredMaxTokens := utils.GetModelMaxTokens(utilsModel, nil)
	// 只有配置达到下限的预算才会被压到下限以下；显式很小的上限是操作者的选择。
	outputFloor := 1
	if configuredMaxTokens >= MinViableOutputTokens {
		outputFloor = MinViableOutputTokens
	}

	type validationResult struct {
		reservedForOutput int
		isValid           bool
		maxTokens         int
	}
	totalWith := func(tokens int) validationResult {
		headroom := math.Max(float64(safetyBuffer), 64)
		reserved, err := coreutil.CalculateMaxOutputTokens(
			float64(contextLimit),
			float64(tokens),
			float64(configuredMaxTokens),
			headroom,
		)
		if err != nil {
			reserved = 0
		}
		return validationResult{
			reservedForOutput: reserved,
			isValid:           reserved >= outputFloor && tokens+reserved+safetyBuffer <= contextLimit,
			maxTokens:         reserved,
		}
	}

	fixedTokens := systemTokens + updateTokens + environmentTokens + toolTokens
	historyCount := historyTokens
	validation := totalWith(historyCount + fixedTokens)
	prunedTurns := 0
	for len(history) > 1 && !validation.isValid {
		// 永不丢弃含最新用户消息的轮次：最旧可丢轮次若是最后一轮，裁剪无济于事，必须报错。
		lastUserIndex := -1
		for index, item := range history {
			if item.Message.Role == "user" {
				lastUserIndex = index
			}
		}
		prunedChatHistory := compaction.DropOldestHistoryTurn(history)
		if len(prunedChatHistory) == len(history) {
			break
		}
		removedCount := len(history) - len(prunedChatHistory)
		// DropOldestHistoryTurn 删除的是连续区段 [prefixLen, prefixLen+removedCount)。
		prefixLen := 0
		for prefixLen < len(prunedChatHistory) && prefixLen < len(history) &&
			reflect.DeepEqual(history[prefixLen], prunedChatHistory[prefixLen]) {
			prefixLen++
		}
		if lastUserIndex >= 0 && lastUserIndex >= prefixLen && lastUserIndex < prefixLen+removedCount {
			break
		}
		for i := prefixLen; i < prefixLen+removedCount && i < len(itemTokens); i++ {
			historyCount -= itemTokens[i]
		}
		itemTokens = append(itemTokens[:prefixLen], itemTokens[prefixLen+removedCount:]...)
		history = prunedChatHistory
		prunedTurns++
		validation = totalWith(historyCount + fixedTokens)
	}
	if prunedTurns > 0 {
		coreutil.SessionLog.Warn("Pruned oldest turns to fit the context window", map[string]any{
			"prunedTurns":    prunedTurns,
			"remainingItems": len(history),
		})
	}
	if !validation.isValid {
		var errorText string
		if validation.reservedForOutput < outputFloor {
			errorText = fmt.Sprintf(
				"only %d output tokens remain in the %d-token window, below the %d-token minimum for a usable reply; compact or start a new session instead of sending a request that can only truncate",
				validation.reservedForOutput, contextLimit, outputFloor,
			)
		} else {
			errorText = "the pruned history still exceeds the context limit"
		}
		return PruneHistoryToContextLimitResult{}, fmt.Errorf("%s", i18n.T("stream.contextValidationFailed", map[string]any{"error": errorText}))
	}
	maxTokens := validation.maxTokens
	return PruneHistoryToContextLimitResult{
		ChatHistory: history,
		MaxTokens:   &maxTokens,
		PrunedTurns: prunedTurns,
	}, nil
}
