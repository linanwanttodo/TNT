// 状态目录（`~/.tnt` 或 TNT_GLOBAL_DIR）保留策略：
// 会话与回收站按天数/体积上限过期（会话是移进 trash 而不是直接删除）、
// 附件仅在注册了引用提供者时才有资格清理；所有磁盘操作都拒绝符号链接逃逸。
//
// 来源：core/util/retention.ts
package util

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	retentionDayMs = 24 * 60 * 60 * 1000
	retentionMiB   = 1024 * 1024
	retentionGiB   = 1024 * retentionMiB
)

// RetentionPolicy 是保留策略阈值（毫秒/字节）。
type RetentionPolicy struct {
	SessionMaxAgeMs      int64 `json:"sessionMaxAgeMs"`
	SessionMaxTotalBytes int64 `json:"sessionMaxTotalBytes"`
	SessionOversizeBytes int64 `json:"sessionOversizeBytes"`
	TrashMaxAgeMs        int64 `json:"trashMaxAgeMs"`
	TrashMaxTotalBytes   int64 `json:"trashMaxTotalBytes"`
	ActiveWindowMs       int64 `json:"activeWindowMs"`
	AttachmentsMaxAgeMs  int64 `json:"attachmentsMaxAgeMs"`
}

// DefaultRetentionPolicy 是默认保留策略。
var DefaultRetentionPolicy = RetentionPolicy{
	SessionMaxAgeMs:      90 * retentionDayMs,
	SessionMaxTotalBytes: 2 * retentionGiB,
	SessionOversizeBytes: 50 * retentionMiB,
	TrashMaxAgeMs:        30 * retentionDayMs,
	TrashMaxTotalBytes:   retentionGiB,
	ActiveWindowMs:       60 * 60 * 1000,
	AttachmentsMaxAgeMs:  90 * retentionDayMs,
}

// AutoRetentionIntervalMs 是自动清理的最小间隔（每天最多一次）。
const AutoRetentionIntervalMs int64 = retentionDayMs

// ResolvedRetention 是解析后的开关与策略。
type ResolvedRetention struct {
	Enabled bool
	Policy  RetentionPolicy
	Source  string // default | env | settings
}

// RetentionSettings 是 settings.json 的 retention 配置（指针表示可缺省）。
type RetentionSettings struct {
	Enabled               *bool    `json:"enabled,omitempty"`
	SessionMaxAgeDays     *float64 `json:"sessionMaxAgeDays,omitempty"`
	SessionMaxTotalBytes  *float64 `json:"sessionMaxTotalBytes,omitempty"`
	SessionOversizeBytes  *float64 `json:"sessionOversizeBytes,omitempty"`
	TrashMaxAgeDays       *float64 `json:"trashMaxAgeDays,omitempty"`
	TrashMaxTotalBytes    *float64 `json:"trashMaxTotalBytes,omitempty"`
	AttachmentsMaxAgeDays *float64 `json:"attachmentsMaxAgeDays,omitempty"`
}

func positiveNumber(value *float64) (float64, bool) {
	if value == nil || *value <= 0 || *value != *value {
		return 0, false
	}
	return *value, true
}

// osEnvMap 把当前进程环境转成 map，供未传 env 的调用方使用。
func osEnvMap() map[string]string {
	result := map[string]string{}
	for _, entry := range os.Environ() {
		if idx := strings.IndexByte(entry, '='); idx >= 0 {
			result[entry[:idx]] = entry[idx+1:]
		}
	}
	return result
}

func retentionSettingsFromMap(raw map[string]any) *RetentionSettings {
	settings := &RetentionSettings{}
	number := func(key string) *float64 {
		value, ok := raw[key].(float64)
		if !ok {
			return nil
		}
		return &value
	}
	if enabled, ok := raw["enabled"].(bool); ok {
		settings.Enabled = &enabled
	}
	settings.SessionMaxAgeDays = number("sessionMaxAgeDays")
	settings.SessionMaxTotalBytes = number("sessionMaxTotalBytes")
	settings.SessionOversizeBytes = number("sessionOversizeBytes")
	settings.TrashMaxAgeDays = number("trashMaxAgeDays")
	settings.TrashMaxTotalBytes = number("trashMaxTotalBytes")
	settings.AttachmentsMaxAgeDays = number("attachmentsMaxAgeDays")
	return settings
}

// ResolveRetention 合并默认值、settings.json 的 retention 与 TNT_RETENTION 环境变量。
// settings 可为 bool、RetentionSettings、*RetentionSettings 或 map[string]any。
func ResolveRetention(env map[string]string, settings any) ResolvedRetention {
	if env == nil {
		env = osEnvMap()
	}
	policy := DefaultRetentionPolicy
	enabled := true
	source := "default"

	switch typed := settings.(type) {
	case bool:
		if !typed {
			enabled = false
			source = "settings"
		}
	case *bool:
		if typed != nil && !*typed {
			enabled = false
			source = "settings"
		}
	case RetentionSettings:
		applyRetentionSettings(&policy, &enabled, &source, &typed)
	case *RetentionSettings:
		if typed != nil {
			applyRetentionSettings(&policy, &enabled, &source, typed)
		}
	case map[string]any:
		applyRetentionSettings(&policy, &enabled, &source, retentionSettingsFromMap(typed))
	}

	if envValue, ok := env["TNT_RETENTION"]; ok {
		normalized := strings.ToLower(strings.TrimSpace(envValue))
		switch normalized {
		case "off", "false", "0":
			enabled = false
			source = "env"
		case "on", "true", "1":
			enabled = true
			source = "env"
		}
	}
	return ResolvedRetention{Enabled: enabled, Policy: policy, Source: source}
}

func applyRetentionSettings(policy *RetentionPolicy, enabled *bool, source *string, settings *RetentionSettings) {
	if settings.Enabled != nil {
		*enabled = *settings.Enabled
		*source = "settings"
	}
	if days, ok := positiveNumber(settings.SessionMaxAgeDays); ok {
		policy.SessionMaxAgeMs = int64(days * retentionDayMs)
	}
	if bytes, ok := positiveNumber(settings.SessionMaxTotalBytes); ok {
		policy.SessionMaxTotalBytes = int64(bytes)
	}
	if bytes, ok := positiveNumber(settings.SessionOversizeBytes); ok {
		policy.SessionOversizeBytes = int64(bytes)
	}
	if days, ok := positiveNumber(settings.TrashMaxAgeDays); ok {
		policy.TrashMaxAgeMs = int64(days * retentionDayMs)
	}
	if bytes, ok := positiveNumber(settings.TrashMaxTotalBytes); ok {
		policy.TrashMaxTotalBytes = int64(bytes)
	}
	if days, ok := positiveNumber(settings.AttachmentsMaxAgeDays); ok {
		policy.AttachmentsMaxAgeMs = int64(days * retentionDayMs)
	}
}

