// 文件状态追踪：记录模型上次被展示或写入某个文件时的样子。写工具拒绝改动磁盘上
// 已变化的文件，否则会静默覆盖 TNT 之外（用户编辑器、格式化器、git 操作、后台任务）
// 做的工作。
//
// 来源：core/tools/fileState.ts
package tools

import (
	"bytes"
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
)

// 快照缓存上限：100 条 × 单条 256KB，内存占用封顶约 25MB。
const (
	maxHashBytes     = 4 * 1024 * 1024
	maxSnapshotBytes = 256 * 1024
	maxSnapshots     = 100
)

// fileStamp 是文件的一次指纹：大小、mtime、inode 与内容摘要。
// 大小/mtime/inode 可能在外部写入时全都不变（保留长度的格式化器、粗粒度文件系统时钟、
// 保持 inode 的编辑器），所以摘要才是让变化可观察的依据；过大的文件不做摘要。
type fileStamp struct {
	size    int64
	mtimeMs int64
	ino     uint64
	hash    string
}

func sameStamp(a, b *fileStamp) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.size == b.size &&
		a.mtimeMs == b.mtimeMs &&
		a.ino == b.ino &&
		(a.hash == "" || b.hash == "" || a.hash == b.hash)
}

type lruMap struct {
	order *list.List
	index map[string]*list.Element
}

func newLRU() *lruMap {
	return &lruMap{order: list.New(), index: map[string]*list.Element{}}
}

type lruEntry struct {
	key   string
	value string
}

func (l *lruMap) set(key, value string, limit int) {
	if element, ok := l.index[key]; ok {
		element.Value.(*lruEntry).value = value
		l.order.MoveToBack(element)
		return
	}
	element := l.order.PushBack(&lruEntry{key: key, value: value})
	l.index[key] = element
	for l.order.Len() > limit {
		oldest := l.order.Front()
		if oldest == nil {
			break
		}
		delete(l.index, oldest.Value.(*lruEntry).key)
		l.order.Remove(oldest)
	}
}

func (l *lruMap) delete(key string) {
	element, ok := l.index[key]
	if !ok {
		return
	}
	delete(l.index, key)
	l.order.Remove(element)
}

func (l *lruMap) clear() {
	l.order.Init()
	l.index = map[string]*list.Element{}
}

// readView 是一次显式 Read 展示的范围：同一指纹同一范围再读只回 stub。
type readView struct {
	stamp    *fileStamp
	rangeKey string
}

var (
	fileStateMu sync.Mutex
	snapshots   = newLRU()
	lastSeen    = map[string]*fileStamp{}
	// 已经宣告过变化时的指纹：否则长任务每一轮都重复同一个陈旧文件，重复的提示
	// 不再是信号；有了它同一变化只说一次，之后再变会再提。
	announced = map[string]*fileStamp{}
	// 模型上一次显式 Read 的视图；写工具落盘后清掉，下一次 Read 仍回全文。
	readViews = map[string]readView{}
	// 只被系统自动注入过片段（规则文件、截断的 @提及）的文件，修改前必须显式 Read。
	partialViews = map[string]bool{}
)

// inodeOf 通过反射读取平台 Stat_t 的 Ino 字段（Windows 没有该字段时返回 0）。
func inodeOf(info os.FileInfo) uint64 {
	value := reflect.ValueOf(info.Sys())
	if !value.IsValid() {
		return 0
	}
	if value.Kind() == reflect.Ptr {
		if value.IsNil() {
			return 0
		}
		value = value.Elem()
	}
	if value.Kind() != reflect.Struct {
		return 0
	}
	field := value.FieldByName("Ino")
	if !field.IsValid() {
		return 0
	}
	switch field.Kind() {
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return field.Uint()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if field.Int() >= 0 {
			return uint64(field.Int())
		}
	}
	return 0
}

// hashOf 返回文件内容的 sha256（超过 MAX_HASH_BYTES 时返回空串，不做摘要）。
// 同大小同 mtime 的改写只有读内容才看得出来，所以不做按元数据的摘要缓存。
// 调用方必须持有 fileStateMu。
func hashOf(filePath string, size int64) string {
	if size > maxHashBytes {
		return ""
	}
	content, err := os.ReadFile(filePath)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(content)
	return hex.EncodeToString(digest[:])
}

