// 调试会话管理：启动/附加适配器、断点、栈/变量/求值、单步与生命周期回收。
//
// 来源：core/dap/session.ts
package dap

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

const (
	startTimeoutMs            = 30_000
	continueTimeoutMs         = 30_000
	initializedEventTimeoutMs = 5_000
	initialStopGraceMs        = 300
	idleTimeoutMs             = 10 * 60_000
	cleanupIntervalMs         = 30_000
	tcpConnectTimeoutMs       = 10_000
	maxOutputBytes            = 200_000
	maxVariableChildren       = 200
)

// LaunchOptions 是启动调试的参数。
type LaunchOptions struct {
	Program     string
	Args        []string
	Cwd         string
	Adapter     string
	StopOnEntry bool
	TimeoutMs   int
	Context     context.Context
}

// AttachOptions 是附加调试的参数。
type AttachOptions struct {
	Cwd       string
	Adapter   string
	Pid       *int
	Port      *int
	Host      string
	TimeoutMs int
	Context   context.Context
}

// DebugVariableNode 是变量树节点。
type DebugVariableNode struct {
	Name      string              `json:"name"`
	Value     string              `json:"value"`
	Type      string              `json:"type,omitempty"`
	Reference int                 `json:"reference"`
	Children  []DebugVariableNode `json:"children,omitempty"`
}

// StepRequestOptions 是单步/继续的可选参数。
type StepRequestOptions struct {
	TimeoutMs int
	Context   context.Context
}

type stopWaiter struct {
	ch   chan string
	once sync.Once
}

func (w *stopWaiter) resolve(state string) {
	w.once.Do(func() {
		w.ch <- state
	})
}

type debugSession struct {
	id              string
	adapter         *ResolvedDapAdapter
	client          *DapClient
	cwd             string
	program         string
	status          DebugSessionStatus
	stopReason      string
	location        *DebugLocation
	exitCode        *int
	threadID        int
	capabilities    DapCapabilities
	breakpoints     map[string][]DebugBreakpoint
	output          string
	outputTruncated bool
	launchedAt      int64
	lastUsedAt      int64
	waiters         map[*stopWaiter]struct{}
}

// DebugSessionManager 管理一个进程里的所有调试会话。
type DebugSessionManager struct {
	mu                 sync.Mutex
	sessions           map[string]*debugSession
	sessionOrder       []string
	current            *debugSession
	pendingBreakpoints map[string][]DebugBreakpoint
	nextID             int
}

var (
	liveManagersMu    sync.Mutex
	liveManagers      = map[*DebugSessionManager]struct{}{}
	shutdownHooksOnce sync.Once
)

// NewDebugSessionManager 创建会话管理器。
func NewDebugSessionManager() *DebugSessionManager {
	manager := &DebugSessionManager{
		sessions:           map[string]*debugSession{},
		pendingBreakpoints: map[string][]DebugBreakpoint{},
	}
	liveManagersMu.Lock()
	liveManagers[manager] = struct{}{}
	liveManagersMu.Unlock()
	installShutdownHooks()
	return manager
}

// installShutdownHooks 为所有管理器启动一个空闲回收定时器。
// shortcut: Go 里没有进程退出前的同步钩子，退出时用显式 DisposeAll/KillAllSync 收尾。
func installShutdownHooks() {
	shutdownHooksOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(cleanupIntervalMs * time.Millisecond)
			defer ticker.Stop()
			for range ticker.C {
				liveManagersMu.Lock()
				managers := make([]*DebugSessionManager, 0, len(liveManagers))
				for manager := range liveManagers {
					managers = append(managers, manager)
				}
				liveManagersMu.Unlock()
				for _, manager := range managers {
					manager.PruneIdle()
				}
			}
		}()
	})
}

func resolveProgram(program, cwd string) string {
	if filepath.IsAbs(program) {
		return program
	}
	resolved, err := filepath.Abs(filepath.Join(cwd, program))
	if err != nil {
		return filepath.Join(cwd, program)
	}
	return resolved
}

func appendOutput(session *debugSession, text string) {
	if text == "" {
		return
	}
	session.output += text
	if len([]byte(session.output))-maxOutputBytes > 0 {
		raw := []byte(session.output)
		start := len(raw) - maxOutputBytes
		if start < 0 {
			start = 0
		}
		session.output = string(raw[start:])
		session.outputTruncated = true
	}
}

func summarizeSession(session *debugSession) DebugSessionSummary {
	breakpoints := make([]DebugBreakpoint, 0)
	for _, entries := range session.breakpoints {
		breakpoints = append(breakpoints, entries...)
	}
	sort.SliceStable(breakpoints, func(i, j int) bool {
		if breakpoints[i].File == breakpoints[j].File {
			return breakpoints[i].Line < breakpoints[j].Line
		}
		return breakpoints[i].File < breakpoints[j].File
	})
	summary := DebugSessionSummary{
		ID:          session.id,
		Adapter:     session.adapter.Name,
		Status:      session.status,
		Cwd:         session.cwd,
		Program:     session.program,
		StopReason:  session.stopReason,
		Location:    session.location,
		ExitCode:    session.exitCode,
		Breakpoints: breakpoints,
		StartedAt:   session.launchedAt,
		OutputBytes: len([]byte(session.output)),
	}
	return summary
}

