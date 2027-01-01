// 本机共享状态：运行中 TUI 写入当前 session id，`tnt --remote` 接受手机请求后
// 写入中继授权，TUI 读取后由宿主端建立 WebSocket 中继循环。
package relay

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

const (
	sessionPointerFile = "remote-session.json"
	grantFile          = "remote-grant.json"
	// pointerFreshWindow 内更新过的指针才认为对应仍在运行的 TUI。
	pointerFreshWindow = 2 * time.Minute
)

// SessionPointer 是运行中 TUI 的会话指针。
type SessionPointer struct {
	SessionID string `json:"sessionId"`
	Cwd       string `json:"cwd,omitempty"`
	PID       int    `json:"pid,omitempty"`
	UpdatedAt int64  `json:"updatedAt"`
}

// Grant 是服务端 accept 后下发的中继会话授权。
type Grant struct {
	SID       string `json:"sid"`
	RelayURL  string `json:"relayUrl"`
	Token     string `json:"token"`
	SessionID string `json:"sessionId,omitempty"`
	ExpiresAt int64  `json:"expiresAt,omitempty"`
}

func stateFile(name string) string {
	dir := coreutil.GlobalDir("")
	_ = os.MkdirAll(dir, 0o755)
	return filepath.Join(dir, name)
}

func writeJSONFile(path string, value any, perm os.FileMode) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), perm); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// WriteSessionPointer 记录当前 TUI 的会话 id。
func WriteSessionPointer(sessionID string) error {
	cwd, _ := os.Getwd()
	return writeJSONFile(stateFile(sessionPointerFile), SessionPointer{
		SessionID: sessionID,
		Cwd:       cwd,
		PID:       os.Getpid(),
		UpdatedAt: time.Now().UnixMilli(),
	}, 0o600)
}

// ReadSessionPointer 读取当前 TUI 的会话指针；过期或不存在时返回 false。
func ReadSessionPointer() (SessionPointer, bool) {
	raw, err := os.ReadFile(stateFile(sessionPointerFile))
	if err != nil {
		return SessionPointer{}, false
	}
	var pointer SessionPointer
	if json.Unmarshal(raw, &pointer) != nil || pointer.SessionID == "" {
		return SessionPointer{}, false
	}
	if time.Since(time.UnixMilli(pointer.UpdatedAt)) > pointerFreshWindow {
		return SessionPointer{}, false
	}
	return pointer, true
}

// ClearSessionPointer 在退出时清除本进程写入的会话指针。
func ClearSessionPointer() {
	path := stateFile(sessionPointerFile)
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var pointer SessionPointer
	if json.Unmarshal(raw, &pointer) != nil || pointer.PID != os.Getpid() {
		return
	}
	_ = os.Remove(path)
}

// WriteGrant 写入手机连接对应的中继授权，供运行中的 TUI 宿主读取。
func WriteGrant(grant Grant) error {
	return writeJSONFile(stateFile(grantFile), grant, 0o600)
}

// ReadGrant 读取当前中继授权；授权过期时视为不存在。
func ReadGrant() (Grant, bool) {
	raw, err := os.ReadFile(stateFile(grantFile))
	if err != nil {
		return Grant{}, false
	}
	var grant Grant
	if json.Unmarshal(raw, &grant) != nil || grant.SID == "" || grant.RelayURL == "" || grant.Token == "" {
		return Grant{}, false
	}
	if grant.ExpiresAt > 0 && time.Now().UnixMilli() > grant.ExpiresAt {
		return Grant{}, false
	}
	return grant, true
}

// ClearGrant 在授权匹配时移除文件，避免 TUI 连到已失效的中继。
func ClearGrant(sid string) {
	path := stateFile(grantFile)
	if current, ok := ReadGrant(); ok && sid != "" && current.SID != sid {
		return
	}
	_ = os.Remove(path)
}