// stampOf 读取文件当前指纹；文件不存在或不可读时返回 nil。
// 调用方必须持有 fileStateMu。
func stampOf(filePath string) *fileStamp {
	info, err := os.Stat(filePath)
	if err != nil {
		return nil
	}
	ino := inodeOf(info)
	size := info.Size()
	mtimeMs := info.ModTime().UnixNano() / int64(1e6)
	return &fileStamp{
		size:    size,
		mtimeMs: mtimeMs,
		ino:     ino,
		hash:    hashOf(filePath, size),
	}
}

// seenKey 让符号链接与相对路径不会给同一个文件留下两条记录：键统一为解析后的路径。
func seenKey(filePath string) string {
	if resolved, err := filepath.EvalSymlinks(filePath); err == nil {
		return resolved
	}
	if absolute, err := filepath.Abs(filePath); err == nil {
		return absolute
	}
	return filePath
}

// snapshotOf 读取有界的内容快照；文件过大、含 NUL 或读不到时返回 nil。
func snapshotOf(filePath string) *string {
	info, err := os.Stat(filePath)
	if err != nil || info.Size() > maxSnapshotBytes {
		return nil
	}
	content, err := os.ReadFile(filePath)
	if err != nil {
		return nil
	}
	if bytes.IndexByte(content, 0) >= 0 {
		return nil
	}
	text := string(content)
	return &text
}

// rememberSnapshot 记录文件内容快照。调用方必须持有 fileStateMu。
func rememberSnapshot(filePath string) {
	snapshots.delete(filePath)
	content := snapshotOf(filePath)
	if content == nil {
		return
	}
	snapshots.set(filePath, *content, maxSnapshots)
}

// MarkFileAsSeen 记录模型刚写过或刚看过该文件（写入与全文提及）。
func MarkFileAsSeen(filePath string) {
	key := seenKey(filePath)
	fileStateMu.Lock()
	defer fileStateMu.Unlock()
	lastSeen[key] = stampOf(key)
	rememberSnapshot(key)
	// 重新读取就是重置：这之后的变化重新算新消息。
	delete(announced, key)
	delete(partialViews, key)
	delete(readViews, key)
}

// MarkFileRead 记录一次显式 Read 展示的范围；同一指纹同一范围的重复 Read 可回 stub。
func MarkFileRead(filePath, rangeKey string) {
	key := seenKey(filePath)
	fileStateMu.Lock()
	defer fileStateMu.Unlock()
	stamp := stampOf(key)
	lastSeen[key] = stamp
	rememberSnapshot(key)
	delete(announced, key)
	delete(partialViews, key)
	if stamp != nil {
		readViews[key] = readView{stamp: stamp, rangeKey: rangeKey}
	} else {
		delete(readViews, key)
	}
}

// UnchangedSinceLastRead 报告文件自上次同一范围的显式 Read 后没有变化。
func UnchangedSinceLastRead(filePath, rangeKey string) bool {
	key := seenKey(filePath)
	fileStateMu.Lock()
	defer fileStateMu.Unlock()
	view, ok := readViews[key]
	if !ok || view.rangeKey != rangeKey {
		return false
	}
	return sameStamp(view.stamp, stampOf(key))
}

// ReadUnchangedStubEnabled 报告未变文件的重复 Read 是否只回一行 stub；
// 环境变量 TNT_READ_UNCHANGED_STUB=0/false 可关闭。
func ReadUnchangedStubEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("TNT_READ_UNCHANGED_STUB"))) {
	case "0", "false", "off", "no":
		return false
	}
	return true
}

// FileUnchangedStub 是重复 Read 未变文件时替代全文的一行提示。
func FileUnchangedStub(filePath string) string {
	return fmt.Sprintf("File unchanged since last read: %s (content not repeated; Read again with a different range, or after the file changes)", filePath)
}

