// 索引与缓存的硬上限执行：缓存按最旧先驱逐；索引先删一次性缓存（仓库地图、
// 自动补全与文档缓存），仍超限才丢弃代码索引并降级检索。
// 来源：core/storage/caps.ts
package storage

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// StorageCapActionReason 是限额动作原因。
type StorageCapActionReason string

const (
	CapReasonCacheEvict StorageCapActionReason = "cache-evict"
	CapReasonIndexCache StorageCapActionReason = "index-cache"
	CapReasonIndexDrop  StorageCapActionReason = "index-drop"
)

// StorageCapAction 是对一个文件或一组文件执行的动作。
type StorageCapAction struct {
	Path         string                 `json:"path"`
	RelativePath string                 `json:"relativePath"`
	SizeBytes    int64                  `json:"sizeBytes"`
	Reason       StorageCapActionReason `json:"reason"`
	Paths        []string               `json:"paths,omitempty"`
}

// StorageCapSizes 是索引与缓存的字节数。
type StorageCapSizes struct {
	IndexBytes int64 `json:"indexBytes"`
	CacheBytes int64 `json:"cacheBytes"`
}

// StorageCapError 是一个删除失败路径。
type StorageCapError struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// StorageCapReport 是限额执行结果。
type StorageCapReport struct {
	Root       string             `json:"root"`
	DryRun     bool               `json:"dryRun"`
	Limits     StorageLimits      `json:"limits"`
	Before     StorageCapSizes    `json:"before"`
	After      StorageCapSizes    `json:"after"`
	Actions    []StorageCapAction `json:"actions"`
	Degraded   bool               `json:"degraded"`
	FreedBytes int64              `json:"freedBytes"`
	Errors     []StorageCapError  `json:"errors"`
	Warnings   []string           `json:"warnings"`
}

// EnforceStorageCapsOptions 是限额执行参数。
type EnforceStorageCapsOptions struct {
	Env    map[string]string
	Limits *StorageLimits
	DryRun bool
}

func removeTarget(target string) error {
	if err := os.RemoveAll(target); err != nil {
		// EPERM 时退化为只删单个文件（Windows 上常见）。
		if os.IsPermission(err) {
			return os.Remove(target)
		}
		return err
	}
	return nil
}

type groupedCandidate struct {
	relativePath string
	paths        []StorageFileEntry
	sizeBytes    int64
	mtimeMs      int64
	reason       StorageCapActionReason
	tier         int
}

var sqliteIndexPattern = regexp.MustCompile(`^(index\.sqlite|autocompleteCache\.sqlite|docs\.sqlite)(-wal|-shm|-journal)?$`)

