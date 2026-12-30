// 文件说明：实现 Hub 会话状态的加载与持久化，优先使用 SQLite 存储并在无数据时回退到旧版 JSON 文件。
package hub

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/server/store"
)

// persistedState 是旧版 JSON 状态快照的结构，用于向后兼容读取。
type persistedState struct {
	Sessions  map[string]*Session `json:"sessions"`
	Order     []string            `json:"order"`
	NextID    int                 `json:"nextId"`
	ServerSeq int64               `json:"serverSeq"`
}

// load 从 SQLite 存储加载会话状态，并在存储不可用时回退到旧 JSON 文件。
func (h *Hub) load() {
	// 优先使用 SQLite 存储中的权威数据。
	if h.db != nil {
		st, err := h.db.LoadSessions()
		if err != nil {
			Logf("hub: load sessions from store: %v", err)
		} else if len(st.Sessions) > 0 || len(st.Order) > 0 || st.NextID > 0 || st.ServerSeq > 0 {
			// 将存储层的会话转换为 Hub 会话结构。
			h.sessions = map[string]*Session{}
			for id, s := range st.Sessions {
				h.sessions[id] = fromStoreSession(s)
			}
			h.order = append([]string{}, st.Order...)
			h.nextID = st.NextID
			h.serverSeq = st.ServerSeq
			h.normalizeLoaded()
			return
		}
	}
	// 存储中没有数据时，尝试读取旧版 sessions.json 作为兜底。
	b, err := os.ReadFile(h.statePath)
	if err != nil {
		return
	}
	var st persistedState
	if err := json.Unmarshal(b, &st); err != nil {
		Logf("hub: ignoring corrupt state file %s: %v", h.statePath, err)
		return
	}
	if st.Sessions != nil {
		h.sessions = st.Sessions
	}
	for _, s := range h.sessions {
		if s.Turns == nil {
			s.Turns = []Turn{}
		}
		if s.UpdatedAt == 0 {
			s.UpdatedAt = s.CreatedAtHint()
		}
	}
	seen := map[string]bool{}
	order := make([]string, 0, len(h.sessions))
	for _, id := range st.Order {
		if h.sessions[id] != nil && !seen[id] {
			order = append(order, id)
			seen[id] = true
		}
	}
	for id := range h.sessions {
		if !seen[id] {
			order = append(order, id)
			seen[id] = true
		}
	}
	h.order = order
	h.nextID = st.NextID
	for id := range h.sessions {
		if n := idNumber(id); n > h.nextID {
			h.nextID = n
		}
	}
	h.serverSeq = st.ServerSeq
}

// normalizeLoaded 修正加载后的会话顺序与自增编号。
func (h *Hub) normalizeLoaded() {
	// 补齐缺失的轮次切片与更新时间。
	for _, s := range h.sessions {
		if s.Turns == nil {
			s.Turns = []Turn{}
		}
		if s.UpdatedAt == 0 {
			s.UpdatedAt = s.CreatedAtHint()
		}
	}
	// 过滤无效顺序并追加未列入顺序的会话。
	seen := map[string]bool{}
	order := make([]string, 0, len(h.sessions))
	for _, id := range h.order {
		if h.sessions[id] != nil && !seen[id] {
			order = append(order, id)
			seen[id] = true
		}
	}
	for id := range h.sessions {
		if !seen[id] {
			order = append(order, id)
			seen[id] = true
		}
	}
	h.order = order
	// 根据会话编号推导下一个可用的自增编号。
	for id := range h.sessions {
		if n := idNumber(id); n > h.nextID {
			h.nextID = n
		}
	}
}

// CreatedAtHint 返回会话的创建时间提示：取最后一个回合的创建时间，无回合时返回 0。
func (s *Session) CreatedAtHint() int64 {
	if len(s.Turns) > 0 {
		return s.Turns[len(s.Turns)-1].CreatedAt
	}
	return 0
}

