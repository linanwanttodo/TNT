// 权限引擎：每个会话/运行一个实例，持有模式、覆盖层、会话批准、拒绝追踪与提示管理器。
//
// 来源：core/permissions/engine.ts
package permissions

import (
	"context"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"reflect"
	"strings"
	"sync"
	"time"
)

var autoModePathTools = map[string]struct{}{"Read": {}, "List": {}, "Glob": {}}

// PermissionFlagOverrides 是命令行标志层的规则覆盖。
type PermissionFlagOverrides struct {
	Allow   []string
	Ask     []string
	Exclude []string
}

// AutoClassifierFunc 是 auto 模式分类器回调。
type AutoClassifierFunc func(input AutoClassifierPromptInput, signal context.Context) AutoClassifierVerdict

// AuthorizeOptions 是 authorize 的选项。
type AuthorizeOptions struct {
	Context     context.Context
	TimeoutMs   *int
	History     []AutoClassifierHistoryItem
	ActionIndex *int
}

// PermissionEngineOptions 是引擎构造选项。
type PermissionEngineOptions struct {
	RuleRepository         RuleRepository
	Logger                 SettingsRuleLogger
	Boundary               *WorkspaceBoundary
	CheckContext           *PermissionCheckContext
	Prompter               func(toolCall ToolCallRequest, options AuthorizeOptions) PermissionRequestResult
	Classifier             AutoClassifierFunc
	Approvals              *SessionApprovalStore
	Manager                *ToolPermissionManager
	DenialTracker          *AutoDenialTracker
	Mode                   PermissionMode
	SessionID              string
	FlagOverrides          PermissionFlagOverrides
	AgentPolicies          []ToolPermissionPolicy
	OverlayPolicies        []ToolPermissionPolicy
	AgentPoliciesExclusive bool
	IsHeadless             bool
}

// PermissionEngineState 是引擎状态快照。
type PermissionEngineState struct {
	Permissions ToolPermissions `json:"permissions"`
	CurrentMode PermissionMode  `json:"currentMode"`
	IsHeadless  bool            `json:"isHeadless"`
}

// AuthorizeResult 是 authorize 的结果。
type AuthorizeResult struct {
	PermissionRequestResult
	Check PermissionCheckResult
}

// ModePolicies 返回某个模式自带的策略表。
func ModePolicies(mode PermissionMode) []ToolPermissionPolicy {
	switch mode {
	case PermissionModePlan:
		return append([]ToolPermissionPolicy{}, PlanModePolicies...)
	case PermissionModeBypassPermissions:
		return append([]ToolPermissionPolicy{}, BypassPermissionsPolicies...)
	case PermissionModeDontAsk:
		return append([]ToolPermissionPolicy{}, DontAskModePolicies...)
	default:
		return []ToolPermissionPolicy{}
	}
}

type policyTableKey struct {
	ptr uintptr
	len int
}

func tableKey(policies []ToolPermissionPolicy) policyTableKey {
	if len(policies) == 0 {
		return policyTableKey{0, 0}
	}
	return policyTableKey{ptr: reflect.ValueOf(policies).Pointer(), len: len(policies)}
}

// PermissionEngine 是权限引擎。
type PermissionEngine struct {
	Boundary      *WorkspaceBoundary
	Approvals     *SessionApprovalStore
	DenialTracker *AutoDenialTracker
	Manager       *ToolPermissionManager

	mu                 sync.Mutex
	options            PermissionEngineOptions
	mode               PermissionMode
	flagOverrides      PermissionFlagOverrides
	agentPolicies      []ToolPermissionPolicy
	overlayPolicies    []ToolPermissionPolicy
	isHeadless         bool
	policies           []ToolPermissionPolicy
	issuedPolicyTables map[policyTableKey]struct{}
	unwatch            func()
}

