// 缓存断点评估与报告：统计一轮请求里上一轮提示词有多少没从缓存读回，
// 超过噪声下限时把前缀差异写成文件，供日志与状态栏引用。
//
// 来源：core/cache/cacheBreakReport.ts
package cache

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// CACHE_MISS_NOISE_FLOOR_TOKENS 是缓存未命中的噪声下限，以下视为断点粒度噪声。
const CACHE_MISS_NOISE_FLOOR_TOKENS = 1024

const maxDiffChars = 20_000
const maxStoredPerSession = 20

// 没有 verdict 可跟随时的全部前缀字段。
var allPrefixFields = []string{
	"model",
	"temperature",
	"maxTokens",
	"mode",
	"systemMessage",
	"tools",
	"history_rewritten",
}

// SYSTEM_PROMPT_REWRITE_REASON 是系统提示词重写贡献的原因标签。
const SYSTEM_PROMPT_REWRITE_REASON = "system_prompt_rewrite"

// CacheRound 是一轮请求的计费输入与缓存读取。
type CacheRound struct {
	// InputTokens 是计费提示词 token（未缓存输入 + 缓存读 + 缓存写）。
	InputTokens      int
	CacheReadTokens  int
	CacheWriteTokens *int
	// ReportedCache 是粘性标记：本会话早期轮次是否上报过缓存活动。
	ReportedCache *bool
}

// CacheHitRate 返回该轮缓存命中率。
func CacheHitRate(round CacheRound) float64 {
	write := 0
	if round.CacheWriteTokens != nil {
		write = *round.CacheWriteTokens
	}
	return CacheHitRateFromTotal(round.InputTokens, round.CacheReadTokens, write)
}

// CacheBreakAssessment 是断点评估结果。
type CacheBreakAssessment struct {
	Report       bool    `json:"report"`
	PreviousRate float64 `json:"previousRate"`
	CurrentRate  float64 `json:"currentRate"`
	DropPoints   float64 `json:"dropPoints"`
	// MissedTokens 是上一轮提示词里没有从缓存读回的 token 数。
	MissedTokens int `json:"missedTokens"`
}

func reportedCacheActivity(round CacheRound) bool {
	if round.ReportedCache != nil && *round.ReportedCache {
		return true
	}
	write := 0
	if round.CacheWriteTokens != nil {
		write = *round.CacheWriteTokens
	}
	return round.CacheReadTokens+write > 0
}

// AssessCacheBreak 比较相邻两轮的命中率与未读回 token 数，判断是否值得报告。
func AssessCacheBreak(previous *CacheRound, current CacheRound) CacheBreakAssessment {
	previousRate := 0.0
	if previous != nil {
		previousRate = CacheHitRate(*previous)
	}
	currentRate := CacheHitRate(current)
	dropPoints := (previousRate - currentRate) * 100

	// 增长中的提示词不算 miss：新轮次的 token 从未出现在上一轮请求里。
	expectedRead := 0
	missedTokens := 0
	if previous != nil {
		expectedRead = min(previous.InputTokens, current.InputTokens)
		missedTokens = max(0, expectedRead-current.CacheReadTokens)
	}
	report := previous != nil && reportedCacheActivity(*previous) && missedTokens > CACHE_MISS_NOISE_FLOOR_TOKENS
	return CacheBreakAssessment{
		Report:       report,
		PreviousRate: previousRate,
		CurrentRate:  currentRate,
		DropPoints:   dropPoints,
		MissedTokens: missedTokens,
	}
}

const breakScopeKey = "__session__"

var (
	breakMu    sync.Mutex
	lastRounds = map[string]CacheRound{}
)

// RecordCacheRound 记录某作用域最近一轮，并按轮次里的缓存活动更新粘性标记。
func RecordCacheRound(scope *string, round CacheRound) {
	key := breakScopeKey
	if scope != nil {
		key = *scope
	}
	breakMu.Lock()
	defer breakMu.Unlock()
	previousReported := false
	if existing, ok := lastRounds[key]; ok && existing.ReportedCache != nil {
		previousReported = *existing.ReportedCache
	}
	write := 0
	if round.CacheWriteTokens != nil {
		write = *round.CacheWriteTokens
	}
	reported := previousReported || round.CacheReadTokens+write > 0
	round.ReportedCache = &reported
	lastRounds[key] = round
}

// RecallCacheRound 读取某作用域最近一轮。
func RecallCacheRound(scope *string) *CacheRound {
	key := breakScopeKey
	if scope != nil {
		key = *scope
	}
	breakMu.Lock()
	defer breakMu.Unlock()
	if round, ok := lastRounds[key]; ok {
		copied := round
		return &copied
	}
	return nil
}