// idNumber 从形如 "session-12" 的标识中提取末尾数字，解析失败时返回 0。
func idNumber(id string) int {
	idx := strings.LastIndex(id, "-")
	if idx < 0 || idx == len(id)-1 {
		return 0
	}
	n, err := strconv.Atoi(id[idx+1:])
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// toStoreSession 将 Hub 会话转换为存储层会话。
func toStoreSession(s *Session) *store.Session {
	// 复制轮次列表，避免共享切片被存储层修改。
	turns := make([]store.Turn, 0, len(s.Turns))
	for _, t := range s.Turns {
		turns = append(turns, store.Turn{ID: t.ID, Role: t.Role, Text: t.Text, CreatedAt: t.CreatedAt})
	}
	return &store.Session{
		ID: s.ID, Title: s.Title, Repo: s.Repo, Status: s.Status, Agent: s.Agent, Model: s.Model,
		IsArchived: s.IsArchived, UpdatedAt: s.UpdatedAt, Turns: turns,
	}
}

// fromStoreSession 将存储层会话还原为 Hub 会话。
func fromStoreSession(s *store.Session) *Session {
	// 复制轮次列表，保证 Hub 内部状态独立。
	turns := make([]Turn, 0, len(s.Turns))
	for _, t := range s.Turns {
		turns = append(turns, Turn{ID: t.ID, Role: t.Role, Text: t.Text, CreatedAt: t.CreatedAt})
	}
	return &Session{
		ID: s.ID, Title: s.Title, Repo: s.Repo, Status: s.Status, Agent: s.Agent, Model: s.Model,
		IsArchived: s.IsArchived, UpdatedAt: s.UpdatedAt, Turns: turns,
	}
}

// stateSnapshot 是在持有 Hub 锁时抓取的持久化快照，版本号用于丢弃过期写入。
type stateSnapshot struct {
	version   uint64
	sessions  map[string]*Session
	order     []string
	nextID    int
	serverSeq int64
}

// snapshotLocked 在持有 h.mu 时复制会话状态；只做内存拷贝，不执行磁盘 IO。
func (h *Hub) snapshotLocked() stateSnapshot {
	h.stateVersion++
	snap := stateSnapshot{
		version:   h.stateVersion,
		sessions:  make(map[string]*Session, len(h.sessions)),
		order:     append([]string(nil), h.order...),
		nextID:    h.nextID,
		serverSeq: h.serverSeq,
	}
	for id, s := range h.sessions {
		if s == nil {
			continue
		}
		cp := *s
		cp.Turns = append([]Turn(nil), s.Turns...)
		snap.sessions[id] = &cp
	}
	return snap
}

// persist 在锁外执行数据库与 JSON 文件写入，通过版本号保证不会用旧快照覆盖新状态。
func (h *Hub) persist(snap stateSnapshot) {
	h.persistMu.Lock()
	defer h.persistMu.Unlock()
	if snap.version < h.persistedVersion {
		return
	}
	h.persistedVersion = snap.version
	// 将内存状态转换为存储层结构并写入数据库。
	if h.db != nil {
		state := store.SessionState{
			Sessions:  make(map[string]*store.Session, len(snap.sessions)),
			Order:     append([]string{}, snap.order...),
			NextID:    snap.nextID,
			ServerSeq: snap.serverSeq,
		}
		for id, s := range snap.sessions {
			state.Sessions[id] = toStoreSession(s)
		}
		if err := h.db.SaveSessions(state); err != nil {
			Logf("hub: save sessions to store: %v", err)
		}
	}
	// 继续写出旧版 JSON 快照，兼容已有工具与测试读取。
	st := persistedState{
		Sessions:  snap.sessions,
		Order:     snap.order,
		NextID:    snap.nextID,
		ServerSeq: snap.serverSeq,
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		Logf("hub: marshal state: %v", err)
		return
	}
	if err := os.MkdirAll(filepath.Dir(h.statePath), 0o755); err != nil {
		Logf("hub: create data dir: %v", err)
		return
	}
	tmp := h.statePath + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		Logf("hub: write state: %v", err)
		return
	}
	if err := os.Rename(tmp, h.statePath); err != nil {
		Logf("hub: replace state: %v", err)
	}
}

// saveLocked 在持有锁时抓取快照并同步持久化，供测试与需要锁内一致性的调用方使用。
func (h *Hub) saveLocked() {
	h.persist(h.snapshotLocked())
}