// NewPermissionEngine 创建权限引擎并立刻解析策略表。
func NewPermissionEngine(options PermissionEngineOptions) *PermissionEngine {
	mode := options.Mode
	if mode == "" {
		mode = PermissionModeAuto
	}
	boundary := options.Boundary
	if boundary == nil && options.CheckContext != nil {
		boundary = options.CheckContext.Boundary
	}
	if boundary == nil {
		boundary = DefaultWorkspaceBoundary
	}
	sessionID := options.SessionID
	sessionProvider := func() string {
		if sessionID != "" {
			return sessionID
		}
		return "default"
	}
	approvals := options.Approvals
	if approvals == nil {
		approvals = NewSessionApprovalStore(SessionApprovalStoreOptions{
			SessionIDProvider: sessionProvider,
			Boundary:          boundary,
		})
	}
	denialTracker := options.DenialTracker
	if denialTracker == nil {
		denialTracker = NewAutoDenialTracker()
	}
	manager := options.Manager
	if manager == nil {
		manager = NewToolPermissionManager(ToolPermissionManagerOptions{SessionIDProvider: sessionProvider})
	}
	engine := &PermissionEngine{
		Boundary:           boundary,
		Approvals:          approvals,
		DenialTracker:      denialTracker,
		Manager:            manager,
		options:            options,
		mode:               mode,
		flagOverrides:      options.FlagOverrides,
		agentPolicies:      append([]ToolPermissionPolicy{}, options.AgentPolicies...),
		overlayPolicies:    append([]ToolPermissionPolicy{}, options.OverlayPolicies...),
		isHeadless:         options.IsHeadless,
		issuedPolicyTables: map[policyTableKey]struct{}{},
	}
	engine.Resolve()
	if watchable, ok := options.RuleRepository.(WatchableRuleRepository); ok {
		engine.unwatch = watchable.Watch(func() { engine.Resolve() })
	}
	return engine
}

// Dispose 取消监听并清理待处理提示。
func (p *PermissionEngine) Dispose() {
	p.mu.Lock()
	unwatch := p.unwatch
	p.unwatch = nil
	p.mu.Unlock()
	if unwatch != nil {
		unwatch()
	}
	p.Manager.CancelAll("")
}

// CurrentMode 返回当前模式。
func (p *PermissionEngine) CurrentMode() PermissionMode {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.mode
}

// State 返回当前状态快照。
func (p *PermissionEngine) State() PermissionEngineState {
	p.mu.Lock()
	defer p.mu.Unlock()
	return PermissionEngineState{
		Permissions: ToolPermissions{Policies: p.policies},
		CurrentMode: p.mode,
		IsHeadless:  p.isHeadless,
	}
}

func (p *PermissionEngine) denyPoliciesLocked() []ToolPermissionPolicy {
	falseValue := false
	bans := ResolvePermissionPrecedence(PermissionSources{
		CommandLineFlags: &PermissionRuleLists{Exclude: p.flagOverrides.Exclude},
		UseDefaults:      &falseValue,
	})
	settingsDeny := []ToolPermissionPolicy{}
	if p.options.RuleRepository != nil {
		for _, policy := range p.options.RuleRepository.LoadPolicies() {
			if policy.Permission == PermissionExclude {
				settingsDeny = append(settingsDeny, policy)
			}
		}
	}
	overlayDeny := []ToolPermissionPolicy{}
	for _, policy := range p.overlayPolicies {
		if policy.Permission == PermissionExclude {
			overlayDeny = append(overlayDeny, policy)
		}
	}
	result := append([]ToolPermissionPolicy{}, bans...)
	result = append(result, settingsDeny...)
	result = append(result, overlayDeny...)
	return result
}

func (p *PermissionEngine) resolveLocked() []ToolPermissionPolicy {
	if IsAbsolutePolicyMode(p.mode) {
		agentNarrowing := []ToolPermissionPolicy{}
		if p.options.AgentPoliciesExclusive {
			for _, policy := range p.agentPolicies {
				if policy.Permission != PermissionAllow {
					agentNarrowing = append(agentNarrowing, policy)
				}
			}
		}
		policies := append([]ToolPermissionPolicy{}, p.denyPoliciesLocked()...)
		policies = append(policies, agentNarrowing...)
		policies = append(policies, ModePolicies(p.mode)...)
		p.policies = policies
	} else if p.options.AgentPoliciesExclusive && len(p.agentPolicies) > 0 {
		policies := append([]ToolPermissionPolicy{}, p.denyPoliciesLocked()...)
		policies = append(policies, p.agentPolicies...)
		p.policies = policies
	} else {
		var settingsPolicies []ToolPermissionPolicy
		if p.options.RuleRepository != nil {
			settingsPolicies = p.options.RuleRepository.LoadPolicies()
		}
		flags := &PermissionRuleLists{
			Allow:   p.flagOverrides.Allow,
			Ask:     p.flagOverrides.Ask,
			Exclude: p.flagOverrides.Exclude,
		}
		policies := ResolvePermissionPrecedence(PermissionSources{
			CommandLineFlags: flags,
			AgentPolicies:    p.agentPolicies,
			SettingsPolicies: settingsPolicies,
		})
		if len(p.overlayPolicies) > 0 {
			policies = ApplyOverlayPolicies(policies, p.overlayPolicies)
		}
		p.policies = policies
	}
	p.issuedPolicyTables[tableKey(p.policies)] = struct{}{}
	p.expandWriteScopeRootsLocked()
	return p.policies
}