func copyDebugBreakpoints(entries []DebugBreakpoint) []DebugBreakpoint {
	out := make([]DebugBreakpoint, len(entries))
	copy(out, entries)
	return out
}

// Current 返回当前可用会话的摘要。
func (m *DebugSessionManager) Current() *DebugSessionSummary {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.current == nil || !isUsableSession(m.current) {
		return nil
	}
	summary := summarizeSession(m.current)
	return &summary
}

// ListSessions 返回所有会话摘要。
func (m *DebugSessionManager) ListSessions() []DebugSessionSummary {
	m.mu.Lock()
	defer m.mu.Unlock()
	summaries := make([]DebugSessionSummary, 0, len(m.sessionOrder))
	for _, id := range m.sessionOrder {
		if session, ok := m.sessions[id]; ok {
			summaries = append(summaries, summarizeSession(session))
		}
	}
	return summaries
}

// Launch 启动调试会话。
func (m *DebugSessionManager) Launch(ctx context.Context, options LaunchOptions) (DebugSessionSummary, error) {
	if err := m.assertNoActiveSession(); err != nil {
		return DebugSessionSummary{}, err
	}
	program := resolveProgram(options.Program, options.Cwd)
	selection := SelectLaunchAdapter(program, options.Cwd, options.Adapter)
	if selection.Kind == "unavailable" {
		return DebugSessionSummary{}, fmt.Errorf(
			`Debug adapter "%s" is configured but "%s" was not found on PATH.`,
			selection.Name, selection.Command,
		)
	}
	if selection.Kind == "none" {
		return DebugSessionSummary{}, fmt.Errorf(
			"No debug adapter is configured for %s. Installed adapters: %s.",
			filepath.Base(program), m.availableText(options.Cwd),
		)
	}
	adapter := selection.Adapter
	session, err := m.open(adapter, options.Cwd, program)
	if err != nil {
		return DebugSessionSummary{}, err
	}
	launchArguments := map[string]any{}
	for key, value := range adapter.LaunchDefaults {
		launchArguments[key] = value
	}
	launchArguments["program"] = program
	launchArguments["cwd"] = options.Cwd
	if len(options.Args) > 0 {
		launchArguments["args"] = options.Args
	}
	if options.StopOnEntry {
		launchArguments["stopOnEntry"] = true
	}
	timeoutMs := options.TimeoutMs
	if timeoutMs == 0 {
		timeoutMs = startTimeoutMs
	}
	requestCtx := options.Context
	if requestCtx == nil {
		requestCtx = ctx
	}
	if err := m.handshake(session, "launch", launchArguments, timeoutMs, requestCtx); err != nil {
		_ = m.dispose(session)
		return DebugSessionSummary{}, err
	}
	Delay(initialStopGraceMs)
	m.settleAfterStart(session)
	m.mu.Lock()
	summary := summarizeSession(session)
	m.mu.Unlock()
	return summary, nil
}

// Attach 附加到已有进程或端口。
func (m *DebugSessionManager) Attach(ctx context.Context, options AttachOptions) (DebugSessionSummary, error) {
	if err := m.assertNoActiveSession(); err != nil {
		return DebugSessionSummary{}, err
	}
	if options.Pid == nil && options.Port == nil {
		return DebugSessionSummary{}, fmt.Errorf("attach requires pid or port")
	}
	selection := SelectAttachAdapter(options.Cwd, options.Adapter)
	if selection.Kind != "adapter" {
		return DebugSessionSummary{}, fmt.Errorf(
			"No attach-capable debug adapter found. Installed adapters: %s.", m.availableText(options.Cwd),
		)
	}
	adapter := selection.Adapter
	session, err := m.open(adapter, options.Cwd, "")
	if err != nil {
		return DebugSessionSummary{}, err
	}
	attachArguments := map[string]any{}
	for key, value := range adapter.AttachDefaults {
		attachArguments[key] = value
	}
	attachArguments["cwd"] = options.Cwd
	if options.Pid != nil {
		attachArguments["processId"] = *options.Pid
		attachArguments["pid"] = *options.Pid
	}
	if options.Port != nil {
		attachArguments["port"] = *options.Port
	}
	if options.Host != "" {
		attachArguments["host"] = options.Host
	}
	timeoutMs := options.TimeoutMs
	if timeoutMs == 0 {
		timeoutMs = startTimeoutMs
	}
	requestCtx := options.Context
	if requestCtx == nil {
		requestCtx = ctx
	}
	if err := m.handshake(session, "attach", attachArguments, timeoutMs, requestCtx); err != nil {
		_ = m.dispose(session)
		return DebugSessionSummary{}, err
	}
	Delay(initialStopGraceMs)
	m.settleAfterStart(session)
	m.mu.Lock()
	summary := summarizeSession(session)
	m.mu.Unlock()
	return summary, nil
}

func (m *DebugSessionManager) workspaceBaseLocked() string {
	if m.current != nil {
		return m.current.cwd
	}
	return util.WorkspaceRoot(context.Background())
}