// ForgetCacheRound 清除某作用域最近一轮：上下文重写后下一轮是新内容而非重复计费。
func ForgetCacheRound(scope *string) {
	key := breakScopeKey
	if scope != nil {
		key = *scope
	}
	breakMu.Lock()
	defer breakMu.Unlock()
	delete(lastRounds, key)
}

// ForgetCacheRounds 清空所有作用域最近一轮。
func ForgetCacheRounds() {
	breakMu.Lock()
	defer breakMu.Unlock()
	lastRounds = map[string]CacheRound{}
}

func boundedValue(value any) string {
	text := ""
	if s, ok := value.(string); ok {
		text = s
	} else {
		if value == nil {
			text = "null"
		} else {
			encoded, err := json.MarshalIndent(value, "", "  ")
			if err != nil {
				text = fmt.Sprint(value)
			} else {
				text = string(encoded)
			}
		}
	}
	if len(text) > maxDiffChars {
		return fmt.Sprintf("%s\n... %d more characters", text[:maxDiffChars], len(text)-maxDiffChars)
	}
	return text
}

// diffText 返回系统消息中移出与新增的行；跳过相同的两端，避免中段新增打印整段提示词。
func diffText(before, after string) (removed, added []string) {
	a := strings.Split(before, "\n")
	b := strings.Split(after, "\n")
	start := 0
	for start < len(a) && start < len(b) && a[start] == b[start] {
		start++
	}
	endA := len(a)
	endB := len(b)
	for endA > start && endB > start && a[endA-1] == b[endB-1] {
		endA--
		endB--
	}
	removed = a[start:endA]
	if len(removed) > 40 {
		removed = removed[:40]
	}
	added = b[start:endB]
	if len(added) > 40 {
		added = added[:40]
	}
	return removed, added
}

type toolIdentity struct {
	name string
	hash int32
}

func toolIdentityOf(tool any) toolIdentity {
	fn := map[string]any{}
	if raw, ok := tool.(map[string]any); ok {
		if function, ok := raw["function"].(map[string]any); ok {
			fn = function
		}
	} else if tool != nil {
		if encoded, err := json.Marshal(tool); err == nil {
			var decoded map[string]any
			if json.Unmarshal(encoded, &decoded) == nil {
				if function, ok := decoded["function"].(map[string]any); ok {
					fn = function
				}
			}
		}
	}
	name := "(unnamed)"
	if s, ok := fn["name"].(string); ok {
		name = s
	}
	description := ""
	if s, ok := fn["description"].(string); ok {
		description = s
	}
	params := fn["parameters"]
	if params == nil {
		params = map[string]any{}
	}
	encodedParams, _ := json.Marshal(params)
	return toolIdentity{
		name: name,
		hash: coreutil.HashString(fmt.Sprintf("%s|%s", description, string(encodedParams))),
	}
}

type toolDiff struct {
	Changed []string `json:"changed"`
	Moved   []string `json:"moved"`
	Added   []string `json:"added"`
	Removed []string `json:"removed"`
}

func diffTools(previous, current []any) toolDiff {
	before := make([]toolIdentity, len(previous))
	for i, tool := range previous {
		before[i] = toolIdentityOf(tool)
	}
	after := make([]toolIdentity, len(current))
	for i, tool := range current {
		after[i] = toolIdentityOf(tool)
	}
	changed := []string{}
	moved := []string{}
	shared := min(len(before), len(after))
	for i := 0; i < shared; i++ {
		if before[i].name != after[i].name {
			moved = append(moved, fmt.Sprintf("slot %d: %s -> %s", i, before[i].name, after[i].name))
		} else if before[i].hash != after[i].hash {
			changed = append(changed, before[i].name)
		}
	}
	added := []string{}
	for _, tool := range after[shared:] {
		added = append(added, tool.name)
	}
	removed := []string{}
	for _, tool := range before[shared:] {
		removed = append(removed, tool.name)
	}
	return toolDiff{Changed: changed, Moved: moved, Added: added, Removed: removed}
}

func headerJSONValue(header RequestHeader, field string) any {
	switch field {
	case "model":
		return header.Model
	case "temperature":
		if header.Temperature == nil {
			return nil
		}
		return *header.Temperature
	case "maxTokens":
		if header.MaxTokens == nil {
			return nil
		}
		return *header.MaxTokens
	case "mode":
		if header.Mode == nil {
			return nil
		}
		return *header.Mode
	}
	return nil
}

func reasonsInclude(reasons []string, target string) bool {
	for _, reason := range reasons {
		if reason == target {
			return true
		}
	}
	return false
}