var writeGrantTools = map[string]struct{}{
	"Write": {}, "Edit": {}, "MultiEdit": {}, "NotebookEdit": {}, "ApplyPatch": {},
}

// expandWriteScopeRootsLocked 把策略表里 Write(...) 允许规则覆盖的工作区外目录登记为可写根。
func (p *PermissionEngine) expandWriteScopeRootsLocked() {
	for _, root := range WriteScopedRoots(p.Boundary, p.policies) {
		ExpandWritableRoot(p.options.SessionID, p.Boundary, root, "Write allow rule scope")
	}
}

// noteWriteGrant 在写入类工具被批准后扩张沙箱可写根并记审计。
func (p *PermissionEngine) noteWriteGrant(toolCall ToolCallRequest) {
	if _, ok := writeGrantTools[toolCall.Name]; !ok {
		return
	}
	for _, target := range writtenPaths(toolCall.Arguments, nil) {
		root, ok := WriteRootForPath(p.Boundary, target)
		if !ok {
			continue
		}
		ExpandWritableRoot(p.options.SessionID, p.Boundary, root, "Write grant: "+toolCall.Name+" "+target)
	}
}

// Resolve 从当前输入与规则仓库重新解析策略表。
func (p *PermissionEngine) Resolve() []ToolPermissionPolicy {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.resolveLocked()
}

// OwnsPolicyTable 报告策略表（当前或已被替换）是否由本引擎发出。
func (p *PermissionEngine) OwnsPolicyTable(policies []ToolPermissionPolicy) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, ok := p.issuedPolicyTables[tableKey(policies)]
	return ok
}

// SwitchMode 运行时切换模式并重置拒绝计数。
func (p *PermissionEngine) SwitchMode(mode PermissionMode) PermissionEngineState {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.mode = mode
	p.DenialTracker.Reset()
	p.resolveLocked()
	return PermissionEngineState{
		Permissions: ToolPermissions{Policies: p.policies},
		CurrentMode: p.mode,
		IsHeadless:  p.isHeadless,
	}
}

// Reload 从仓库重新加载规则，保留标志/代理输入。
func (p *PermissionEngine) Reload() PermissionEngineState {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.resolveLocked()
	return PermissionEngineState{
		Permissions: ToolPermissions{Policies: p.policies},
		CurrentMode: p.mode,
		IsHeadless:  p.isHeadless,
	}
}

// SetFlagOverrides 替换标志覆盖并重新解析。
func (p *PermissionEngine) SetFlagOverrides(overrides PermissionFlagOverrides) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.flagOverrides = overrides
	p.resolveLocked()
}

// SetAgentPolicies 替换代理策略并重新解析。
func (p *PermissionEngine) SetAgentPolicies(policies []ToolPermissionPolicy, exclusive bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.agentPolicies = append([]ToolPermissionPolicy{}, policies...)
	p.options.AgentPoliciesExclusive = exclusive
	p.resolveLocked()
}

// SetClassifier 重新绑定分类器。
func (p *PermissionEngine) SetClassifier(classifier AutoClassifierFunc) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.options.Classifier = classifier
}

// SetOverlayPolicies 替换宿主覆盖策略并重新解析。
func (p *PermissionEngine) SetOverlayPolicies(policies []ToolPermissionPolicy) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.overlayPolicies = append([]ToolPermissionPolicy{}, policies...)
	p.resolveLocked()
}