// SetBreakpoints 设置（或更新）某文件的断点；没有会话时仅记录为 pending。
func (m *DebugSessionManager) SetBreakpoints(file string, lines []int, condition string) ([]DebugBreakpoint, error) {
	m.mu.Lock()
	session := m.current
	base := m.workspaceBaseLocked()
	absolute := resolveProgramIfRelative(file, base)
	seen := map[int]bool{}
	unique := make([]int, 0, len(lines))
	for _, line := range lines {
		if line > 0 && !seen[line] {
			seen[line] = true
			unique = append(unique, line)
		}
	}
	sort.Ints(unique)
	next := make([]DebugBreakpoint, 0, len(unique))
	for _, line := range unique {
		entry := DebugBreakpoint{File: absolute, Line: line, Verified: false}
		if condition != "" {
			entry.Condition = condition
		}
		next = append(next, entry)
	}
	m.pendingBreakpoints[absolute] = next
	if session == nil || !isUsableSession(session) {
		m.mu.Unlock()
		return next, nil
	}
	session.breakpoints[absolute] = next
	session.lastUsedAt = time.Now().UnixMilli()
	m.mu.Unlock()
	return m.pushBreakpoints(session, absolute)
}

func resolveProgramIfRelative(file, base string) string {
	if filepath.IsAbs(file) {
		return file
	}
	resolved, err := filepath.Abs(filepath.Join(base, file))
	if err != nil {
		return filepath.Join(base, file)
	}
	return resolved
}

// ClearBreakpoints 清除指定文件（或全部）的断点。
func (m *DebugSessionManager) ClearBreakpoints(ctx context.Context, file string) error {
	m.mu.Lock()
	session := m.current
	base := m.workspaceBaseLocked()
	if file != "" && session == nil {
		if cwd, err := os.Getwd(); err == nil {
			base = cwd
		}
	}
	var targets []string
	if file != "" {
		targets = []string{resolveProgramIfRelative(file, base)}
	} else {
		for target := range m.pendingBreakpoints {
			targets = append(targets, target)
		}
		sort.Strings(targets)
	}
	m.mu.Unlock()
	for _, target := range targets {
		m.mu.Lock()
		delete(m.pendingBreakpoints, target)
		if session != nil && isUsableSession(session) {
			delete(session.breakpoints, target)
		}
		m.mu.Unlock()
		if session != nil && isUsableSession(session) {
			if _, err := m.sendBreakpoints(ctx, session, target, []DebugBreakpoint{}); err != nil {
				return err
			}
		}
	}
	return nil
}

// Threads 返回调试线程列表。
func (m *DebugSessionManager) Threads(ctx context.Context) ([]DapThread, error) {
	session, err := m.requireCurrent()
	if err != nil {
		return nil, err
	}
	body, err := session.client.SendRequest("threads", nil, &DapRequestOptions{Context: ctx})
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Threads []DapThread `json:"threads"`
	}
	if len(body) > 0 {
		_ = json.Unmarshal(body, &parsed)
	}
	if parsed.Threads == nil {
		return []DapThread{}, nil
	}
	return parsed.Threads, nil
}

// StackTrace 返回当前线程栈帧。
func (m *DebugSessionManager) StackTrace(ctx context.Context, levels ...int) ([]DapStackFrame, error) {
	session, err := m.requireCurrent()
	if err != nil {
		return nil, err
	}
	levelCount := 20
	if len(levels) > 0 {
		levelCount = levels[0]
	}
	body, err := session.client.SendRequest("stackTrace", map[string]any{
		"threadId":   session.threadID,
		"startFrame": 0,
		"levels":     levelCount,
	}, &DapRequestOptions{Context: ctx})
	if err != nil {
		return nil, err
	}
	var parsed struct {
		StackFrames []DapStackFrame `json:"stackFrames"`
	}
	if len(body) > 0 {
		_ = json.Unmarshal(body, &parsed)
	}
	if parsed.StackFrames == nil {
		return []DapStackFrame{}, nil
	}
	return parsed.StackFrames, nil
}

// Scopes 返回指定栈帧（缺省顶帧）的作用域。
func (m *DebugSessionManager) Scopes(ctx context.Context, frameID *int) ([]DapScope, error) {
	session, err := m.requireCurrent()
	if err != nil {
		return nil, err
	}
	id := frameID
	if id == nil {
		id, err = m.topFrameID(ctx, session)
		if err != nil {
			return nil, err
		}
	}
	if id == nil {
		return nil, fmt.Errorf("No stack frame is available; stop the program first.")
	}
	body, err := session.client.SendRequest("scopes", map[string]any{"frameId": *id}, &DapRequestOptions{Context: ctx})
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Scopes []DapScope `json:"scopes"`
	}
	if len(body) > 0 {
		_ = json.Unmarshal(body, &parsed)
	}
	if parsed.Scopes == nil {
		return []DapScope{}, nil
	}
	return parsed.Scopes, nil
}

// Variables 读取变量引用指向的变量树。
func (m *DebugSessionManager) Variables(ctx context.Context, variablesReference int, depth ...int) ([]DebugVariableNode, error) {
	session, err := m.requireCurrent()
	if err != nil {
		return nil, err
	}
	depthValue := 1
	if len(depth) > 0 {
		depthValue = depth[0]
	}
	return m.readVariables(ctx, session, variablesReference, depthValue)
}

