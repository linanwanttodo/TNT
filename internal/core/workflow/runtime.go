// 动态 workflow 运行时：限制、预算预留与记账、重试、取消、确认闸门、
// 事件时间线。脚本在沙箱（sandbox.go）里跑，agent() 调用经宿主 WorkflowDispatch。
//
// 语义要点：
//   - 限制/预算错误抛进脚本，脚本可以捕获；捕获后正常返回则运行完成。
//     用户取消无法被捕获掉：终态总是 cancelled，返回值被丢弃。
//   - 用自己的用量跨过预算的那个 agent 仍会拿到结果；在飞代理被中止，之后的
//     agent() 直接抛 WorkflowBudgetError 不派发。派发前先预留估算预算，所以
//     并发不会把超支乘以并发宽度。
//   - 脚本落定（返回、抛错、超时或被取消）后，它没 await 的派发会被中止并
//     短暂等待，让用量入账而不是被悄悄丢掉。
//   - parallel 条目失败与 pipeline 阶段失败对那一条给 null（并记日志），
//     取消则抛出。
//   - 脚本/宿主运行时失败不会让 runWorkflow 返回错误——都体现在
//     status/error 上；只有编程错误（缺 script/dispatch）才直接报错。
//
// 来源：core/workflow/runtime.ts
package workflow

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	WorkflowDefaultConcurrency = 8
	WorkflowDefaultMaxAgents   = 200
	maxRetries                 = 3
	scriptPreviewLimit         = 2000
	maxLogs                    = 1000
	maxLogChars                = 4000
	maxPhases                  = 100
	maxToolCallsPerAgent       = 200
	maxOutputDeltaChars        = 4000
	outputFlushInterval        = 250 * time.Millisecond
	settleGrace                = 2 * time.Second
)

// WorkflowBudgetError 是 USD / token 预算触顶时抛进脚本的错误。
type WorkflowBudgetError struct{ Message string }

func (e *WorkflowBudgetError) Error() string     { return e.Message }
func (e *WorkflowBudgetError) ErrorName() string { return "WorkflowBudgetError" }

// WorkflowLimitError 是超过 maxAgents 时抛进脚本的错误。
type WorkflowLimitError struct{ Message string }

func (e *WorkflowLimitError) Error() string     { return e.Message }
func (e *WorkflowLimitError) ErrorName() string { return "WorkflowLimitError" }

// WorkflowCancelledError 是运行被取消时抛出的错误（对应 TS 的
// AbortError）。
type WorkflowCancelledError struct{ Message string }

func (e *WorkflowCancelledError) Error() string {
	if e.Message == "" {
		return "workflow run cancelled"
	}
	return e.Message
}
func (e *WorkflowCancelledError) ErrorName() string { return "AbortError" }

// WorkflowTypeError 对应 JS 的 TypeError（参数校验失败）。
type WorkflowTypeError struct{ Message string }

func (e *WorkflowTypeError) Error() string     { return e.Message }
func (e *WorkflowTypeError) ErrorName() string { return "TypeError" }

/* ------------------------------------------------------------------ */
/* 辅助                                                                */
/* ------------------------------------------------------------------ */