func reasonsHaveSystemMessage(reasons []string) bool {
	for _, reason := range reasons {
		if strings.HasPrefix(reason, "systemMessage") {
			return true
		}
	}
	return false
}

// DescribePrefixDiff 按字段说明两轮之间前缀里移出了什么。
func DescribePrefixDiff(previous, current RequestHeader, reasons []string) map[string]any {
	diff := map[string]any{}

	for _, field := range []string{"model", "temperature", "maxTokens", "mode"} {
		if !reasonsInclude(reasons, field) {
			continue
		}
		before := headerJSONValue(previous, field)
		after := headerJSONValue(current, field)
		if sameValue(before, after) {
			continue
		}
		diff[field] = map[string]any{"before": before, "after": after}
	}

	systemBefore := ""
	if previous.SystemMessage != nil {
		systemBefore = *previous.SystemMessage
	}
	systemAfter := ""
	if current.SystemMessage != nil {
		systemAfter = *current.SystemMessage
	}
	if reasonsHaveSystemMessage(reasons) && systemBefore != systemAfter {
		removed, added := diffText(systemBefore, systemAfter)
		diff["systemMessage"] = map[string]any{"removed": removed, "added": added}
		if moved := describeSystemMessageTextChange(systemBefore, systemAfter); moved != "" {
			diff["systemMessageSections"] = moved
		}
	}

	updatesBefore := previous.SystemMessageUpdates
	updatesAfter := current.SystemMessageUpdates
	if reasonsHaveSystemMessage(reasons) && !sameValue(updatesBefore, updatesAfter) {
		boundedBefore := make([]string, len(updatesBefore))
		for i, value := range updatesBefore {
			boundedBefore[i] = boundedValue(value)
		}
		boundedAfter := make([]string, len(updatesAfter))
		for i, value := range updatesAfter {
			boundedAfter[i] = boundedValue(value)
		}
		diff["systemMessageUpdates"] = map[string]any{"before": boundedBefore, "after": boundedAfter}
	}

	if reasonsInclude(reasons, "tools") && !sameValue(previous.Tools, current.Tools) {
		diff["tools"] = diffTools(previous.Tools, current.Tools)
	}

	if reasonsInclude(reasons, "history_rewritten") {
		diff["history"] = "rewritten between rounds, so the cached messages no longer line up"
	}

	// mode 不属于前缀，但模式切换时的断点值得带上这个上下文。
	previousMode := headerJSONValue(previous, "mode")
	currentMode := headerJSONValue(current, "mode")
	if len(diff) > 0 && !sameValue(previousMode, currentMode) {
		diff["mode"] = map[string]any{"before": previousMode, "after": currentMode}
	}
	return diff
}

var unsafeFileNameRe = regexp.MustCompile(`[^A-Za-z0-9._-]`)

func safeFileName(value string) string {
	cleaned := unsafeFileNameRe.ReplaceAllString(value, "_")
	if len(cleaned) > 64 {
		cleaned = cleaned[:64]
	}
	if cleaned == "" {
		return "break"
	}
	return cleaned
}

// shortcut: core/session（batch 14）未落盘；会话 id 与断点目录通过钩子注入，
// 未注入时退回 "unknown" 与 sessions 目录下的缓存断点子目录。
var CurrentSessionID = func() string { return "" }

var CacheBreaksDir = func(sessionID string) string {
	if sessionID == "" {
		sessionID = "unknown"
	}
	return filepath.Join(coreutil.GetSessionsFolderPath(), sessionID, "cache-breaks")
}

// WriteCacheBreakReportOptions 是 WriteCacheBreakReport 的入参。
type WriteCacheBreakReportOptions struct {
	Verdict    *CachePrefixVerdict
	Previous   RequestHeader
	Current    RequestHeader
	Assessment CacheBreakAssessment
	// ExtraReasons 是合并进报告原因列表的额外原因。
	ExtraReasons []string
}