// Evaluate 在指定/顶部栈帧求值表达式。
func (m *DebugSessionManager) Evaluate(ctx context.Context, expression string, frameID *int, evalContext ...string) (DapEvaluateResponse, error) {
	session, err := m.requireCurrent()
	if err != nil {
		return DapEvaluateResponse{}, err
	}
	contextName := "repl"
	if len(evalContext) > 0 && evalContext[0] != "" {
		contextName = evalContext[0]
	}
	resolvedFrame := frameID
	if resolvedFrame == nil && session.status == "stopped" {
		resolvedFrame, err = m.topFrameID(ctx, session)
		if err != nil {
			return DapEvaluateResponse{}, err
		}
	}
	args := map[string]any{"expression": expression, "context": contextName}
	if resolvedFrame != nil {
		args["frameId"] = *resolvedFrame
	}
	body, err := session.client.SendRequest("evaluate", args, &DapRequestOptions{Context: ctx})
	if err != nil {
		return DapEvaluateResponse{}, err
	}
	var parsed DapEvaluateResponse
	if len(body) > 0 {
		_ = json.Unmarshal(body, &parsed)
	}
	result := DapEvaluateResponse{Result: parsed.Result}
	if parsed.Type != "" {
		result.Type = parsed.Type
	}
	return result, nil
}

// Continue 继续运行并等待下一次停止/退出。
func (m *DebugSessionManager) Continue(ctx context.Context, options *StepRequestOptions) (DebugRunOutcome, error) {
	session, err := m.requireCurrent()
	if err != nil {
		return DebugRunOutcome{}, err
	}
	m.touch(session)
	outcomeCh := m.awaitStop(session, options)
	if _, err := session.client.SendRequest("continue", map[string]any{"threadId": session.threadID}, requestOptionsFromStep(ctx, options)); err != nil {
		return DebugRunOutcome{}, err
	}
	return m.finishStop(ctx, session, <-outcomeCh)
}

// Step 执行单步操作（step_over / step_in / step_out）。
func (m *DebugSessionManager) Step(ctx context.Context, kind string, options *StepRequestOptions) (DebugRunOutcome, error) {
	session, err := m.requireCurrent()
	if err != nil {
		return DebugRunOutcome{}, err
	}
	m.touch(session)
	command := "stepOut"
	switch kind {
	case "step_over":
		command = "next"
	case "step_in":
		command = "stepIn"
	}
	outcomeCh := m.awaitStop(session, options)
	if _, err := session.client.SendRequest(command, map[string]any{"threadId": session.threadID}, requestOptionsFromStep(ctx, options)); err != nil {
		return DebugRunOutcome{}, err
	}
	return m.finishStop(ctx, session, <-outcomeCh)
}

func requestOptionsFromStep(ctx context.Context, options *StepRequestOptions) *DapRequestOptions {
	opts := &DapRequestOptions{Context: ctx}
	if options != nil {
		if options.TimeoutMs > 0 {
			opts.TimeoutMs = options.TimeoutMs
		}
		if options.Context != nil {
			opts.Context = options.Context
		}
	}
	return opts
}

// Pause 暂停正在运行的程序。
func (m *DebugSessionManager) Pause(ctx context.Context, options *StepRequestOptions) (DebugSessionSummary, error) {
	session, err := m.requireCurrent()
	if err != nil {
		return DebugSessionSummary{}, err
	}
	m.mu.Lock()
	status := session.status
	m.mu.Unlock()
	if status != "running" {
		m.mu.Lock()
		summary := summarizeSession(session)
		m.mu.Unlock()
		return summary, nil
	}
	outcomeCh := m.awaitStop(session, options)
	if _, err := session.client.SendRequest("pause", map[string]any{"threadId": session.threadID}, &DapRequestOptions{Context: ctx}); err != nil {
		return DebugSessionSummary{}, err
	}
	<-outcomeCh
	m.mu.Lock()
	summary := summarizeSession(session)
	m.mu.Unlock()
	return summary, nil
}

// GetOutput 返回摘要与累计输出。
func (m *DebugSessionManager) GetOutput() (DebugSessionSummary, string, error) {
	session, err := m.requireCurrent()
	if err != nil {
		return DebugSessionSummary{}, "", err
	}
	m.mu.Lock()
	summary := summarizeSession(session)
	output := session.output
	m.mu.Unlock()
	return summary, output, nil
}

// Terminate 结束当前会话并与适配器断开。
func (m *DebugSessionManager) Terminate(ctx context.Context) (*DebugSessionSummary, error) {
	m.mu.Lock()
	session := m.current
	if session == nil {
		m.mu.Unlock()
		return nil, nil
	}
	summary := summarizeSession(session)
	session.status = "terminated"
	m.wakeLocked(session, "terminated")
	supportsTerminate := session.capabilities.SupportsTerminateRequest != nil && *session.capabilities.SupportsTerminateRequest
	m.mu.Unlock()

	if supportsTerminate {
		_, _ = session.client.SendRequest("terminate", nil, &DapRequestOptions{TimeoutMs: 5_000, Context: ctx})
	}
	_, _ = session.client.SendRequest("disconnect", map[string]any{"terminateDebuggee": true}, &DapRequestOptions{TimeoutMs: 5_000, Context: ctx})
	_ = m.dispose(session)
	return &summary, nil
}

