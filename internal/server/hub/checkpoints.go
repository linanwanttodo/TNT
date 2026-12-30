// 文件说明：实现回合检查点的记录、快照保存与工作区回退逻辑。
package hub

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/server/protocol"
)

// Checkpoint 记录某个已完成回合对应的文件快照与 git 提交，用于后续回退工作区。
type Checkpoint struct {
	ChatID    string `json:"chat"`
	TurnID    string `json:"turnId"`
	RunTurnID string `json:"runTurnId,omitempty"`
	Commit    string `json:"commit,omitempty"`
	Snapshot  string `json:"snapshot"`
	CreatedAt int64  `json:"createdAt"`
}

var (
	errCheckpointNotFound = errors.New("checkpoint not found")
	commitShaPattern      = regexp.MustCompile(`^[0-9a-fA-F]{7,40}$`)
)

// SetWorkspaceDir 覆盖 hub 使用的工作区目录，桌面端用于指向真实工作目录。
func (h *Hub) SetWorkspaceDir(dir string) {
	h.mu.Lock()
	if strings.TrimSpace(dir) != "" {
		h.workspaceDir = dir
	}
	h.mu.Unlock()
}

// WorkspaceDir 返回当前工作区目录。
func (h *Hub) WorkspaceDir() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.workspaceDir
}

// Checkpoints 列出某个会话的全部检查点，按创建顺序排列。
func (h *Hub) Checkpoints(chatID string) []Checkpoint {
	h.mu.Lock()
	defer h.mu.Unlock()
	list := h.checkpoints[chatID]
	out := make([]Checkpoint, 0, len(list))
	for _, cp := range list {
		if cp != nil {
			out = append(out, *cp)
		}
	}
	return out
}

// HandleCheckpoints 提供 GET /api/checkpoints?chat=<id>，返回该会话的检查点列表。
func (h *Hub) HandleCheckpoints(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeCheckpointJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	chatID := strings.TrimSpace(r.URL.Query().Get("chat"))
	if chatID == "" {
		writeCheckpointJSON(w, http.StatusBadRequest, map[string]any{"error": "missing chat"})
		return
	}
	// 检查会话是否存在，避免返回无意义的空列表。
	h.mu.Lock()
	known := h.sessions[chatID] != nil
	h.mu.Unlock()
	if !known {
		writeCheckpointJSON(w, http.StatusNotFound, map[string]any{"error": "unknown chat"})
		return
	}
	writeCheckpointJSON(w, http.StatusOK, map[string]any{"chat": chatID, "checkpoints": h.Checkpoints(chatID)})
}

func writeCheckpointJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// recordCheckpoint 在回合完成时抓取工作区快照和 git 提交号，并持久化。
func (h *Hub) recordCheckpoint(chatID, turnID, runTurnID string) *Checkpoint {
	ws := h.WorkspaceDir()
	now := time.Now().UnixMilli()
	snapDir := filepath.Join(h.dataDir, "checkpoints", safeSegment(chatID), safeSegment(turnID))
	// 每次记录前先清掉旧目录，避免同名回合残留文件。
	_ = os.RemoveAll(snapDir)
	if err := copyWorkspaceSnapshot(ws, snapDir, h.dataDir); err != nil {
		Logf("hub: snapshot workspace for %s/%s: %v", chatID, turnID, err)
		snapDir = ""
	}
	cp := &Checkpoint{
		ChatID:    chatID,
		TurnID:    turnID,
		RunTurnID: runTurnID,
		Commit:    gitHeadCommit(ws),
		Snapshot:  snapDir,
		CreatedAt: now,
	}
	h.mu.Lock()
	if h.checkpoints == nil {
		h.checkpoints = map[string][]*Checkpoint{}
	}
	// 同一回合重复完成时覆盖旧记录，保持列表唯一。
	list := h.checkpoints[chatID]
	replaced := false
	for i, old := range list {
		if old != nil && old.TurnID == turnID {
			list[i] = cp
			replaced = true
			break
		}
	}
	if !replaced {
		h.checkpoints[chatID] = append(list, cp)
	}
	snap := h.snapshotLocked()
	h.mu.Unlock()
	h.persist(snap)
	return cp
}

func safeSegment(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "unknown"
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), ".")
	if out == "" || out == ".." {
		return "unknown"
	}
	return out
}

// gitHeadCommit 返回工作区所在 git 仓库的 HEAD 提交号，非 git 仓库时返回空串。
func gitHeadCommit(ws string) string {
	if strings.TrimSpace(ws) == "" {
		return ""
	}
	cmd := exec.Command("git", "-C", ws, "rev-parse", "--verify", "HEAD")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	sha := strings.TrimSpace(string(out))
	if !commitShaPattern.MatchString(sha) {
		return ""
	}
	return sha
}

// copyWorkspaceSnapshot 把工作区中的普通文件复制到快照目录，跳过 .git 与 checkpoint 数据目录。
func copyWorkspaceSnapshot(src, dst, dataDir string) error {
	if strings.TrimSpace(src) == "" {
		return errors.New("workspace dir is empty")
	}
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("workspace is not a directory")
	}
	absSrc, _ := filepath.Abs(src)
	absData, _ := filepath.Abs(dataDir)
	absDst, _ := filepath.Abs(dst)
	if err := os.MkdirAll(absDst, 0o755); err != nil {
		return err
	}
	// 仅当源目录包含数据目录时才跳过它，恢复快照时源目录本身就在数据目录内。
	skipData := pathWithin(absData, absSrc)
	return filepath.WalkDir(absSrc, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		absPath, _ := filepath.Abs(path)
		if absPath == absSrc {
			return nil
		}
		// 跳过 git 元数据、数据目录以及快照目录自身。
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "node_modules" {
				return filepath.SkipDir
			}
			if (skipData && (pathWithin(absPath, absData) || pathWithin(absData, absPath))) ||
				pathWithin(absDst, absPath) || pathWithin(absPath, absDst) {
				return filepath.SkipDir
			}
		}
		if d.Type()&os.ModeSymlink != 0 || !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(absSrc, absPath)
		if err != nil {
			return err
		}
		target := filepath.Join(absDst, rel)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return copyFile(absPath, target)
	})
}

