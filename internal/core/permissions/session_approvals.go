// 会话级批准存储：介于 once 与 always 之间，只保存在内存里并按会话隔离。
//
// 来源：core/permissions/sessionApprovals.ts
package permissions

import (
	"regexp"
	"strings"
	"sync"
)

const (
	maxSessionApprovalSessions = 20
	maxSessionApprovalKeys     = 500
	maxFullAccessSessions      = 20
)

// SessionApprovalStoreOptions 是构造选项。
type SessionApprovalStoreOptions struct {
	SessionIDProvider func() string
	Boundary          *WorkspaceBoundary
}

type sessionApprovalKeys struct {
	set   map[string]struct{}
	order []string
}

// SessionApprovalStore 是会话批准存储；每个引擎/会话持有一个实例。
type SessionApprovalStore struct {
	mu                 sync.Mutex
	approvals          map[string]*sessionApprovalKeys
	sessionOrder       []string
	fullAccessSessions map[string]struct{}
	fullAccessOrder    []string
	sessionIDProvider  func() string
	Boundary           *WorkspaceBoundary
}

// NewSessionApprovalStore 创建会话批准存储。
func NewSessionApprovalStore(options SessionApprovalStoreOptions) *SessionApprovalStore {
	provider := options.SessionIDProvider
	if provider == nil {
		provider = func() string { return "default" }
	}
	boundary := options.Boundary
	if boundary == nil {
		boundary = DefaultWorkspaceBoundary
	}
	return &SessionApprovalStore{
		approvals:          map[string]*sessionApprovalKeys{},
		fullAccessSessions: map[string]struct{}{},
		sessionIDProvider:  provider,
		Boundary:           boundary,
	}
}

func (s *SessionApprovalStore) session(sessionID string) string {
	if sessionID != "" {
		return sessionID
	}
	return s.sessionIDProvider()
}

var sessionApprovalWhitespace = regexp.MustCompile(`\s+`)

var sessionFileScopedTools = map[string]struct{}{
	"Edit": {}, "MultiEdit": {}, "Write": {}, "Delete": {}, "NotebookEdit": {},
}

func sessionArgsMap(toolArgs any) map[string]any {
	if args, ok := toolArgs.(map[string]any); ok && args != nil {
		return args
	}
	return map[string]any{}
}

// Key 返回“本会话不再询问”真正覆盖的范围；不安全重复的调用返回空串。
func (s *SessionApprovalStore) Key(toolName string, toolArgs any) string {
	if strings.HasPrefix(toolName, "mcp__") {
		return ""
	}
	args := sessionArgsMap(toolArgs)
	if IsDestructiveCall(toolName, args, s.Boundary) {
		return ""
	}
	if toolName == "Bash" && HasConfigDefinedGitCommand(args["command"]) {
		return ""
	}
	if toolName == "Bash" {
		command, _ := args["command"].(string)
		if strings.TrimSpace(command) == "" {
			return ""
		}
		normalized := strings.TrimSpace(sessionApprovalWhitespace.ReplaceAllString(command, " "))
		return "Bash(" + s.Boundary.Root() + "::" + normalized + ")"
	}
	if _, ok := sessionFileScopedTools[toolName]; ok {
		target, ok := args["filepath"].(string)
		if !ok {
			target, _ = args["file_path"].(string)
		}
		if strings.TrimSpace(target) == "" {
			return ""
		}
		return toolName + "(" + resolvePathFrom(s.Boundary.Root(), target) + ")"
	}
	return ""
}

func (s *SessionApprovalStore) moveSessionToEnd(sessionID string) {
	for i, id := range s.sessionOrder {
		if id == sessionID {
			s.sessionOrder = append(s.sessionOrder[:i], s.sessionOrder[i+1:]...)
			break
		}
	}
	s.sessionOrder = append(s.sessionOrder, sessionID)
}

func (s *SessionApprovalStore) Remember(toolName string, toolArgs any, sessionID string) string {
	key := s.Key(toolName, toolArgs)
	if key == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	session := s.session(sessionID)
	stored, ok := s.approvals[session]
	if !ok {
		stored = &sessionApprovalKeys{set: map[string]struct{}{}}
		s.approvals[session] = stored
		s.sessionOrder = append(s.sessionOrder, session)
		if len(s.approvals) > maxSessionApprovalSessions && len(s.sessionOrder) > 0 {
			oldest := s.sessionOrder[0]
			if oldest != session {
				delete(s.approvals, oldest)
				s.sessionOrder = s.sessionOrder[1:]
			}
		}
	}
	if len(stored.set) >= maxSessionApprovalKeys {
		stored.set = map[string]struct{}{}
		stored.order = []string{}
	}
	if _, exists := stored.set[key]; !exists {
		stored.set[key] = struct{}{}
		stored.order = append(stored.order, key)
	}
	s.moveSessionToEnd(session)
	return key
}

