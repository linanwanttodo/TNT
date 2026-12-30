// 本地 dev-data 事件日志的批量轮转追加写入器。
//
// 与 TS 保持相同落盘格式（每行一个 JSON 对象、每个事件一个文件），但：
// - 内存排队异步刷盘，最多每 flushIntervalMs 一次或排队达到 flushBytes；
// - 单文件超过 maxFileBytes 时轮转，保留 maxFiles 个（活动文件 + 轮转兄弟）；
// - 整个 dev-data 目录有总量上限，按最旧的轮转文件优先删除，活动文件永不删除；
// - 所有失败在 console 报错后吞掉，dev data 是尽力而为的遥测，不能破坏调用方。
//
// 来源：core/data/devDataWriter.ts
package data

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// DevDataWriterOptions 是写入器可调参数；零值字段用默认值补齐。
type DevDataWriterOptions struct {
	MaxFileBytes      int64
	MaxFiles          int
	MaxTotalBytes     int64
	FlushIntervalMs   int64
	FlushBytes        int64
	CapScanIntervalMs int64
}

const (
	DEV_DATA_MAX_FILE_BYTES       = 10 * 1024 * 1024
	DEV_DATA_MAX_FILES            = 3
	DEV_DATA_MAX_TOTAL_BYTES      = 100 * 1024 * 1024
	DEV_DATA_FLUSH_INTERVAL_MS    = 1000
	DEV_DATA_FLUSH_BYTES          = 64 * 1024
	DEV_DATA_CAP_SCAN_INTERVAL_MS = 60_000
)

// 便于测试注入的钩子；生产路径就是 os.MkdirAll/appendFile 等直接调用。
var (
	mkdirAllFile = os.MkdirAll
)

type appendEntry struct {
	filepath string
	lines    []string
	done     bool
}

type appendBatch struct {
	entries   []*appendEntry
	cancelled bool
}

// BatchedRotatingAppendWriter 批量轮转追加写入器。
type BatchedRotatingAppendWriter struct {
	maxFileBytes      int64
	maxFiles          int
	maxTotalBytes     int64
	flushIntervalMs   int64
	flushBytes        int64
	capScanIntervalMs int64
	lastCapScanAt     int64

	mu          sync.Mutex
	queues      map[string][]string
	queuedBytes map[string]int64
	timer       *time.Timer
	flushChain  chan struct{} // 串行化异步刷盘；容量 1 的令牌锁
	inFlight    map[*appendBatch]struct{}
	closed      bool
}

func defaultInt64(v int64, fallback int64) int64 {
	if v == 0 {
		return fallback
	}
	return v
}

// NewBatchedRotatingAppendWriter 创建写入器并按 TS 默认值补齐缺省选项。
func NewBatchedRotatingAppendWriter(options DevDataWriterOptions) *BatchedRotatingAppendWriter {
	maxFiles := options.MaxFiles
	if maxFiles == 0 {
		maxFiles = DEV_DATA_MAX_FILES
	}
	if maxFiles < 1 {
		maxFiles = 1
	}
	w := &BatchedRotatingAppendWriter{
		maxFileBytes:      defaultInt64(options.MaxFileBytes, DEV_DATA_MAX_FILE_BYTES),
		maxFiles:          maxFiles,
		maxTotalBytes:     defaultInt64(options.MaxTotalBytes, DEV_DATA_MAX_TOTAL_BYTES),
		flushIntervalMs:   defaultInt64(options.FlushIntervalMs, DEV_DATA_FLUSH_INTERVAL_MS),
		flushBytes:        defaultInt64(options.FlushBytes, DEV_DATA_FLUSH_BYTES),
		capScanIntervalMs: defaultInt64(options.CapScanIntervalMs, DEV_DATA_CAP_SCAN_INTERVAL_MS),
		queues:            map[string][]string{},
		queuedBytes:       map[string]int64{},
		flushChain:        make(chan struct{}, 1),
		inFlight:          map[*appendBatch]struct{}{},
	}
	w.flushChain <- struct{}{}
	return w
}