func groupIndexCandidates(files []StorageFileEntry) []groupedCandidate {
	candidates := []groupedCandidate{}
	lancedb := []StorageFileEntry{}
	for _, file := range files {
		if strings.HasPrefix(file.RelativePath, "index/lancedb/") {
			lancedb = append(lancedb, file)
		}
	}
	if len(lancedb) > 0 {
		minMtime := lancedb[0].MtimeMs
		var size int64
		for _, file := range lancedb {
			size += file.SizeBytes
			if file.MtimeMs < minMtime {
				minMtime = file.MtimeMs
			}
		}
		candidates = append(candidates, groupedCandidate{
			relativePath: "index/lancedb",
			paths:        lancedb,
			sizeBytes:    size,
			mtimeMs:      minMtime,
			reason:       CapReasonIndexDrop,
			tier:         2,
		})
	}
	sqliteFamilies := map[string][]StorageFileEntry{}
	loose := []StorageFileEntry{}
	for _, file := range files {
		if strings.HasPrefix(file.RelativePath, "index/lancedb/") {
			continue
		}
		baseName := path.Base(file.RelativePath)
		match := sqliteIndexPattern.FindStringSubmatch(baseName)
		if match != nil && strings.HasPrefix(file.RelativePath, "index/") {
			key := "index/" + match[1]
			sqliteFamilies[key] = append(sqliteFamilies[key], file)
			continue
		}
		loose = append(loose, file)
	}
	for key, family := range sqliteFamilies {
		isCore := key == "index/index.sqlite"
		isDisposable := key == "index/autocompleteCache.sqlite" || key == "index/docs.sqlite"
		if !isCore && !isDisposable {
			continue
		}
		minMtime := family[0].MtimeMs
		var size int64
		for _, file := range family {
			size += file.SizeBytes
			if file.MtimeMs < minMtime {
				minMtime = file.MtimeMs
			}
		}
		reason := CapReasonIndexDrop
		tier := 2
		_ = isCore
		if isDisposable {
			reason = CapReasonIndexCache
			tier = 1
		}
		candidates = append(candidates, groupedCandidate{
			relativePath: key,
			paths:        family,
			sizeBytes:    size,
			mtimeMs:      minMtime,
			reason:       reason,
			tier:         tier,
		})
	}
	for _, file := range loose {
		parts := strings.Split(file.RelativePath, "/")
		sub := ""
		if len(parts) > 1 {
			sub = parts[1]
		}
		// 索引目录里的设置类状态不是可丢弃的。
		if file.RelativePath == "index/globalContext.json" {
			continue
		}
		if strings.HasPrefix(file.RelativePath, "index/code-mode") || strings.HasPrefix(file.RelativePath, "code-mode/") {
			continue
		}
		disposable := strings.HasPrefix(file.RelativePath, "index/repo-map") ||
			strings.HasPrefix(file.RelativePath, "repo-map/") ||
			sub == "repo-map"
		reason := CapReasonIndexDrop
		tier := 2
		if disposable {
			reason = CapReasonIndexCache
			tier = 1
		}
		candidates = append(candidates, groupedCandidate{
			relativePath: file.RelativePath,
			paths:        []StorageFileEntry{file},
			sizeBytes:    file.SizeBytes,
			mtimeMs:      file.MtimeMs,
			reason:       reason,
			tier:         tier,
		})
	}
	return candidates
}

// EnforceStorageCaps 按上限驱逐缓存并裁剪索引。
func EnforceStorageCaps(root string, options EnforceStorageCapsOptions) StorageCapReport {
	resolved := ResolveStorageLimits(root, options.Env)
	limits := resolved.Limits
	if options.Limits != nil {
		limits = *options.Limits
	}
	dryRun := options.DryRun
	files := ListStorageFiles(root)
	cacheFiles := []StorageFileEntry{}
	indexFiles := []StorageFileEntry{}
	var before StorageCapSizes
	for _, file := range files {
		if file.Category == CategoryCache {
			cacheFiles = append(cacheFiles, file)
			before.CacheBytes += file.SizeBytes
		} else if file.Category == CategoryIndex {
			indexFiles = append(indexFiles, file)
			before.IndexBytes += file.SizeBytes
		}
	}
	actions := []StorageCapAction{}
	errorsList := []StorageCapError{}
	var freedBytes int64
	degraded := false

	execute := func(target string) bool {
		if dryRun {
			return true
		}
		if err := removeTarget(target); err != nil {
			errorsList = append(errorsList, StorageCapError{Path: target, Message: err.Error()})
			return false
		}
		return true
	}

	cacheExcess := before.CacheBytes - limits.CacheMaxBytes
	if cacheExcess > 0 {
		ordered := append([]StorageFileEntry{}, cacheFiles...)
		sort.SliceStable(ordered, func(left, right int) bool { return ordered[left].MtimeMs < ordered[right].MtimeMs })
		var freed int64
		for _, file := range ordered {
			if freed >= cacheExcess {
				break
			}
			if !execute(file.Path) {
				continue
			}
			actions = append(actions, StorageCapAction{Path: file.Path, RelativePath: file.RelativePath, SizeBytes: file.SizeBytes, Reason: CapReasonCacheEvict})
			freed += file.SizeBytes
			freedBytes += file.SizeBytes
		}
	}

	indexExcess := before.IndexBytes - limits.IndexMaxBytes
	if indexExcess > 0 {
		candidates := groupIndexCandidates(indexFiles)
		sort.SliceStable(candidates, func(left, right int) bool {
			if candidates[left].tier != candidates[right].tier {
				return candidates[left].tier < candidates[right].tier
			}
			return candidates[left].mtimeMs < candidates[right].mtimeMs
		})
		var freed int64
		for _, candidate := range candidates {
			if freed >= indexExcess {
				break
			}
			targets := []StorageFileEntry{}
			for _, file := range candidate.paths {
				if execute(file.Path) {
					targets = append(targets, file)
				}
			}
			if len(targets) == 0 {
				continue
			}
			var bytes int64
			paths := make([]string, 0, len(targets))
			for _, file := range targets {
				bytes += file.SizeBytes
				paths = append(paths, file.Path)
			}
			actions = append(actions, StorageCapAction{
				Path:         filepath.Join(root, filepath.FromSlash(candidate.relativePath)),
				RelativePath: candidate.relativePath,
				SizeBytes:    bytes,
				Reason:       candidate.reason,
				Paths:        paths,
			})
			freed += bytes
			freedBytes += bytes
			if candidate.reason == CapReasonIndexDrop {
				degraded = true
			}
		}
	}

	warnings := []string{}
	if degraded && dryRun {
		warnings = append(warnings, "Index trim would drop the code index; retrieval is degraded until the next reindex.")
	} else if degraded {
		warnings = append(warnings, "Index cap exceeded: the code index was dropped to stay under the cap; retrieval is degraded until the next reindex.")
	}
	if len(errorsList) > 0 {
		warnings = append(warnings, strconv.Itoa(len(errorsList))+" path(s) could not be removed; the caps will be retried on the next run.")
	}

	afterFiles := files
	if !dryRun {
		afterFiles = ListStorageFiles(root)
	}
	var after StorageCapSizes
	for _, file := range afterFiles {
		if file.Category == CategoryIndex {
			after.IndexBytes += file.SizeBytes
		} else if file.Category == CategoryCache {
			after.CacheBytes += file.SizeBytes
		}
	}
	if after.IndexBytes > limits.IndexMaxBytes && !degraded {
		warnings = append(warnings, "Index still uses "+FormatStorageBytes(after.IndexBytes)+" after trimming (cap "+FormatStorageBytes(limits.IndexMaxBytes)+").")
	}
	if after.CacheBytes > limits.CacheMaxBytes {
		warnings = append(warnings, "Cache still uses "+FormatStorageBytes(after.CacheBytes)+" after eviction (cap "+FormatStorageBytes(limits.CacheMaxBytes)+").")
	}
	return StorageCapReport{
		Root:       root,
		DryRun:     dryRun,
		Limits:     limits,
		Before:     before,
		After:      after,
		Actions:    actions,
		Degraded:   degraded,
		FreedBytes: freedBytes,
		Errors:     errorsList,
		Warnings:   warnings,
	}
}

