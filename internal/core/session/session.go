// 会话管理的对外入口：当前会话单例、保存/加载/列表、团队运行账本与任务、
// 子会话记录、用量统计。底层持久化在 store.go。
// 来源：core/session/index.ts
package session

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/advisor"
	"github.com/linanwanttodo/TNT/internal/core/cache"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/loop"
	"github.com/linanwanttodo/TNT/internal/core/stream"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// ExtendedSessionMetadata 是本地/远程会话的扩展元数据。
type ExtendedSessionMetadata struct {
	core.BaseSessionMetadata
	FirstUserMessage string        `json:"firstUserMessage,omitempty"`
	IsRemote         bool          `json:"isRemote,omitempty"`
	RemoteID         string        `json:"remoteId,omitempty"`
	UpdatedAt        string        `json:"updatedAt,omitempty"`
	Source           SessionSource `json:"source,omitempty"`
}

var (
	activeLeaseMu sync.Mutex
	activeLeaseID *string
)

func releaseActiveLease() {
	activeLeaseMu.Lock()
	id := activeLeaseID
	activeLeaseID = nil
	activeLeaseMu.Unlock()
	if id != nil {
		SessionStoreSingleton.ReleaseLease(*id)
	}
}

func acquireActiveLease(sessionID string) error {
	activeLeaseMu.Lock()
	if activeLeaseID != nil && *activeLeaseID == sessionID {
		activeLeaseMu.Unlock()
		return nil
	}
	activeLeaseMu.Unlock()
	if err := SessionStoreSingleton.AcquireLease(sessionID); err != nil {
		return err
	}
	activeLeaseMu.Lock()
	previous := activeLeaseID
	value := sessionID
	activeLeaseID = &value
	activeLeaseMu.Unlock()
	if previous != nil {
		SessionStoreSingleton.ReleaseLease(*previous)
	}
	return nil
}

// GetSessionFilePath 返回当前会话文件路径（v2 transcript 优先，未迁移的旧文件次之）。
func GetSessionFilePath() string {
	sessionID := GetCurrentSessionID()
	transcript := GetTranscriptPath(sessionID)
	if _, err := os.Stat(transcript); err == nil {
		return transcript
	}
	legacy := GetLegacySessionPath(sessionID)
	if _, err := os.Stat(legacy); err == nil {
		return legacy
	}
	return transcript
}

// GetToolResultsDir 返回超大工具结果的存放目录。
func GetToolResultsDir(sessionID string) string {
	return EnsureSessionScopedDir("tool-results", sessionID)
}

// GetCacheBreaksDir 返回缓存断点日志目录。
func GetCacheBreaksDir(sessionID string) string {
	return EnsureSessionScopedDir("cache-breaks", sessionID)
}

// GetBlockOverflowDir 返回终端无法显示内容的溢出目录。
func GetBlockOverflowDir(sessionID string) string {
	return EnsureSessionScopedDir("block-overflow", sessionID)
}

// SessionManager 是当前会话的单例管理器。
type SessionManager struct {
	mu                   sync.Mutex
	currentSession       *core.Session
	historyGeneration    int
	hasRecordedTurnUsage bool
	sessionUsage         core.SessionUsage
}

var (
	sessionManagerOnce sync.Once
	sessionManagerInst *SessionManager
)

// GetSessionManager 返回进程单例。
func GetSessionManager() *SessionManager {
	sessionManagerOnce.Do(func() {
		sessionManagerInst = &SessionManager{sessionUsage: emptySessionUsage()}
	})
	return sessionManagerInst
}

func emptySessionUsage() core.SessionUsage {
	return core.SessionUsage{
		Usage: core.Usage{
			PromptTokensDetails: &core.PromptTokensDetail{},
		},
	}
}

// GetCurrentSession 返回当前会话；没有则创建（TNT_TEST_SESSION_ID 或 uuid）。
func (m *SessionManager) GetCurrentSession() core.Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.currentSession == nil {
		sessionID := os.Getenv("TNT_TEST_SESSION_ID")
		if sessionID == "" {
			sessionID = uuid.NewString()
		}
		cwd, _ := os.Getwd()
		usage := m.sessionUsage
		usageCopy := cloneSessionUsage(usage)
		m.currentSession = &core.Session{
			SessionID:          sessionID,
			Title:              config.DefaultSessionTitle,
			WorkspaceDirectory: cwd,
			History:            []core.ChatHistoryItem{},
			Usage:              usageCopy,
		}
	}
	return *m.currentSession
}

func (m *SessionManager) setCurrentLocked(session core.Session) {
	copied := session
	m.currentSession = &copied
}

// SetSession 设置当前会话并同步用量。
func (m *SessionManager) SetSession(session core.Session) {
	m.mu.Lock()
	m.setCurrentLocked(session)
	m.historyGeneration++
	m.mu.Unlock()
	m.syncUsageFromSession()
}

// UpdateHistory 更新当前会话历史并保存。
func (m *SessionManager) UpdateHistory(history []core.ChatHistoryItem) {
	m.mu.Lock()
	if m.currentSession == nil {
		m.mu.Unlock()
		m.GetCurrentSession()
		m.mu.Lock()
	}
	m.currentSession.History = history
	m.historyGeneration++
	m.mu.Unlock()
	SaveSession()
}

// GetHistoryGeneration 返回历史代数。
func (m *SessionManager) GetHistoryGeneration() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.historyGeneration
}

// ReplaceHistoryIfGeneration 在代数匹配时替换历史。
func (m *SessionManager) ReplaceHistoryIfGeneration(expected int, history []core.ChatHistoryItem) bool {
	if m.GetHistoryGeneration() != expected {
		return false
	}
	m.UpdateHistory(history)
	return true
}

// UpdateTitle 更新当前会话标题并保存。
func (m *SessionManager) UpdateTitle(title string) {
	m.GetCurrentSession()
	m.mu.Lock()
	if m.currentSession != nil {
		m.currentSession.Title = title
	}
	m.mu.Unlock()
	SaveSession()
}

// UpdateCurrent 原地修改当前会话字段并保存（TS getCurrentSession 返回活对象引用）。
func (m *SessionManager) UpdateCurrent(mutate func(*core.Session)) {
	m.mu.Lock()
	if m.currentSession == nil {
		m.mu.Unlock()
		m.GetCurrentSession()
		m.mu.Lock()
	}
	mutate(m.currentSession)
	m.historyGeneration++
	m.mu.Unlock()
	SaveSession()
}

// Clear 清空当前会话状态。
func (m *SessionManager) Clear() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.currentSession = nil
	m.historyGeneration++
	m.hasRecordedTurnUsage = false
	m.sessionUsage = emptySessionUsage()
}

// HasSession 报告是否已有当前会话。
func (m *SessionManager) HasSession() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.currentSession != nil
}

// GetSessionID 返回当前会话 id（必要时创建会话）。
func (m *SessionManager) GetSessionID() string {
	return m.GetCurrentSession().SessionID
}

// SessionUsageMeta 是单次请求的账本维度。
type SessionUsageMeta struct {
	AgentType             string
	SessionID             string
	SystemPromptRewritten bool
}

// TrackUsage 累计用量并保存。
func (m *SessionManager) TrackUsage(cost float64, usage core.Usage, kind string, unpriced bool, meta *SessionUsageMeta) {
	if kind == "" {
		kind = "turn"
	}
	m.mu.Lock()
	m.sessionUsage.TotalCost += cost
	if unpriced {
		m.sessionUsage.UnpricedRequests++
	}
	if usage.PromptTokens <= 0 {
		m.sessionUsage.UnreportedUsageRequests++
	} else {
		m.sessionUsage.ReportedUsageRequests++
	}
	m.sessionUsage.PromptTokens += usage.PromptTokens
	m.sessionUsage.CompletionTokens += usage.CompletionTokens
	if usage.PromptTokensDetails != nil {
		if m.sessionUsage.PromptTokensDetails == nil {
			m.sessionUsage.PromptTokensDetails = &core.PromptTokensDetail{}
		}
		m.sessionUsage.PromptTokensDetails.CachedTokens += usage.PromptTokensDetails.CachedTokens
		m.sessionUsage.PromptTokensDetails.CacheWriteTokens += usage.PromptTokensDetails.CacheWriteTokens
	}
	if meta != nil && (meta.AgentType != "" || meta.SessionID != "") {
		m.recordAgentUsageRowLocked(cost, usage, meta)
	}
	if meta != nil && meta.SystemPromptRewritten {
		m.sessionUsage.SystemPromptRewrites++
	}
	if kind == "compaction" {
		m.recordCompactionUsageLocked(cost, usage)
	}
	if kind == "turn" && !m.hasRecordedTurnUsage {
		m.hasRecordedTurnUsage = true
		cached := 0
		cacheWrite := 0
		if usage.PromptTokensDetails != nil {
			cached = usage.PromptTokensDetails.CachedTokens
			cacheWrite = usage.PromptTokensDetails.CacheWriteTokens
		}
		m.sessionUsage.ColdStart = &core.ColdStartUsage{InputTokens: usage.PromptTokens, CachedTokens: cached, CacheWriteTokens: cacheWrite}
		cold := *m.sessionUsage.ColdStart
		m.mu.Unlock()
		coreutil.Logger.Info("Session cache cold start", map[string]any{
			"inputTokens":      cold.InputTokens,
			"cachedTokens":     cold.CachedTokens,
			"cacheWriteTokens": cold.CacheWriteTokens,
			"cost":             cost,
		})
		m.mu.Lock()
	}
	if m.currentSession == nil {
		sessionID := os.Getenv("TNT_TEST_SESSION_ID")
		if sessionID == "" {
			sessionID = uuid.NewString()
		}
		cwd, _ := os.Getwd()
		m.currentSession = &core.Session{SessionID: sessionID, Title: config.DefaultSessionTitle, WorkspaceDirectory: cwd, History: []core.ChatHistoryItem{}}
	}
	usageCopy := cloneSessionUsage(m.sessionUsage)
	m.currentSession.Usage = usageCopy
	m.mu.Unlock()
	SaveSession()
}