// Append 排队一行（不含换行）。
func (w *BatchedRotatingAppendWriter) Append(filepath string, line string) {
	w.mu.Lock()
	w.queues[filepath] = append(w.queues[filepath], line)
	bytes := w.queuedBytes[filepath] + int64(len(line)) + 1
	w.queuedBytes[filepath] = bytes
	shouldFlushNow := bytes >= w.flushBytes
	if !shouldFlushNow {
		w.scheduleFlushLocked()
	}
	w.mu.Unlock()
	if shouldFlushNow {
		go func() { _ = w.Flush() }()
	}
}

func (w *BatchedRotatingAppendWriter) scheduleFlushLocked() {
	if w.timer != nil || w.closed {
		return
	}
	w.timer = time.AfterFunc(time.Duration(w.flushIntervalMs)*time.Millisecond, func() {
		w.mu.Lock()
		w.timer = nil
		w.mu.Unlock()
		_ = w.Flush()
	})
}

// Flush 立即把已排队的行落盘；并发调用安全，按到达顺序串行执行。
func (w *BatchedRotatingAppendWriter) Flush() error {
	w.mu.Lock()
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	pending := w.queues
	w.queues = map[string][]string{}
	w.queuedBytes = map[string]int64{}
	if len(pending) == 0 {
		w.mu.Unlock()
		return nil
	}
	batch := &appendBatch{}
	for filepath, lines := range pending {
		batch.entries = append(batch.entries, &appendEntry{filepath: filepath, lines: lines})
	}
	// 保持插入顺序不可得（map 无序）；按文件路径排序只为确定性。
	sort.Slice(batch.entries, func(i, j int) bool { return batch.entries[i].filepath < batch.entries[j].filepath })
	w.inFlight[batch] = struct{}{}
	w.mu.Unlock()

	// 串行化刷盘链：用带缓冲 channel 当令牌。
	<-w.flushChain
	defer func() {
		w.mu.Lock()
		delete(w.inFlight, batch)
		w.mu.Unlock()
		w.flushChain <- struct{}{}
	}()

	for _, entry := range batch.entries {
		w.mu.Lock()
		cancelled := batch.cancelled || entry.done
		w.mu.Unlock()
		if cancelled {
			continue
		}
		w.appendBatch(entry, batch)
	}
	return nil
}

// FlushSync 同步刷盘，供进程退出钩子使用；同时取消在途异步批次以免重复写入。
func (w *BatchedRotatingAppendWriter) FlushSync() {
	w.mu.Lock()
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	pending := map[string][]string{}
	collect := func(filepath string, lines []string) {
		pending[filepath] = append(pending[filepath], lines...)
	}
	for batch := range w.inFlight {
		batch.cancelled = true
		for _, entry := range batch.entries {
			if !entry.done {
				entry.done = true
				collect(entry.filepath, entry.lines)
			}
		}
	}
	for fp, lines := range w.queues {
		collect(fp, lines)
	}
	w.queues = map[string][]string{}
	w.queuedBytes = map[string]int64{}
	w.mu.Unlock()

	for fp, lines := range pending {
		func() {
			defer func() {
				if r := recover(); r != nil {
					fmt.Fprintln(os.Stderr, "Error writing local dev data:", r)
				}
			}()
			var builder strings.Builder
			for _, line := range lines {
				builder.WriteString(line)
				builder.WriteByte('\n')
			}
			payload := builder.String()
			if err := os.MkdirAll(filepath.Dir(fp), 0o755); err != nil {
				fmt.Fprintln(os.Stderr, "Error writing local dev data:", err)
				return
			}
			w.rotateIfNeededSync(fp, int64(len(payload)))
			if err := appendFile(fp, payload); err != nil {
				fmt.Fprintln(os.Stderr, "Error writing local dev data:", err)
			}
		}()
	}
}

var appendFile = func(path, payload string) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(payload)
	return err
}

// Discard 丢弃排队与在途的行（例如用户关闭遥测），不写盘。
func (w *BatchedRotatingAppendWriter) Discard() {
	w.mu.Lock()
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	for batch := range w.inFlight {
		batch.cancelled = true
	}
	w.queues = map[string][]string{}
	w.queuedBytes = map[string]int64{}
	w.mu.Unlock()
}