// RetentionRoot 解析状态根目录，不创建任何目录（只读报告安全）。
func RetentionRoot(env map[string]string) string {
	if env == nil {
		env = osEnvMap()
	}
	if override := env["TNT_GLOBAL_DIR"]; override != "" {
		if filepath.IsAbs(override) {
			return override
		}
		if resolved, err := filepath.Abs(override); err == nil {
			return resolved
		}
		return override
	}
	home, err := os.UserHomeDir()
	if err != nil {
		home = ""
	}
	return filepath.Join(home, ".tnt")
}

// ReadRetentionSettings 读取 `<root>/settings.json` 的 retention 键；解析失败返回 nil。
func ReadRetentionSettings(root string) any {
	data, err := os.ReadFile(filepath.Join(root, "settings.json"))
	if err != nil {
		return nil
	}
	var parsed map[string]any
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil
	}
	value, ok := parsed["retention"]
	if !ok {
		return nil
	}
	switch typed := value.(type) {
	case bool:
		return typed
	case map[string]any:
		return typed
	default:
		return nil
	}
}

// SessionKind 是会话存储形态。
type SessionKind string

const (
	SessionKindCLIDir     SessionKind = "cli-dir"
	SessionKindVSCodeFile SessionKind = "vscode-file"
)

// SessionEntry 是扫描到的一个会话。
type SessionEntry struct {
	ID              string      `json:"id"`
	Kind            SessionKind `json:"kind"`
	Path            string      `json:"path"`
	SizeBytes       int64       `json:"sizeBytes"`
	MtimeMs         int64       `json:"mtimeMs"`
	UpdatedAtMs     int64       `json:"updatedAtMs"`
	ParentSessionID string      `json:"parentSessionId,omitempty"`
	Title           string      `json:"title,omitempty"`
	Leased          bool        `json:"leased"`
	Symlinked       bool        `json:"symlinked"`
}

// TrashEntry 是回收站里的一个条目。
type TrashEntry struct {
	Path        string `json:"path"`
	SizeBytes   int64  `json:"sizeBytes"`
	TrashedAtMs int64  `json:"trashedAtMs"`
	MtimeMs     int64  `json:"mtimeMs"`
	Symlinked   bool   `json:"symlinked"`
}

// AttachmentFile 是 attachments/ 下的一个文件。
type AttachmentFile struct {
	Path      string `json:"path"`
	SizeBytes int64  `json:"sizeBytes"`
	MtimeMs   int64  `json:"mtimeMs"`
}

// TreeMeasure 是目录树统计。
type TreeMeasure struct {
	SizeBytes     int64
	FileCount     int
	NewestMtimeMs int64
	OldestMtimeMs int64
}

// MeasureTree 递归统计文件或目录；符号链接只按链接本身计量、不跟随。
func MeasureTree(target string) TreeMeasure {
	result := TreeMeasure{OldestMtimeMs: -1}
	stack := []string{target}
	for len(stack) > 0 {
		current := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		info, err := os.Lstat(current)
		if err != nil {
			continue
		}
		mtime := info.ModTime().UnixMilli()
		if mtime > result.NewestMtimeMs {
			result.NewestMtimeMs = mtime
		}
		if result.OldestMtimeMs < 0 || mtime < result.OldestMtimeMs {
			result.OldestMtimeMs = mtime
		}
		if info.IsDir() {
			entries, err := os.ReadDir(current)
			if err != nil {
				continue
			}
			for _, entry := range entries {
				stack = append(stack, filepath.Join(current, entry.Name()))
			}
		} else {
			result.SizeBytes += info.Size()
			result.FileCount++
		}
	}
	if result.OldestMtimeMs < 0 {
		result.OldestMtimeMs = 0
	}
	return result
}

func readJSONFile(target string) map[string]any {
	data, err := os.ReadFile(target)
	if err != nil {
		return nil
	}
	var parsed any
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil
	}
	object, ok := parsed.(map[string]any)
	if !ok {
		return nil
	}
	return object
}

func parseTimeMs(value any) (int64, bool) {
	text, ok := value.(string)
	if !ok {
		return 0, false
	}
	layouts := []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05", "2006-01-02"}
	for _, layout := range layouts {
		if parsed, err := time.Parse(layout, text); err == nil {
			return parsed.UnixMilli(), true
		}
	}
	return 0, false
}

func pidAlive(pid int) bool {
	process, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = process.Signal(syscall.Signal(0))
	if err == nil {
		return true
	}
	return errors.Is(err, syscall.EPERM) || strings.Contains(strings.ToLower(err.Error()), "operation not permitted")
}

func leaseHeld(sessionDir string, now, activeWindowMs int64) bool {
	lockPath := filepath.Join(sessionDir, "lock")
	info, err := os.Lstat(lockPath)
	if err != nil {
		return false
	}
	holder := readJSONFile(lockPath)
	if holder != nil {
		if pidValue, ok := holder["pid"].(float64); ok && pidValue > 0 && pidValue == float64(int(pidValue)) {
			return pidAlive(int(pidValue))
		}
	}
	return now-info.ModTime().UnixMilli() < activeWindowMs
}

// ScanOptions 是扫描配置；零值表示使用当前时间与默认活跃窗口。
type ScanOptions struct {
	Now            int64
	ActiveWindowMs int64
}