func errorMessage(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func sanitizeUsageNumber(value any) float64 {
	if number, ok := jsNumber(value); ok && !math.IsNaN(number) && !math.IsInf(number, 0) && number > 0 {
		return number
	}
	return 0
}

// UsageTotals 是一次运行或一个 agent 的用量合计。
type UsageTotals struct {
	PromptTokens     int     `json:"promptTokens"`
	CompletionTokens int     `json:"completionTokens"`
	CostUsd          float64 `json:"costUsd"`
}

func usageFromNumbers(prompt, completion, cost float64) UsageTotals {
	return UsageTotals{
		PromptTokens:     int(sanitizeUsageNumber(prompt)),
		CompletionTokens: int(sanitizeUsageNumber(completion)),
		CostUsd:          sanitizeUsageNumber(cost),
	}
}

func usageOfOutcome(outcome *WorkflowAgentOutcome) UsageTotals {
	if outcome == nil || outcome.Usage == nil {
		return UsageTotals{}
	}
	return UsageTotals{
		PromptTokens:     maxIntZero(outcome.Usage.PromptTokens),
		CompletionTokens: maxIntZero(outcome.Usage.CompletionTokens),
		CostUsd:          sanitizeUsageNumber(outcome.Usage.CostUsd),
	}
}

func usageOfError(err error) UsageTotals {
	var dispatchErr *WorkflowDispatchError
	if err != nil && errors.As(err, &dispatchErr) && dispatchErr.Usage != nil {
		return usageFromNumbers(
			float64(dispatchErr.Usage.PromptTokens),
			float64(dispatchErr.Usage.CompletionTokens),
			dispatchErr.Usage.CostUsd,
		)
	}
	return UsageTotals{}
}

func maxIntZero(value int) int {
	if value > 0 {
		return value
	}
	return 0
}

func hasUsage(totals UsageTotals) bool {
	return totals.PromptTokens > 0 || totals.CompletionTokens > 0 || totals.CostUsd > 0
}

// agentDetail 是宿主上报的 agent 细节（进度、结果或错误附加字段），
// 进入时间线前已清洗。
type agentDetail struct {
	SessionID       string
	SessionOpenable bool
	Model           string
	ToolCalls       []WorkflowToolCallInfo
}

func cleanShortString(value string) string {
	if strings.TrimSpace(value) == "" {
		return ""
	}
	return sliceChars(value, 200)
}

func cleanToolCall(id, name, status string) (WorkflowToolCallInfo, bool) {
	id = cleanShortString(id)
	name = cleanShortString(name)
	if id == "" || name == "" {
		return WorkflowToolCallInfo{}, false
	}
	switch status {
	case "completed", "failed":
	default:
		status = "running"
	}
	return WorkflowToolCallInfo{ID: id, Name: name, Status: status}, true
}

func mergeToolCall(detail *agentDetail, call WorkflowToolCallInfo) {
	for index := range detail.ToolCalls {
		if detail.ToolCalls[index].ID == call.ID {
			detail.ToolCalls[index].Name = call.Name
			detail.ToolCalls[index].Status = call.Status
			return
		}
	}
	if len(detail.ToolCalls) < maxToolCallsPerAgent {
		detail.ToolCalls = append(detail.ToolCalls, call)
	}
}

func absorbDetailFields(detail *agentDetail, sessionID string, sessionOpenable bool, model string, toolCalls []WorkflowToolCallInfo) {
	if cleaned := cleanShortString(sessionID); cleaned != "" {
		detail.SessionID = cleaned
		detail.SessionOpenable = sessionOpenable
	}
	if cleaned := cleanShortString(model); cleaned != "" {
		detail.Model = cleaned
	}
	for _, entry := range toolCalls {
		if call, ok := cleanToolCall(entry.ID, entry.Name, entry.Status); ok {
			mergeToolCall(detail, call)
		}
	}
}

func absorbOutcomeDetail(detail *agentDetail, outcome *WorkflowAgentOutcome) {
	if outcome == nil {
		return
	}
	absorbDetailFields(detail, outcome.SessionID, outcome.SessionOpenable, outcome.Model, outcome.ToolCalls)
}

func absorbErrorDetail(detail *agentDetail, err error) {
	var dispatchErr *WorkflowDispatchError
	if err != nil && errors.As(err, &dispatchErr) {
		absorbDetailFields(detail, dispatchErr.SessionID, dispatchErr.SessionOpenable, dispatchErr.Model, dispatchErr.ToolCalls)
	}
}

type normalizedLimits struct {
	Concurrency  int
	MaxAgents    int
	BudgetUsd    *float64
	BudgetTokens *int
}

func normalizeLimits(limits *WorkflowLimits) normalizedLimits {
	out := normalizedLimits{
		Concurrency: WorkflowDefaultConcurrency,
		MaxAgents:   WorkflowDefaultMaxAgents,
	}
	if limits == nil {
		return out
	}
	if limits.Concurrency > 0 {
		out.Concurrency = maxInt(1, limits.Concurrency)
	}
	// maxAgents: TS 的 positiveInt 用有限数字且 Math.max(0, floor(v))；
	// Go 侧 0 值等价于未给，负值同样钳到 0。这里保留显式 0 的语义：
	// 缺少值时用默认 200。
	if limits.MaxAgents != 0 {
		out.MaxAgents = maxInt(0, limits.MaxAgents)
	}
	if limits.BudgetUsd != nil && *limits.BudgetUsd >= 0 && !math.IsNaN(*limits.BudgetUsd) && !math.IsInf(*limits.BudgetUsd, 0) {
		value := *limits.BudgetUsd
		out.BudgetUsd = &value
	}
	if limits.BudgetTokens != nil && *limits.BudgetTokens >= 0 {
		value := *limits.BudgetTokens
		out.BudgetTokens = &value
	}
	return out
}

/* ------------------------------------------------------------------ */
/* 脚本返回值可序列化检查                                               */
/* ------------------------------------------------------------------ */

func findUnserializable(value any, path string, seen map[any]struct{}) string {
	if value == nil {
		return ""
	}
	switch typed := value.(type) {
	case string, bool:
		return ""
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) {
			return path + ": non-finite number is not JSON-serializable"
		}
		return ""
	case []any:
		// JSON 往返后的切片不可能有环；仍按 TS 语义查非有限数字。
		for index, item := range typed {
			if problem := findUnserializable(item, fmt.Sprintf("%s[%d]", path, index), seen); problem != "" {
				return problem
			}
		}
		return ""
	case map[string]any:
		for key, item := range typed {
			if problem := findUnserializable(item, path+"."+key, seen); problem != "" {
				return problem
			}
		}
		return ""
	default:
		return path + ": only plain objects are JSON-serializable"
	}
}

/* ------------------------------------------------------------------ */
/* agent 选项解析                                                       */
/* ------------------------------------------------------------------ */

type parsedAgentOptions struct {
	AgentType *string
	Model     *string
	Label     *string
	Phase     *string
	Isolation *string
	Schema    any
	HasSchema bool
	Retries   int
}

