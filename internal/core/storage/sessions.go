// 存储界面的会话文件管理：列出 <root>/sessions 下的会话并删除（移入可恢复的
// <root>/trash/sessions）。活跃租约与符号链接条目永不删除。
// 来源：core/storage/sessions.ts
package storage

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// SessionKind 是会话存储形态（来自 util/retention）。
type SessionKind = coreutil.SessionKind

// StorageSessionInfo 是存储清单里的一个会话。
type StorageSessionInfo struct {
	ID          string      `json:"id"`
	Kind        SessionKind `json:"kind"`
	Title       string      `json:"title,omitempty"`
	SizeBytes   int64       `json:"sizeBytes"`
	UpdatedAtMs int64       `json:"updatedAtMs"`
	Leased      bool        `json:"leased"`
	Symlinked   bool        `json:"symlinked"`
}

// SessionDeleteResult 是会话删除结果。
type SessionDeleteResult struct {
	OK        bool   `json:"ok"`
	TrashedTo string `json:"trashedTo,omitempty"`
	Error     string `json:"error,omitempty"`
}

// ListStorageSessions 列出会话（按更新时间倒序）。
func ListStorageSessions(root string, now int64) []StorageSessionInfo {
	entries := coreutil.ScanSessions(root, coreutil.ScanOptions{Now: now})
	result := make([]StorageSessionInfo, 0, len(entries))
	for _, entry := range entries {
		result = append(result, StorageSessionInfo{
			ID:          entry.ID,
			Kind:        entry.Kind,
			Title:       entry.Title,
			SizeBytes:   entry.SizeBytes,
			UpdatedAtMs: entry.UpdatedAtMs,
			Leased:      entry.Leased,
			Symlinked:   entry.Symlinked,
		})
	}
	for i := 1; i < len(result); i++ {
		for j := i; j > 0 && result[j].UpdatedAtMs > result[j-1].UpdatedAtMs; j-- {
			result[j], result[j-1] = result[j-1], result[j]
		}
	}
	return result
}

func trashStamp(now int64) string {
	stamp := time.UnixMilli(now).UTC().Format("2006-01-02T15:04:05.000Z")
	stamp = strings.ReplaceAll(stamp, ":", "-")
	return strings.ReplaceAll(stamp, ".", "-")
}

func isWithin(root, target string) bool {
	resolvedRoot := filepath.Clean(root)
	resolvedTarget := filepath.Clean(target)
	return resolvedTarget == resolvedRoot || strings.HasPrefix(resolvedTarget, resolvedRoot+string(filepath.Separator))
}

func pruneSessionsIndex(root, id string) {
	indexPath := filepath.Join(root, "sessions", "sessions.json")
	data, err := os.ReadFile(indexPath)
	if err != nil {
		return
	}
	var parsed any
	if json.Unmarshal(data, &parsed) != nil {
		return
	}
	rows, ok := parsed.([]any)
	if !ok {
		return
	}
	kept := make([]any, 0, len(rows))
	for _, row := range rows {
		if record, ok := row.(map[string]any); ok {
			if sessionID, _ := record["sessionId"].(string); sessionID == id {
				continue
			}
		}
		kept = append(kept, row)
	}
	if len(kept) != len(rows) {
		payload, _ := json.Marshal(kept)
		_ = coreutil.WriteFileAtomically(indexPath, string(payload))
	}
}

// DeleteStorageSessionOptions 是删除参数。
type DeleteStorageSessionTarget struct {
	ID   string
	Kind SessionKind
}

// DeleteStorageSession 把一个会话移入回收站；被租用/符号链接/越界路径会拒绝。
func DeleteStorageSession(root string, target DeleteStorageSessionTarget, now int64) SessionDeleteResult {
	if now == 0 {
		now = time.Now().UnixMilli()
	}
	if now == 0 {
		now = time.Now().UnixMilli()
	}
	entries := coreutil.ScanSessions(root, coreutil.ScanOptions{Now: now})
	var matched *coreutil.SessionEntry
	for index := range entries {
		entry := entries[index]
		if entry.ID == target.ID && (target.Kind == "" || entry.Kind == target.Kind) {
			matched = &entries[index]
			break
		}
	}
	if matched == nil {
		return SessionDeleteResult{OK: false, Error: "session not found: " + target.ID}
	}
	entry := *matched
	if entry.Symlinked {
		return SessionDeleteResult{OK: false, Error: "refused: session entry is a symlink"}
	}
	if entry.Leased {
		return SessionDeleteResult{OK: false, Error: "refused: session is open in another process"}
	}
	sessionsDir := filepath.Join(root, "sessions")
	realEntry, err := filepath.EvalSymlinks(entry.Path)
	if err != nil {
		return SessionDeleteResult{OK: false, Error: err.Error()}
	}
	realSessionsDir, err := filepath.EvalSymlinks(sessionsDir)
	if err != nil {
		return SessionDeleteResult{OK: false, Error: err.Error()}
	}
	if filepath.Dir(realEntry) != realSessionsDir {
		return SessionDeleteResult{OK: false, Error: "refused: session path escapes sessions/"}
	}
	trashDir := filepath.Join(root, "trash", "sessions")
	if err := os.MkdirAll(trashDir, 0o700); err != nil {
		return SessionDeleteResult{OK: false, Error: err.Error()}
	}
	base := filepath.Base(entry.Path)
	destination := filepath.Join(trashDir, trashStamp(now)+"-"+base)
	suffix := 1
	for {
		if _, err := os.Lstat(destination); err != nil {
			break
		}
		suffix++
		destination = filepath.Join(trashDir, trashStamp(now)+"-"+strconv.Itoa(suffix)+"-"+base)
	}
	if !isWithin(root, destination) {
		return SessionDeleteResult{OK: false, Error: "refused: trash destination escapes root"}
	}
	if err := os.Rename(entry.Path, destination); err != nil {
		return SessionDeleteResult{OK: false, Error: err.Error()}
	}
	if entry.Kind == coreutil.SessionKindVSCodeFile {
		pruneSessionsIndex(root, entry.ID)
	}
	return SessionDeleteResult{OK: true, TrashedTo: destination}
}

var _ = errors.New