// DisposeAll 释放所有会话。
func (m *DebugSessionManager) DisposeAll(ctx context.Context) error {
	m.mu.Lock()
	sessions := make([]*debugSession, 0, len(m.sessions))
	for _, session := range m.sessions {
		sessions = append(sessions, session)
	}
	m.mu.Unlock()
	for _, session := range sessions {
		_ = m.dispose(session)
	}
	m.mu.Lock()
	m.current = nil
	m.mu.Unlock()
	return nil
}

// ResetForTests 同步清理所有会话状态。
func (m *DebugSessionManager) ResetForTests() {
	m.mu.Lock()
	sessions := make([]*debugSession, 0, len(m.sessions))
	for _, session := range m.sessions {
		sessions = append(sessions, session)
	}
	m.mu.Unlock()
	for _, session := range sessions {
		m.disposeSync(session)
	}
	m.mu.Lock()
	m.sessions = map[string]*debugSession{}
	m.sessionOrder = nil
	m.current = nil
	m.pendingBreakpoints = map[string][]DebugBreakpoint{}
	m.mu.Unlock()
	liveManagersMu.Lock()
	delete(liveManagers, m)
	liveManagersMu.Unlock()
}

// PruneIdle 回收空闲或适配器已死的会话。
func (m *DebugSessionManager) PruneIdle() {
	now := time.Now().UnixMilli()
	m.mu.Lock()
	sessions := make([]*debugSession, 0, len(m.sessions))
	for _, session := range m.sessions {
		stale := now-session.lastUsedAt > idleTimeoutMs
		if stale || !session.client.IsAlive() {
			sessions = append(sessions, session)
		}
	}
	m.mu.Unlock()
	for _, session := range sessions {
		m.disposeSync(session)
	}
}

// KillAllSync 同步结束全部会话。
func (m *DebugSessionManager) KillAllSync() {
	m.mu.Lock()
	sessions := make([]*debugSession, 0, len(m.sessions))
	for _, session := range m.sessions {
		sessions = append(sessions, session)
	}
	m.mu.Unlock()
	for _, session := range sessions {
		func() {
			defer func() { _ = recover() }()
			m.disposeSync(session)
		}()
	}
}

func (m *DebugSessionManager) availableText(cwd string) string {
	names := GetAvailableAdapterNames(cwd)
	if len(names) > 0 {
		return strings.Join(names, ", ")
	}
	return "none"
}

func (m *DebugSessionManager) assertNoActiveSession() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.current != nil && isUsableSession(m.current) {
		return fmt.Errorf("Debug session %s is still active. Disconnect it before starting another.", m.current.id)
	}
	return nil
}

func isUsableSession(session *debugSession) bool {
	return session.status != "terminated" && session.status != "exited" && session.client.IsAlive()
}

func (m *DebugSessionManager) requireCurrent() (*debugSession, error) {
	m.mu.Lock()
	session := m.current
	if session == nil {
		m.mu.Unlock()
		return nil, fmt.Errorf("No active debug session. Use the launch or attach action first.")
	}
	if !session.client.IsAlive() {
		status := session.status
		id := session.id
		m.mu.Unlock()
		return nil, fmt.Errorf("Debug session %s is no longer running (last status: %s).", id, status)
	}
	session.lastUsedAt = time.Now().UnixMilli()
	m.mu.Unlock()
	return session, nil
}

func (m *DebugSessionManager) touch(session *debugSession) {
	m.mu.Lock()
	session.lastUsedAt = time.Now().UnixMilli()
	m.mu.Unlock()
}

func (m *DebugSessionManager) open(adapter *ResolvedDapAdapter, cwd, program string) (*debugSession, error) {
	client, err := m.connectAdapter(adapter, cwd)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.nextID++
	session := &debugSession{
		id:          fmt.Sprintf("debug-%d", m.nextID),
		adapter:     adapter,
		client:      client,
		cwd:         cwd,
		program:     program,
		status:      "launching",
		threadID:    1,
		breakpoints: map[string][]DebugBreakpoint{},
		launchedAt:  time.Now().UnixMilli(),
		lastUsedAt:  time.Now().UnixMilli(),
		waiters:     map[*stopWaiter]struct{}{},
	}
	for file, entries := range m.pendingBreakpoints {
		session.breakpoints[file] = copyDebugBreakpoints(entries)
	}
	m.sessions[session.id] = session
	m.sessionOrder = append(m.sessionOrder, session.id)
	m.current = session
	m.mu.Unlock()
	m.wireEvents(session)
	return session, nil
}