func cloneSessionUsage(usage core.SessionUsage) *core.SessionUsage {
	payload, err := json.Marshal(usage)
	if err != nil {
		copied := usage
		return &copied
	}
	var cloned core.SessionUsage
	if json.Unmarshal(payload, &cloned) != nil {
		copied := usage
		return &copied
	}
	return &cloned
}

func (m *SessionManager) recordCompactionUsageLocked(cost float64, usage core.Usage) {
	cachedTokens := 0
	cacheWriteTokens := 0
	if usage.PromptTokensDetails != nil {
		cachedTokens = usage.PromptTokensDetails.CachedTokens
		cacheWriteTokens = usage.PromptTokensDetails.CacheWriteTokens
	}
	compaction := m.sessionUsage.Compaction
	if compaction == nil {
		compaction = &core.CompactionUsage{}
	}
	previous := *compaction
	updated := core.CompactionUsage{
		Requests:         previous.Requests + 1,
		InputTokens:      previous.InputTokens + usage.PromptTokens,
		OutputTokens:     previous.OutputTokens + usage.CompletionTokens,
		CachedTokens:     previous.CachedTokens + cachedTokens,
		CacheWriteTokens: previous.CacheWriteTokens + cacheWriteTokens,
		Cost:             previous.Cost + cost,
		ReductionBuckets: previous.ReductionBuckets,
	}
	m.sessionUsage.Compaction = &updated
	hitRate := 0.0
	if split := cache.CacheSplitFromUsage(usage); split != nil {
		hitRate = split.HitRate
	}
	coreutil.Logger.Info("Compaction usage", map[string]any{
		"inputTokens":      usage.PromptTokens,
		"outputTokens":     usage.CompletionTokens,
		"cacheReadTokens":  cachedTokens,
		"cacheWriteTokens": cacheWriteTokens,
		"cacheHitRatio":    hitRate,
		"cost":             cost,
		"requests":         updated.Requests,
		"costSoFar":        updated.Cost,
		"inputTokensSoFar": updated.InputTokens,
	})
}

func (m *SessionManager) recordAgentUsageRowLocked(cost float64, usage core.Usage, meta *SessionUsageMeta) {
	rows := m.sessionUsage.AgentRows
	index := -1
	for i, row := range rows {
		if row.AgentType == meta.AgentType && row.SessionID == meta.SessionID {
			index = i
			break
		}
	}
	var previous core.AgentUsageRow
	if index >= 0 {
		previous = rows[index]
	} else {
		previous = core.AgentUsageRow{AgentType: meta.AgentType, SessionID: meta.SessionID}
	}
	updated := core.AgentUsageRow{
		AgentType:        previous.AgentType,
		SessionID:        previous.SessionID,
		Cost:             previous.Cost + cost,
		PromptTokens:     previous.PromptTokens + usage.PromptTokens,
		CompletionTokens: previous.CompletionTokens + usage.CompletionTokens,
		Rounds:           previous.Rounds + 1,
	}
	if index >= 0 {
		rows[index] = updated
	} else {
		rows = append(rows, updated)
	}
	m.sessionUsage.AgentRows = rows
}

// NoteUnreportedUsage 记录一次拿不到用量的请求。
func (m *SessionManager) NoteUnreportedUsage() {
	m.GetCurrentSession()
	m.mu.Lock()
	m.sessionUsage.UnreportedUsageRequests++
	if m.currentSession != nil {
		m.currentSession.Usage = cloneSessionUsage(m.sessionUsage)
	}
	m.mu.Unlock()
	SaveSession()
}

// TrackCompactionReduction 按缩减比例归档一次压缩。
func (m *SessionManager) TrackCompactionReduction(reductionRatio float64) {
	bucket := CompactionReductionBucket(reductionRatio)
	m.mu.Lock()
	compaction := m.sessionUsage.Compaction
	if compaction == nil {
		compaction = &core.CompactionUsage{}
	}
	previous := *compaction
	buckets := map[core.CompactionReductionBucket]int{}
	for key, value := range previous.ReductionBuckets {
		buckets[key] = value
	}
	buckets[bucket]++
	previous.ReductionBuckets = buckets
	m.sessionUsage.Compaction = &previous
	m.mu.Unlock()
	SaveSession()
}

// GetTotalCost 返回当前会话累计成本。
func (m *SessionManager) GetTotalCost() float64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sessionUsage.TotalCost
}

// GetUsage 返回当前会话用量副本。
func (m *SessionManager) GetUsage() core.SessionUsage {
	m.mu.Lock()
	defer m.mu.Unlock()
	usageCopy := cloneSessionUsage(m.sessionUsage)
	if usageCopy == nil {
		return m.sessionUsage
	}
	return *usageCopy
}

func (m *SessionManager) syncUsageFromSession() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.currentSession != nil && m.currentSession.Usage != nil {
		usageCopy := cloneSessionUsage(*m.currentSession.Usage)
		if usageCopy != nil {
			m.sessionUsage = *usageCopy
		}
		m.hasRecordedTurnUsage = usageCopy != nil && usageCopy.ColdStart != nil
		return
	}
	m.sessionUsage = emptySessionUsage()
}

// GetCurrentSessionID 返回当前会话 id。
func GetCurrentSessionID() string {
	return GetSessionManager().GetSessionID()
}

// CurrentOrLatestSessionID 返回当前会话 id；没有会话时返回最新保存的会话 id。
func CurrentOrLatestSessionID() string {
	manager := GetSessionManager()
	if manager.HasSession() {
		return manager.GetSessionID()
	}
	listed := SessionStoreSingleton.List(SessionStoreListOptions{Limit: 1})
	if len(listed) > 0 {
		return listed[0].SessionID
	}
	return ""
}

// CurrentSessionID 返回运行中工作所属对话 id（宿主命名优先，其次 CLI 当前会话）。
func CurrentSessionID(ctx context.Context) string {
	if hosted := CurrentHostedSession(ctx); hosted != nil {
		if hosted.ConversationID != "" {
			return hosted.ConversationID
		}
		return hosted.SessionID
	}
	return GetCurrentSessionID()
}

// ActiveSessionID 返回当前运行中的会话 id（不创建会话）。
func ActiveSessionID(ctx context.Context) string {
	if hosted := CurrentHostedSession(ctx); hosted != nil {
		if hosted.ConversationID != "" {
			return hosted.ConversationID
		}
		return hosted.SessionID
	}
	manager := GetSessionManager()
	if manager.HasSession() {
		return manager.GetSessionID()
	}
	return ""
}

func modifySessionBeforeSave(session core.Session) core.Session {
	filtered := make([]core.ChatHistoryItem, 0, len(session.History))
	for _, item := range session.History {
		if item.Message.Role != "system" {
			filtered = append(filtered, item)
		}
	}
	copied := session
	copied.History = filtered
	return copied
}

// GetSessionPersistenceSnapshot 返回落盘前的会话视图（去掉系统消息）。
func GetSessionPersistenceSnapshot(session core.Session) core.Session {
	return modifySessionBeforeSave(session)
}

// StateSnapshot 是 /state 端点的完整状态快照。
type StateSnapshot struct {
	Session            core.Session `json:"session"`
	IsProcessing       bool         `json:"isProcessing"`
	MessageQueueLength int          `json:"messageQueueLength"`
	PendingPermission  any          `json:"pendingPermission"`
}

