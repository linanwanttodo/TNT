// 本地用量账本：把每次请求追加到按日分文件的 JSONL（`$TNT_HOME/usage/usage-YYYY-MM-DD.jsonl`），
// 并提供读取与汇总入口。同步写入是有意为之：print 模式进程可能在一轮后立刻退出。
//
// 来源：core/usage/usageLedger.ts
package usage

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// UsageRetentionDays 之后的日文件会在下一次追加时被清理（与热力图窗口一致）。
const UsageRetentionDays = UsageWindowDays

// UsageMaxDailyBytes 是单日账本的大小上限；达到后停止追加，旧行仍可读。
const UsageMaxDailyBytes = 512 * 1024

var usageFilePattern = regexp.MustCompile(`^usage-(\d{4}-\d{2}-\d{2})\.jsonl$`)

var (
	lastPruneDayMu    sync.Mutex
	lastPruneDayByDir = map[string]string{}
)

// UsageLedgerDir 返回账本目录：`$TNT_HOME/usage`，除非 `TNT_USAGE_DIR` 指到别处（测试用）。
func UsageLedgerDir() string {
	if override := os.Getenv("TNT_USAGE_DIR"); override != "" {
		return override
	}
	return filepath.Join(util.GetTntGlobalPath(), "usage")
}

func normalizeUsageRecord(record UsageRecord) UsageRecord {
	currency := record.Currency
	if currency == "" {
		currency = "USD"
	}
	return UsageRecord{
		Timestamp:        record.Timestamp,
		SessionID:        record.SessionID,
		Model:            record.Model,
		InputTokens:      finiteNonNegativeInt(record.InputTokens),
		OutputTokens:     finiteNonNegativeInt(record.OutputTokens),
		CacheReadTokens:  finiteNonNegativeInt(record.CacheReadTokens),
		CacheWriteTokens: finiteNonNegativeInt(record.CacheWriteTokens),
		Cost:             finiteNonNegativeFloat(record.Cost),
		Currency:         currency,
		Estimated:        record.Estimated,
		Unpriced:         record.Unpriced,
	}
}

// jsNumber 模拟 JS 的 Number(value)：数字、数字字符串、布尔值可转，其余为 NaN。
func jsNumber(value any) float64 {
	switch v := value.(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case int64:
		return float64(v)
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return 0
		}
		parsed, err := strconv.ParseFloat(trimmed, 64)
		if err != nil {
			return math.NaN()
		}
		return parsed
	case bool:
		if v {
			return 1
		}
		return 0
	case nil:
		return 0
	default:
		return math.NaN()
	}
}

func finiteNonNegativeFromAny(value any) float64 {
	return finiteNonNegativeFloat(jsNumber(value))
}

func parseUsageRecord(raw any) (UsageRecord, bool) {
	value, ok := raw.(map[string]any)
	if !ok || value == nil {
		return UsageRecord{}, false
	}
	timestamp := jsNumber(value["timestamp"])
	if math.IsNaN(timestamp) || math.IsInf(timestamp, 0) || timestamp <= 0 {
		return UsageRecord{}, false
	}
	sessionID, _ := value["sessionId"].(string)
	model, _ := value["model"].(string)
	currency, ok := value["currency"].(string)
	if !ok {
		currency = "USD"
	}
	estimated, _ := value["estimated"].(bool)
	unpriced, _ := value["unpriced"].(bool)
	return UsageRecord{
		Timestamp:        int64(timestamp),
		SessionID:        sessionID,
		Model:            model,
		InputTokens:      int(finiteNonNegativeFromAny(value["inputTokens"])),
		OutputTokens:     int(finiteNonNegativeFromAny(value["outputTokens"])),
		CacheReadTokens:  int(finiteNonNegativeFromAny(value["cacheReadTokens"])),
		CacheWriteTokens: int(finiteNonNegativeFromAny(value["cacheWriteTokens"])),
		Cost:             finiteNonNegativeFromAny(value["cost"]),
		Currency:         currency,
		Estimated:        estimated,
		Unpriced:         unpriced,
	}, true
}

func pruneOldFiles(dir string, now int64) error {
	today := LocalDayKey(now)
	lastPruneDayMu.Lock()
	if lastPruneDayByDir[dir] == today {
		lastPruneDayMu.Unlock()
		return nil
	}
	lastPruneDayByDir[dir] = today
	lastPruneDayMu.Unlock()

	cutoff := ShiftDay(today, -UsageRetentionDays)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	// 账本里出现晚于今天的文件说明时钟被回拨（NTP 或手动改动）；
	// 此时按回拨后的 cutoff 清理会误删近期数据，所以这轮跳过，等时钟追上再清。
	for _, name := range names {
		match := usageFilePattern.FindStringSubmatch(name)
		if match != nil && match[1] > today {
			return nil
		}
	}
	for _, name := range names {
		match := usageFilePattern.FindStringSubmatch(name)
		if match == nil || match[1] >= cutoff {
			continue
		}
		// 已被其它进程删掉或锁住的文件不值得让追加失败。
		_ = os.Remove(filepath.Join(dir, name))
	}
	return nil
}

