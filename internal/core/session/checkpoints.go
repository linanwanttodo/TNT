// 回合内文件检查点：首次写文件前保存原始字节，回退到较早消息时恢复工作树。
// 检查点按写入时的 user 消息数（turnIndex）分组；同一回合多次写入只留首份。
// 来源：core/session/checkpoints.ts
package session

import (
	"context"
	"crypto/sha1"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

type fileCheckpoint struct {
	Path      string  `json:"path"`
	Content   *string `json:"content"`
	TurnIndex int     `json:"turnIndex"`
	CreatedAt string  `json:"createdAt"`
	Mode      *int    `json:"mode,omitempty"`
}

type checkpointFile struct {
	Version   int              `json:"version"`
	SessionID string           `json:"sessionId"`
	Entries   []fileCheckpoint `json:"entries"`
}

const maxCheckpointEntries = 200
const maxSnapshotBytes = 2 * 1024 * 1024

func checkpointPath(sessionID string) string {
	EnsureSessionRoot(sessionID)
	resolved, err := utils.ResolveWithin(GetSessionRoot(sessionID), "checkpoints.json")
	if err != nil {
		return filepath.Join(GetSessionRoot(sessionID), "checkpoints.json")
	}
	return resolved
}

func safeCurrentSessionID() string {
	defer func() { _ = recover() }()
	manager := GetSessionManager()
	if !manager.HasSession() {
		return ""
	}
	return manager.GetSessionID()
}

// CurrentCheckpointTurnIndex 返回当前回合索引（user 消息数）。
func CurrentCheckpointTurnIndex(ctx context.Context) int {
	if services, ok := engine.TryEngineServices(ctx); ok && services.ChatHistory != nil {
		count := 0
		for _, item := range services.ChatHistory.GetHistory() {
			if item.Message.Role == "user" {
				count++
			}
		}
		return count
	}
	count := 0
	for _, item := range GetSessionManager().GetCurrentSession().History {
		if item.Message.Role == "user" {
			count++
		}
	}
	return count
}

func readCheckpoints(sessionID string) checkpointFile {
	data, err := os.ReadFile(checkpointPath(sessionID))
	if err == nil {
		var parsed checkpointFile
		if json.Unmarshal(data, &parsed) == nil && parsed.Version == 1 && parsed.Entries != nil {
			return parsed
		}
	}
	return checkpointFile{Version: 1, SessionID: sessionID, Entries: []fileCheckpoint{}}
}

func writeCheckpoints(file checkpointFile) {
	payload, _ := json.Marshal(file)
	_ = coreutil.WriteFileAtomically(checkpointPath(file.SessionID), string(payload))
}

// SnapshotBeforeWrite 在回合内首次写文件前保存其原始字节。
func SnapshotBeforeWrite(ctx context.Context, filePath string) {
	sessionID := safeCurrentSessionID()
	if sessionID == "" {
		return
	}
	absolute, err := filepath.Abs(filePath)
	if err != nil {
		return
	}
	turnIndex := CurrentCheckpointTurnIndex(ctx)
	file := readCheckpoints(sessionID)
	for _, entry := range file.Entries {
		if entry.Path == absolute && entry.TurnIndex == turnIndex {
			return
		}
	}
	var content *string
	var mode *int
	if info, err := os.Stat(absolute); err == nil {
		if info.Size() > maxSnapshotBytes {
			return
		}
		raw, err := os.ReadFile(absolute)
		if err != nil {
			return
		}
		for _, b := range raw {
			if b == 0 {
				return
			}
		}
		text := string(raw)
		content = &text
		permissions := int(info.Mode().Perm())
		mode = &permissions
	} else if !os.IsNotExist(err) {
		return
	}
	file.Entries = append(file.Entries, fileCheckpoint{
		Path:      absolute,
		Content:   content,
		TurnIndex: turnIndex,
		CreatedAt: nowISO(),
		Mode:      mode,
	})
	for len(file.Entries) > maxCheckpointEntries {
		file.Entries = file.Entries[1:]
	}
	func() {
		defer func() {
			if recover() != nil {
				coreutil.Logger.Warn("Could not record a file checkpoint")
			}
		}()
		writeCheckpoints(file)
	}()
}

// RestoreResult 是恢复结果。
type RestoreResult struct {
	Restored []string `json:"restored"`
	Deleted  []string `json:"deleted"`
}

// RestoreFilesAfterMessage 恢复首次编辑发生在指定消息索引之后的文件。
func RestoreFilesAfterMessage(ctx context.Context, sessionID string, messageIndex int, historyOverride []core.ChatHistoryItem) RestoreResult {
	file := readCheckpoints(sessionID)
	var history []core.ChatHistoryItem
	if historyOverride != nil {
		history = historyOverride
	} else if services, ok := engine.TryEngineServices(ctx); ok && services.ChatHistory != nil {
		history = services.ChatHistory.GetHistory()
	} else {
		history = GetSessionManager().GetCurrentSession().History
	}
	if messageIndex < 0 {
		messageIndex = 0
	}
	targetTurn := 0
	for index := 0; index < len(history) && index < messageIndex; index++ {
		if history[index].Message.Role == "user" {
			targetTurn++
		}
	}
	byPath := map[string]fileCheckpoint{}
	order := []string{}
	for _, entry := range file.Entries {
		if entry.TurnIndex <= targetTurn {
			continue
		}
		current, exists := byPath[entry.Path]
		if !exists || entry.TurnIndex < current.TurnIndex || (entry.TurnIndex == current.TurnIndex && entry.CreatedAt < current.CreatedAt) {
			if !exists {
				order = append(order, entry.Path)
			}
			byPath[entry.Path] = entry
		}
	}
	result := RestoreResult{Restored: []string{}, Deleted: []string{}}
	failed := map[string]bool{}
	for _, filePath := range order {
		entry := byPath[filePath]
		if entry.Content == nil {
			if err := os.Remove(filePath); err != nil && !os.IsNotExist(err) {
				failed[filePath] = true
				coreutil.Logger.Warn("Could not restore a file checkpoint", map[string]any{"path": filePath, "error": err.Error()})
				continue
			}
			result.Deleted = append(result.Deleted, filePath)
			continue
		}
		if err := coreutil.WriteFileAtomically(filePath, *entry.Content); err != nil {
			failed[filePath] = true
			coreutil.Logger.Warn("Could not restore a file checkpoint", map[string]any{"path": filePath, "error": err.Error()})
			continue
		}
		if entry.Mode != nil {
			_ = os.Chmod(filePath, os.FileMode(*entry.Mode))
		}
		result.Restored = append(result.Restored, filePath)
	}
	kept := make([]fileCheckpoint, 0, len(file.Entries))
	for _, entry := range file.Entries {
		if entry.TurnIndex <= targetTurn || failed[entry.Path] {
			kept = append(kept, entry)
		}
	}
	file.Entries = kept
	func() {
		defer func() { _ = recover() }()
		writeCheckpoints(file)
	}()
	return result
}

// ClearCheckpoints 删除会话的检查点文件。
func ClearCheckpoints(sessionID string) {
	_ = os.Remove(checkpointPath(sessionID))
}

var (
	_ = sha1.New
	_ = strings.TrimSpace
	_ = time.Now
)