// GetCompleteStateSnapshot 组装 /state 快照。
func GetCompleteStateSnapshot(session core.Session, isProcessing bool, messageQueueLength int, pendingPermission any) StateSnapshot {
	return StateSnapshot{
		Session:            GetSessionPersistenceSnapshot(session),
		IsProcessing:       isProcessing,
		MessageQueueLength: messageQueueLength,
		PendingPermission:  pendingPermission,
	}
}

func hasSessionContent(session core.Session) bool {
	if len(session.History) == 0 {
		return false
	}
	for _, item := range session.History {
		if !item.Hidden && item.Message.Role != "system" {
			return true
		}
	}
	return false
}

var retryableSaveCodes = map[string]bool{"EBUSY": true, "EAGAIN": true, "ETXTBSY": true, "EINTR": true}

const saveAttempts = 3

func isRetryableSaveError(err error) bool {
	var coded interface{ ErrorCode() string }
	if errorsAs(err, &coded) {
		return retryableSaveCodes[coded.ErrorCode()]
	}
	return false
}

// errorsAs 是 errors.As 的最小包装，避免与局部命名冲突。
func errorsAs(err error, target any) bool {
	if err == nil {
		return false
	}
	switch pointer := target.(type) {
	case *interface{ ErrorCode() string }:
		type coded interface{ ErrorCode() string }
		if value, ok := err.(coded); ok {
			*pointer = value
			return true
		}
	}
	return false
}

// SaveSession 保存当前会话；失败记录到 saveStatus 并返回。
func SaveSession() SaveSessionResult {
	var lastError error
	attempts := 0
	for attempt := 1; attempt <= saveAttempts; attempt++ {
		attempts = attempt
		manager := GetSessionManager()
		if !manager.HasSession() {
			return SaveSessionResult{OK: true, Skipped: "no-session"}
		}
		session := manager.GetCurrentSession()
		if !hasSessionContent(session) {
			return SaveSessionResult{OK: true, Skipped: "empty"}
		}
		sessionToSave := GetSessionPersistenceSnapshot(session)
		if err := acquireActiveLease(session.SessionID); err != nil {
			lastError = err
		} else {
			if err := HistoryAdapterInstance.Save(sessionToSave); err != nil {
				lastError = err
			} else {
				ClearLastSessionSaveFailure()
				return SaveSessionResult{OK: true}
			}
		}
		if !isRetryableSaveError(lastError) || attempt == saveAttempts {
			break
		}
		coreutil.Logger.Warn("Retrying a session save after a transient write error", map[string]any{"attempt": attempt})
	}
	if lastError == nil {
		lastError = fmt.Errorf("Session save failed")
	}
	coreutil.Logger.Error("Error saving session:", lastError)
	RecordSessionSaveFailure(lastError)
	return SaveSessionResult{OK: false, Error: lastError, Attempts: attempts}
}

// LoadSession 加载当前工作区最新的可恢复会话。
func LoadSession() *core.Session {
	cwd, _ := os.Getwd()
	candidates := SessionStoreSingleton.List(SessionStoreListOptions{Cwd: &cwd, Limit: 5, ExcludeLeased: true})
	if len(candidates) == 0 {
		return nil
	}
	session := LoadSessionByID(candidates[0].SessionID)
	if session == nil {
		return nil
	}
	session.History = RepairDanglingToolCalls(session.History)
	if err := acquireActiveLease(session.SessionID); err != nil {
		coreutil.Logger.Error("Error loading session:", err)
		return nil
	}
	GetSessionManager().SetSession(*session)
	return session
}

// CreateSessionOptions 是创建会话参数。
type CreateSessionOptions struct {
	Source       SessionSource
	PersistEmpty bool
	Lease        bool
}

// CreateSession 创建新会话并设为当前会话。
func CreateSession(history []core.ChatHistoryItem, sessionID string, options CreateSessionOptions) core.Session {
	if history == nil {
		history = []core.ChatHistoryItem{}
	}
	if sessionID == "" {
		sessionID = uuid.NewString()
	}
	cwd, _ := os.Getwd()
	session := core.Session{
		SessionID:          sessionID,
		Title:              config.DefaultSessionTitle,
		WorkspaceDirectory: cwd,
		History:            history,
		Usage:              cloneSessionUsage(emptySessionUsage()),
	}
	manager := GetSessionManager()
	if manager.HasSession() && manager.GetSessionID() != session.SessionID {
		SessionStoreSingleton.FlushPending(manager.GetSessionID())
	}
	if options.Lease {
		_ = acquireActiveLease(session.SessionID)
	}
	if err := SessionStoreSingleton.EnsureSession(session, EnsureSessionOptions{Source: options.Source, PersistEmpty: options.PersistEmpty}); err != nil {
		if options.Lease {
			releaseActiveLease()
		}
		coreutil.Logger.Error("Error creating session:", err)
		return session
	}
	manager.SetSession(session)
	return session
}

// FlushSessionPersistence 立即刷出延迟状态与限流 meta。
func FlushSessionPersistence() {
	SessionStoreSingleton.FlushPending("")
}

// ClearSession 清空当前会话（删除其持久化数据）。
func ClearSession() {
	manager := GetSessionManager()
	if manager.HasSession() {
		sessionID := manager.GetSessionID()
		releaseActiveLease()
		HistoryAdapterInstance.Delete(sessionID)
		manager.Clear()
	}
}

// HasSession 报告当前会话是否已落盘。
func HasSession() bool {
	manager := GetSessionManager()
	if !manager.HasSession() {
		return false
	}
	sessionID := manager.GetSessionID()
	if _, err := os.Stat(GetTranscriptPath(sessionID)); err == nil {
		return true
	}
	if _, err := os.Stat(GetLegacySessionPath(sessionID)); err == nil {
		return true
	}
	return false
}

// GetRemoteSessions 返回远程会话（Hub 集成已移除，总是空）。
func GetRemoteSessions() []ExtendedSessionMetadata {
	return []ExtendedSessionMetadata{}
}

// ListSessions 列出本地与远程会话元数据。
func ListSessions(limit int) []ExtendedSessionMetadata {
	if limit == 0 {
		limit = 100
	}
	local := []ExtendedSessionMetadata{}
	for _, meta := range HistoryAdapterInstance.List(ListHistoryOptions{Limit: limit}) {
		local = append(local, ExtendedSessionMetadata{
			BaseSessionMetadata: meta,
			IsRemote:            false,
		})
	}
	remote := GetRemoteSessions()
	all := append(local, remote...)
	for i := 1; i < len(all); i++ {
		for j := i; j > 0; j-- {
			if updatedMs(all[j]) <= updatedMs(all[j-1]) {
				break
			}
			all[j], all[j-1] = all[j-1], all[j]
		}
	}
	if len(all) > limit {
		all = all[:limit]
	}
	return all
}

func updatedMs(meta ExtendedSessionMetadata) int64 {
	stamp := meta.UpdatedAt
	if stamp == "" {
		stamp = meta.DateCreated
	}
	if parsed, err := time.Parse(time.RFC3339Nano, stamp); err == nil {
		return parsed.UnixMilli()
	}
	return 0
}

// LoadSessionByID 按 id 加载会话（修复悬空工具调用之外的账本结算）。
func LoadSessionByID(sessionID string) *core.Session {
	if err := AssertSessionID(sessionID); err != nil {
		return nil
	}
	if live := GetLiveSession(sessionID); live != nil {
		return live
	}
	session, err := HistoryAdapterInstance.Load(sessionID)
	if err != nil {
		coreutil.Logger.Error("Error loading session by ID:", err)
		return nil
	}
	activeRunID := ""
	if scope := currentTeamRunScope(nil); scope != nil && scope.sessionID == sessionID {
		activeRunID = scope.runID
	}
	if len(session.TeamRuns) > 0 {
		session.TeamRuns = settleStaleTeamRuns(session.TeamRuns, activeRunID)
	}
	return &session
}

// SessionLeaseConflict 是最近一次打开失败的租约冲突。
type SessionLeaseConflict struct {
	SessionID string
	PID       float64
}

var (
	leaseConflictMu   sync.Mutex
	lastLeaseConflict *SessionLeaseConflict
)

// TakeSessionLeaseConflict 取走最近一次租约冲突（一次性）。
func TakeSessionLeaseConflict() *SessionLeaseConflict {
	leaseConflictMu.Lock()
	defer leaseConflictMu.Unlock()
	conflict := lastLeaseConflict
	lastLeaseConflict = nil
	return conflict
}