// AppendUsageRecordOptions 是追加选项；Dir/Now 为空时分别用账本目录与记录时间戳。
type AppendUsageRecordOptions struct {
	Dir string
	Now *int64
}

// AppendUsageRecord 把一条请求追加到其本地日的 JSONL 文件，返回是否写入成功。
func AppendUsageRecord(record UsageRecord, options AppendUsageRecordOptions) bool {
	dir := options.Dir
	if dir == "" {
		dir = UsageLedgerDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		util.Logger.Debug("Failed to append usage ledger record", map[string]any{"error": err.Error()})
		return false
	}
	file := filepath.Join(dir, fmt.Sprintf("usage-%s.jsonl", LocalDayKey(record.Timestamp)))
	var size int64
	if info, err := os.Stat(file); err == nil {
		size = info.Size()
	}
	if size >= UsageMaxDailyBytes {
		return false
	}
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(normalizeUsageRecord(record)); err != nil {
		util.Logger.Debug("Failed to append usage ledger record", map[string]any{"error": err.Error()})
		return false
	}
	if err := appendFileSync(file, buf.Bytes()); err != nil {
		util.Logger.Debug("Failed to append usage ledger record", map[string]any{"error": err.Error()})
		return false
	}
	now := record.Timestamp
	if options.Now != nil {
		now = *options.Now
	}
	if err := pruneOldFiles(dir, now); err != nil {
		util.Logger.Debug("Failed to append usage ledger record", map[string]any{"error": err.Error()})
		return false
	}
	return true
}

func appendFileSync(file string, data []byte) error {
	handle, err := os.OpenFile(file, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	if _, err := handle.Write(data); err != nil {
		_ = handle.Close()
		return err
	}
	return handle.Close()
}

// ReadUsageRecordsOptions 是读取选项；SinceDay 非空时只读该日及之后的文件。
type ReadUsageRecordsOptions struct {
	Dir      string
	SinceDay *string
}

type usageFileEntry struct {
	name string
	day  string
}

// ReadUsageRecords 读取所有可读的账本记录，可按 sinceDay 过滤。
func ReadUsageRecords(options ReadUsageRecordsOptions) []UsageRecord {
	dir := options.Dir
	if dir == "" {
		dir = UsageLedgerDir()
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []UsageRecord{}
	}
	files := make([]usageFileEntry, 0, len(entries))
	for _, entry := range entries {
		match := usageFilePattern.FindStringSubmatch(entry.Name())
		if match == nil {
			continue
		}
		day := match[1]
		if options.SinceDay != nil && day < *options.SinceDay {
			continue
		}
		files = append(files, usageFileEntry{name: entry.Name(), day: day})
	}
	sort.SliceStable(files, func(i, j int) bool { return files[i].day < files[j].day })

	records := []UsageRecord{}
	for _, file := range files {
		content, err := os.ReadFile(filepath.Join(dir, file.name))
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(content), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			var raw any
			if err := json.Unmarshal([]byte(line), &raw); err != nil {
				// 崩溃留下的半截行跳过，不影响其余记录。
				continue
			}
			if record, ok := parseUsageRecord(raw); ok {
				records = append(records, record)
			}
		}
	}
	return records
}

// ReadUsageSummaryOptions 是账本汇总选项；未指定时分别用当前时间、默认窗口与账本目录。
type ReadUsageSummaryOptions struct {
	Now        *int64
	WindowDays *int
	Dir        string
}

// ReadUsageSummary 从本地账本装配各界面渲染的用量汇总。
func ReadUsageSummary(options ReadUsageSummaryOptions) UsageSummary {
	now := time.Now().UnixMilli()
	if options.Now != nil {
		now = *options.Now
	}
	windowDays := UsageWindowDays
	if options.WindowDays != nil {
		windowDays = *options.WindowDays
	}
	today := LocalDayKey(now)
	effectiveWindow := windowDays
	if effectiveWindow < 1 {
		effectiveWindow = 1
	}
	sinceDay := ShiftDay(today, -(effectiveWindow - 1))
	records := ReadUsageRecords(ReadUsageRecordsOptions{Dir: options.Dir, SinceDay: &sinceDay})
	return SummarizeUsage(records, SummarizeUsageOptions{Now: now, WindowDays: &windowDays})
}