func parseAgentOptions(raw any) (parsedAgentOptions, error) {
	options := parsedAgentOptions{}
	if raw == nil {
		return options, nil
	}
	record, ok := raw.(map[string]any)
	if !ok {
		return options, &WorkflowTypeError{Message: "agent(prompt, opts): opts must be an object"}
	}
	stringField := func(key string) (*string, error) {
		value, exists := record[key]
		if !exists {
			return nil, nil
		}
		text, ok := value.(string)
		if !ok {
			return nil, &WorkflowTypeError{Message: "agent opts." + key + " must be a string"}
		}
		return &text, nil
	}
	var err error
	if options.AgentType, err = stringField("agentType"); err != nil {
		return options, err
	}
	if options.Model, err = stringField("model"); err != nil {
		return options, err
	}
	if options.Label, err = stringField("label"); err != nil {
		return options, err
	}
	if options.Phase, err = stringField("phase"); err != nil {
		return options, err
	}
	if options.Isolation, err = stringField("isolation"); err != nil {
		return options, err
	}
	if retriesRaw, exists := record["retries"]; exists {
		number, ok := jsNumber(retriesRaw)
		if !ok || math.IsNaN(number) || math.IsInf(number, 0) {
			return options, &WorkflowTypeError{Message: "agent opts.retries must be a number"}
		}
		clamped := int(math.Floor(number))
		if clamped < 0 {
			clamped = 0
		}
		if clamped > maxRetries {
			clamped = maxRetries
		}
		options.Retries = clamped
	}
	if schemaRaw, exists := record["schema"]; exists {
		data, err := json.Marshal(schemaRaw)
		if err != nil {
			return options, &WorkflowTypeError{Message: "agent opts.schema must be JSON-serializable"}
		}
		var cloned any
		if err := json.Unmarshal(data, &cloned); err != nil {
			return options, &WorkflowTypeError{Message: "agent opts.schema must be JSON-serializable"}
		}
		options.Schema = cloned
		options.HasSchema = true
	}
	return options, nil
}

func agentStartedEvent(id string, options parsedAgentOptions, phase string, currentPhase string) WorkflowEvent {
	event := WorkflowEvent{
		Type:      EventAgentStarted,
		ID:        id,
		Timestamp: nowMs(),
	}
	if options.Label != nil {
		event.Label = *options.Label
	}
	effectivePhase := currentPhase
	if options.Phase != nil {
		effectivePhase = *options.Phase
	}
	if phase != "" {
		effectivePhase = phase
	}
	event.Phase = effectivePhase
	if options.AgentType != nil {
		event.AgentType = *options.AgentType
	}
	if options.Model != nil {
		event.Model = *options.Model
	}
	return event
}

func agentRequest(prompt string, attempt int, options parsedAgentOptions, phase string) WorkflowAgentRequest {
	request := WorkflowAgentRequest{Prompt: prompt, Attempt: attempt}
	if options.AgentType != nil {
		request.AgentType = *options.AgentType
	}
	if options.Model != nil {
		request.Model = *options.Model
	}
	if options.Label != nil {
		request.Label = *options.Label
	}
	if phase != "" {
		request.Phase = phase
	}
	if options.Schema != nil {
		request.Schema = options.Schema
	}
	if options.Isolation != nil {
		request.Isolation = *options.Isolation
	}
	return request
}

func applyDetailToEvent(event *WorkflowEvent, detail *agentDetail, mutex *sync.Mutex) {
	mutex.Lock()
	defer mutex.Unlock()
	if detail.SessionID != "" {
		event.SessionID = detail.SessionID
		if detail.SessionOpenable {
			event.SessionOpenable = true
		}
	}
	if detail.Model != "" {
		event.Model = detail.Model
	}
	if len(detail.ToolCalls) > 0 {
		calls := make([]WorkflowToolCallInfo, len(detail.ToolCalls))
		copy(calls, detail.ToolCalls)
		event.ToolCalls = calls
	}
}

func agentFinishedEvent(id string, usage UsageTotals, detail *agentDetail, mutex *sync.Mutex) WorkflowEvent {
	event := WorkflowEvent{Type: EventAgentFinished, ID: id, Timestamp: nowMs()}
	if hasUsage(usage) {
		copied := usage
		event.Usage = &copied
	}
	applyDetailToEvent(&event, detail, mutex)
	return event
}

func agentFailedEvent(id string, message string, usage UsageTotals, detail *agentDetail, mutex *sync.Mutex) WorkflowEvent {
	event := WorkflowEvent{Type: EventAgentFailed, ID: id, Error: message, Timestamp: nowMs()}
	if hasUsage(usage) {
		copied := usage
		event.Usage = &copied
	}
	applyDetailToEvent(&event, detail, mutex)
	return event
}

func resolveAgentOutcomeValue(outcome WorkflowAgentOutcome, options parsedAgentOptions) (any, error) {
	if !options.HasSchema {
		return outcome.Text, nil
	}
	var structured any
	if outcome.Structured != nil {
		structured = outcome.Structured
	} else {
		extracted, ok := ExtractJSONFromText(outcome.Text)
		if !ok {
			return nil, errors.New("agent outcome did not contain JSON matching the requested schema")
		}
		structured = extracted
	}
	if problems := ValidateAgainstSchema(structured, options.Schema); len(problems) > 0 {
		return nil, errors.New("agent outcome failed schema validation: " + strings.Join(problems, "; "))
	}
	return structured, nil
}

/* ------------------------------------------------------------------ */
/* WorkflowRun                                                         */
/* ------------------------------------------------------------------ */

type budgetWaiter struct {
	done chan struct{}
	err  error
}