// SelectSession 加载指定会话并设为当前会话。
func SelectSession(sessionID string) *core.Session {
	session := LoadSessionByID(sessionID)
	if session == nil {
		return nil
	}
	session.History = RepairDanglingToolCalls(session.History)
	if err := acquireActiveLease(sessionID); err != nil {
		var leaseErr *SessionLeaseError
		if errorsAsLease(err, &leaseErr) {
			conflict := &SessionLeaseConflict{SessionID: sessionID}
			if leaseErr.Holder != nil {
				conflict.PID = leaseErr.Holder.PID
			}
			leaseConflictMu.Lock()
			lastLeaseConflict = conflict
			leaseConflictMu.Unlock()
			coreutil.Logger.Warn("Session is open in another TNT process", map[string]any{"sessionId": sessionID, "pid": conflict.PID})
		} else {
			coreutil.Logger.Error("Could not lease session:", err)
		}
		return nil
	}
	GetSessionManager().SetSession(*session)
	return session
}

func errorsAsLease(err error, target **SessionLeaseError) bool {
	if leaseErr, ok := err.(*SessionLeaseError); ok {
		*target = leaseErr
		return true
	}
	return false
}

// ResumeSession 恢复显式指定或最新的会话。
func ResumeSession(sessionID string) *core.Session {
	if sessionID != "" {
		return SelectSession(sessionID)
	}
	return LoadSession()
}

// LoadOrCreateSessionByID 按 id 加载或创建会话。
func LoadOrCreateSessionByID(sessionID string, history []core.ChatHistoryItem, options CreateSessionOptions) core.Session {
	if existing := LoadSessionByID(sessionID); existing != nil {
		_ = acquireActiveLease(sessionID)
		GetSessionManager().SetSession(*existing)
		return *existing
	}
	source := options.Source
	if source == "" {
		source = SourceServe
	}
	persistEmpty := true
	if !options.PersistEmpty {
		// 显式选项：调用方传入 false 时保持 false（零值无法区分，按 TS 默认 true 处理）。
		persistEmpty = true
	}
	lease := true
	return CreateSession(history, sessionID, CreateSessionOptions{Source: source, PersistEmpty: persistEmpty, Lease: lease})
}

// UpdateSessionHistory 更新当前会话历史。
func UpdateSessionHistory(history []core.ChatHistoryItem) {
	GetSessionManager().UpdateHistory(history)
}

// GetSessionHistoryGeneration 返回历史代数。
func GetSessionHistoryGeneration() int {
	return GetSessionManager().GetHistoryGeneration()
}

// ReplaceSessionHistoryIfGeneration 在代数匹配时替换历史。
func ReplaceSessionHistoryIfGeneration(expected int, history []core.ChatHistoryItem) bool {
	return GetSessionManager().ReplaceHistoryIfGeneration(expected, history)
}

// UpdateSessionTitle 更新当前会话标题。
func UpdateSessionTitle(title string) {
	GetSessionManager().UpdateTitle(title)
}

// GetSessionGoal 返回会话目标。
func GetSessionGoal() string {
	goal := GetSessionManager().GetCurrentSession().Goal
	return strings.TrimSpace(goal)
}

// GetSessionOutputStyle 返回会话选择的输出风格。
func GetSessionOutputStyle() string {
	return strings.TrimSpace(GetSessionManager().GetCurrentSession().OutputStyle)
}

// SetSessionOutputStyle 设置或清除输出风格。
func SetSessionOutputStyle(name string) {
	GetSessionManager().UpdateCurrent(func(session *core.Session) {
		session.OutputStyle = strings.TrimSpace(name)
	})
}

// GetSessionPromptProfile 返回会话提示词 profile。
func GetSessionPromptProfile() string {
	return strings.TrimSpace(GetSessionManager().GetCurrentSession().PromptProfile)
}

// SetSessionPromptProfile 设置或清除提示词 profile。
func SetSessionPromptProfile(name string) {
	GetSessionManager().UpdateCurrent(func(session *core.Session) {
		session.PromptProfile = strings.TrimSpace(name)
	})
}

// GetSessionFullMode 返回本会话是否开启全量工具与完整提示。
func GetSessionFullMode() bool {
	return GetSessionManager().GetCurrentSession().FullMode
}

// SetSessionFullMode 设置本会话的全量模式标志并持久化到会话记录。
func SetSessionFullMode(enabled bool) {
	GetSessionManager().UpdateCurrent(func(session *core.Session) {
		session.FullMode = enabled
	})
}

// GetSessionActiveTeam 返回本会话激活的团队名。
func GetSessionActiveTeam() string {
	return strings.TrimSpace(GetSessionManager().GetCurrentSession().ActiveTeam)
}

// SetSessionActiveTeam 设置或清除激活的团队。
func SetSessionActiveTeam(name string) {
	GetSessionManager().UpdateCurrent(func(session *core.Session) {
		session.ActiveTeam = strings.TrimSpace(name)
	})
}

// SetSessionChatModel 记录会话当前聊天模型并立即持久化。
func SetSessionChatModel(session *core.Session, title string) {
	session.ChatModelTitle = &title
	SessionStoreSingleton.Sync(*session)
}

// GetSessionTeamModelOverrides 返回团队成员模型覆盖的副本。
func GetSessionTeamModelOverrides() map[string]string {
	overrides := GetSessionManager().GetCurrentSession().TeamModelOverrides
	if len(overrides) == 0 {
		return nil
	}
	copied := map[string]string{}
	for key, value := range overrides {
		copied[key] = value
	}
	return copied
}

// GetSessionTeamModelOverride 返回单个成员的模型覆盖。
func GetSessionTeamModelOverride(memberName string) string {
	normalized := strings.TrimSpace(memberName)
	if normalized == "" {
		return ""
	}
	overrides := GetSessionManager().GetCurrentSession().TeamModelOverrides
	return strings.TrimSpace(overrides[normalized])
}

// SetSessionTeamModelOverride 记录成员后续派发使用的模型。
func SetSessionTeamModelOverride(memberName, modelName string) {
	member := strings.TrimSpace(memberName)
	model := strings.TrimSpace(modelName)
	GetSessionManager().UpdateCurrent(func(session *core.Session) {
		next := map[string]string{}
		for key, value := range session.TeamModelOverrides {
			next[key] = value
		}
		next[member] = model
		session.TeamModelOverrides = next
	})
}

// ClearSessionTeamModelOverride 移除一个成员或全部成员覆盖；保留空对象。
func ClearSessionTeamModelOverride(memberName string) {
	if GetSessionManager().GetCurrentSession().TeamModelOverrides == nil {
		return
	}
	GetSessionManager().UpdateCurrent(func(session *core.Session) {
		if session.TeamModelOverrides == nil {
			return
		}
		if strings.TrimSpace(memberName) == "" {
			session.TeamModelOverrides = map[string]string{}
		} else {
			next := map[string]string{}
			for key, value := range session.TeamModelOverrides {
				if key != strings.TrimSpace(memberName) {
					next[key] = value
				}
			}
			session.TeamModelOverrides = next
		}
	})
}

const (
	MaxTeamRuns              = 20
	MaxTeamRunMembers        = 16
	maxTeamTasks             = 200
	maxTeamBriefs            = 100
	maxConcurrentTeamMembers = 8
)

var (
	teamRunMu              sync.Mutex
	currentTeamRunIDs      = map[string]string{}
	teamRunSessions        = map[string]string{}
	teamRunChangeListeners = map[int]TeamRunChangeListener{}
	teamRunListenersSeq    int
)

// TeamRunChangeListener 观察账本每次变更。
type TeamRunChangeListener func(sessionID string, runs []core.TeamRunRecord)

type teamRunScopeValue struct {
	runID     string
	sessionID string
}

type teamRunScopeKey struct{}

// goroutine 作用域栈模拟 TS 的 AsyncLocalStorage：Go 没有环境上下文，
// 而调用方（以及 get 系列函数）多数不传 ctx，只能按 goroutine 记住当前运行作用域。
var (
	teamRunScopeMu  sync.Mutex
	goroutineScopes = map[int64][]*teamRunScopeValue{}
)

func currentGoroutineID() int64 {
	var buf [64]byte
	n := runtime.Stack(buf[:], false)
	fields := strings.Fields(string(buf[:n]))
	if len(fields) >= 2 {
		if id, err := strconv.ParseInt(fields[1], 10, 64); err == nil {
			return id
		}
	}
	return 0
}

// RunInTeamRunScope 在团队运行作用域下运行任务。
func RunInTeamRunScope[T any](ctx context.Context, runID string, task func(context.Context) T) T {
	sessionID := GetSessionManager().GetCurrentSession().SessionID
	if ctx == nil {
		ctx = context.Background()
	}
	scope := &teamRunScopeValue{runID: runID, sessionID: sessionID}
	gid := currentGoroutineID()
	teamRunScopeMu.Lock()
	goroutineScopes[gid] = append(goroutineScopes[gid], scope)
	teamRunScopeMu.Unlock()
	defer func() {
		teamRunScopeMu.Lock()
		stack := goroutineScopes[gid]
		if len(stack) > 0 {
			stack = stack[:len(stack)-1]
		}
		if len(stack) == 0 {
			delete(goroutineScopes, gid)
		} else {
			goroutineScopes[gid] = stack
		}
		teamRunScopeMu.Unlock()
	}()
	return task(context.WithValue(ctx, teamRunScopeKey{}, scope))
}