func (m *DebugSessionManager) connectAdapter(adapter *ResolvedDapAdapter, cwd string) (*DapClient, error) {
	if adapter.ConnectMode != DapConnectModeTCP {
		return SpawnDapClient(DapSpawnOptions{
			Name:    adapter.Name,
			Command: adapter.ResolvedCommand,
			Args:    adapter.Args,
			Cwd:     cwd,
		})
	}
	port, err := ReservePort()
	if err != nil {
		return nil, err
	}
	args := make([]string, len(adapter.Args))
	for i, arg := range adapter.Args {
		args[i] = strings.ReplaceAll(arg, "${port}", fmt.Sprintf("%d", port))
	}
	transport, err := SpawnAdapter(SpawnAdapterOptions{
		Command: adapter.ResolvedCommand,
		Args:    args,
		Cwd:     cwd,
	})
	if err != nil {
		return nil, err
	}
	// tcp 模式下协议走 socket，排空 stdout 防止适配器阻塞
	go func() { _, _ = io.Copy(io.Discard, transport.Readable()) }()
	deadline := time.Now().Add(tcpConnectTimeoutMs * time.Millisecond)
	lastErr := fmt.Errorf("adapter did not open its port")
	for time.Now().Before(deadline) {
		if !transport.IsAlive() {
			return nil, fmt.Errorf("DAP adapter %s exited before listening: %s", adapter.Name, transport.StderrTail())
		}
		socket, connectErr := ConnectAdapter(ConnectAdapterOptions{Host: "127.0.0.1", Port: port, TimeoutMs: 500})
		if connectErr == nil {
			wrapped := withAdapterProcess(socket, transport)
			return ConnectDapClient(DapClientConnectOptions{
				Name:      adapter.Name,
				Cwd:       cwd,
				Host:      "127.0.0.1",
				Port:      port,
				Transport: wrapped,
			})
		}
		lastErr = connectErr
		Delay(100)
	}
	transport.Kill("SIGKILL")
	return nil, fmt.Errorf("Could not connect to DAP adapter %s on port %d: %s", adapter.Name, port, lastErr.Error())
}

type adapterProcessTransport struct {
	socket  DapTransport
	process DapTransport
}

func (t *adapterProcessTransport) Readable() io.ReadCloser  { return t.socket.Readable() }
func (t *adapterProcessTransport) Writable() io.WriteCloser { return t.socket.Writable() }
func (t *adapterProcessTransport) Exited() <-chan int       { return t.process.Exited() }
func (t *adapterProcessTransport) IsAlive() bool            { return t.socket.IsAlive() && t.process.IsAlive() }
func (t *adapterProcessTransport) StderrTail() string       { return t.process.StderrTail() }
func (t *adapterProcessTransport) Kill(signal string) {
	t.socket.Kill(signal)
	t.process.Kill(signal)
}
func (t *adapterProcessTransport) Dispose() error {
	_ = t.socket.Dispose()
	return t.process.Dispose()
}

// withAdapterProcess 让 tcp 客户端复用适配器进程的 stderr、存活与终止能力。
func withAdapterProcess(socket, process DapTransport) DapTransport {
	return &adapterProcessTransport{socket: socket, process: process}
}

func (m *DebugSessionManager) wireEvents(session *debugSession) {
	client := session.client
	client.OnEvent("stopped", func(body json.RawMessage) {
		var stopped DapStoppedEventBody
		if len(body) > 0 {
			_ = json.Unmarshal(body, &stopped)
		}
		m.mu.Lock()
		session.status = "stopped"
		session.stopReason = stopped.Reason
		if stopped.ThreadID != nil {
			session.threadID = *stopped.ThreadID
		}
		session.lastUsedAt = time.Now().UnixMilli()
		m.wakeLocked(session, "stopped")
		m.mu.Unlock()
	})
	client.OnEvent("exited", func(body json.RawMessage) {
		var exited DapExitedEventBody
		if len(body) > 0 {
			_ = json.Unmarshal(body, &exited)
		}
		m.mu.Lock()
		if exited.ExitCode != nil {
			code := *exited.ExitCode
			session.exitCode = &code
		}
		session.status = "exited"
		m.wakeLocked(session, "exited")
		m.mu.Unlock()
	})
	client.OnEvent("terminated", func(body json.RawMessage) {
		m.mu.Lock()
		session.status = "terminated"
		m.wakeLocked(session, "terminated")
		m.mu.Unlock()
	})
	client.OnEvent("output", func(body json.RawMessage) {
		var output DapOutputEventBody
		if len(body) > 0 {
			_ = json.Unmarshal(body, &output)
		}
		m.mu.Lock()
		appendOutput(session, output.Output)
		m.mu.Unlock()
	})
	client.OnDisconnect(func(err error) {
		m.mu.Lock()
		if session.status != "exited" {
			session.status = "terminated"
		}
		m.wakeLocked(session, "terminated")
		m.mu.Unlock()
	})
}

// wakeLocked 唤醒所有等待停止的 waiter；调用方必须持有 m.mu。
func (m *DebugSessionManager) wakeLocked(session *debugSession, state string) {
	waiters := make([]*stopWaiter, 0, len(session.waiters))
	for waiter := range session.waiters {
		waiters = append(waiters, waiter)
	}
	session.waiters = map[*stopWaiter]struct{}{}
	for _, waiter := range waiters {
		waiter.resolve(state)
	}
}

func (m *DebugSessionManager) wake(session *debugSession, state string) {
	m.mu.Lock()
	m.wakeLocked(session, state)
	m.mu.Unlock()
}