// PersistAllowRule 通过本引擎的规则仓库持久化“总是允许”并重新解析。
func (p *PermissionEngine) PersistAllowRule(toolName string, args map[string]any) error {
	p.mu.Lock()
	repo := p.options.RuleRepository
	p.mu.Unlock()
	if repo == nil {
		return nil
	}
	rule := GeneratePolicyRule(toolName, args)
	if rule == nil {
		return nil
	}
	if err := repo.AppendAllowRule(*rule); err != nil {
		return err
	}
	p.Resolve()
	return nil
}

// Check 检查一次工具调用的权限。
func (p *PermissionEngine) Check(toolCall ToolCallRequest) PermissionCheckResult {
	p.mu.Lock()
	policies := p.policies
	checkContext := PermissionCheckContext{}
	if p.options.CheckContext != nil {
		checkContext = *p.options.CheckContext
	}
	p.mu.Unlock()
	checkContext.Boundary = p.Boundary
	return CheckToolPermission(toolCall, ToolPermissions{Policies: policies}, checkContext)
}

func (p *PermissionEngine) isOutsideWorkspaceRead(toolCall ToolCallRequest) bool {
	if _, ok := autoModePathTools[toolCall.Name]; !ok {
		return false
	}
	args := toolCall.Arguments
	if args == nil {
		return false
	}
	for _, key := range []string{"filepath", "file_path", "dirpath", "path"} {
		if value, ok := args[key].(string); ok && strings.TrimSpace(value) != "" {
			if !p.Boundary.IsWithin(value, "") {
				return true
			}
		}
	}
	return false
}

// Authorize 执行一次完整门禁：策略检查、会话批准、auto 分类，再询问人类。
func (p *PermissionEngine) Authorize(toolCall ToolCallRequest, options AuthorizeOptions) AuthorizeResult {
	if options.Context == nil {
		options.Context = context.Background()
	}
	check := p.Check(toolCall)
	mode := p.CurrentMode()
	outsideAutoRead := mode == PermissionModeAuto && p.isOutsideWorkspaceRead(toolCall)
	if outsideAutoRead && check.Permission == PermissionAllow {
		check.Permission = PermissionAsk
		check.Reason = i18n.T("permissions.outsideReadNotice", nil)
	}
	if check.Permission == PermissionAllow {
		p.noteWriteGrant(toolCall)
		return AuthorizeResult{PermissionRequestResult: PermissionRequestResult{Approved: true, Decision: PermissionDecisionOnce}, Check: check}
	}
	if check.Permission == PermissionExclude {
		return AuthorizeResult{PermissionRequestResult: PermissionRequestResult{Approved: false, Decision: PermissionDecisionDeny}, Check: check}
	}

	destructive := IsDestructiveCall(toolCall.Name, toolCall.Arguments, p.Boundary)
	if (p.Approvals.HasFullAccess("") && !destructive) || p.Approvals.Has(toolCall.Name, toolCall.Arguments, "") {
		p.noteWriteGrant(toolCall)
		return AuthorizeResult{PermissionRequestResult: PermissionRequestResult{Approved: true, Decision: PermissionDecisionSession}, Check: check}
	}

	p.mu.Lock()
	isHeadless := p.isHeadless
	p.mu.Unlock()
	if mode == PermissionModeAuto && !isHeadless && !outsideAutoRead {
		verdict := p.classify(toolCall, options)
		if verdict != nil && verdict.Outcome == "allow" {
			latest := p.Check(toolCall)
			if latest.Permission == PermissionExclude {
				return AuthorizeResult{PermissionRequestResult: PermissionRequestResult{Approved: false, Decision: PermissionDecisionDeny}, Check: latest}
			}
			p.DenialTracker.NoteSuccess()
			p.noteWriteGrant(toolCall)
			return AuthorizeResult{PermissionRequestResult: PermissionRequestResult{Approved: true, Decision: PermissionDecisionOnce}, Check: latest}
		}
		if verdict != nil && verdict.Outcome == "block" {
			p.DenialTracker.NoteDenial()
			if !p.DenialTracker.ShouldPrompt() {
				blocked := check
				blocked.Reason = verdict.Reason
				return AuthorizeResult{PermissionRequestResult: PermissionRequestResult{Approved: false, Decision: PermissionDecisionDeny}, Check: blocked}
			}
		}
	}

	if isHeadless {
		return AuthorizeResult{PermissionRequestResult: PermissionRequestResult{Approved: false, Decision: PermissionDecisionDeny}, Check: check}
	}

	var result PermissionRequestResult
	p.mu.Lock()
	prompter := p.options.Prompter
	p.mu.Unlock()
	if prompter != nil {
		result = prompter(toolCall, options)
	} else {
		timeout := DefaultPermissionTimeoutMs
		if options.TimeoutMs != nil {
			timeout = *options.TimeoutMs
		}
		result = p.Manager.RequestPermission(toolCall, timeout, PermissionRequestOptions{
			Context:   options.Context,
			TimeoutMs: options.TimeoutMs,
		})
	}

	if result.Approved {
		latest := p.Check(toolCall)
		if latest.Permission == PermissionExclude {
			return AuthorizeResult{PermissionRequestResult: PermissionRequestResult{Approved: false, Decision: PermissionDecisionDeny}, Check: latest}
		}
		decision := result.Decision
		if decision == "" {
			if result.Remember {
				decision = PermissionDecisionSession
			} else {
				decision = PermissionDecisionOnce
			}
		}
		if decision == PermissionDecisionSession || decision == PermissionDecisionAlways {
			p.Approvals.Remember(toolCall.Name, toolCall.Arguments, "")
		}
		if decision == PermissionDecisionAlways {
			if err := p.PersistAllowRule(toolCall.Name, toolCall.Arguments); err != nil {
				p.mu.Lock()
				logger := p.options.Logger
				p.mu.Unlock()
				if logger != nil {
					logger.Warn("Failed to persist permission rule", err)
				}
			}
		}
		result.Decision = decision
		p.noteWriteGrant(toolCall)
		return AuthorizeResult{PermissionRequestResult: result, Check: check}
	}
	return AuthorizeResult{PermissionRequestResult: result, Check: check}
}