func currentTeamRunScope(ctx context.Context) *teamRunScopeValue {
	if ctx != nil {
		if value, ok := ctx.Value(teamRunScopeKey{}).(*teamRunScopeValue); ok {
			return value
		}
	}
	gid := currentGoroutineID()
	teamRunScopeMu.Lock()
	defer teamRunScopeMu.Unlock()
	stack := goroutineScopes[gid]
	if len(stack) == 0 {
		return nil
	}
	return stack[len(stack)-1]
}

// SubscribeTeamRunChanges 订阅账本变更；返回取消函数。
func SubscribeTeamRunChanges(listener TeamRunChangeListener) func() {
	teamRunMu.Lock()
	teamRunListenersSeq++
	id := teamRunListenersSeq
	teamRunChangeListeners[id] = listener
	teamRunMu.Unlock()
	return func() {
		teamRunMu.Lock()
		delete(teamRunChangeListeners, id)
		teamRunMu.Unlock()
	}
}

func cloneTeamRuns(runs []core.TeamRunRecord) []core.TeamRunRecord {
	payload, err := json.Marshal(runs)
	if err != nil {
		return append([]core.TeamRunRecord{}, runs...)
	}
	var cloned []core.TeamRunRecord
	if json.Unmarshal(payload, &cloned) != nil {
		return append([]core.TeamRunRecord{}, runs...)
	}
	return cloned
}

func notifyTeamRunsChanged(sessionID string, teamRuns []core.TeamRunRecord) {
	teamRunMu.Lock()
	listeners := make([]TeamRunChangeListener, 0, len(teamRunChangeListeners))
	for _, listener := range teamRunChangeListeners {
		listeners = append(listeners, listener)
	}
	teamRunMu.Unlock()
	if len(listeners) == 0 {
		return
	}
	runs := cloneTeamRuns(teamRuns)
	for _, listener := range listeners {
		func() {
			defer func() {
				if recover() != nil {
					coreutil.Logger.Error("Team-run listener failed:", nil)
				}
			}()
			listener(sessionID, runs)
		}()
	}
}

func mutateTeamRuns(mutate func(runs []core.TeamRunRecord) []core.TeamRunRecord, targetSessionID string) {
	scopedSessionID := targetSessionID
	if scopedSessionID == "" {
		if scope := currentTeamRunScope(nil); scope != nil {
			scopedSessionID = scope.sessionID
		}
	}
	session := GetSessionManager().GetCurrentSession()
	if scopedSessionID != "" {
		loaded := LoadSessionByID(scopedSessionID)
		if loaded == nil {
			return
		}
		session = *loaded
	}
	next := mutate(session.TeamRuns)
	if len(next) > MaxTeamRuns {
		next = next[len(next)-MaxTeamRuns:]
	}
	session.TeamRuns = next
	if scopedSessionID != "" {
		manager := GetSessionManager()
		manager.mu.Lock()
		if current := manager.currentSession; current != nil && current.SessionID == session.SessionID {
			current.TeamRuns = next
		}
		manager.mu.Unlock()
		_ = SessionStoreSingleton.Sync(GetSessionPersistenceSnapshot(session))
	} else {
		GetSessionManager().mu.Lock()
		if current := GetSessionManager().currentSession; current != nil {
			current.TeamRuns = next
		}
		GetSessionManager().mu.Unlock()
		SaveSession()
	}
	notifyTeamRunsChanged(session.SessionID, next)
}

// GetTeamRunSessionID 返回某次运行所属会话 id。
func GetTeamRunSessionID(runID string) string {
	teamRunMu.Lock()
	owner := teamRunSessions[runID]
	teamRunMu.Unlock()
	if owner != "" {
		return owner
	}
	if scope := currentTeamRunScope(nil); scope != nil {
		return scope.sessionID
	}
	return ""
}

// GetTeamBriefs 返回某次运行的简报。
func GetTeamBriefs(runID string) []core.TeamBrief {
	var session core.Session
	if scope := currentTeamRunScope(nil); scope != nil {
		if loaded := LoadSessionByID(scope.sessionID); loaded != nil {
			session = *loaded
		}
	}
	if session.SessionID == "" {
		session = GetSessionManager().GetCurrentSession()
	}
	for _, run := range session.TeamRuns {
		if run.RunID == runID {
			return append([]core.TeamBrief{}, run.Briefs...)
		}
	}
	return []core.TeamBrief{}
}

// AppendTeamBrief 追加一条简报。
func AppendTeamBrief(runID string, input core.TeamBrief) *core.TeamBrief {
	content := strings.TrimSpace(input.Content)
	if len(content) > 2000 {
		content = content[:2000]
	}
	if content == "" {
		return nil
	}
	brief := core.TeamBrief{
		BriefID:   "brief-" + shortUUID(8),
		From:      strings.TrimSpace(input.From),
		To:        strings.TrimSpace(input.To),
		Type:      input.Type,
		Content:   content,
		CreatedAt: nowISO(),
	}
	appended := false
	teamRunMu.Lock()
	target := teamRunSessions[runID]
	teamRunMu.Unlock()
	mutateTeamRuns(func(runs []core.TeamRunRecord) []core.TeamRunRecord {
		result := make([]core.TeamRunRecord, 0, len(runs))
		for _, run := range runs {
			if run.RunID != runID || run.Status != "running" {
				result = append(result, run)
				continue
			}
			appended = true
			updated := run
			briefs := append(append([]core.TeamBrief{}, run.Briefs...), brief)
			if len(briefs) > maxTeamBriefs {
				briefs = briefs[len(briefs)-maxTeamBriefs:]
			}
			updated.Briefs = briefs
			result = append(result, updated)
		}
		return result
	}, target)
	if !appended {
		return nil
	}
	return &brief
}

func taskIsBlocked(task core.TeamTask, tasks []core.TeamTask) bool {
	if task.Status == "completed" {
		return false
	}
	for _, dependencyID := range task.DependsOn {
		blocked := true
		for _, candidate := range tasks {
			if candidate.TaskID == dependencyID && candidate.Status == "completed" {
				blocked = false
				break
			}
		}
		if blocked {
			return true
		}
	}
	return false
}

func taskView(task core.TeamTask, tasks []core.TeamTask) core.TeamTaskView {
	copied := task
	copied.DependsOn = append([]string{}, task.DependsOn...)
	return core.TeamTaskView{TeamTask: copied, Blocked: taskIsBlocked(task, tasks)}
}

func currentRun(sessionID string) *core.TeamRunRecord {
	runID := GetCurrentTeamRunID(sessionID)
	if runID == "" {
		return nil
	}
	target := sessionID
	if target == "" {
		target = GetSessionManager().GetSessionID()
	}
	session := LoadSessionByID(target)
	if session == nil {
		current := GetSessionManager().GetCurrentSession()
		session = &current
	}
	for index := range session.TeamRuns {
		if session.TeamRuns[index].RunID == runID {
			run := session.TeamRuns[index]
			return &run
		}
	}
	return nil
}

// ListTeamTasks 返回一次团队运行的任务视图。
func ListTeamTasks(runID, sessionID string) []core.TeamTaskView {
	run := currentRun(sessionID)
	if run == nil || run.RunID != runID || run.Status != "running" {
		return []core.TeamTaskView{}
	}
	tasks := run.Tasks
	result := make([]core.TeamTaskView, 0, len(tasks))
	for _, task := range tasks {
		result = append(result, taskView(task, tasks))
	}
	return result
}

// GetTeamTask 返回单个任务视图。
func GetTeamTask(runID, taskID string) *core.TeamTaskView {
	for _, task := range ListTeamTasks(runID, "") {
		if task.TaskID == taskID {
			copied := task
			return &copied
		}
	}
	return nil
}

// CreateTeamTaskInput 是创建任务参数。
type CreateTeamTaskInput struct {
	TaskID      string
	Subject     string
	Description string
	DependsOn   []string
}