// WorkflowRun 是一次执行的完整状态机。
type WorkflowRun struct {
	opts   RunWorkflowOptions
	runId  string
	limits normalizedLimits
	meta   *WorkflowMeta

	mu                sync.Mutex
	emitMu            sync.Mutex
	usage             UsageTotals
	phases            []string
	logs              []string
	currentPhase      string
	agentsReserved    int
	agentsStarted     int
	agentSequence     int
	finished          bool
	cancelledByUser   bool
	budgetError       *WorkflowBudgetError
	aborted           bool
	abortReason       error
	abortCh           chan struct{}
	logsTruncated     bool
	budgetInFlight    int
	maxObservedCost   float64
	maxObservedTokens int
	usageObserved     bool
	budgetWaiters     []*budgetWaiter
	dispatchServed    int
	inFlight          map[chan struct{}]struct{}
	userCancelCh      chan struct{}
	userAborted       bool
	sem               chan struct{}
	budgetCond        *sync.Cond
}

func newWorkflowRun(opts RunWorkflowOptions) (*WorkflowRun, error) {
	if opts.Script == "" {
		// TS: typeof opts?.script !== "string"；Go 的零值空脚本允许运行，
		// 但缺 dispatch 一定是编程错误。
	}
	if opts.Dispatch == nil {
		return nil, errors.New("runWorkflow: opts.dispatch must be a function")
	}
	run := &WorkflowRun{
		opts:         opts,
		runId:        opts.RunID,
		limits:       normalizeLimits(opts.Limits),
		meta:         opts.Meta,
		abortCh:      make(chan struct{}),
		userCancelCh: make(chan struct{}),
		inFlight:     map[chan struct{}]struct{}{},
	}
	if run.runId == "" {
		run.runId = randomUUID()
	}
	if run.meta == nil {
		run.meta = ParseWorkflowMeta(opts.Script)
	}
	run.sem = make(chan struct{}, run.limits.Concurrency)
	run.budgetCond = sync.NewCond(&run.mu)
	if opts.Signal != nil {
		if isClosedChannel(opts.Signal) {
			run.userAborted = true
			run.cancelledByUser = true
			run.aborted = true
			run.abortReason = &WorkflowCancelledError{}
			close(run.abortCh)
			close(run.userCancelCh)
		} else {
			go func() {
				<-opts.Signal
				run.markUserCancelled()
			}()
		}
	}
	return run, nil
}

func (r *WorkflowRun) markUserCancelled() {
	r.mu.Lock()
	if r.userAborted {
		r.mu.Unlock()
		return
	}
	r.userAborted = true
	r.cancelledByUser = true
	reason := error(&WorkflowCancelledError{})
	r.abortLocked(reason)
	r.mu.Unlock()
	close(r.userCancelCh)
}

func (r *WorkflowRun) abortLocked(reason error) {
	if r.aborted {
		return
	}
	r.aborted = true
	r.abortReason = reason
	close(r.abortCh)
	for _, waiter := range r.budgetWaiters {
		waiter.err = reason
		close(waiter.done)
	}
	r.budgetWaiters = nil
	r.budgetCond.Broadcast()
}

func (r *WorkflowRun) emit(event WorkflowEvent) {
	r.mu.Lock()
	finished := r.finished
	r.mu.Unlock()
	if finished {
		return
	}
	r.emitMu.Lock()
	defer r.emitMu.Unlock()
	if r.opts.OnEvent != nil {
		func() {
			defer func() { _ = recover() }()
			r.opts.OnEvent(event)
		}()
	}
	if r.opts.Ledger == nil {
		return
	}
	ledgerEvent := event
	if event.Type == EventAgentProgress && event.OutputDelta != "" {
		// 输出增量只用于实时展示：ledger 只留结构化时间线。只带输出的
		// 进度事件不写行。
		if event.SessionID == "" && event.Model == "" && event.ToolCall == nil {
			return
		}
		ledgerEvent.OutputDelta = ""
	}
	ledgerEvent.RunID = r.runId
	func() {
		defer func() { _ = recover() }()
		r.opts.Ledger.Append(ledgerEvent)
	}()
}

func (r *WorkflowRun) emitLog(message string) {
	r.mu.Lock()
	if len(r.logs) >= maxLogs {
		if !r.logsTruncated {
			r.logsTruncated = true
			marker := fmt.Sprintf("[workflow logs truncated at %d entries]", maxLogs)
			r.logs = append(r.logs, marker)
			r.mu.Unlock()
			r.emit(WorkflowEvent{Type: EventLog, Message: marker, Timestamp: nowMs()})
			return
		}
		r.mu.Unlock()
		return
	}
	text := sliceChars(message, maxLogChars)
	r.logs = append(r.logs, text)
	r.mu.Unlock()
	r.emit(WorkflowEvent{Type: EventLog, Message: text, Timestamp: nowMs()})
}

func (r *WorkflowRun) finalize(status WorkflowRunStatus, result any, errText string) WorkflowRunResult {
	r.emit(WorkflowEvent{Type: EventRunFinished, Status: string(status), Timestamp: nowMs()})
	r.mu.Lock()
	r.finished = true
	usage := r.usage
	phases := append([]string(nil), r.phases...)
	logs := append([]string(nil), r.logs...)
	started := r.agentsStarted
	r.mu.Unlock()
	return WorkflowRunResult{
		RunID:         r.runId,
		Status:        status,
		Result:        result,
		Error:         errText,
		AgentsStarted: started,
		Usage:         usage,
		Phases:        phases,
		Logs:          logs,
	}
}

