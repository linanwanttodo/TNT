// 会话文件的路径规则与 id 校验：id 会进入文件系统，首次拼接前必须校验；
// 状态根优先级 TNT_GLOBAL_DIR > 测试模式 HOME/.tnt > globalDir。
// 来源：core/session/paths.ts
package session

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// sessionIDPattern 允许冒号，因为委派运行一直用 <parent>:<short>。
var sessionIDPattern = regexp.MustCompile("^[A-Za-z0-9._:-]{1,128}$")

// InvalidSessionIDError 表示会话 id 不合法。
type InvalidSessionIDError struct {
	SessionID string
}

func (e *InvalidSessionIDError) Error() string {
	encoded, _ := json.Marshal(e.SessionID)
	return i18n.T("sessionCore.invalidSessionID", map[string]any{"id": string(encoded)})
}

// AssertSessionID 校验会话 id；不合法时返回 InvalidSessionIDError。
func AssertSessionID(sessionID string) error {
	if !sessionIDPattern.MatchString(sessionID) || sessionID == "." || sessionID == ".." ||
		strings.Contains(sessionID, "/") || strings.Contains(sessionID, "\\") {
		return &InvalidSessionIDError{SessionID: sessionID}
	}
	return nil
}

// FsSessionName 返回一个会话的目录名：普通 id 原样使用，可能清洗后冲突的 id
// 附加短内容哈希，保证两个 id 不会指向同一目录。
func FsSessionName(sessionID string) (string, error) {
	if err := AssertSessionID(sessionID); err != nil {
		return "", err
	}
	var builder strings.Builder
	for _, r := range sessionID {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			builder.WriteRune(r)
		} else {
			builder.WriteRune('_')
		}
	}
	safe := builder.String()
	if len(safe) > 96 {
		safe = safe[:96]
	}
	if safe == sessionID {
		return safe, nil
	}
	sum := sha1.Sum([]byte(sessionID))
	digest := hex.EncodeToString(sum[:])[:8]
	return safe + "-" + digest, nil
}

// sessionsBaseRoot 返回所有会话产物与删除回收站的状态根。
// TNT_GLOBAL_DIR 即使在测试模式也优先：显式覆盖永远高于兜底锚点，
// 一次 clearAll 不会清掉操作者的真实会话。
func sessionsBaseRoot() string {
	if override := os.Getenv("TNT_GLOBAL_DIR"); override != "" {
		resolved, err := utils.ResolveWithin(override, ".")
		if err == nil {
			return resolved
		}
	}
	if os.Getenv("TNT_TEST") != "" && os.Getenv("HOME") != "" {
		if resolved, err := utils.ResolveWithin(os.Getenv("HOME"), ".tnt"); err == nil {
			return resolved
		}
	}
	resolved, err := utils.ResolveWithin(coreutil.GlobalDir(""), ".")
	if err != nil {
		return coreutil.GlobalDir("")
	}
	return resolved
}

func resolveWithinOrBest(root, candidate string) string {
	resolved, err := utils.ResolveWithin(root, candidate)
	if err != nil {
		return filepath.Join(root, candidate)
	}
	return resolved
}

// GetSessionDir 返回 <root>/sessions（仅活动会话）。
func GetSessionDir() string {
	dir := resolveWithinOrBest(sessionsBaseRoot(), "sessions")
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

// GetSessionsTrashDir 返回 <root>/trash/sessions：删除是改名而非销毁，可恢复。
func GetSessionsTrashDir() string {
	dir := resolveWithinOrBest(sessionsBaseRoot(), "trash/sessions")
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

// GetSessionRoot 返回一个会话的目录。
func GetSessionRoot(sessionID string) string {
	name, err := FsSessionName(sessionID)
	if err != nil {
		name = sessionID
	}
	return resolveWithinOrBest(GetSessionDir(), name)
}

// GetTranscriptPath 返回会话 transcript 路径。
func GetTranscriptPath(sessionID string) string {
	return resolveWithinOrBest(GetSessionRoot(sessionID), "session.jsonl")
}

// GetSessionMetaPath 返回 meta.json 路径。
func GetSessionMetaPath(sessionID string) string {
	return resolveWithinOrBest(GetSessionRoot(sessionID), "meta.json")
}

// GetSessionSnapshotPath 返回周期性投影 snapshot.json 路径。
func GetSessionSnapshotPath(sessionID string) string {
	return resolveWithinOrBest(GetSessionRoot(sessionID), "snapshot.json")
}

// GetSessionArchivePath 返回压缩重写前旧 transcript 的归档路径；默认不加载。
func GetSessionArchivePath(sessionID, stamp string) string {
	return resolveWithinOrBest(GetSessionRoot(sessionID), "session."+stamp+".archive.jsonl.gz")
}

// GetSessionSearchIndexPath 返回本地会话全文检索索引库路径。
func GetSessionSearchIndexPath() string {
	return resolveWithinOrBest(sessionsBaseRoot(), "session-search.sqlite")
}

// GetSessionLeasePath 返回租约锁路径。
func GetSessionLeasePath(sessionID string) string {
	return resolveWithinOrBest(GetSessionRoot(sessionID), "lock")
}

// EnsureSessionRoot 确保会话目录存在并返回它。
func EnsureSessionRoot(sessionID string) string {
	root := GetSessionRoot(sessionID)
	_ = os.MkdirAll(root, 0o700)
	return root
}

// GetLegacySessionPath 返回旧版扁平 JSON 会话路径。
func GetLegacySessionPath(sessionID string) string {
	if err := AssertSessionID(sessionID); err != nil {
		return resolveWithinOrBest(GetSessionDir(), sessionID+".json")
	}
	return resolveWithinOrBest(GetSessionDir(), sessionID+".json")
}

// GetLegacySessionsListPath 返回旧版会话列表路径。
func GetLegacySessionsListPath() string {
	return resolveWithinOrBest(GetSessionDir(), "sessions.json")
}

// GetLegacySessionScopedDir 返回 v2 之前的 sidecar 布局：<global>/<kind>/<sanitised-id>。
func GetLegacySessionScopedDir(kind, sessionID string) string {
	_ = AssertSessionID(sessionID)
	var builder strings.Builder
	for _, r := range sessionID {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			builder.WriteRune(r)
		} else {
			builder.WriteRune('_')
		}
	}
	safe := builder.String()
	if len(safe) > 64 {
		safe = safe[:64]
	}
	return resolveWithinOrBest(filepath.Dir(GetSessionDir()), filepath.Join(kind, safe))
}

// EnsureSessionScopedDir 确保会话下的 sidecar 目录存在。
func EnsureSessionScopedDir(kind, sessionID string) string {
	dir := resolveWithinOrBest(GetSessionRoot(sessionID), kind)
	_ = os.MkdirAll(dir, 0o700)
	return dir
}