// ScanSessions 扫描 `<root>/sessions/` 下的 CLI 目录与 VS Code json 文件。
func ScanSessions(root string, options ...ScanOptions) []SessionEntry {
	now := time.Now().UnixMilli()
	activeWindowMs := DefaultRetentionPolicy.ActiveWindowMs
	if len(options) > 0 {
		if options[0].Now != 0 {
			now = options[0].Now
		}
		if options[0].ActiveWindowMs != 0 {
			activeWindowMs = options[0].ActiveWindowMs
		}
	}
	sessionsDir := filepath.Join(root, "sessions")
	dirEntries, err := os.ReadDir(sessionsDir)
	if err != nil {
		return nil
	}

	indexByID := map[string]map[string]any{}
	if data, err := os.ReadFile(filepath.Join(sessionsDir, "sessions.json")); err == nil {
		var parsed any
		if json.Unmarshal(data, &parsed) == nil {
			if rows, ok := parsed.([]any); ok {
				for _, row := range rows {
					record, ok := row.(map[string]any)
					if !ok {
						continue
					}
					if sessionID, ok := record["sessionId"].(string); ok {
						indexByID[sessionID] = record
					}
				}
			}
		}
	}

	entries := make([]SessionEntry, 0, len(dirEntries))
	for _, dirEntry := range dirEntries {
		name := dirEntry.Name()
		if name == "sessions.json" {
			continue
		}
		full := filepath.Join(sessionsDir, name)
		info, err := os.Lstat(full)
		if err != nil {
			continue
		}
		symlinked := info.Mode()&os.ModeSymlink != 0

		if info.IsDir() || (symlinked && isDirectoryThroughLink(full)) {
			measure := MeasureTree(full)
			var meta map[string]any
			if !symlinked {
				meta = readJSONFile(filepath.Join(full, "meta.json"))
			}
			id := name
			if meta != nil {
				if value, ok := meta["sessionId"].(string); ok {
					id = value
				}
			}
			mtime := maxInt64(measure.NewestMtimeMs, info.ModTime().UnixMilli())
			updatedAt := mtime
			if meta != nil {
				if parsed, ok := parseTimeMs(meta["updatedAt"]); ok {
					updatedAt = parsed
				}
			}
			entry := SessionEntry{
				ID:          id,
				Kind:        SessionKindCLIDir,
				Path:        full,
				SizeBytes:   measure.SizeBytes,
				MtimeMs:     mtime,
				UpdatedAtMs: updatedAt,
				Leased:      false,
				Symlinked:   symlinked,
			}
			if meta != nil {
				if value, ok := meta["parentSessionId"].(string); ok {
					entry.ParentSessionID = value
				}
				if value, ok := meta["title"].(string); ok {
					entry.Title = value
				}
			}
			if !symlinked {
				entry.Leased = leaseHeld(full, now, activeWindowMs)
			}
			entries = append(entries, entry)
		} else if strings.HasSuffix(name, ".json") || strings.HasSuffix(name, ".json.legacy") {
			id := legacySessionNamePattern.ReplaceAllString(name, "")
			indexed := indexByID[id]
			mtime := info.ModTime().UnixMilli()
			updatedAt := mtime
			title := ""
			if indexed != nil {
				if parsed, ok := parseTimeMs(indexed["dateCreated"]); ok && parsed > updatedAt {
					updatedAt = parsed
				}
				if value, ok := indexed["title"].(string); ok {
					title = value
				}
			}
			entries = append(entries, SessionEntry{
				ID:          id,
				Kind:        SessionKindVSCodeFile,
				Path:        full,
				SizeBytes:   info.Size(),
				MtimeMs:     mtime,
				UpdatedAtMs: updatedAt,
				Title:       title,
				Leased:      false,
				Symlinked:   symlinked,
			})
		}
	}
	return entries
}

var legacySessionNamePattern = regexp.MustCompile(`\.json(\.legacy)?$`)

func isDirectoryThroughLink(target string) bool {
	info, err := os.Stat(target)
	if err != nil {
		return false
	}
	return info.IsDir()
}