func (r *WorkflowRun) spentTokensLocked() int {
	return r.usage.PromptTokens + r.usage.CompletionTokens
}

func (r *WorkflowRun) checkBudgetLocked() {
	if r.budgetError != nil {
		return
	}
	message := ""
	if r.limits.BudgetUsd != nil && r.usage.CostUsd >= *r.limits.BudgetUsd {
		message = fmt.Sprintf("workflow budget exceeded: spent $%.4f of $%s budget", r.usage.CostUsd, trimFloat(*r.limits.BudgetUsd))
	} else if r.limits.BudgetTokens != nil && r.spentTokensLocked() >= *r.limits.BudgetTokens {
		message = fmt.Sprintf("workflow token budget exceeded: spent %d of %d tokens", r.spentTokensLocked(), *r.limits.BudgetTokens)
	}
	if message != "" {
		r.budgetError = &WorkflowBudgetError{Message: message}
		r.abortLocked(r.budgetError)
	}
}

func trimFloat(value float64) string {
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%f", value), "0"), ".")
}

func (r *WorkflowRun) assertCanDispatch() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cancelledByUser {
		return &WorkflowCancelledError{}
	}
	r.checkBudgetLocked()
	if r.budgetError != nil {
		return r.budgetError
	}
	return nil
}

// budget reservation gate：派发前预留估算预算，让并发不能把超支放大。
func (r *WorkflowRun) canReserveBudgetLocked() bool {
	if r.budgetInFlight == 0 {
		return true
	}
	if r.limits.BudgetUsd != nil {
		unit := *r.limits.BudgetUsd
		if r.usageObserved {
			unit = r.maxObservedCost
		}
		if unit > 0 && r.usage.CostUsd+float64(r.budgetInFlight+1)*unit > *r.limits.BudgetUsd {
			return false
		}
	}
	if r.limits.BudgetTokens != nil {
		unit := *r.limits.BudgetTokens
		if r.usageObserved {
			unit = r.maxObservedTokens
		}
		if unit > 0 && float64(r.spentTokensLocked()+(r.budgetInFlight+1)*unit) > float64(*r.limits.BudgetTokens) {
			return false
		}
	}
	return true
}

func (r *WorkflowRun) hasBudgetCap() bool {
	return r.limits.BudgetUsd != nil || r.limits.BudgetTokens != nil
}

func (r *WorkflowRun) acquireBudgetReservation() error {
	if !r.hasBudgetCap() {
		return nil
	}
	if err := r.assertCanDispatch(); err != nil {
		return err
	}
	r.mu.Lock()
	if r.aborted {
		reason := r.abortReason
		r.mu.Unlock()
		return reason
	}
	if len(r.budgetWaiters) == 0 && r.canReserveBudgetLocked() {
		r.budgetInFlight++
		r.mu.Unlock()
		return nil
	}
	waiter := &budgetWaiter{done: make(chan struct{})}
	r.budgetWaiters = append(r.budgetWaiters, waiter)
	r.mu.Unlock()
	<-waiter.done
	if waiter.err != nil {
		return waiter.err
	}
	if err := r.assertCanDispatch(); err != nil {
		r.releaseBudgetReservation()
		return err
	}
	return nil
}

func (r *WorkflowRun) releaseBudgetReservation() {
	if !r.hasBudgetCap() {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.budgetInFlight--
	for len(r.budgetWaiters) > 0 && r.canReserveBudgetLocked() {
		waiter := r.budgetWaiters[0]
		r.budgetWaiters = r.budgetWaiters[1:]
		r.budgetInFlight++
		waiter.err = nil
		close(waiter.done)
	}
}

func (r *WorkflowRun) tryAcquireSem() bool {
	select {
	case r.semaphore() <- struct{}{}:
		return true
	default:
		return false
	}
}

func (r *WorkflowRun) semaphore() chan struct{} {
	return r.sem
}

func (r *WorkflowRun) acquireSem() error {
	sem := r.semaphore()
	select {
	case sem <- struct{}{}:
		return nil
	case <-r.abortCh:
		return &WorkflowCancelledError{}
	}
}

func (r *WorkflowRun) releaseSem() {
	select {
	case <-r.semaphore():
	default:
	}
}

func (r *WorkflowRun) phase(title string) {
	r.mu.Lock()
	r.currentPhase = title
	known := false
	for _, existing := range r.phases {
		if existing == title {
			known = true
			break
		}
	}
	if !known && len(r.phases) < maxPhases {
		r.phases = append(r.phases, title)
	}
	r.mu.Unlock()
	r.emit(WorkflowEvent{Type: EventPhase, Title: title, Timestamp: nowMs()})
}

type outputBuffer struct {
	mu      sync.Mutex
	pending string
	timer   *time.Timer
	closed  bool
	emit    func(delta string)
}

func (b *outputBuffer) append(delta string) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.pending += delta
	if b.timer == nil {
		b.timer = time.AfterFunc(outputFlushInterval, func() { b.flush(false) })
	}
	b.mu.Unlock()
}

func (b *outputBuffer) flush(settled bool) {
	b.mu.Lock()
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
	pending := b.pending
	b.pending = ""
	b.mu.Unlock()
	if pending == "" || settled {
		return
	}
	runes := []rune(pending)
	for offset := 0; offset < len(runes); offset += maxOutputDeltaChars {
		end := minInt(offset+maxOutputDeltaChars, len(runes))
		b.emit(string(runes[offset:end]))
	}
}