// CreateTeamTask 为运行中的团队创建任务。
func CreateTeamTask(runID string, input CreateTeamTaskInput) *core.TeamTaskView {
	subject := strings.TrimSpace(input.Subject)
	if len(subject) > 500 {
		subject = subject[:500]
	}
	if subject == "" {
		return nil
	}
	dependsOn := []string{}
	seen := map[string]bool{}
	for _, id := range input.DependsOn {
		if !seen[id] {
			seen[id] = true
			dependsOn = append(dependsOn, id)
		}
		if len(dependsOn) >= 50 {
			break
		}
	}
	var created *core.TeamTaskView
	teamRunMu.Lock()
	target := teamRunSessions[runID]
	teamRunMu.Unlock()
	mutateTeamRuns(func(runs []core.TeamRunRecord) []core.TeamRunRecord {
		result := make([]core.TeamRunRecord, 0, len(runs))
		for _, run := range runs {
			if run.RunID != runID || run.Status != "running" || len(run.Tasks) >= maxTeamTasks {
				result = append(result, run)
				continue
			}
			taskIDs := map[string]bool{}
			for _, task := range run.Tasks {
				taskIDs[task.TaskID] = true
			}
			invalid := input.TaskID != "" && taskIDs[input.TaskID]
			if !invalid {
				for _, dependencyID := range dependsOn {
					if !taskIDs[dependencyID] {
						invalid = true
						break
					}
				}
			}
			if invalid {
				result = append(result, run)
				continue
			}
			now := nowISO()
			taskID := input.TaskID
			if taskID == "" {
				taskID = "task-" + shortUUID(8)
			}
			task := core.TeamTask{
				TaskID:    taskID,
				Subject:   subject,
				Status:    "pending",
				DependsOn: dependsOn,
				CreatedAt: now,
				UpdatedAt: now,
			}
			if description := strings.TrimSpace(input.Description); description != "" {
				if len(description) > 4000 {
					description = description[:4000]
				}
				task.Description = description
			}
			nextTasks := append(append([]core.TeamTask{}, run.Tasks...), task)
			view := taskView(task, nextTasks)
			created = &view
			updated := run
			updated.Tasks = nextTasks
			result = append(result, updated)
		}
		return result
	}, target)
	return created
}

// ClaimTeamTask 认领一个任务。
func ClaimTeamTask(runID, taskID, memberName string) *core.TeamTaskView {
	member := strings.TrimSpace(memberName)
	if member == "" {
		return nil
	}
	var claimed *core.TeamTaskView
	teamRunMu.Lock()
	target := teamRunSessions[runID]
	teamRunMu.Unlock()
	mutateTeamRuns(func(runs []core.TeamRunRecord) []core.TeamRunRecord {
		result := make([]core.TeamRunRecord, 0, len(runs))
		for _, run := range runs {
			if run.RunID != runID || run.Status != "running" {
				result = append(result, run)
				continue
			}
			isMember := false
			for _, candidate := range run.Members {
				if candidate.Name == member {
					isMember = true
					break
				}
			}
			if !isMember {
				result = append(result, run)
				continue
			}
			tasks := run.Tasks
			index := -1
			for i, candidate := range tasks {
				if candidate.TaskID == taskID {
					index = i
					break
				}
			}
			if index < 0 {
				result = append(result, run)
				continue
			}
			task := tasks[index]
			if task.Status == "completed" || (task.Status == "in_progress" && task.Owner != member) || taskIsBlocked(task, tasks) {
				result = append(result, run)
				continue
			}
			updated := task
			updated.Status = "in_progress"
			updated.Owner = member
			updated.UpdatedAt = nowISO()
			view := taskView(updated, tasks)
			claimed = &view
			nextTasks := append([]core.TeamTask{}, tasks...)
			nextTasks[index] = updated
			runCopy := run
			runCopy.Tasks = nextTasks
			result = append(result, runCopy)
		}
		return result
	}, target)
	return claimed
}

// CompleteTeamTask 完成任务。
func CompleteTeamTask(runID, taskID, memberName string) *core.TeamTaskView {
	member := strings.TrimSpace(memberName)
	var completed *core.TeamTaskView
	teamRunMu.Lock()
	target := teamRunSessions[runID]
	teamRunMu.Unlock()
	mutateTeamRuns(func(runs []core.TeamRunRecord) []core.TeamRunRecord {
		result := make([]core.TeamRunRecord, 0, len(runs))
		for _, run := range runs {
			if run.RunID != runID || run.Status != "running" {
				result = append(result, run)
				continue
			}
			tasks := run.Tasks
			index := -1
			for i, candidate := range tasks {
				if candidate.TaskID == taskID {
					index = i
					break
				}
			}
			if index < 0 {
				result = append(result, run)
				continue
			}
			task := tasks[index]
			if task.Status == "completed" || (member != "" && task.Owner != member) || taskIsBlocked(task, tasks) {
				result = append(result, run)
				continue
			}
			now := nowISO()
			updated := task
			updated.Status = "completed"
			if member != "" {
				updated.Owner = member
			}
			updated.CompletedAt = now
			updated.UpdatedAt = now
			view := taskView(updated, tasks)
			completed = &view
			nextTasks := append([]core.TeamTask{}, tasks...)
			nextTasks[index] = updated
			runCopy := run
			runCopy.Tasks = nextTasks
			result = append(result, runCopy)
		}
		return result
	}, target)
	return completed
}

func teamRunConcurrency(mode core.TeamRunMode, memberCount int) *int {
	if memberCount <= 0 {
		return nil
	}
	if mode == "serial" {
		value := 1
		return &value
	}
	if mode == "parallel" {
		value := memberCount
		if value > maxConcurrentTeamMembers {
			value = maxConcurrentTeamMembers
		}
		return &value
	}
	return nil
}

// BeginTeamRunOptions 是开启团队运行参数。
type BeginTeamRunOptions struct {
	Team          string
	Goal          string
	Mode          core.TeamRunMode
	Members       []string
	WorkflowGraph *ToolCallCreateWorkflowCausalityGraph
}

// BeginTeamRun 开启一次团队运行并设为当前运行。
func BeginTeamRun(options BeginTeamRunOptions) core.TeamRunRecord {
	members := []core.TeamRunMemberRecord{}
	for _, raw := range options.Members {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		members = append(members, core.TeamRunMemberRecord{Name: name, Status: "pending"})
		if len(members) >= MaxTeamRunMembers {
			break
		}
	}
	run := core.TeamRunRecord{
		RunID:     "team-" + shortUUID(8),
		Team:      strings.TrimSpace(options.Team),
		Goal:      strings.TrimSpace(options.Goal),
		Mode:      options.Mode,
		StartedAt: nowISO(),
		Status:    "running",
		Members:   members,
	}
	if concurrency := teamRunConcurrency(options.Mode, len(members)); concurrency != nil {
		run.Concurrency = *concurrency
	}
	if options.WorkflowGraph != nil {
		RememberTeamWorkflowGraph(run.RunID, *options.WorkflowGraph)
	}
	sessionID := GetSessionManager().GetCurrentSession().SessionID
	if scope := currentTeamRunScope(nil); scope != nil {
		sessionID = scope.sessionID
	}
	mutateTeamRuns(func(runs []core.TeamRunRecord) []core.TeamRunRecord {
		return append(runs, run)
	}, sessionID)
	teamRunMu.Lock()
	teamRunSessions[run.RunID] = sessionID
	currentTeamRunIDs[sessionID] = run.RunID
	teamRunMu.Unlock()
	return run
}

// GetSessionTeamRuns 返回当前会话运行账本副本。
func GetSessionTeamRuns() []core.TeamRunRecord {
	runs := GetSessionManager().GetCurrentSession().TeamRuns
	return cloneTeamRuns(runs)
}

// GetCurrentTeamRunID 返回当前运行 id。sessionID 为空时优先取当前运行作用域。
func GetCurrentTeamRunID(sessionID string) string {
	scope := currentTeamRunScope(nil)
	if scope != nil && sessionID == "" {
		return scope.runID
	}
	target := sessionID
	if target == "" {
		if scope != nil {
			target = scope.sessionID
		} else {
			target = GetSessionManager().GetSessionID()
		}
	}
	teamRunMu.Lock()
	defer teamRunMu.Unlock()
	return currentTeamRunIDs[target]
}

// GetCurrentTeamRunMember 返回当前运行中匹配 memberName 的成员信息。
func GetCurrentTeamRunMember(memberName string) *struct{ RunID string } {
	run := currentRun("")
	if run == nil {
		return nil
	}
	name := strings.TrimSpace(memberName)
	for _, member := range run.Members {
		if member.Name == name {
			return &struct{ RunID string }{RunID: run.RunID}
		}
	}
	return nil
}

// StartTeamMemberRun 记录成员开始运行。
func StartTeamMemberRun(runID, memberName, model string) {
	teamRunMu.Lock()
	target := teamRunSessions[runID]
	teamRunMu.Unlock()
	mutateTeamRuns(func(runs []core.TeamRunRecord) []core.TeamRunRecord {
		result := make([]core.TeamRunRecord, 0, len(runs))
		for _, run := range runs {
			if run.RunID != runID || run.Status != "running" {
				result = append(result, run)
				continue
			}
			members := make([]core.TeamRunMemberRecord, 0, len(run.Members))
			for _, member := range run.Members {
				if member.Name != memberName {
					members = append(members, member)
					continue
				}
				updated := core.TeamRunMemberRecord{Name: member.Name, Status: "running", StartedAt: nowISO()}
				if model != "" {
					updated.Model = model
				}
				members = append(members, updated)
			}
			runCopy := run
			runCopy.Members = members
			result = append(result, runCopy)
		}
		return result
	}, target)
}

