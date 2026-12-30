// 记忆目录扫描：只读文件头部构建索引，缓存 header，失败时降级而不是抛错。
// 记忆目录是用户状态，半写文件、同名目录、无 frontmatter 文件都不能拖垮系统消息。
//
// 来源：core/memory/scan.ts
package memory

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"
)

// MaxScanBytes 是扫描时每个文件最多读取的字节数。
const MaxScanBytes = 8192

// MaxScanFiles 是一次扫描最多处理的文件数。
const MaxScanFiles = 400

// ScanResult 是一次目录扫描的结果。
type ScanResult struct {
	// Headers 是活跃记忆，作用域越具体越靠前。
	Headers []MemoryHeader
	// Archived 是被保留计划退休的记忆。
	Archived []ArchivedMemory
	// Unreadable 是完全读不了的文件路径。
	Unreadable []string
}

type cachedHeader struct {
	mtimeMs float64
	bytes   int64
	header  MemoryHeader
}

var (
	headerCacheMu sync.Mutex
	headerCache   = make(map[string]cachedHeader)
)

const maxCachedHeaders = 2000

// ClearMemoryScanCache 清空扫描缓存。
func ClearMemoryScanCache() {
	headerCacheMu.Lock()
	headerCache = make(map[string]cachedHeader)
	headerCacheMu.Unlock()
}

func readHead(filePath string, bytes int64) (string, bool) {
	file, err := os.Open(filePath)
	if err != nil {
		return "", false
	}
	defer file.Close()
	if bytes < 0 {
		bytes = 0
	}
	buf := make([]byte, bytes)
	n, err := file.Read(buf)
	if err != nil && n == 0 {
		return "", false
	}
	return string(buf[:n]), true
}

type memoryFileCandidate struct {
	filePath string
	mtimeMs  float64
	bytes    int64
}

func memoryFilesIn(dir string) []memoryFileCandidate {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	files := make([]memoryFileCandidate, 0)
	for _, entry := range entries {
		if !mdSuffixRe.MatchString(entry.Name()) {
			continue
		}
		filePath := filepath.Join(dir, entry.Name())
		info, err := os.Stat(filePath)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		files = append(files, memoryFileCandidate{
			filePath: filePath,
			mtimeMs:  float64(info.ModTime().UnixNano()) / 1e6,
			bytes:    info.Size(),
		})
	}
	return files
}

// ScanOptions 是 ScanMemoryDirs 的选项。
type ScanOptions struct {
	Today     string
	MaxActive *int
	MaxFiles  *int
}

// ScanMemoryDirs 扫描所有记忆目录：作用域靠前者优先，同作用域内新文件优先，
// 然后按保留计划裁掉过期、被替代和超容量的记忆。
func ScanMemoryDirs(locations []MemoryLocation, options ScanOptions) ScanResult {
	today := options.Today
	if today == "" {
		today = TodayIso(time.Now())
	}
	maxFiles := MaxScanFiles
	if options.MaxFiles != nil {
		maxFiles = *options.MaxFiles
	}

	headers := make([]MemoryHeader, 0)
	unreadable := make([]string, 0)
	seen := make(map[string]struct{})
	files := 0

	for _, location := range locations {
		candidates := memoryFilesIn(location.Dir)
		sort.SliceStable(candidates, func(i, j int) bool {
			if candidates[j].mtimeMs != candidates[i].mtimeMs {
				return candidates[j].mtimeMs < candidates[i].mtimeMs
			}
			return candidates[i].filePath < candidates[j].filePath
		})
		for _, candidate := range candidates {
			if files >= maxFiles {
				break
			}
			files++
			slug := SlugOf(filepath.Base(candidate.filePath))
			// 更具体的作用域已经回答了同名 slug。
			if _, ok := seen[slug]; ok {
				continue
			}
			headerCacheMu.Lock()
			cached, ok := headerCache[candidate.filePath]
			headerCacheMu.Unlock()
			var entry *MemoryHeader
			if ok && cached.mtimeMs == candidate.mtimeMs && cached.bytes == candidate.bytes && cached.header.Scope == location.Scope {
				h := cached.header
				entry = &h
			} else {
				entry = readHeader(candidate, location)
			}
			if entry == nil {
				unreadable = append(unreadable, candidate.filePath)
				continue
			}
			seen[slug] = struct{}{}
			headers = append(headers, *entry)
		}
	}

	plan := PlanRetention(headers, today, options.MaxActive)
	return ScanResult{Headers: plan.Active, Archived: plan.Archived, Unreadable: unreadable}
}

func readHeader(candidate memoryFileCandidate, location MemoryLocation) *MemoryHeader {
	head, ok := readHead(candidate.filePath, MaxScanBytes)
	if !ok {
		return nil
	}
	parsed := ParseMemory(head, MemoryFileInput{
		FilePath: candidate.filePath,
		Scope:    location.Scope,
		Team:     location.Team,
		MtimeMs:  candidate.mtimeMs,
		Bytes:    candidate.bytes,
	})
	header := parsed.MemoryHeader
	headerCacheMu.Lock()
	if len(headerCache) >= maxCachedHeaders {
		headerCache = make(map[string]cachedHeader)
	}
	headerCache[candidate.filePath] = cachedHeader{
		mtimeMs: candidate.mtimeMs,
		bytes:   candidate.bytes,
		header:  header,
	}
	headerCacheMu.Unlock()
	return &header
}

// ArchiveMemoryFile 把退休记忆移动到同级 archive/ 目录，返回目标路径。
// 归档目录里已有同名文件时加数字后缀，不丢任何一份。
func ArchiveMemoryFile(header MemoryHeader) (string, bool) {
	source := header.FilePath
	targetDir := filepath.Join(filepath.Dir(source), ArchiveDir)
	name := filepath.Base(source)
	stem := mdSuffixRe.ReplaceAllString(name, "")
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return "", false
	}
	target := filepath.Join(targetDir, name)
	for suffix := 2; ; suffix++ {
		if _, err := os.Stat(target); os.IsNotExist(err) {
			break
		}
		target = filepath.Join(targetDir, stem+"-"+strconv.Itoa(suffix)+".md")
	}
	if err := os.Rename(source, target); err != nil {
		return "", false
	}
	headerCacheMu.Lock()
	delete(headerCache, source)
	headerCacheMu.Unlock()
	return target, true
}

// ReadMemoryEntry 读取一条记忆的完整正文，仅用于实际注入的少数条目。
func ReadMemoryEntry(header MemoryHeader) (MemoryEntry, bool) {
	limit := header.Bytes
	if limit < 1024 {
		limit = 1024
	}
	content, ok := readHead(header.FilePath, limit)
	if !ok {
		return MemoryEntry{}, false
	}
	return ParseMemory(content, MemoryFileInput{
		FilePath: header.FilePath,
		Scope:    header.Scope,
		Team:     header.Team,
		MtimeMs:  header.MtimeMs,
		Bytes:    header.Bytes,
	}), true
}