func (m *DebugSessionManager) handshake(session *debugSession, command string, args map[string]any, timeoutMs int, ctx context.Context) error {
	client := session.client
	// initialize 之前先同步注册：适配器可能在同一个读分片里先发 initialized 事件
	initializedCh := make(chan struct{}, 1)
	unsubscribeInitialized := client.OnEvent("initialized", func(json.RawMessage) {
		select {
		case initializedCh <- struct{}{}:
		default:
		}
	})
	capabilities, err := client.Initialize(ctx, map[string]any{
		"clientID":                     "tnt",
		"clientName":                   "TNT",
		"adapterID":                    session.adapter.Name,
		"locale":                       "en-US",
		"linesStartAt1":                true,
		"columnsStartAt1":              true,
		"pathFormat":                   "path",
		"supportsRunInTerminalRequest": false,
	}, &DapRequestOptions{TimeoutMs: timeoutMs, Context: ctx})
	if err != nil {
		unsubscribeInitialized()
		return err
	}
	m.mu.Lock()
	session.capabilities = capabilities
	m.mu.Unlock()

	startCh := client.SendRequestAsync(command, args, &DapRequestOptions{TimeoutMs: timeoutMs, Context: ctx})
	initTimeout := timeoutMs
	if initTimeout > initializedEventTimeoutMs {
		initTimeout = initializedEventTimeoutMs
	}
	initTimer := time.NewTimer(time.Duration(initTimeout) * time.Millisecond)
	select {
	case <-initializedCh:
	case <-initTimer.C:
	case <-ctx.Done():
	}
	initTimer.Stop()
	unsubscribeInitialized()
	m.applyBreakpoints(ctx, session)
	if capabilities.SupportsConfigurationDoneRequest == nil || *capabilities.SupportsConfigurationDoneRequest {
		if _, err := client.SendRequest("configurationDone", nil, &DapRequestOptions{TimeoutMs: timeoutMs, Context: ctx}); err != nil {
			return err
		}
	}
	return (<-startCh).Err
}

func (m *DebugSessionManager) applyBreakpoints(ctx context.Context, session *debugSession) {
	m.mu.Lock()
	files := make([]string, 0, len(session.breakpoints))
	for file := range session.breakpoints {
		files = append(files, file)
	}
	sort.Strings(files)
	m.mu.Unlock()
	for _, file := range files {
		_, _ = m.pushBreakpoints(session, file)
	}
}

func (m *DebugSessionManager) pushBreakpoints(session *debugSession, file string) ([]DebugBreakpoint, error) {
	m.mu.Lock()
	entries := copyDebugBreakpoints(session.breakpoints[file])
	m.mu.Unlock()
	placed, err := m.sendBreakpoints(context.Background(), session, file, entries)
	if err != nil {
		return nil, err
	}
	mapped := make([]DebugBreakpoint, 0, len(entries))
	for index, entry := range entries {
		if index < len(placed) {
			result := placed[index]
			updated := entry
			if result.Line != nil {
				updated.Line = *result.Line
			}
			updated.Verified = result.Verified
			if result.Message != "" {
				updated.Message = result.Message
			}
			mapped = append(mapped, updated)
		} else {
			mapped = append(mapped, entry)
		}
	}
	m.mu.Lock()
	session.breakpoints[file] = mapped
	m.pendingBreakpoints[file] = copyDebugBreakpoints(mapped)
	m.mu.Unlock()
	return mapped, nil
}

func (m *DebugSessionManager) sendBreakpoints(ctx context.Context, session *debugSession, file string, entries []DebugBreakpoint) ([]DapBreakpoint, error) {
	breakpoints := make([]map[string]any, 0, len(entries))
	for _, entry := range entries {
		item := map[string]any{"line": entry.Line}
		if entry.Condition != "" {
			item["condition"] = entry.Condition
		}
		breakpoints = append(breakpoints, item)
	}
	body, err := session.client.SendRequest("setBreakpoints", map[string]any{
		"source":      map[string]any{"path": file, "name": filepath.Base(file)},
		"breakpoints": breakpoints,
	}, &DapRequestOptions{Context: ctx})
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Breakpoints []DapBreakpoint `json:"breakpoints"`
	}
	if len(body) > 0 {
		_ = json.Unmarshal(body, &parsed)
	}
	return parsed.Breakpoints, nil
}

func (m *DebugSessionManager) awaitStop(session *debugSession, options *StepRequestOptions) <-chan string {
	m.mu.Lock()
	status := session.status
	if status == "terminated" || status == "exited" {
		m.mu.Unlock()
		ch := make(chan string, 1)
		ch <- status
		return ch
	}
	waiter := &stopWaiter{ch: make(chan string, 1)}
	session.waiters[waiter] = struct{}{}
	m.mu.Unlock()

	timeoutMs := continueTimeoutMs
	var ctx context.Context
	if options != nil {
		if options.TimeoutMs > 0 {
			timeoutMs = options.TimeoutMs
		}
		ctx = options.Context
	}
	if ctx == nil {
		ctx = context.Background()
	}
	go func() {
		timer := time.NewTimer(time.Duration(timeoutMs) * time.Millisecond)
		defer timer.Stop()
		select {
		case <-timer.C:
			m.finishWaiter(session, waiter, "")
		case <-ctx.Done():
			m.finishWaiter(session, waiter, "")
		}
	}()
	return waiter.ch
}

func (m *DebugSessionManager) finishWaiter(session *debugSession, waiter *stopWaiter, state string) {
	m.mu.Lock()
	delete(session.waiters, waiter)
	m.mu.Unlock()
	waiter.resolve(state)
}