// FinishTeamMemberRunOutcome 是成员结束结果。
type FinishTeamMemberRunOutcome struct {
	Report            *string
	SubagentSessionID string
	Error             string
	Success           bool
	Cancelled         bool
}

// FinishTeamMemberRun 记录成员结束。
func FinishTeamMemberRun(runID, memberName string, outcome FinishTeamMemberRunOutcome) {
	teamRunMu.Lock()
	target := teamRunSessions[runID]
	teamRunMu.Unlock()
	mutateTeamRuns(func(runs []core.TeamRunRecord) []core.TeamRunRecord {
		result := make([]core.TeamRunRecord, 0, len(runs))
		for _, run := range runs {
			if run.RunID != runID || run.Status != "running" {
				result = append(result, run)
				continue
			}
			members := make([]core.TeamRunMemberRecord, 0, len(run.Members))
			for _, member := range run.Members {
				if member.Name != memberName {
					members = append(members, member)
					continue
				}
				finished := member
				if outcome.Cancelled {
					finished.Status = "cancelled"
				} else if outcome.Success {
					finished.Status = "completed"
				} else {
					finished.Status = "failed"
				}
				finished.FinishedAt = nowISO()
				if outcome.SubagentSessionID != "" {
					finished.SubagentSessionID = outcome.SubagentSessionID
				}
				if outcome.Success && outcome.Report != nil {
					finished.Report = *outcome.Report
				} else {
					finished.Report = ""
				}
				if !outcome.Success && outcome.Error != "" {
					finished.Error = outcome.Error
				} else {
					finished.Error = ""
				}
				members = append(members, finished)
			}
			runCopy := run
			runCopy.Members = members
			result = append(result, runCopy)
		}
		return result
	}, target)
}

// FinishTeamRun 结算一次运行。
func FinishTeamRun(runID string, status core.TeamRunStatus) {
	teamRunMu.Lock()
	target := teamRunSessions[runID]
	teamRunMu.Unlock()
	mutateTeamRuns(func(runs []core.TeamRunRecord) []core.TeamRunRecord {
		result := make([]core.TeamRunRecord, 0, len(runs))
		for _, run := range runs {
			if run.RunID == runID {
				run.Status = status
			}
			result = append(result, run)
		}
		return result
	}, target)
	teamRunMu.Lock()
	delete(teamRunSessions, runID)
	for sessionID, currentRunID := range currentTeamRunIDs {
		if currentRunID == runID {
			delete(currentTeamRunIDs, sessionID)
		}
	}
	teamRunMu.Unlock()
}

// ClearSessionTeamRuns 忘掉当前会话的账本与运行中 run id。
func ClearSessionTeamRuns() {
	sessionID := GetSessionManager().GetCurrentSession().SessionID
	ForgetSessionTeamState(sessionID)
	mutateTeamRuns(func([]core.TeamRunRecord) []core.TeamRunRecord { return []core.TeamRunRecord{} }, sessionID)
}

// ForgetSessionTeamState 丢弃一个会话的团队状态（run 指针、归属、图缓存）。
func ForgetSessionTeamState(sessionID string) {
	advisor.ClearDeliveredNotes(sessionID)
	teamRunMu.Lock()
	delete(currentTeamRunIDs, sessionID)
	for runID, ownerSessionID := range teamRunSessions {
		if ownerSessionID != sessionID {
			continue
		}
		delete(teamRunSessions, runID)
		ForgetTeamWorkflowGraph(runID)
	}
	teamRunMu.Unlock()
}

func settleStaleTeamRuns(runs []core.TeamRunRecord, activeRunID string) []core.TeamRunRecord {
	settled := false
	finishedAt := nowISO()
	normalized := make([]core.TeamRunRecord, 0, len(runs))
	for _, run := range runs {
		if run.Status != "running" || (activeRunID != "" && run.RunID == activeRunID) {
			normalized = append(normalized, run)
			continue
		}
		settled = true
		members := make([]core.TeamRunMemberRecord, 0, len(run.Members))
		for _, member := range run.Members {
			if member.Status == "completed" || member.Status == "failed" || member.Status == "cancelled" {
				members = append(members, member)
				continue
			}
			interrupted := member
			interrupted.Status = "failed"
			interrupted.FinishedAt = finishedAt
			interrupted.Error = "Subagent execution was interrupted by a process restart."
			interrupted.Report = ""
			members = append(members, interrupted)
		}
		runCopy := run
		runCopy.Status = "failed"
		runCopy.Members = members
		normalized = append(normalized, runCopy)
	}
	if !settled {
		return runs
	}
	return normalized
}

// SetSessionGoal 设置或清除会话目标（目标改变时重置目标生命周期）。
func SetSessionGoal(goal string) {
	normalized := strings.TrimSpace(goal)
	GetSessionManager().UpdateCurrent(func(session *core.Session) {
		previous := strings.TrimSpace(session.Goal)
		session.Goal = normalized
		if normalized != previous {
			session.GoalState = nil
		}
	})
}

// GetLiveSession 返回本进程正在运行的活动会话（指向管理器持有的活对象）。
func GetLiveSession(sessionID string) *core.Session {
	manager := GetSessionManager()
	manager.mu.Lock()
	defer manager.mu.Unlock()
	if manager.currentSession == nil || manager.currentSession.SessionID != sessionID {
		return nil
	}
	return manager.currentSession
}

// PersistSessionGoalState 持久化目标生命周期（nil 表示清除）。
func PersistSessionGoalState(sessionID string, goalState *core.SessionGoalState) {
	session := GetLiveSession(sessionID)
	if session == nil {
		session = LoadSessionByID(sessionID)
	}
	if session == nil {
		return
	}
	session.GoalState = goalState
	if err := SessionStoreSingleton.Sync(*session); err != nil {
		coreutil.Logger.Error("Error persisting goal state:", err)
	}
}

// SaveSubagentSessionOptions 是保存子会话参数。
type SaveSubagentSessionOptions struct {
	ParentSessionID string
	SubagentType    string
	History         []core.ChatHistoryItem
	DelegationDepth *int
}

// SaveSubagentSession 把委派运行保存为独立会话。
func SaveSubagentSession(options SaveSubagentSessionOptions) core.Session {
	depth := 1
	if current := GetSessionManager().GetCurrentSession(); current.DelegationDepth >= 0 {
		depth = current.DelegationDepth + 1
	}
	if options.DelegationDepth != nil {
		depth = *options.DelegationDepth
	}
	cwd, _ := os.Getwd()
	child := core.Session{
		SessionID:               options.ParentSessionID + ":" + shortUUID(8),
		Title:                   options.SubagentType + " session",
		WorkspaceDirectory:      cwd,
		History:                 options.History,
		ParentSessionID:         options.ParentSessionID,
		SubagentType:            options.SubagentType,
		DelegationDepth:         depth,
		PendingSubagentMessages: []string{},
		Usage:                   cloneSessionUsage(emptySessionUsage()),
	}
	if err := HistoryAdapterInstance.Save(GetSessionPersistenceSnapshot(child)); err != nil {
		coreutil.Logger.Error("Error saving subagent session:", err)
	}
	return child
}

func estimateChildCost(modelName string, promptTokens, completionTokens, cachedTokens, cacheWriteTokens int) float64 {
	usage := core.Usage{
		PromptTokens:        promptTokens,
		CompletionTokens:    completionTokens,
		PromptTokensDetails: &core.PromptTokensDetail{CachedTokens: cachedTokens, CacheWriteTokens: cacheWriteTokens},
	}
	if priced := coreutil.CalculateRequestCost(stream.DetectProvider(modelName), modelName, usage); priced != nil {
		return priced.Cost
	}
	return stream.CalculateFallbackCost(promptTokens, completionTokens)
}