const autoCapsStateFile = ".storage-caps-state.json"
const autoCapsIntervalMs int64 = 24 * 60 * 60 * 1000

// AutoStorageCapsResult 是启动自动限额的结果。
type AutoStorageCapsResult struct {
	Ran    bool              `json:"ran"`
	Reason string            `json:"reason"`
	Report *StorageCapReport `json:"report,omitempty"`
}

// MaybeEnforceStorageCaps 每天最多跑一次；TNT_STORAGE_CAPS=off 关闭。
func MaybeEnforceStorageCaps(root string, options EnforceStorageCapsOptions, now int64) AutoStorageCapsResult {
	env := options.Env
	if env == nil {
		env = map[string]string{}
	}
	if strings.EqualFold(env["TNT_STORAGE_CAPS"], "off") {
		return AutoStorageCapsResult{Ran: false, Reason: "disabled"}
	}
	if now == 0 {
		now = time.Now().UnixMilli()
	}
	statePath := filepath.Join(root, autoCapsStateFile)
	if data, err := os.ReadFile(statePath); err == nil {
		var state struct {
			LastRunAt *float64 `json:"lastRunAt"`
		}
		if json.Unmarshal(data, &state) == nil && state.LastRunAt != nil && now-int64(*state.LastRunAt) < autoCapsIntervalMs {
			return AutoStorageCapsResult{Ran: false, Reason: "not-due"}
		}
	}
	report := EnforceStorageCaps(root, options)
	if err := os.MkdirAll(root, 0o755); err == nil {
		payload, _ := json.Marshal(map[string]any{"lastRunAt": now, "freedBytes": report.FreedBytes})
		_ = coreutil.WriteFileAtomically(statePath, string(payload))
	}
	return AutoStorageCapsResult{Ran: true, Reason: "ran", Report: &report}
}