// WriteCacheBreakReport 把断点差异写到会话目录并返回路径；写入失败不丢评估，返回 nil。
func WriteCacheBreakReport(options WriteCacheBreakReportOptions) *string {
	verdict := options.Verdict
	previous := options.Previous
	current := options.Current
	assessment := options.Assessment
	sessionID := CurrentSessionID()
	dir := CacheBreaksDir(sessionID)
	if sessionID == "" {
		sessionID = "unknown"
	}
	reasons := []string{}
	if verdict != nil {
		reasons = append(reasons, verdict.Reasons...)
	} else {
		reasons = append(reasons, allPrefixFields...)
	}
	reasons = append(reasons, options.ExtraReasons...)
	prefixState := "cold"
	if verdict != nil {
		prefixState = string(verdict.State)
	}
	at := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	body := map[string]any{
		"at":      at,
		"session": sessionID,
		"reasons": reasons,
		"prefix":  prefixState,
		"hitRate": map[string]any{
			"previous":   roundTo(assessment.PreviousRate, 4),
			"current":    roundTo(assessment.CurrentRate, 4),
			"dropPoints": roundTo(assessment.DropPoints, 2),
		},
		"missedTokens": assessment.MissedTokens,
		"diff":         DescribePrefixDiff(previous, current, reasons),
	}
	encoded, err := json.MarshalIndent(body, "", "  ")
	if err != nil {
		coreutil.SessionLog.Warn("Could not write the cache break report", map[string]any{"error": err.Error()})
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		coreutil.SessionLog.Warn("Could not write the cache break report", map[string]any{"error": err.Error()})
		return nil
	}
	stamp := safeFileName(regexp.MustCompile(`[:.]`).ReplaceAllString(at, "-"))
	micros := int64(math.Floor(math.Mod(float64(time.Now().UnixNano()), 1e6)))
	// 同一毫秒内的第二次写入会撞名（Windows 时钟粒度更粗），改用独占创建，撞上就换带序号的备用名。
	for seq := 0; ; seq++ {
		name := fmt.Sprintf("%s-%d.json", stamp, micros)
		if seq > 0 {
			name = fmt.Sprintf("%s-%d-%d.json", stamp, micros, seq)
		}
		file := filepath.Join(dir, name)
		handle, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			coreutil.SessionLog.Warn("Could not write the cache break report", map[string]any{"error": err.Error()})
			return nil
		}
		_, err = handle.Write(encoded)
		if closeErr := handle.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			coreutil.SessionLog.Warn("Could not write the cache break report", map[string]any{"error": err.Error()})
			return nil
		}
		utils.PruneOldest(dir, maxStoredPerSession, nil)
		return &file
	}
}

func roundTo(value float64, digits int) float64 {
	scale := math.Pow(10, float64(digits))
	return math.Round(value*scale) / scale
}

// 下面两个辅助函数是 prompt/systemMessageSections.ts（batch 08）的局部移植，
// 只在断点报告里用来指出系统提示词哪一段变了。
var systemSectionMarkers = []struct {
	name   string
	marker string
}{
	{"planMode", `<context name="planMode">`},
	{"promptProfile", `<context name="profile">`},
	{"headless", "IMPORTANT: You are running in headless mode"},
	{"jsonOutput", "IMPORTANT: You are operating in JSON output mode"},
	{"outputStyle", `<context name="outputStyle"`},
	{"userRules", `<context name="userRules">`},
	{"environment", "Here is useful information about the environment you are running in:"},
}

func splitSystemMessageBySections(text string) map[string]string {
	type foundEntry struct {
		name string
		at   int
	}
	found := []foundEntry{}
	for _, entry := range systemSectionMarkers {
		if at := strings.Index(text, entry.marker); at >= 0 {
			found = append(found, foundEntry{name: entry.name, at: at})
		}
	}
	// 按出现位置排序（简单插入排序，最多 7 项）。
	for i := 1; i < len(found); i++ {
		for j := i; j > 0 && found[j].at < found[j-1].at; j-- {
			found[j], found[j-1] = found[j-1], found[j]
		}
	}
	parts := map[string]string{}
	if len(found) > 0 {
		parts["base"] = text[:found[0].at]
	} else {
		parts["base"] = text
	}
	for i, entry := range found {
		end := len(text)
		if i+1 < len(found) {
			end = found[i+1].at
		}
		parts[entry.name] = text[entry.at:end]
	}
	return parts
}

func describeSystemMessageTextChange(previous, current string) string {
	if previous == current {
		return ""
	}
	before := splitSystemMessageBySections(previous)
	after := splitSystemMessageBySections(current)
	moved := []string{}
	for name, text := range after {
		was, ok := before[name]
		if !ok {
			moved = append(moved, name+" added")
		} else if strings.TrimSpace(was) != strings.TrimSpace(text) {
			moved = append(moved, name+" rewritten")
		}
	}
	for name := range before {
		if _, ok := after[name]; !ok {
			moved = append(moved, name+" dropped")
		}
	}
	// map 遍历无序，排序保证输出稳定。
	for i := 1; i < len(moved); i++ {
		for j := i; j > 0 && moved[j] < moved[j-1]; j-- {
			moved[j], moved[j-1] = moved[j-1], moved[j]
		}
	}
	return strings.Join(moved, "; ")
}