func (w *BatchedRotatingAppendWriter) appendBatch(entry *appendEntry, batch *appendBatch) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintln(os.Stderr, "Error writing local dev data:", r)
		}
	}()
	fp := entry.filepath
	var builder strings.Builder
	for _, line := range entry.lines {
		builder.WriteString(line)
		builder.WriteByte('\n')
	}
	payload := builder.String()
	if err := mkdirAllFile(filepath.Dir(fp), 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "Error writing local dev data:", err)
		return
	}
	w.mu.Lock()
	cancelled := batch.cancelled
	w.mu.Unlock()
	if cancelled {
		return
	}
	rotated := w.rotateIfNeeded(fp, int64(len(payload)))
	w.mu.Lock()
	cancelled = batch.cancelled
	w.mu.Unlock()
	if cancelled {
		return
	}
	if err := appendFile(fp, payload); err != nil {
		fmt.Fprintln(os.Stderr, "Error writing local dev data:", err)
		return
	}
	w.mu.Lock()
	entry.done = true
	cancelled = batch.cancelled
	now := time.Now().UnixMilli()
	needScan := false
	if !cancelled && (rotated || now-w.lastCapScanAt >= w.capScanIntervalMs) {
		w.lastCapScanAt = now
		needScan = true
	}
	w.mu.Unlock()
	if needScan {
		w.enforceTotalCap(filepath.Dir(filepath.Dir(fp)))
	}
}

func (w *BatchedRotatingAppendWriter) rotateIfNeeded(filepath string, incomingBytes int64) bool {
	info, err := os.Stat(filepath)
	if err != nil {
		return false
	}
	size := info.Size()
	if size == 0 || size+incomingBytes <= w.maxFileBytes {
		return false
	}
	for index := w.maxFiles - 1; index >= 1; index-- {
		from := filepath
		if index != 1 {
			from = fmt.Sprintf("%s.%d", filepath, index-1)
		}
		to := fmt.Sprintf("%s.%d", filepath, index)
		_ = os.Rename(from, to)
	}
	if w.maxFiles == 1 {
		_ = os.Remove(filepath)
	}
	return true
}

func (w *BatchedRotatingAppendWriter) rotateIfNeededSync(filepath string, incomingBytes int64) {
	info, err := os.Stat(filepath)
	if err != nil {
		return
	}
	size := info.Size()
	if size == 0 || size+incomingBytes <= w.maxFileBytes {
		return
	}
	for index := w.maxFiles - 1; index >= 1; index-- {
		from := filepath
		if index != 1 {
			from = fmt.Sprintf("%s.%d", filepath, index-1)
		}
		to := fmt.Sprintf("%s.%d", filepath, index)
		_ = os.Rename(from, to)
	}
	if w.maxFiles == 1 {
		_ = os.Remove(filepath)
	}
}

type rotatedFile struct {
	filepath string
	size     int64
	mtimeMs  int64
}

var rotatedNameRe = regexp.MustCompile(`\.jsonl\.\d+$`)

func (w *BatchedRotatingAppendWriter) enforceTotalCap(rootDir string) {
	var rotated []rotatedFile
	var total int64
	var scan func(dir string, depth int)
	scan = func(dir string, depth int) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			entryPath := filepath.Join(dir, entry.Name())
			info, err := entry.Info()
			if err != nil {
				continue
			}
			if info.IsDir() && depth < 2 {
				scan(entryPath, depth+1)
			} else if info.Mode().IsRegular() {
				total += info.Size()
				if rotatedNameRe.MatchString(entry.Name()) {
					rotated = append(rotated, rotatedFile{
						filepath: entryPath,
						size:     info.Size(),
						mtimeMs:  info.ModTime().UnixMilli(),
					})
				}
			}
		}
	}
	scan(rootDir, 0)
	if total <= w.maxTotalBytes {
		return
	}
	sort.Slice(rotated, func(i, j int) bool { return rotated[i].mtimeMs < rotated[j].mtimeMs })
	for _, file := range rotated {
		if total <= w.maxTotalBytes {
			break
		}
		if err := os.Remove(file.filepath); err == nil {
			total -= file.size
		}
	}
}