func (p *PermissionEngine) classify(toolCall ToolCallRequest, options AuthorizeOptions) *AutoClassifierVerdict {
	if _, ok := AutoSafeTools[toolCall.Name]; ok {
		return &AutoClassifierVerdict{Outcome: "allow", Reason: i18n.T("permissions.readOnlyTool", nil)}
	}
	if p.DenialTracker.ShouldPrompt() {
		return nil
	}
	p.mu.Lock()
	classifier := p.options.Classifier
	p.mu.Unlock()
	if classifier == nil {
		return nil
	}
	parent := options.Context
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	actionIndex := len(options.History)
	if options.ActionIndex != nil {
		actionIndex = *options.ActionIndex
	}
	var verdict AutoClassifierVerdict
	panicHit := false
	func() {
		defer func() {
			if recover() != nil {
				panicHit = true
			}
		}()
		verdict = classifier(AutoClassifierPromptInput{
			ToolName:    toolCall.Name,
			ToolArgs:    toolCall.Arguments,
			History:     options.History,
			ActionIndex: actionIndex,
		}, ctx)
	}()
	if panicHit {
		return &AutoClassifierVerdict{Outcome: "unavailable", Reason: i18n.T("permissions.classifierUnavailableShort", nil)}
	}
	return &verdict
}

func overlayMatchesTool(policy ToolPermissionPolicy, tool string) bool {
	return policy.Subject != "" || policy.Tool == tool || strings.HasPrefix(policy.Tool, tool+"(")
}

func overlayIsCatchAll(policy ToolPermissionPolicy) bool {
	return policy.Tool == "*" && policy.Subject == ""
}

func mergeOverlayPolicy(base, entry ToolPermissionPolicy) ToolPermissionPolicy {
	merged := base
	merged.Permission = entry.Permission
	if entry.Tool != "" {
		merged.Tool = entry.Tool
	}
	if entry.ArgumentMatches != nil {
		merged.ArgumentMatches = entry.ArgumentMatches
	}
	if entry.Subject != "" {
		merged.Subject = entry.Subject
	}
	if entry.SubjectPattern != "" {
		merged.SubjectPattern = entry.SubjectPattern
	}
	if entry.ReadOnlyOnly {
		merged.ReadOnlyOnly = true
	}
	if entry.ReadOnlyAllow {
		merged.ReadOnlyAllow = true
	}
	if entry.DocsOnly {
		merged.DocsOnly = true
	}
	if entry.WorkspaceOnly {
		merged.WorkspaceOnly = true
	}
	if entry.AllowUnsafeCalls {
		merged.AllowUnsafeCalls = true
	}
	return merged
}