func usageFromChildHistory(history []core.ChatHistoryItem, sessionID, modelName string) core.SessionUsage {
	promptTokens := 0
	completionTokens := 0
	cachedTokens := 0
	cacheWriteTokens := 0
	for _, item := range history {
		message := item.Message
		if message.Role != "assistant" || message.Usage == nil {
			continue
		}
		promptTokens += message.Usage.PromptTokens
		completionTokens += message.Usage.CompletionTokens
		if message.Usage.PromptTokensDetails != nil {
			cachedTokens += message.Usage.PromptTokensDetails.CachedTokens
			cacheWriteTokens += message.Usage.PromptTokensDetails.CacheWriteTokens
		}
	}
	recordedCost := 0.0
	recordedPrompt := 0
	recordedCompletion := 0
	if sessionID != "" {
		usage := GetSessionManager().GetUsage()
		for _, row := range usage.AgentRows {
			if row.SessionID == sessionID {
				recordedCost += row.Cost
				recordedPrompt += row.PromptTokens
				recordedCompletion += row.CompletionTokens
			}
		}
	}
	hasRecorded := recordedPrompt+recordedCompletion > 0
	totalCost := 0.0
	if hasRecorded {
		totalCost = recordedCost
	}
	if modelName != "" {
		unrecordedPrompt := promptTokens
		if hasRecorded {
			unrecordedPrompt -= recordedPrompt
		}
		if unrecordedPrompt < 0 {
			unrecordedPrompt = 0
		}
		unrecordedCompletion := completionTokens
		if hasRecorded {
			unrecordedCompletion -= recordedCompletion
		}
		if unrecordedCompletion < 0 {
			unrecordedCompletion = 0
		}
		if unrecordedPrompt > 0 || unrecordedCompletion > 0 {
			cached := cachedTokens
			cacheWrite := cacheWriteTokens
			if hasRecorded {
				cached = 0
				cacheWrite = 0
			}
			totalCost += estimateChildCost(modelName, unrecordedPrompt, unrecordedCompletion, cached, cacheWrite)
		}
	}
	promptResult := promptTokens
	if recordedPrompt > promptResult {
		promptResult = recordedPrompt
	}
	completionResult := completionTokens
	if recordedCompletion > completionResult {
		completionResult = recordedCompletion
	}
	return core.SessionUsage{
		Usage: core.Usage{
			PromptTokens:        promptResult,
			CompletionTokens:    completionResult,
			PromptTokensDetails: &core.PromptTokensDetail{CachedTokens: cachedTokens, CacheWriteTokens: cacheWriteTokens},
		},
		TotalCost: totalCost,
	}
}

// UpdateSubagentSessionOptions 是更新子会话参数。
type UpdateSubagentSessionOptions struct {
	SessionID          string
	History            []core.ChatHistoryItem
	Notice             string
	Usage              *core.SessionUsage
	ModelName          string
	PendingMessages    []string
	HasPendingMessages bool
}

// UpdateSubagentSession 更新派发开始时创建的子会话。
func UpdateSubagentSession(options UpdateSubagentSessionOptions) *core.Session {
	child := LoadSessionByID(options.SessionID)
	if child == nil {
		return nil
	}
	history := append([]core.ChatHistoryItem{}, options.History...)
	if options.Notice != "" {
		alreadyNoted := false
		for _, item := range history {
			if item.Message.Role == "user" && MessageContentText(item.Message.Content) == options.Notice {
				alreadyNoted = true
				break
			}
		}
		if !alreadyNoted {
			history = append(history, core.ChatHistoryItem{
				Message:      core.ChatMessage{Role: "user", Content: options.Notice},
				ContextItems: []core.ContextItemWithID{},
			})
		}
	}
	child.History = history
	if options.Usage != nil {
		child.Usage = options.Usage
	} else {
		usage := usageFromChildHistory(history, options.SessionID, options.ModelName)
		child.Usage = &usage
	}
	if options.HasPendingMessages {
		child.PendingSubagentMessages = append([]string{}, options.PendingMessages...)
	}
	if err := SessionStoreSingleton.withWriteLease(options.SessionID, func() error {
		SessionStoreSingleton.Sync(GetSessionPersistenceSnapshot(*child))
		return nil
	}); err != nil {
		coreutil.Logger.Error("Error updating subagent session:", err)
		return nil
	}
	return child
}

// ListSubagentSessions 列出某父会话派生的子会话（最新在前）。
func ListSubagentSessions(parentSessionID string) []ExtendedSessionMetadata {
	metas := SessionStoreSingleton.List(SessionStoreListOptions{ParentSessionID: &parentSessionID, IncludeSubagents: true})
	result := make([]ExtendedSessionMetadata, 0, len(metas))
	for _, meta := range metas {
		result = append(result, ExtendedSessionMetadata{BaseSessionMetadata: meta.BaseSessionMetadata, IsRemote: false})
	}
	return result
}

// PruneSubagentSessions 裁剪已完成子会话（活跃子会话不裁剪）。
func PruneSubagentSessions(options SubagentRetentionOptions) SubagentRetentionResult {
	active := map[string]bool{}
	for _, id := range options.ActiveSessionIDs {
		active[id] = true
	}
	merged := options
	merged.ActiveSessionIDs = []string{}
	for id := range active {
		merged.ActiveSessionIDs = append(merged.ActiveSessionIDs, id)
	}
	result, err := SessionStoreSingleton.PruneSubagentSessions(merged)
	if err != nil {
		return SubagentRetentionResult{PrunedSessionIDs: []string{}}
	}
	return result
}

// GetCurrentSession 返回当前会话。
func GetCurrentSession() core.Session {
	return GetSessionManager().GetCurrentSession()
}

// SessionTitleByID 返回会话的已存标题；未知会话或默认标题返回空串。
func SessionTitleByID(sessionID string) string {
	if sessionID == "" {
		return ""
	}
	manager := GetSessionManager()
	manager.mu.Lock()
	var liveTitle string
	if manager.currentSession != nil && manager.currentSession.SessionID == sessionID {
		liveTitle = manager.currentSession.Title
	}
	manager.mu.Unlock()
	if liveTitle != "" && liveTitle != config.DefaultSessionTitle {
		return liveTitle
	}
	if meta := SessionStoreSingleton.readMeta(sessionID); meta != nil && meta.Title != "" && meta.Title != config.DefaultSessionTitle {
		return meta.Title
	}
	return ""
}

// SessionIDPrefix 返回会话 id 的前 8 位。
func SessionIDPrefix(sessionID string) string {
	runes := []rune(sessionID)
	if len(runes) > 8 {
		return string(runes[:8])
	}
	return sessionID
}

// SessionLabel 组合 "标题 (id 前 8 位)"；无有效标题时只返回 id 前 8 位。
func SessionLabel(title, sessionID string) string {
	prefix := SessionIDPrefix(sessionID)
	if title != "" && title != config.DefaultSessionTitle {
		if prefix == "" {
			return title
		}
		return title + " (" + prefix + ")"
	}
	return prefix
}

// StartNewSession 开启新会话（先丢弃旧会话的团队状态与租约）。
func StartNewSession(history []core.ChatHistoryItem) core.Session {
	if history == nil {
		history = []core.ChatHistoryItem{}
	}
	manager := GetSessionManager()
	if manager.HasSession() {
		ForgetSessionTeamState(manager.GetSessionID())
	}
	releaseActiveLease()
	manager.Clear()
	cwd, _ := os.Getwd()
	newSession := core.Session{
		SessionID:          uuid.NewString(),
		Title:              config.DefaultSessionTitle,
		WorkspaceDirectory: cwd,
		History:            history,
		Usage:              cloneSessionUsage(emptySessionUsage()),
	}
	_ = SessionStoreSingleton.EnsureSession(newSession, EnsureSessionOptions{})
	manager.SetSession(newSession)
	return newSession
}

// CompactionReductionBucket 把压缩缩减比例归入桶。
func CompactionReductionBucket(reductionRatio float64) core.CompactionReductionBucket {
	if reductionRatio < loop.DefaultTurnBudgetLimits.CompactionMinReductionRatio {
		return core.CompactionReductionThresholdFloor
	}
	if reductionRatio < 0.5 {
		return core.CompactionReductionLt50
	}
	if reductionRatio < 0.8 {
		return core.CompactionReduction50To79
	}
	if reductionRatio < 1 {
		return core.CompactionReduction80To99
	}
	return core.CompactionReductionGte100
}

// TrackSessionUsage 为当前会话记一次用量。
func TrackSessionUsage(cost float64, usage core.Usage, kind string, unpriced bool, meta *SessionUsageMeta) {
	GetSessionManager().TrackUsage(cost, usage, kind, unpriced, meta)
}

// TrackCompactionReduction 记录一次压缩的缩减比例。
func TrackCompactionReduction(reductionRatio float64) {
	GetSessionManager().TrackCompactionReduction(reductionRatio)
}

// NoteUnreportedRequest 记录一次拿不到用量的请求。
func NoteUnreportedRequest() {
	GetSessionManager().NoteUnreportedUsage()
}

// GetTotalSessionCost 返回当前会话累计成本。
func GetTotalSessionCost() float64 {
	return GetSessionManager().GetTotalCost()
}

// GetSessionUsage 返回当前会话用量统计。
func GetSessionUsage() core.SessionUsage {
	return GetSessionManager().GetUsage()
}