// MarkFilePartialView 记录系统自动注入（规则文件、截断的 @提及）只展示过片段的文件：
// 写工具要求模型先显式 Read 整份内容。
func MarkFilePartialView(filePath string) {
	key := seenKey(filePath)
	fileStateMu.Lock()
	defer fileStateMu.Unlock()
	lastSeen[key] = stampOf(key)
	rememberSnapshot(key)
	delete(announced, key)
	delete(readViews, key)
	partialViews[key] = true
}

// IsPartialView 报告文件当前只被系统注入过片段视图。
func IsPartialView(filePath string) bool {
	key := seenKey(filePath)
	fileStateMu.Lock()
	defer fileStateMu.Unlock()
	return partialViews[key]
}

// HasSeenFile 报告本次会话是否记录过该文件。
func HasSeenFile(filePath string) bool {
	key := seenKey(filePath)
	fileStateMu.Lock()
	defer fileStateMu.Unlock()
	_, ok := lastSeen[key]
	return ok
}

// ChangedFile 是模型看过但已不再相同的文件。
type ChangedFile struct {
	Path string
	// Deleted 为真表示文件已消失而不是内容不同。
	Deleted bool
	// Previous 是模型被展示过的内容（有有界快照时）。
	Previous *string
}

// ChangedFilesSinceSeen 返回模型看过且已变化的文件，每次变化只报告一次。
// 结果按路径排序，保证同一组变化每次生成相同文本。
func ChangedFilesSinceSeen() []ChangedFile {
	fileStateMu.Lock()
	defer fileStateMu.Unlock()
	changed := []ChangedFile{}
	for key, seen := range lastSeen {
		if seen == nil {
			continue
		}
		current := stampOf(key)
		if sameStamp(current, seen) {
			continue
		}
		if previous, ok := announced[key]; ok && sameStamp(previous, current) {
			continue
		}
		announced[key] = current
		var previous *string
		if element, ok := snapshots.index[key]; ok {
			snapshotCopy := element.Value.(*lruEntry).value
			previous = &snapshotCopy
		}
		changed = append(changed, ChangedFile{
			Path:     key,
			Deleted:  current == nil,
			Previous: previous,
		})
	}
	sort.Slice(changed, func(i, j int) bool { return changed[i].Path < changed[j].Path })
	return changed
}

// ChangedSinceSeen 报告文件是否在记录之后被外部改动过。
// 只在有正面证据时算数：记录时文件不在磁盘上没有指纹可比，那时拒绝会把测试夹具或
// 已消失的文件变成伪造的“别人改过”消息。
func ChangedSinceSeen(filePath string) bool {
	key := seenKey(filePath)
	fileStateMu.Lock()
	defer fileStateMu.Unlock()
	seen, ok := lastSeen[key]
	if !ok || seen == nil {
		return false
	}
	current := stampOf(key)
	if current == nil {
		return true
	}
	if current.size != seen.size || current.mtimeMs != seen.mtimeMs || current.ino != seen.ino {
		return true
	}
	// 指纹看似没变，摘要用来抓保留长度和时间戳的外部写入。
	return current.hash != "" && seen.hash != "" && current.hash != seen.hash
}

// ForgetSeenFiles 清空全部已见记录、快照与摘要缓存。
func ForgetSeenFiles() {
	fileStateMu.Lock()
	defer fileStateMu.Unlock()
	lastSeen = map[string]*fileStamp{}
	announced = map[string]*fileStamp{}
	readViews = map[string]readView{}
	partialViews = map[string]bool{}
	snapshots.clear()
}

// changedSinceSeen 是 ChangedSinceSeen 的包内别名（multiEdit 等同包工具按 TS 习惯调用）。
func changedSinceSeen(filePath string) bool { return ChangedSinceSeen(filePath) }

// InvalidateReadView 丢弃该文件的重复读缓存：编辑失败后模型需要重新看到全文才能修正 old_string。
func InvalidateReadView(filePath string) {
	key := seenKey(filePath)
	fileStateMu.Lock()
	defer fileStateMu.Unlock()
	delete(readViews, key)
}