func (m *DebugSessionManager) finishStop(ctx context.Context, session *debugSession, outcome string) (DebugRunOutcome, error) {
	if outcome == "" {
		m.mu.Lock()
		summary := summarizeSession(session)
		m.mu.Unlock()
		return DebugRunOutcome{State: "running", TimedOut: true, Summary: summary}, nil
	}
	if outcome == "stopped" {
		m.refreshLocation(ctx, session)
	}
	m.mu.Lock()
	summary := summarizeSession(session)
	m.mu.Unlock()
	return DebugRunOutcome{State: outcome, TimedOut: false, Summary: summary}, nil
}

func (m *DebugSessionManager) settleAfterStart(session *debugSession) {
	m.mu.Lock()
	status := session.status
	if status == "stopped" {
		m.mu.Unlock()
		m.refreshLocation(context.Background(), session)
		return
	}
	if status == "launching" {
		session.status = "running"
	}
	m.mu.Unlock()
}

func (m *DebugSessionManager) refreshLocation(ctx context.Context, session *debugSession) {
	frames, err := m.stackFrames(ctx, session, 1)
	if err != nil || len(frames) == 0 {
		return
	}
	m.mu.Lock()
	session.location = toLocation(frames[0])
	m.mu.Unlock()
}

func (m *DebugSessionManager) stackFrames(ctx context.Context, session *debugSession, levels int) ([]DapStackFrame, error) {
	m.mu.Lock()
	threadID := session.threadID
	m.mu.Unlock()
	body, err := session.client.SendRequest("stackTrace", map[string]any{
		"threadId":   threadID,
		"startFrame": 0,
		"levels":     levels,
	}, &DapRequestOptions{Context: ctx})
	if err != nil {
		return nil, err
	}
	var parsed struct {
		StackFrames []DapStackFrame `json:"stackFrames"`
	}
	if len(body) > 0 {
		_ = json.Unmarshal(body, &parsed)
	}
	return parsed.StackFrames, nil
}

func (m *DebugSessionManager) topFrameID(ctx context.Context, session *debugSession) (*int, error) {
	frames, err := m.stackFrames(ctx, session, 1)
	if err != nil {
		return nil, nil
	}
	if len(frames) == 0 {
		return nil, nil
	}
	frame := frames[0]
	m.mu.Lock()
	session.location = toLocation(frame)
	m.mu.Unlock()
	id := frame.ID
	return &id, nil
}

func (m *DebugSessionManager) readVariables(ctx context.Context, session *debugSession, reference, depth int) ([]DebugVariableNode, error) {
	body, err := session.client.SendRequest("variables", map[string]any{
		"variablesReference": reference,
		"count":              maxVariableChildren,
	}, &DapRequestOptions{Context: ctx})
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Variables []DapVariable `json:"variables"`
	}
	if len(body) > 0 {
		_ = json.Unmarshal(body, &parsed)
	}
	nodes := make([]DebugVariableNode, 0, len(parsed.Variables))
	for _, variable := range parsed.Variables {
		node := DebugVariableNode{
			Name:      variable.Name,
			Value:     variable.Value,
			Type:      variable.Type,
			Reference: variable.VariablesReference,
		}
		if node.Reference > 0 && depth > 1 {
			children, childErr := m.readVariables(ctx, session, node.Reference, depth-1)
			if childErr == nil {
				node.Children = children
			} else {
				node.Children = []DebugVariableNode{}
			}
		}
		nodes = append(nodes, node)
	}
	return nodes, nil
}

func (m *DebugSessionManager) dispose(session *debugSession) error {
	m.mu.Lock()
	session.status = "terminated"
	m.wakeLocked(session, "terminated")
	delete(m.sessions, session.id)
	m.removeOrderLocked(session.id)
	if m.current == session {
		m.current = nil
	}
	m.mu.Unlock()
	return session.client.Dispose()
}

func (m *DebugSessionManager) removeOrderLocked(id string) {
	for i, existing := range m.sessionOrder {
		if existing == id {
			m.sessionOrder = append(m.sessionOrder[:i], m.sessionOrder[i+1:]...)
			return
		}
	}
}

func (m *DebugSessionManager) disposeSync(session *debugSession) {
	m.mu.Lock()
	session.status = "terminated"
	delete(m.sessions, session.id)
	m.removeOrderLocked(session.id)
	if m.current == session {
		m.current = nil
	}
	m.mu.Unlock()
	_ = session.client.Dispose()
}

func toLocation(frame DapStackFrame) *DebugLocation {
	location := &DebugLocation{
		Line:         intPointer(frame.Line),
		Column:       intPointer(frame.Column),
		FunctionName: frame.Name,
	}
	if frame.Source != nil && frame.Source.Path != "" {
		location.File = frame.Source.Path
	}
	return location
}

func intPointer(v int) *int { return &v }

var (
	singletonMu    sync.Mutex
	debugSingleton *DebugSessionManager
)

// DebugSessions 返回进程内单例管理器。
func DebugSessions() *DebugSessionManager {
	singletonMu.Lock()
	defer singletonMu.Unlock()
	if debugSingleton == nil {
		debugSingleton = NewDebugSessionManager()
	}
	return debugSingleton
}

// ResetDebugSessionsForTests 重置单例。
func ResetDebugSessionsForTests() {
	singletonMu.Lock()
	current := debugSingleton
	debugSingleton = nil
	singletonMu.Unlock()
	if current != nil {
		current.ResetForTests()
	}
}