// Has 报告调用是否已在会话批准里。
func (s *SessionApprovalStore) Has(toolName string, toolArgs any, sessionID string) bool {
	key := s.Key(toolName, toolArgs)
	if key == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, ok := s.approvals[s.session(sessionID)]
	if !ok {
		return false
	}
	_, exists := stored.set[key]
	return exists
}

// Keys 返回会话里保存的批准键。
func (s *SessionApprovalStore) Keys(sessionID string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, ok := s.approvals[s.session(sessionID)]
	if !ok {
		return []string{}
	}
	return append([]string(nil), stored.order...)
}

// GrantFullAccess 授予会话完全访问（仅内存，最旧优先驱逐）。
func (s *SessionApprovalStore) GrantFullAccess(sessionID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	session := s.session(sessionID)
	delete(s.fullAccessSessions, session)
	for i, id := range s.fullAccessOrder {
		if id == session {
			s.fullAccessOrder = append(s.fullAccessOrder[:i], s.fullAccessOrder[i+1:]...)
			break
		}
	}
	s.fullAccessSessions[session] = struct{}{}
	s.fullAccessOrder = append(s.fullAccessOrder, session)
	if len(s.fullAccessSessions) > maxFullAccessSessions && len(s.fullAccessOrder) > 0 {
		oldest := s.fullAccessOrder[0]
		if oldest != session {
			delete(s.fullAccessSessions, oldest)
			s.fullAccessOrder = s.fullAccessOrder[1:]
		}
	}
}

// HasFullAccess 报告会话是否有完全访问。
func (s *SessionApprovalStore) HasFullAccess(sessionID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.fullAccessSessions[s.session(sessionID)]
	return ok
}

// ClearFullAccess 清空一个会话（空串表示全部）的完全访问。
func (s *SessionApprovalStore) ClearFullAccess(sessionID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sessionID == "" {
		s.fullAccessSessions = map[string]struct{}{}
		s.fullAccessOrder = nil
		return
	}
	delete(s.fullAccessSessions, sessionID)
	for i, id := range s.fullAccessOrder {
		if id == sessionID {
			s.fullAccessOrder = append(s.fullAccessOrder[:i], s.fullAccessOrder[i+1:]...)
			break
		}
	}
}

// Clear 清空一个会话的批准与完全访问，或清空整个存储。
func (s *SessionApprovalStore) Clear(sessionID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sessionID == "" {
		s.approvals = map[string]*sessionApprovalKeys{}
		s.sessionOrder = nil
		s.fullAccessSessions = map[string]struct{}{}
		s.fullAccessOrder = nil
		return
	}
	delete(s.approvals, sessionID)
	for i, id := range s.sessionOrder {
		if id == sessionID {
			s.sessionOrder = append(s.sessionOrder[:i], s.sessionOrder[i+1:]...)
			break
		}
	}
	delete(s.fullAccessSessions, sessionID)
	for i, id := range s.fullAccessOrder {
		if id == sessionID {
			s.fullAccessOrder = append(s.fullAccessOrder[:i], s.fullAccessOrder[i+1:]...)
			break
		}
	}
}

// DefaultSessionApprovalStore 是单会话进程的进程级批准存储。
var DefaultSessionApprovalStore = NewSessionApprovalStore(SessionApprovalStoreOptions{})

// SessionApprovalKey 用默认存储计算批准键。
func SessionApprovalKey(toolName string, toolArgs any) string {
	return DefaultSessionApprovalStore.Key(toolName, toolArgs)
}

// RememberSessionApproval 用默认存储记住批准。
func RememberSessionApproval(toolName string, toolArgs any) string {
	return DefaultSessionApprovalStore.Remember(toolName, toolArgs, "")
}

// HasSessionApproval 用默认存储查询批准。
func HasSessionApproval(toolName string, toolArgs any) bool {
	return DefaultSessionApprovalStore.Has(toolName, toolArgs, "")
}

// SessionApprovalKeys 返回默认存储的批准键。
func SessionApprovalKeys() []string {
	return DefaultSessionApprovalStore.Keys("")
}

// GrantSessionFullAccess 给默认存储授予完全访问。
func GrantSessionFullAccess(sessionID string) {
	DefaultSessionApprovalStore.GrantFullAccess(sessionID)
}

// HasSessionFullAccess 查询默认存储的完全访问。
func HasSessionFullAccess(sessionID string) bool {
	return DefaultSessionApprovalStore.HasFullAccess(sessionID)
}

// ClearSessionFullAccess 清理默认存储的完全访问。
func ClearSessionFullAccess(sessionID string) {
	DefaultSessionApprovalStore.ClearFullAccess(sessionID)
}

// ClearSessionApprovals 清理默认存储的会话批准。
func ClearSessionApprovals(sessionID string) {
	DefaultSessionApprovalStore.Clear(sessionID)
}