func (b *outputBuffer) close() {
	b.mu.Lock()
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
	b.closed = true
	b.mu.Unlock()
}

// runAgent 执行一次 agent() 调用（含重试）。它由沙箱桥在自己的 goroutine 里调用。
// releaseTurn 在并发名额/预算预留落定后释放，让脚本里先发起的 agent 仍按调用顺序抢占。
func (r *WorkflowRun) runAgent(prompt any, rawOpts any, releaseTurn func()) (any, error) {
	if releaseTurn != nil {
		defer releaseTurn()
	}
	promptText, ok := prompt.(string)
	if !ok {
		return nil, &WorkflowTypeError{Message: "agent(prompt, opts): prompt must be a string"}
	}
	options, err := parseAgentOptions(rawOpts)
	if err != nil {
		return nil, err
	}
	if err := r.assertCanDispatch(); err != nil {
		return nil, err
	}
	r.mu.Lock()
	if r.agentsReserved >= r.limits.MaxAgents {
		limit := r.limits.MaxAgents
		r.mu.Unlock()
		return nil, &WorkflowLimitError{Message: fmt.Sprintf("workflow agent limit exceeded: maxAgents=%d", limit)}
	}
	r.agentsReserved++
	r.agentSequence++
	seq := r.agentSequence
	currentPhase := r.currentPhase
	r.mu.Unlock()

	id := fmt.Sprintf("agent-%d", seq)
	phase := currentPhase
	if options.Phase != nil {
		phase = *options.Phase
	}

	if !r.tryAcquireSem() {
		if err := r.acquireSem(); err != nil {
			if dispatchErr := r.assertCanDispatch(); dispatchErr != nil {
				return nil, dispatchErr
			}
			return nil, &WorkflowCancelledError{}
		}
	}
	if err := r.acquireBudgetReservation(); err != nil {
		if releaseTurn != nil {
			releaseTurn()
		}
		r.releaseSem()
		if dispatchErr := r.assertCanDispatch(); dispatchErr != nil {
			return nil, dispatchErr
		}
		if err == nil {
			return nil, &WorkflowCancelledError{}
		}
		return nil, err
	}
	if releaseTurn != nil {
		releaseTurn()
	}
	defer func() {
		r.releaseBudgetReservation()
		r.releaseSem()
	}()

	started := false
	var settledFlag atomic.Bool
	var agentUsage UsageTotals
	detail := &agentDetail{}
	var detailMu sync.Mutex

	bookUsage := func(outcome *WorkflowAgentOutcome, callErr error) {
		var reported UsageTotals
		if outcome != nil {
			reported = usageOfOutcome(outcome)
		} else {
			reported = usageOfError(callErr)
		}
		r.mu.Lock()
		r.usage.PromptTokens += reported.PromptTokens
		r.usage.CompletionTokens += reported.CompletionTokens
		r.usage.CostUsd += reported.CostUsd
		agentUsage.PromptTokens += reported.PromptTokens
		agentUsage.CompletionTokens += reported.CompletionTokens
		agentUsage.CostUsd += reported.CostUsd
		r.maxObservedCost = math.Max(r.maxObservedCost, agentUsage.CostUsd)
		r.maxObservedTokens = maxInt(r.maxObservedTokens, agentUsage.PromptTokens+agentUsage.CompletionTokens)
		r.usageObserved = true
		r.checkBudgetLocked()
		r.mu.Unlock()
	}

	output := &outputBuffer{emit: func(delta string) {
		r.emit(WorkflowEvent{Type: EventAgentProgress, ID: id, OutputDelta: delta, Timestamp: nowMs()})
	}}
	flushOutput := func() { output.flush(settledFlag.Load()) }

	report := func(progress WorkflowAgentProgress) {
		r.mu.Lock()
		finished := r.finished
		r.mu.Unlock()
		if !started || settledFlag.Load() || finished {
			return
		}
		sessionID := cleanShortString(progress.SessionID)
		model := cleanShortString(progress.Model)
		var toolCall *WorkflowToolCallInfo
		if progress.ToolCall != nil {
			if cleaned, ok := cleanToolCall(progress.ToolCall.ID, progress.ToolCall.Name, progress.ToolCall.Status); ok {
				toolCall = &cleaned
			}
		}
		structural := sessionID != "" || model != "" || toolCall != nil
		if structural {
			detailMu.Lock()
			absorbDetailFields(detail, progress.SessionID, progress.SessionOpenable, progress.Model, nil)
			if toolCall != nil {
				mergeToolCall(detail, *toolCall)
			}
			detailMu.Unlock()
			event := WorkflowEvent{
				Type:      EventAgentProgress,
				ID:        id,
				SessionID: sessionID,
				Model:     model,
				Timestamp: nowMs(),
			}
			if sessionID != "" && progress.SessionOpenable {
				event.SessionOpenable = true
			}
			if toolCall != nil {
				event.ToolCall = toolCall
			}
			r.emit(event)
		}
		if progress.OutputDelta != "" {
			output.append(progress.OutputDelta)
		}
	}

	budgetErrorValue := func() *WorkflowBudgetError {
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.budgetError
	}
	isAborted := func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.aborted
	}
	isCancelledByUser := func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.cancelledByUser
	}

	failSettled := func(err error) error {
		if err == nil {
			return &WorkflowCancelledError{}
		}
		return err
	}

	for attempt := 1; ; attempt++ {
		if err := r.assertCanDispatch(); err != nil {
			if started && settledFlag.CompareAndSwap(false, true) {
				flushOutput()
				r.emit(agentFailedEvent(id, errorMessage(err), agentUsage, detail, &detailMu))
			}
			return nil, err
		}
		if !started {
			started = true
			r.mu.Lock()
			r.agentsStarted++
			r.mu.Unlock()
			r.emit(agentStartedEvent(id, options, phase, currentPhase))
		}
		request := agentRequest(promptText, attempt, options, phase)

		outcome, callErr := r.opts.Dispatch(request, r.abortCh, report)
		var attemptErr error
		if callErr == nil {
			detailMu.Lock()
			absorbOutcomeDetail(detail, &outcome)
			detailMu.Unlock()
			budgetCrossed := budgetErrorValue() != nil
			bookUsage(&outcome, nil)
			if budgetCrossed {
				flushOutput()
				settledFlag.Store(true)
				r.emit(agentFinishedEvent(id, agentUsage, detail, &detailMu))
				return nil, failSettled(budgetErrorValue())
			}
			value, valueErr := resolveAgentOutcomeValue(outcome, options)
			if valueErr == nil {
				flushOutput()
				settledFlag.Store(true)
				r.emit(agentFinishedEvent(id, agentUsage, detail, &detailMu))
				return value, nil
			}
			attemptErr = valueErr
		} else {
			attemptErr = callErr
		}

		if settledFlag.Load() {
			return nil, attemptErr
		}
		budgetBeforeBooking := budgetErrorValue()
		bookUsage(nil, attemptErr)
		detailMu.Lock()
		absorbErrorDetail(detail, attemptErr)
		detailMu.Unlock()
		if isCancelledByUser() {
			flushOutput()
			settledFlag.Store(true)
			r.emit(agentFailedEvent(id, "workflow run cancelled", agentUsage, detail, &detailMu))
			return nil, &WorkflowCancelledError{}
		}
		if budgetBeforeBooking != nil {
			flushOutput()
			settledFlag.Store(true)
			r.emit(agentFailedEvent(id, budgetBeforeBooking.Message, agentUsage, detail, &detailMu))
			return nil, budgetBeforeBooking
		}
		if attempt <= options.Retries && (!isAborted() || budgetErrorValue() != nil) {
			continue
		}
		flushOutput()
		settledFlag.Store(true)
		r.emit(agentFailedEvent(id, errorMessage(attemptErr), agentUsage, detail, &detailMu))
		return nil, attemptErr
	}
}