func overlayInsert(result []ToolPermissionPolicy, index int, policy ToolPermissionPolicy) []ToolPermissionPolicy {
	result = append(result, ToolPermissionPolicy{})
	copy(result[index+1:], result[index:])
	result[index] = policy
	return result
}

// ApplyOverlayPolicies 把宿主覆盖策略叠加到已解析策略表上。
func ApplyOverlayPolicies(base []ToolPermissionPolicy, overlay []ToolPermissionPolicy) []ToolPermissionPolicy {
	result := append([]ToolPermissionPolicy{}, base...)
	for _, entry := range overlay {
		if entry.Permission == PermissionExclude {
			excludeEntry := entry
			excludeEntry.ReadOnlyAllow = false
			excludeEntry.ReadOnlyOnly = false
			index := -1
			for i, policy := range result {
				if overlayMatchesTool(policy, entry.Tool) && policy.Permission != PermissionExclude {
					index = i
					break
				}
			}
			if index >= 0 {
				result = overlayInsert(result, index, excludeEntry)
			} else {
				catchAll := -1
				for i, policy := range result {
					if overlayIsCatchAll(policy) {
						catchAll = i
						break
					}
				}
				if catchAll >= 0 {
					result = overlayInsert(result, catchAll, excludeEntry)
				} else {
					result = append(result, excludeEntry)
				}
			}
			continue
		}
		index := -1
		for i, policy := range result {
			if policy.Subject == "" && policy.Tool == entry.Tool && policy.Permission != PermissionExclude {
				index = i
				break
			}
		}
		if index >= 0 {
			result[index] = mergeOverlayPolicy(result[index], entry)
			continue
		}
		denyIndex := -1
		for i, policy := range result {
			if policy.Subject == "" && policy.Tool == entry.Tool && policy.Permission == PermissionExclude {
				denyIndex = i
				break
			}
		}
		if denyIndex >= 0 {
			result = overlayInsert(result, denyIndex+1, entry)
			continue
		}
		catchAll := -1
		for i, policy := range result {
			if overlayIsCatchAll(policy) {
				catchAll = i
				break
			}
		}
		if catchAll >= 0 {
			result = overlayInsert(result, catchAll, entry)
		} else {
			result = append(result, entry)
		}
	}
	return result
}

// PermissionEngineMap 是保持插入顺序的引擎映射，用于有界驱逐。
type PermissionEngineMap struct {
	mu      sync.Mutex
	order   []string
	entries map[string]*PermissionEngine
}

// NewPermissionEngineMap 创建有序引擎映射。
func NewPermissionEngineMap() *PermissionEngineMap {
	return &PermissionEngineMap{entries: map[string]*PermissionEngine{}}
}

// Set 插入或替换引擎。
func (m *PermissionEngineMap) Set(id string, engine *PermissionEngine) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.entries[id]; !exists {
		m.order = append(m.order, id)
	}
	m.entries[id] = engine
}

// Get 读取引擎。
func (m *PermissionEngineMap) Get(id string) (*PermissionEngine, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	engine, ok := m.entries[id]
	return engine, ok
}

// Delete 删除引擎；JS Map 删除后重插会排到末尾。
func (m *PermissionEngineMap) Delete(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.entries, id)
	for i, existing := range m.order {
		if existing == id {
			m.order = append(m.order[:i], m.order[i+1:]...)
			break
		}
	}
}

// Keys 按插入顺序返回 id。
func (m *PermissionEngineMap) Keys() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.order...)
}

// Len 返回引擎数量。
func (m *PermissionEngineMap) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.entries)
}

// EvictStalePermissionEngines 有界驱逐最旧的、非活跃的引擎并释放它们。
func EvictStalePermissionEngines(engines *PermissionEngineMap, max int, isActive func(sessionID string) bool) []string {
	if isActive == nil {
		isActive = func(string) bool { return false }
	}
	evicted := []string{}
	for _, sessionID := range engines.Keys() {
		if engines.Len() <= max {
			break
		}
		if isActive(sessionID) {
			continue
		}
		if engine, ok := engines.Get(sessionID); ok && engine != nil {
			engine.Dispose()
		}
		engines.Delete(sessionID)
		evicted = append(evicted, sessionID)
	}
	return evicted
}