var trashStampPattern = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})T(\d{2})-(\d{2})-(\d{2})-(\d{3})Z-`)

// TrashStampMs 解析回收站条目名前缀的时间戳。
func TrashStampMs(name string) (int64, bool) {
	match := trashStampPattern.FindStringSubmatch(name)
	if match == nil {
		return 0, false
	}
	text := fmt.Sprintf("%sT%s:%s:%s.%sZ", match[1], match[2], match[3], match[4], match[5])
	parsed, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		return 0, false
	}
	return parsed.UnixMilli(), true
}

// ScanTrash 扫描 trash/ 与 trash/sessions/ 下带时间戳前缀的条目。
func ScanTrash(root string) []TrashEntry {
	trashDir := filepath.Join(root, "trash")
	var entries []TrashEntry
	collect := func(dir, skip string) {
		dirEntries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, dirEntry := range dirEntries {
			name := dirEntry.Name()
			if name == skip {
				continue
			}
			stampedAt, ok := TrashStampMs(name)
			if !ok {
				continue
			}
			full := filepath.Join(dir, name)
			info, err := os.Lstat(full)
			if err != nil {
				continue
			}
			measure := MeasureTree(full)
			entries = append(entries, TrashEntry{
				Path:        full,
				SizeBytes:   measure.SizeBytes,
				TrashedAtMs: stampedAt,
				MtimeMs:     maxInt64(measure.NewestMtimeMs, info.ModTime().UnixMilli()),
				Symlinked:   info.Mode()&os.ModeSymlink != 0,
			})
		}
	}
	collect(trashDir, "sessions")
	collect(filepath.Join(trashDir, "sessions"), "")
	return entries
}

// ScanAttachments 扫描 attachments/ 目录；返回 (文件列表, 目录是否存在)。
func ScanAttachments(root string) ([]AttachmentFile, bool) {
	dir := filepath.Join(root, "attachments")
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, false
	}
	if !info.IsDir() {
		return nil, false
	}
	var files []AttachmentFile
	stack := []string{dir}
	for len(stack) > 0 {
		current := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		entries, err := os.ReadDir(current)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			full := filepath.Join(current, entry.Name())
			child, err := os.Lstat(full)
			if err != nil {
				continue
			}
			if child.IsDir() {
				stack = append(stack, full)
			} else if child.Mode().IsRegular() {
				files = append(files, AttachmentFile{
					Path:      full,
					SizeBytes: child.Size(),
					MtimeMs:   child.ModTime().UnixMilli(),
				})
			}
		}
	}
	return files, true
}

// SessionRemovalReason 是会话被移除的原因。
type SessionRemovalReason string

const (
	SessionRemovalAge    SessionRemovalReason = "age"
	SessionRemovalSize   SessionRemovalReason = "size"
	SessionRemovalParent SessionRemovalReason = "parent"
)

// PlannedSessionRemoval 是一条计划移除的会话。
type PlannedSessionRemoval struct {
	Entry  SessionEntry         `json:"entry"`
	Reason SessionRemovalReason `json:"reason"`
}

// SessionRetentionPlan 是会话清理计划。
type SessionRetentionPlan struct {
	Remove       []PlannedSessionRemoval `json:"remove"`
	Keep         []SessionEntry          `json:"keep"`
	Oversize     []SessionEntry          `json:"oversize"`
	TotalBytes   int64                   `json:"totalBytes"`
	KeptBytes    int64                   `json:"keptBytes"`
	RemovedBytes int64                   `json:"removedBytes"`
}

// IsActiveSession 判断会话是否处于活跃状态（符号链接、租约、受保护或近期修改）。
func IsActiveSession(entry SessionEntry, policy RetentionPolicy, now int64, protectedIDs map[string]struct{}) bool {
	if entry.Symlinked || entry.Leased {
		return true
	}
	if _, ok := protectedIDs[entry.ID]; ok {
		return true
	}
	return now-entry.MtimeMs < policy.ActiveWindowMs
}

// PlanSessionRetention 纯函数：按年龄与总体积规划要移进回收站的会话，
// 活跃会话与受保护会话永远保留；子会话跟随被移除的父会话（除非自身活跃）。
func PlanSessionRetention(
	entries []SessionEntry,
	policy RetentionPolicy,
	now int64,
	protectedIDs map[string]struct{},
) SessionRetentionPlan {
	ids := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		ids[entry.ID] = struct{}{}
	}
	childrenOf := map[string][]SessionEntry{}
	for _, entry := range entries {
		if entry.ParentSessionID != "" {
			if _, ok := ids[entry.ParentSessionID]; ok {
				childrenOf[entry.ParentSessionID] = append(childrenOf[entry.ParentSessionID], entry)
			}
		}
	}

	removed := map[string]PlannedSessionRemoval{}
	removable := func(entry SessionEntry) bool {
		if _, ok := removed[entry.Path]; ok {
			return false
		}
		return !IsActiveSession(entry, policy, now, protectedIDs)
	}
	var removeWithChildren func(entry SessionEntry, reason SessionRemovalReason)
	removeWithChildren = func(entry SessionEntry, reason SessionRemovalReason) {
		if _, ok := removed[entry.Path]; ok {
			return
		}
		removed[entry.Path] = PlannedSessionRemoval{Entry: entry, Reason: reason}
		for _, child := range childrenOf[entry.ID] {
			if removable(child) {
				removeWithChildren(child, SessionRemovalParent)
			}
		}
	}

	for _, entry := range entries {
		if removable(entry) && now-entry.UpdatedAtMs > policy.SessionMaxAgeMs {
			removeWithChildren(entry, SessionRemovalAge)
		}
	}

	var totalBytes int64
	for _, entry := range entries {
		totalBytes += entry.SizeBytes
	}
	var keptBytes int64
	sumKept := func() int64 {
		var total int64
		for _, entry := range entries {
			if _, ok := removed[entry.Path]; !ok {
				total += entry.SizeBytes
			}
		}
		return total
	}
	keptBytes = sumKept()
	if keptBytes > policy.SessionMaxTotalBytes {
		oldestFirst := make([]SessionEntry, 0, len(entries))
		for _, entry := range entries {
			if removable(entry) {
				oldestFirst = append(oldestFirst, entry)
			}
		}
		sort.SliceStable(oldestFirst, func(i, j int) bool {
			return oldestFirst[i].UpdatedAtMs < oldestFirst[j].UpdatedAtMs
		})
		for _, entry := range oldestFirst {
			if keptBytes <= policy.SessionMaxTotalBytes {
				break
			}
			if !removable(entry) {
				continue
			}
			before := keptBytes
			removeWithChildren(entry, SessionRemovalSize)
			keptBytes = sumKept()
			if keptBytes == before {
				break
			}
		}
	}

	keep := make([]SessionEntry, 0, len(entries))
	for _, entry := range entries {
		if _, ok := removed[entry.Path]; !ok {
			keep = append(keep, entry)
		}
	}
	removeList := make([]PlannedSessionRemoval, 0, len(removed))
	for _, item := range removed {
		removeList = append(removeList, item)
	}
	sort.SliceStable(removeList, func(i, j int) bool {
		return removeList[i].Entry.UpdatedAtMs < removeList[j].Entry.UpdatedAtMs
	})
	oversize := make([]SessionEntry, 0)
	for _, entry := range keep {
		if entry.SizeBytes > policy.SessionOversizeBytes {
			oversize = append(oversize, entry)
		}
	}
	return SessionRetentionPlan{
		Remove:       removeList,
		Keep:         keep,
		Oversize:     oversize,
		TotalBytes:   totalBytes,
		KeptBytes:    keptBytes,
		RemovedBytes: totalBytes - keptBytes,
	}
}

// TrashRemovalReason 是回收站条目被删除的原因。
type TrashRemovalReason string

const (
	TrashRemovalAge  TrashRemovalReason = "age"
	TrashRemovalSize TrashRemovalReason = "size"
)

// PlannedTrashRemoval 是一条计划删除的回收站条目。
type PlannedTrashRemoval struct {
	Entry  TrashEntry         `json:"entry"`
	Reason TrashRemovalReason `json:"reason"`
}

// TrashRetentionPlan 是回收站清理计划。
type TrashRetentionPlan struct {
	Remove       []PlannedTrashRemoval `json:"remove"`
	Keep         []TrashEntry          `json:"keep"`
	TotalBytes   int64                 `json:"totalBytes"`
	KeptBytes    int64                 `json:"keptBytes"`
	RemovedBytes int64                 `json:"removedBytes"`
}

// PlanTrashRetention 纯函数：按年龄与总字节规划回收站删除；
// 体积清理会跳过活跃窗口内刚删的条目。
func PlanTrashRetention(entries []TrashEntry, policy RetentionPolicy, now int64) TrashRetentionPlan {
	removed := map[string]PlannedTrashRemoval{}
	for _, entry := range entries {
		if !entry.Symlinked && now-entry.TrashedAtMs > policy.TrashMaxAgeMs {
			removed[entry.Path] = PlannedTrashRemoval{Entry: entry, Reason: TrashRemovalAge}
		}
	}
	var totalBytes, keptBytes int64
	for _, entry := range entries {
		totalBytes += entry.SizeBytes
		if _, ok := removed[entry.Path]; !ok {
			keptBytes += entry.SizeBytes
		}
	}
	if keptBytes > policy.TrashMaxTotalBytes {
		oldestFirst := make([]TrashEntry, 0, len(entries))
		for _, entry := range entries {
			if _, ok := removed[entry.Path]; ok {
				continue
			}
			if entry.Symlinked {
				continue
			}
			if now-entry.TrashedAtMs < policy.ActiveWindowMs {
				continue
			}
			oldestFirst = append(oldestFirst, entry)
		}
		sort.SliceStable(oldestFirst, func(i, j int) bool {
			return oldestFirst[i].TrashedAtMs < oldestFirst[j].TrashedAtMs
		})
		for _, entry := range oldestFirst {
			if keptBytes <= policy.TrashMaxTotalBytes {
				break
			}
			removed[entry.Path] = PlannedTrashRemoval{Entry: entry, Reason: TrashRemovalSize}
			keptBytes -= entry.SizeBytes
		}
	}
	removeList := make([]PlannedTrashRemoval, 0, len(removed))
	for _, item := range removed {
		removeList = append(removeList, item)
	}
	sort.SliceStable(removeList, func(i, j int) bool {
		return removeList[i].Entry.TrashedAtMs < removeList[j].Entry.TrashedAtMs
	})
	keep := make([]TrashEntry, 0, len(entries))
	for _, entry := range entries {
		if _, ok := removed[entry.Path]; !ok {
			keep = append(keep, entry)
		}
	}
	return TrashRetentionPlan{
		Remove:       removeList,
		Keep:         keep,
		TotalBytes:   totalBytes,
		KeptBytes:    keptBytes,
		RemovedBytes: totalBytes - keptBytes,
	}
}

// PruneHookContext 是清理钩子的上下文。
type PruneHookContext struct {
	Root   string
	Policy RetentionPolicy
	Now    int64
	DryRun bool
}

// PruneHookReport 是清理钩子的报告。
type PruneHookReport struct {
	Name            string `json:"name"`
	SizeBytes       *int64 `json:"sizeBytes,omitempty"`
	FileCount       *int   `json:"fileCount,omitempty"`
	ExpiredCount    *int   `json:"expiredCount,omitempty"`
	ExpiredBytes    *int64 `json:"expiredBytes,omitempty"`
	ActionableCount *int   `json:"actionableCount,omitempty"`
	RemovedCount    int    `json:"removedCount"`
	RemovedBytes    int64  `json:"removedBytes"`
	Note            string `json:"note,omitempty"`
}

// RetentionPruneHook 是接入保留清理的存储钩子。
type RetentionPruneHook struct {
	Name  string
	Scan  func(context PruneHookContext) (PruneHookReport, error)
	Prune func(context PruneHookContext) (PruneHookReport, error)
}

var (
	pruneHooksMu sync.Mutex
	pruneHooks   = map[string]RetentionPruneHook{}
)

// RegisterRetentionPruneHook 注册清理钩子并返回注销函数。
func RegisterRetentionPruneHook(hook RetentionPruneHook) func() {
	pruneHooksMu.Lock()
	pruneHooks[hook.Name] = hook
	pruneHooksMu.Unlock()
	return func() {
		pruneHooksMu.Lock()
		if current, ok := pruneHooks[hook.Name]; ok && current.Name == hook.Name {
			delete(pruneHooks, hook.Name)
		}
		pruneHooksMu.Unlock()
	}
}

// RegisteredPruneHooks 返回已注册的清理钩子（按注册顺序）。
func RegisteredPruneHooks() []RetentionPruneHook {
	pruneHooksMu.Lock()
	defer pruneHooksMu.Unlock()
	names := make([]string, 0, len(pruneHooks))
	for name := range pruneHooks {
		names = append(names, name)
	}
	sort.Strings(names)
	hooks := make([]RetentionPruneHook, 0, len(names))
	for _, name := range names {
		hooks = append(hooks, pruneHooks[name])
	}
	return hooks
}

// AttachmentReferenceProvider 返回仍被会话引用的附件绝对路径集合。
type AttachmentReferenceProvider func() (map[string]struct{}, error)

var (
	attachmentProviderMu        sync.Mutex
	attachmentReferenceProvider AttachmentReferenceProvider
)

// RegisterAttachmentReferenceProvider 注册附件引用提供者并返回注销函数。
func RegisterAttachmentReferenceProvider(provider AttachmentReferenceProvider) func() {
	attachmentProviderMu.Lock()
	attachmentReferenceProvider = provider
	attachmentProviderMu.Unlock()
	return func() {
		attachmentProviderMu.Lock()
		if attachmentReferenceProvider != nil {
			attachmentReferenceProvider = nil
		}
		attachmentProviderMu.Unlock()
	}
}

func attachmentsReport(context PruneHookContext, prune bool) (PruneHookReport, error) {
	files, exists := ScanAttachments(context.Root)
	if !exists {
		return PruneHookReport{
			Name:         "attachments",
			RemovedCount: 0,
			RemovedBytes: 0,
			Note:         "no attachments directory",
		}, nil
	}
	var totalBytes int64
	for _, file := range files {
		totalBytes += file.SizeBytes
	}
	expired := make([]AttachmentFile, 0)
	var expiredBytes int64
	for _, file := range files {
		if context.Now-file.MtimeMs > context.Policy.AttachmentsMaxAgeMs {
			expired = append(expired, file)
			expiredBytes += file.SizeBytes
		}
	}
	fileCount := len(files)
	expiredCount := len(expired)
	report := PruneHookReport{
		Name:         "attachments",
		SizeBytes:    &totalBytes,
		FileCount:    &fileCount,
		ExpiredCount: &expiredCount,
		ExpiredBytes: &expiredBytes,
		RemovedCount: 0,
		RemovedBytes: 0,
	}
	if len(expired) == 0 {
		zero := 0
		report.ActionableCount = &zero
		return report, nil
	}
	attachmentProviderMu.Lock()
	provider := attachmentReferenceProvider
	attachmentProviderMu.Unlock()
	if provider == nil {
		zero := 0
		report.ActionableCount = &zero
		report.Note = "expired attachments kept: no reference information registered, so nothing can prove a file is unreferenced"
		return report, nil
	}
	referenced, err := provider()
	if err != nil {
		referenced = nil
	}
	actionable := make([]AttachmentFile, 0, len(expired))
	for _, file := range expired {
		if _, ok := referenced[file.Path]; !ok && isReallyWithin(context.Root, file.Path) {
			actionable = append(actionable, file)
		}
	}
	actionableCount := len(actionable)
	report.ActionableCount = &actionableCount
	if !prune {
		return report, nil
	}
	for _, file := range actionable {
		if !context.DryRun {
			if err := os.Remove(file.Path); err != nil {
				continue
			}
		}
		report.RemovedCount++
		report.RemovedBytes += file.SizeBytes
	}
	return report, nil
}

// AttachmentsPruneHook 是内置附件清理钩子。
var AttachmentsPruneHook = RetentionPruneHook{
	Name: "attachments",
	Scan: func(context PruneHookContext) (PruneHookReport, error) {
		return attachmentsReport(context, false)
	},
	Prune: func(context PruneHookContext) (PruneHookReport, error) {
		return attachmentsReport(context, true)
	},
}

// RetentionRunOptions 是一次清理运行的选项。
type RetentionRunOptions struct {
	Policy       *RetentionPolicy
	Now          int64
	DryRun       bool
	ProtectedIDs any // map[string]struct{} 或 func() (map[string]struct{}, error)
	Hooks        []RetentionPruneHook
}

// RemovedSession 是被移到回收站的会话记录。
type RemovedSession struct {
	ID        string               `json:"id"`
	Kind      SessionKind          `json:"kind"`
	Path      string               `json:"path"`
	SizeBytes int64                `json:"sizeBytes"`
	Reason    SessionRemovalReason `json:"reason"`
	TrashedTo string               `json:"trashedTo,omitempty"`
}

// RemovedTrashEntry 是被删除的回收站条目。
type RemovedTrashEntry struct {
	Path      string             `json:"path"`
	SizeBytes int64              `json:"sizeBytes"`
	Reason    TrashRemovalReason `json:"reason"`
}

// OversizeSession 是超过单会话阈值的保留会话。
type OversizeSession struct {
	ID        string `json:"id"`
	Path      string `json:"path"`
	SizeBytes int64  `json:"sizeBytes"`
}

// RetentionError 是清理过程中的错误记录。
type RetentionError struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// RetentionReport 是一次清理的报告。
type RetentionReport struct {
	Root     string          `json:"root"`
	DryRun   bool            `json:"dryRun"`
	Policy   RetentionPolicy `json:"policy"`
	Sessions struct {
		TotalBytes int64             `json:"totalBytes"`
		KeptBytes  int64             `json:"keptBytes"`
		Removed    []RemovedSession  `json:"removed"`
		Oversize   []OversizeSession `json:"oversize"`
	} `json:"sessions"`
	Trash struct {
		TotalBytes int64               `json:"totalBytes"`
		KeptBytes  int64               `json:"keptBytes"`
		Removed    []RemovedTrashEntry `json:"removed"`
	} `json:"trash"`
	Hooks      []PruneHookReport `json:"hooks"`
	FreedBytes int64             `json:"freedBytes"`
	Errors     []RetentionError  `json:"errors"`
	Skipped    bool              `json:"skipped,omitempty"`
}

func isWithin(root, target string) bool {
	resolvedRoot, err := filepath.Abs(root)
	if err != nil {
		resolvedRoot = filepath.Clean(root)
	}
	resolved, err := filepath.Abs(target)
	if err != nil {
		resolved = filepath.Clean(target)
	}
	return resolved == resolvedRoot || strings.HasPrefix(resolved, resolvedRoot+string(filepath.Separator))
}

// isReallyWithin 在解析符号链接后再检查包含关系：根本身可以是符号链接，两侧都解析。
func isReallyWithin(root, target string) bool {
	if !isWithin(root, target) {
		return false
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false
	}
	realTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		parentReal, parentErr := filepath.EvalSymlinks(filepath.Dir(target))
		if parentErr != nil {
			return false
		}
		realTarget = filepath.Join(parentReal, filepath.Base(target))
	}
	if realRoot == realTarget {
		return true
	}
	return strings.HasPrefix(realTarget, realRoot+string(filepath.Separator))
}

func isSymlinkPath(dir string) bool {
	info, err := os.Lstat(dir)
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeSymlink != 0
}

func trashStamp(now int64) string {
	stamp := time.UnixMilli(now).UTC().Format("2006-01-02T15:04:05.000Z")
	stamp = strings.ReplaceAll(stamp, ":", "-")
	stamp = strings.ReplaceAll(stamp, ".", "-")
	return stamp
}

const (
	retentionLockFile      = ".retention.lock"
	retentionLockStaleMs   = 60 * 60 * 1000
	retentionLockTokenRand = 8
)

type retentionLockHolder struct {
	PID       *float64 `json:"pid,omitempty"`
	StartedAt *float64 `json:"startedAt,omitempty"`
	Token     string   `json:"token,omitempty"`
}

func readRetentionLock(path string) *retentionLockHolder {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var holder retentionLockHolder
	if err := json.Unmarshal(data, &holder); err != nil {
		return nil
	}
	return &holder
}

func retentionLockIsStale(path string, holder *retentionLockHolder) bool {
	now := time.Now().UnixMilli()
	if holder == nil {
		info, err := os.Stat(path)
		if err != nil {
			return true
		}
		return now-info.ModTime().UnixMilli() > retentionLockStaleMs
	}
	if holder.StartedAt != nil && now-int64(*holder.StartedAt) > retentionLockStaleMs {
		return true
	}
	if holder.PID != nil && int(*holder.PID) != os.Getpid() && *holder.PID > 0 {
		return !pidAlive(int(*holder.PID))
	}
	return false
}

func retentionRandomToken() string {
	buf := make([]byte, retentionLockTokenRand)
	if _, err := rand.Read(buf); err != nil {
		return "0"
	}
	return hex.EncodeToString(buf)
}

// acquireRetentionLock 用 O_EXCL 锁文件保证同一时刻只有一个清理进程；死进程的锁会被打破。
func acquireRetentionLock(root string) func() {
	lockPath := filepath.Join(root, retentionLockFile)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil
	}
	token := fmt.Sprintf("%d:%d:%s", os.Getpid(), time.Now().UnixMilli(), retentionRandomToken())
	for attempt := 0; attempt < 3; attempt++ {
		file, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			payload, _ := json.Marshal(map[string]any{
				"pid":       os.Getpid(),
				"startedAt": time.Now().UnixMilli(),
				"token":     token,
			})
			_, _ = file.Write(payload)
			_ = file.Close()
			return func() {
				holder := readRetentionLock(lockPath)
				if holder != nil && holder.Token == token {
					_ = os.Remove(lockPath)
				}
			}
		}
		if !errors.Is(err, os.ErrExist) {
			return nil
		}
		if !retentionLockIsStale(lockPath, readRetentionLock(lockPath)) {
			return nil
		}
		parked := fmt.Sprintf("%s.stale.%d.%s", lockPath, os.Getpid(), retentionRandomToken())
		if err := os.Rename(lockPath, parked); err != nil {
			continue
		}
		if !retentionLockIsStale(parked, readRetentionLock(parked)) {
			_ = os.Link(parked, lockPath)
			_ = os.Remove(parked)
			return nil
		}
		_ = os.Remove(parked)
	}
	return nil
}

// RunRetention 执行一次清理：规划并移动过期会话、清理回收站、运行清理钩子。
func RunRetention(root string, options ...RetentionRunOptions) (RetentionReport, error) {
	var opts RetentionRunOptions
	if len(options) > 0 {
		opts = options[0]
	}
	policy := DefaultRetentionPolicy
	if opts.Policy != nil {
		policy = *opts.Policy
	}
	if !opts.DryRun {
		release := acquireRetentionLock(root)
		if release == nil {
			report := emptyRetentionReport(root, false, policy)
			report.Skipped = true
			report.Errors = []RetentionError{{
				Path:    filepath.Join(root, retentionLockFile),
				Message: "another retention pass is running; skipped",
			}}
			return report, nil
		}
		defer release()
	}
	return runRetentionLocked(root, opts)
}

func emptyRetentionReport(root string, dryRun bool, policy RetentionPolicy) RetentionReport {
	report := RetentionReport{
		Root:   root,
		DryRun: dryRun,
		Policy: policy,
		Hooks:  []PruneHookReport{},
		Errors: []RetentionError{},
	}
	report.Sessions.Removed = []RemovedSession{}
	report.Sessions.Oversize = []OversizeSession{}
	report.Trash.Removed = []RemovedTrashEntry{}
	return report
}

func runRetentionLocked(root string, options RetentionRunOptions) (RetentionReport, error) {
	policy := DefaultRetentionPolicy
	if options.Policy != nil {
		policy = *options.Policy
	}
	now := options.Now
	if now == 0 {
		now = time.Now().UnixMilli()
	}
	dryRun := options.DryRun
	errorsList := []RetentionError{}

	resolveProtectedIDs := func() map[string]struct{} {
		switch typed := options.ProtectedIDs.(type) {
		case func() (map[string]struct{}, error):
			ids, err := typed()
			if err != nil || ids == nil {
				return map[string]struct{}{}
			}
			return ids
		case map[string]struct{}:
			return typed
		default:
			return map[string]struct{}{}
		}
	}

	sessionPlan := PlanSessionRetention(
		ScanSessions(root, ScanOptions{Now: now, ActiveWindowMs: policy.ActiveWindowMs}),
		policy,
		now,
		resolveProtectedIDs(),
	)

	removedSessions := []RemovedSession{}
	removedVscodeIDs := map[string]struct{}{}
	sessionsTrashDir := filepath.Join(root, "trash", "sessions")
	for _, planned := range sessionPlan.Remove {
		entry := planned.Entry
		reason := planned.Reason
		record := RemovedSession{
			ID:        entry.ID,
			Kind:      entry.Kind,
			Path:      entry.Path,
			SizeBytes: entry.SizeBytes,
			Reason:    reason,
		}
		if dryRun {
			removedSessions = append(removedSessions, record)
			continue
		}
		if _, ok := resolveProtectedIDs()[entry.ID]; ok {
			continue
		}
		if entry.Kind != SessionKindVSCodeFile && leaseHeld(entry.Path, time.Now().UnixMilli(), policy.ActiveWindowMs) {
			continue
		}
		if !isReallyWithin(root, entry.Path) || entry.Symlinked {
			errorsList = append(errorsList, RetentionError{
				Path:    entry.Path,
				Message: "refused: outside the state root or behind a symlink",
			})
			continue
		}
		if isSymlinkPath(filepath.Join(root, "trash")) || isSymlinkPath(sessionsTrashDir) {
			errorsList = append(errorsList, RetentionError{
				Path:    sessionsTrashDir,
				Message: "refused: trash directory is a symlink",
			})
			continue
		}
		if err := os.MkdirAll(sessionsTrashDir, 0o700); err != nil {
			errorsList = append(errorsList, RetentionError{Path: entry.Path, Message: err.Error()})
			continue
		}
		destination := filepath.Join(sessionsTrashDir, trashStamp(now)+"-"+filepath.Base(entry.Path))
		suffix := 1
		for {
			if _, err := os.Lstat(destination); err != nil {
				break
			}
			suffix++
			destination = filepath.Join(sessionsTrashDir, fmt.Sprintf("%s-%d-%s", trashStamp(now), suffix, filepath.Base(entry.Path)))
		}
		if err := os.Rename(entry.Path, destination); err != nil {
			errorsList = append(errorsList, RetentionError{Path: entry.Path, Message: err.Error()})
			continue
		}
		record.TrashedTo = destination
		removedSessions = append(removedSessions, record)
		if entry.Kind == SessionKindVSCodeFile {
			removedVscodeIDs[entry.ID] = struct{}{}
		}
		moveLegacyScopedDirs(root, entry.ID, sessionsTrashDir, now, &errorsList)
	}

	if !dryRun && len(removedVscodeIDs) > 0 {
		pruneSessionsIndex(root, removedVscodeIDs, &errorsList)
	}

	trashPlan := PlanTrashRetention(ScanTrash(root), policy, now)
	removedTrash := []RemovedTrashEntry{}
	for _, planned := range trashPlan.Remove {
		entry := planned.Entry
		if !dryRun {
			if !isReallyWithin(root, entry.Path) || entry.Symlinked {
				errorsList = append(errorsList, RetentionError{
					Path:    entry.Path,
					Message: "refused: outside the state root or behind a symlink",
				})
				continue
			}
			if err := os.RemoveAll(entry.Path); err != nil {
				errorsList = append(errorsList, RetentionError{Path: entry.Path, Message: err.Error()})
				continue
			}
		}
		removedTrash = append(removedTrash, RemovedTrashEntry{
			Path:      entry.Path,
			SizeBytes: entry.SizeBytes,
			Reason:    planned.Reason,
		})
	}

	context := PruneHookContext{Root: root, Policy: policy, Now: now, DryRun: dryRun}
	hooks := []RetentionPruneHook{AttachmentsPruneHook}
	for _, hook := range RegisteredPruneHooks() {
		if hook.Name == "attachments" {
			continue
		}
		hooks = append(hooks, hook)
	}
	hooks = append(hooks, options.Hooks...)
	hookReports := []PruneHookReport{}
	for _, hook := range hooks {
		var report PruneHookReport
		var err error
		if dryRun || hook.Prune == nil {
			report, err = hook.Scan(context)
		} else {
			report, err = hook.Prune(context)
		}
		if err != nil {
			errorsList = append(errorsList, RetentionError{
				Path:    root,
				Message: fmt.Sprintf("prune hook %s: %s", hook.Name, err.Error()),
			})
			continue
		}
		hookReports = append(hookReports, report)
	}

	report := emptyRetentionReport(root, dryRun, policy)
	report.Sessions.TotalBytes = sessionPlan.TotalBytes
	report.Sessions.KeptBytes = sessionPlan.KeptBytes
	report.Sessions.Removed = removedSessions
	for _, entry := range sessionPlan.Oversize {
		report.Sessions.Oversize = append(report.Sessions.Oversize, OversizeSession{
			ID:        entry.ID,
			Path:      entry.Path,
			SizeBytes: entry.SizeBytes,
		})
	}
	report.Trash.TotalBytes = trashPlan.TotalBytes
	report.Trash.KeptBytes = trashPlan.KeptBytes
	report.Trash.Removed = removedTrash
	report.Hooks = hookReports
	for _, entry := range removedTrash {
		report.FreedBytes += entry.SizeBytes
	}
	for _, hook := range hookReports {
		report.FreedBytes += hook.RemovedBytes
	}
	report.Errors = errorsList
	return report, nil
}

// moveLegacyScopedDirs 把旧版按会话 id 分目录的 sidecar 一并移进回收站，并做符号链接逃逸校验。
func moveLegacyScopedDirs(root, sessionID, sessionsTrashDir string, now int64, errorsList *[]RetentionError) {
	safe := legacySidecarSanitizer.ReplaceAllString(sessionID, "_")
	if len(safe) > 64 {
		safe = safe[:64]
	}
	if safe == "" || safe == "." || safe == ".." {
		*errorsList = append(*errorsList, RetentionError{
			Path:    root,
			Message: fmt.Sprintf("refused: legacy sidecars for session id %q do not name a scoped directory", sessionID),
		})
		return
	}
	for _, kind := range []string{"tool-results", "cache-breaks", "block-overflow"} {
		kindDir := filepath.Join(root, kind)
		scoped := filepath.Join(kindDir, safe)
		scopedInfo, err := os.Lstat(scoped)
		if err != nil {
			continue
		}
		if scopedInfo.Mode()&os.ModeSymlink != 0 {
			*errorsList = append(*errorsList, RetentionError{
				Path:    scoped,
				Message: "refused: legacy sidecar is a symlink",
			})
			continue
		}
		if !scopedInfo.IsDir() {
			continue
		}
		realScoped, err := filepath.EvalSymlinks(scoped)
		if err != nil {
			*errorsList = append(*errorsList, RetentionError{
				Path:    scoped,
				Message: "legacy sidecar not moved: " + err.Error(),
			})
			continue
		}
		realKindDir, err := filepath.EvalSymlinks(kindDir)
		if err != nil {
			*errorsList = append(*errorsList, RetentionError{
				Path:    scoped,
				Message: "legacy sidecar not moved: " + err.Error(),
			})
			continue
		}
		if filepath.Dir(realScoped) != realKindDir || !isReallyWithin(root, scoped) {
			*errorsList = append(*errorsList, RetentionError{
				Path:    scoped,
				Message: "refused: legacy sidecar resolves outside the state root (symlinked parent?)",
			})
			continue
		}
		destination := filepath.Join(sessionsTrashDir, fmt.Sprintf("%s-%s-%s", trashStamp(now), kind, safe))
		suffix := 1
		for {
			if _, err := os.Lstat(destination); err != nil {
				break
			}
			suffix++
			destination = filepath.Join(sessionsTrashDir, fmt.Sprintf("%s-%d-%s-%s", trashStamp(now), suffix, kind, safe))
		}
		absDestination, _ := filepath.Abs(destination)
		absTrashDir, _ := filepath.Abs(sessionsTrashDir)
		if isSymlinkPath(sessionsTrashDir) ||
			!isReallyWithin(root, destination) ||
			filepath.Dir(absDestination) != absTrashDir {
			*errorsList = append(*errorsList, RetentionError{
				Path:    destination,
				Message: "refused: legacy sidecar destination is outside the trash",
			})
			continue
		}
		if err := os.Rename(scoped, destination); err != nil {
			*errorsList = append(*errorsList, RetentionError{
				Path:    scoped,
				Message: "legacy sidecar not moved: " + err.Error(),
			})
		}
	}
}

var legacySidecarSanitizer = regexp.MustCompile(`[^A-Za-z0-9._-]`)

// pruneSessionsIndex 在 sessions 锁内重读 sessions.json 并移除已删除的 VS Code 会话行。
func pruneSessionsIndex(root string, removedIDs map[string]struct{}, errorsList *[]RetentionError) {
	indexPath := filepath.Join(root, "sessions", "sessions.json")
	if isSymlinkPath(filepath.Join(root, "sessions")) || !isReallyWithin(root, indexPath) {
		*errorsList = append(*errorsList, RetentionError{
			Path:    indexPath,
			Message: "sessions index not updated: outside the state root or behind a symlink",
		})
		return
	}
	err := withRetentionSessionsListLock(indexPath, func() error {
		data, err := os.ReadFile(indexPath)
		if err != nil {
			return err
		}
		var parsed any
		if err := json.Unmarshal(data, &parsed); err != nil {
			return err
		}
		rows, ok := parsed.([]any)
		if !ok {
			return nil
		}
		kept := make([]any, 0, len(rows))
		for _, row := range rows {
			if record, ok := row.(map[string]any); ok {
				if sessionID, ok := record["sessionId"].(string); ok {
					if _, removed := removedIDs[sessionID]; removed {
						continue
					}
				}
			}
			kept = append(kept, row)
		}
		if len(kept) == len(rows) {
			return nil
		}
		encoded, err := json.Marshal(kept)
		if err != nil {
			return err
		}
		return WriteFileAtomically(indexPath, string(encoded))
	})
	if err != nil {
		*errorsList = append(*errorsList, RetentionError{
			Path:    indexPath,
			Message: "sessions index not updated: " + err.Error(),
		})
	}
}

// withRetentionSessionsListLock 是 sessions_list_lock.ts 的同包实现：
// 跨进程 O_EXCL 锁文件，过期（30 秒）且持有进程已死亡的锁会被打破。
func withRetentionSessionsListLock(listPath string, fn func() error) error {
	const (
		lockTimeoutMs = 5000
		lockStaleMs   = 30000
	)
	lockPath := listPath + ".lock"
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o755); err != nil {
		return err
	}
	token := fmt.Sprintf("%d:%s", os.Getpid(), retentionRandomToken())
	deadline := time.Now().UnixMilli() + lockTimeoutMs
	for {
		file, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_, _ = file.WriteString(token)
			_ = file.Close()
			break
		}
		if !errors.Is(err, os.ErrExist) {
			return err
		}
		stale := sessionsLockIsStale(lockPath, lockStaleMs)
		if stale == 2 {
			continue
		}
		if stale == 1 {
			_ = os.Remove(lockPath)
			continue
		}
		if time.Now().UnixMilli() >= deadline {
			return fmt.Errorf("Timed out waiting for the sessions.json lock (%s)", lockPath)
		}
		time.Sleep(10 * time.Millisecond)
	}
	defer func() {
		if data, err := os.ReadFile(lockPath); err == nil && string(data) == token {
			_ = os.Remove(lockPath)
		}
	}()
	return fn()
}

// sessionsLockIsStale 返回 0=活跃、1=过期、2=锁已消失需重试。
func sessionsLockIsStale(lockPath string, staleMs int64) int {
	info, err := os.Stat(lockPath)
	if err != nil {
		return 2
	}
	if time.Now().UnixMilli()-info.ModTime().UnixMilli() <= staleMs {
		return 0
	}
	data, err := os.ReadFile(lockPath)
	if err != nil {
		return 2
	}
	pidText := strings.SplitN(string(data), ":", 2)[0]
	var pid int
	if _, err := fmt.Sscanf(pidText, "%d", &pid); err != nil || pid <= 0 || pid == os.Getpid() {
		return 1
	}
	if pidAlive(pid) {
		return 0
	}
	return 1
}

const retentionStateFile = ".retention-state.json"

// AutoRetentionResult 是自动清理的结果。
type AutoRetentionResult struct {
	Ran    bool             `json:"ran"`
	Reason string           `json:"reason"` // disabled | not-due | ran
	Report *RetentionReport `json:"report,omitempty"`
}

// AutoRetentionOptions 在运行选项之外带一个环境变量表。
type AutoRetentionOptions struct {
	RetentionRunOptions
	Env map[string]string
}

// MaybeRunAutoRetention 每天最多运行一次自动清理（开关由 retention 设置与环境变量决定）。
func MaybeRunAutoRetention(root string, options ...AutoRetentionOptions) (AutoRetentionResult, error) {
	var opts AutoRetentionOptions
	if len(options) > 0 {
		opts = options[0]
	}
	now := opts.Now
	if now == 0 {
		now = time.Now().UnixMilli()
	}
	resolved := ResolveRetention(opts.Env, ReadRetentionSettings(root))
	if !resolved.Enabled {
		return AutoRetentionResult{Ran: false, Reason: "disabled"}, nil
	}

	statePath := filepath.Join(root, retentionStateFile)
	state := readJSONFile(statePath)
	if state != nil {
		if lastRunAt, ok := state["lastRunAt"].(float64); ok {
			if int64(lastRunAt) != 0 && now-int64(lastRunAt) < AutoRetentionIntervalMs {
				return AutoRetentionResult{Ran: false, Reason: "not-due"}, nil
			}
		}
	}

	policy := resolved.Policy
	if opts.Policy != nil {
		policy = *opts.Policy
	}
	runOptions := opts.RetentionRunOptions
	runOptions.Now = now
	runOptions.Policy = &policy
	report, err := RunRetention(root, runOptions)
	if err != nil {
		return AutoRetentionResult{Ran: false, Reason: "not-due"}, err
	}
	if report.Skipped {
		return AutoRetentionResult{Ran: false, Reason: "not-due", Report: &report}, nil
	}
	if err := os.MkdirAll(root, 0o755); err == nil {
		payload, _ := json.Marshal(map[string]any{
			"lastRunAt":  now,
			"freedBytes": report.FreedBytes,
		})
		_ = WriteFileAtomically(statePath, string(payload))
	}
	return AutoRetentionResult{Ran: true, Reason: "ran", Report: &report}, nil
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