func pathWithin(child, parent string) bool {
	if child == "" || parent == "" {
		return false
	}
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// restoreSnapshot 用快照目录覆盖当前工作区，先清空除 .git 与数据目录之外的内容。
func restoreSnapshot(ws, snap, dataDir string) error {
	if strings.TrimSpace(snap) == "" {
		return errors.New("checkpoint has no snapshot")
	}
	info, err := os.Stat(snap)
	if err != nil || !info.IsDir() {
		return errors.New("snapshot directory missing")
	}
	absWs, _ := filepath.Abs(ws)
	absData, _ := filepath.Abs(dataDir)
	entries, err := os.ReadDir(absWs)
	if err != nil {
		return err
	}
	for _, e := range entries {
		p := filepath.Join(absWs, e.Name())
		// 保留 .git 和位于工作区内的数据目录，防止回退误删状态文件。
		if e.Name() == ".git" || pathWithin(absData, p) {
			continue
		}
		if err := os.RemoveAll(p); err != nil {
			return err
		}
	}
	return copyWorkspaceSnapshot(snap, absWs, dataDir)
}

// rewindCheckpoint 将工作区恢复到指定回合的检查点，并截断之后的对话记录。
func (h *Hub) rewindCheckpoint(chatID, turnID string) (*Checkpoint, []Turn, error) {
	h.mu.Lock()
	s := h.sessions[chatID]
	if s == nil {
		h.mu.Unlock()
		return nil, nil, errSessionNotFound
	}
	if h.runs[chatID] != nil {
		h.mu.Unlock()
		return nil, nil, errTurnInProgress
	}
	var cp *Checkpoint
	for _, item := range h.checkpoints[chatID] {
		if item == nil {
			continue
		}
		// 兼容按回合 id 或底层运行 id 查找。
		if item.TurnID == turnID || item.RunTurnID == turnID {
			cp = item
			break
		}
	}
	if cp == nil {
		h.mu.Unlock()
		return nil, nil, errCheckpointNotFound
	}
	cpCopy := *cp
	ws := h.workspaceDir
	dataDir := h.dataDir
	h.mu.Unlock()

	// 若存在 git 提交号，先用 git 还原已跟踪文件与索引。
	if cpCopy.Commit != "" && commitShaPattern.MatchString(cpCopy.Commit) {
		cmd := exec.Command("git", "-C", ws, "reset", "--hard", cpCopy.Commit)
		if out, err := cmd.CombinedOutput(); err != nil {
			Logf("hub: git reset %s: %v (%s)", cpCopy.Commit, err, strings.TrimSpace(string(out)))
		}
	}
	if cpCopy.Snapshot != "" {
		if err := restoreSnapshot(ws, cpCopy.Snapshot, dataDir); err != nil {
			Logf("hub: restore snapshot for %s/%s: %v", chatID, cpCopy.TurnID, err)
		}
	}

	h.mu.Lock()
	s = h.sessions[chatID]
	var snap stateSnapshot
	var remaining []Turn
	if s != nil {
		// 截断检查点回合之后的所有对话。
		cut := len(s.Turns)
		found := false
		for i, t := range s.Turns {
			if t.ID == cpCopy.TurnID {
				cut = i + 1
				found = true
				break
			}
		}
		if !found {
			cut = 0
		}
		s.Turns = append([]Turn{}, s.Turns[:cut]...)
		s.Status = "idle"
		s.UpdatedAt = time.Now().UnixMilli()
		remaining = append([]Turn{}, s.Turns...)
		snap = h.snapshotLocked()
	}
	h.mu.Unlock()
	if snap.version > 0 {
		h.persist(snap)
	}
	return &cpCopy, remaining, nil
}

// actionRewind 处理 dispatchAction 中 type=rewind 的请求。
func (h *Hub) actionRewind(c *Client, req protocol.Request, chatID string, action map[string]any) {
	turnID, _ := action["turnId"].(string)
	if turnID == "" {
		turnID, _ = action["checkpointId"].(string)
	}
	if chatID == "" || turnID == "" {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrInvalidRequest, Message: "missing chat or turnId"}})
		return
	}
	cp, turns, err := h.rewindCheckpoint(chatID, turnID)
	if err != nil {
		switch {
		case errors.Is(err, errSessionNotFound):
			c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrSessionNotFound, Message: "session not found"}})
		case errors.Is(err, errTurnInProgress):
			c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrTurnInProgress, Message: "turn already in progress"}})
		case errors.Is(err, errCheckpointNotFound):
			c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrNotFound, Message: "checkpoint not found"}})
		default:
			c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrInvalidRequest, Message: err.Error()}})
		}
		return
	}
	h.broadcast(protocol.EventMessage("chat/turnRewound", map[string]any{
		"chat":       chatID,
		"turnId":     cp.TurnID,
		"checkpoint": cp,
		"turns":      toWireTurns(turns),
	}))
	c.reply(protocol.Response{ID: req.ID, Result: map[string]any{"rewound": true, "turnId": cp.TurnID, "checkpoint": cp}})
}