// trackedAgent 记录每个 agent() 调用，脚本落定时可以中止并等待脚本没 await
// 的派发。
func (r *WorkflowRun) trackedAgent(prompt any, rawOpts any, order int) (any, error) {
	// 沙箱里 parallel() 的请求按脚本顺序到达；Go 的 goroutine 调度不保序，
	// 这里用到达票号恢复 TS 的同步抢占顺序（先发起的先拿并发名额与预算预留）。
	r.mu.Lock()
	for r.dispatchServed != order && !r.aborted {
		r.budgetCond.Wait()
	}
	r.mu.Unlock()
	var releaseOnce sync.Once
	releaseTurn := func() {
		releaseOnce.Do(func() {
			r.mu.Lock()
			r.dispatchServed++
			r.budgetCond.Broadcast()
			r.mu.Unlock()
		})
	}
	defer releaseTurn()
	done := make(chan struct{})
	r.mu.Lock()
	r.inFlight[done] = struct{}{}
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.inFlight, done)
		r.mu.Unlock()
		close(done)
	}()
	return r.runAgent(prompt, rawOpts, releaseTurn)
}

func (r *WorkflowRun) execute() WorkflowRunResult {
	opts := r.opts
	meta := r.meta
	limits := r.limits

	startedEvent := WorkflowEvent{Type: EventRunStarted, RunID: r.runId, Meta: meta, Timestamp: nowMs()}
	r.emit(startedEvent)

	if r.isUserCancelled() {
		return r.finalize(RunStatusCancelled, nil, "workflow run cancelled")
	}

	scriptBody := StripWorkflowMeta(opts.Script)
	if scanError := ScanWorkflowScript(scriptBody); scanError != "" {
		return r.finalize(RunStatusFailed, nil, "workflow script rejected: "+scanError)
	}

	var argsJSON *string
	if opts.Args != nil {
		data, err := json.Marshal(opts.Args)
		if err != nil {
			return r.finalize(RunStatusFailed, nil, "workflow args must be JSON-serializable")
		}
		text := string(data)
		argsJSON = &text
	}

	if opts.Confirm != nil {
		preview := opts.Script
		if len([]rune(preview)) > scriptPreviewLimit {
			preview = sliceChars(preview, scriptPreviewLimit) + "\n…[truncated]"
		}
		plan := WorkflowPlan{
			Meta:          meta,
			Concurrency:   limits.Concurrency,
			MaxAgents:     limits.MaxAgents,
			BudgetUsd:     limits.BudgetUsd,
			BudgetTokens:  limits.BudgetTokens,
			ScriptPreview: preview,
		}
		type confirmOutcome struct {
			ok  bool
			err error
		}
		confirmedCh := make(chan confirmOutcome, 1)
		go func() {
			ok, err := opts.Confirm(plan)
			confirmedCh <- confirmOutcome{ok: ok, err: err}
		}()
		select {
		case <-r.userCancelCh:
			return r.finalize(RunStatusCancelled, nil, "workflow run cancelled")
		case result := <-confirmedCh:
			if r.isUserCancelled() {
				return r.finalize(RunStatusCancelled, nil, "workflow run cancelled")
			}
			if result.err != nil {
				return r.finalize(RunStatusFailed, nil, "workflow confirm failed: "+result.err.Error())
			}
			if !result.ok {
				return r.finalize(RunStatusRejected, nil, "workflow run rejected at confirmation")
			}
		}
	}

	type scriptOutcome struct {
		value any
		err   error
	}
	scriptDone := make(chan scriptOutcome, 1)
	go func() {
		bridge := WorkflowSandboxBridge{
			Agent: func(prompt string, options any, order int) (any, error) {
				return r.trackedAgent(prompt, options, order)
			},
			Phase:    func(title string) { r.phase(title) },
			Log:      func(message string) { r.emitLog(message) },
			ArgsJSON: argsJSON,
			Budget: WorkflowScriptBudget{
				TotalUsd:    limits.BudgetUsd,
				TotalTokens: limits.BudgetTokens,
				SpentUsd: func() float64 {
					r.mu.Lock()
					defer r.mu.Unlock()
					return r.usage.CostUsd
				},
				SpentTokens: func() int {
					r.mu.Lock()
					defer r.mu.Unlock()
					return r.spentTokensLocked()
				},
			},
		}
		value, err := ExecuteWorkflowScript(scriptBody, bridge, ExecuteWorkflowScriptOptions{
			Signal:        r.userCancelCh,
			SyncTimeoutMs: opts.SyncTimeoutMs,
			WallTimeoutMs: opts.WallTimeoutMs,
		})
		if err != nil {
			var timeoutErr *WorkflowScriptTimeoutError
			if errors.As(err, &timeoutErr) {
				r.mu.Lock()
				r.abortLocked(timeoutErr)
				r.mu.Unlock()
			}
		}
		scriptDone <- scriptOutcome{value: value, err: err}
	}()

	var outcome scriptOutcome
	cancelled := false
	select {
	case <-r.userCancelCh:
		cancelled = true
	case outcome = <-scriptDone:
	}

	// 脚本已落定（返回、抛错、超时）或用户取消：中止仍在飞的派发——包括脚本
	// 没 await 的——并给一个有界的宽限期让用量/事件入账。
	r.mu.Lock()
	if !r.aborted {
		r.abortLocked(&WorkflowCancelledError{Message: "workflow script settled; aborting unawaited agent dispatch"})
	}
	inflight := make([]chan struct{}, 0, len(r.inFlight))
	for done := range r.inFlight {
		inflight = append(inflight, done)
	}
	r.mu.Unlock()
	if len(inflight) > 0 {
		allDone := make(chan struct{})
		go func() {
			for _, done := range inflight {
				<-done
			}
			close(allDone)
		}()
		select {
		case <-allDone:
		case <-time.After(settleGrace):
			r.emitLog(fmt.Sprintf(
				"workflow finalize gave up waiting for %d in-flight agent dispatch(es) after %dms; any later usage from them is not booked",
				len(inflight), settleGrace.Milliseconds(),
			))
		}
	}

	if cancelled || r.isUserCancelled() {
		return r.finalize(RunStatusCancelled, nil, "workflow run cancelled")
	}
	if outcome.err != nil {
		return r.finalize(RunStatusFailed, nil, errorMessage(outcome.err))
	}
	if outcome.value == nil {
		return r.finalize(RunStatusCompleted, nil, "")
	}
	if problem := findUnserializable(outcome.value, "result", map[any]struct{}{}); problem != "" {
		return r.finalize(RunStatusFailed, nil, "workflow result is not serializable: "+problem)
	}
	data, err := json.Marshal(outcome.value)
	if err != nil {
		return r.finalize(RunStatusFailed, nil, "workflow result is not serializable: "+err.Error())
	}
	var normalized any
	if err := json.Unmarshal(data, &normalized); err != nil {
		return r.finalize(RunStatusFailed, nil, "workflow result is not serializable: "+err.Error())
	}
	return r.finalize(RunStatusCompleted, normalized, "")
}

func (r *WorkflowRun) isUserCancelled() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cancelledByUser
}

// RunWorkflow 让脚本对着宿主派发端口执行一次 workflow。
func RunWorkflow(opts RunWorkflowOptions) (WorkflowRunResult, error) {
	run, err := newWorkflowRun(opts)
	if err != nil {
		return WorkflowRunResult{}, err
	}
	return run.execute(), nil
}

func nowMs() int64 { return time.Now().UnixMilli() }

func randomUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("fallback-%d", time.Now().UnixNano())
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%s-%s-%s-%s-%s",
		hex.EncodeToString(b[0:4]),
		hex.EncodeToString(b[4:6]),
		hex.EncodeToString(b[6:8]),
		hex.EncodeToString(b[8:10]),
		hex.EncodeToString(b[10:16]),
	)
}
