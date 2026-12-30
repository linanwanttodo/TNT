// MeetingRoom 引擎：轮次调度、只同步正文、共享看板、预算与停止链。
// 与表面无关；宿主注入 MemberRunner 并渲染快照/事件。
// 轮次流程：broadcast（宿主主题或指令）→ 成员并行工作 → 正文进入房间 → 可选互评 → 总结。
// 来源：core/meeting/room.ts
package meeting

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

// MeetingContextChars 是成员单次上下文里会议转录的字符上限。
const MeetingContextChars = 24000

// MeetingContextMessageChars 是共享转录中单条消息正文的截断长度。
const MeetingContextMessageChars = 4000

var nextIDCounter atomic.Int64

func nextID(prefix string) string {
	return fmt.Sprintf("%s-%d", prefix, nextIDCounter.Add(1))
}

// MeetingRoomMemberOption 是构造房间时的成员规格。
type MeetingRoomMemberOption struct {
	ID           string
	Name         string
	Role         string
	Kind         MemberKind
	KernelID     string
	KernelName   string
	WorktreePath string
	Branch       string
}

// MeetingRoomOptions 是 MeetingRoom 构造选项。
type MeetingRoomOptions struct {
	Topic     string
	Members   []MeetingRoomMemberOption
	Runner    MemberRunner
	MaxRounds *int
	MaxUsd    *float64
	MaxTokens *int
	Now       func() int64
}

type pendingPermission struct {
	request MeetingPermissionRequest
	resolve chan *string
}

type roomListener struct {
	id int
	fn func(MeetingEvent)
}

// MeetingRoom 是会议房间。
type MeetingRoom struct {
	mu   sync.Mutex
	opts MeetingRoomOptions

	runner MemberRunner
	now    func() int64

	listeners      []roomListener
	nextListenerID int
	controllers    map[string]context.CancelFunc
	processLogs    map[string]string
	pendingPerms   map[string]*pendingPermission
	permOrder      []string

	phase    MeetingPhase
	round    int
	members  []MeetingMember
	messages []MeetingMessage
	board    MeetingBoard
	budget   MeetingBudget
	stopped  bool
}

func cloneValue[T any](value T) T {
	b, err := json.Marshal(value)
	if err != nil {
		return value
	}
	var out T
	if err := json.Unmarshal(b, &out); err != nil {
		return value
	}
	return out
}

// NewMeetingRoom 创建会议房间；成员为空时报错（与 TS 构造器一致）。
func NewMeetingRoom(options MeetingRoomOptions) (*MeetingRoom, error) {
	if len(options.Members) == 0 {
		return nil, errors.New("A meeting needs at least one member")
	}
	now := options.Now
	if now == nil {
		now = func() int64 { return time.Now().UnixMilli() }
	}
	members := make([]MeetingMember, 0, len(options.Members))
	for _, m := range options.Members {
		members = append(members, MeetingMember{
			ID:           m.ID,
			Name:         m.Name,
			Role:         m.Role,
			Status:       MemberStatusIdle,
			RoundsSpoken: 0,
			Kind:         m.Kind,
			KernelID:     m.KernelID,
			KernelName:   m.KernelName,
			WorktreePath: m.WorktreePath,
			Branch:       m.Branch,
		})
	}
	maxRounds := 6
	if options.MaxRounds != nil {
		maxRounds = *options.MaxRounds
	}
	room := &MeetingRoom{
		opts:         options,
		runner:       options.Runner,
		now:          now,
		controllers:  map[string]context.CancelFunc{},
		processLogs:  map[string]string{},
		pendingPerms: map[string]*pendingPermission{},
		phase:        MeetingPhaseIdle,
		round:        0,
		members:      members,
		messages:     []MeetingMessage{},
		board: MeetingBoard{
			Goal:      options.Topic,
			Findings:  []string{},
			Decisions: []string{},
			Todos:     []string{},
		},
		budget: MeetingBudget{
			MaxRounds: maxRounds,
			MaxUsd:    options.MaxUsd,
			MaxTokens: options.MaxTokens,
		},
	}
	return room, nil
}

// On 订阅房间事件，返回取消订阅函数。
func (r *MeetingRoom) On(listener func(MeetingEvent)) func() {
	r.mu.Lock()
	r.nextListenerID++
	id := r.nextListenerID
	r.listeners = append(r.listeners, roomListener{id: id, fn: listener})
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		for i, entry := range r.listeners {
			if entry.id == id {
				r.listeners = append(r.listeners[:i], r.listeners[i+1:]...)
				return
			}
		}
	}
}

func (r *MeetingRoom) emit(event MeetingEvent) {
	r.mu.Lock()
	listeners := make([]func(MeetingEvent), 0, len(r.listeners))
	for _, entry := range r.listeners {
		listeners = append(listeners, entry.fn)
	}
	r.mu.Unlock()
	for _, listener := range listeners {
		listener(event)
	}
}

// Snapshot 返回房间的深拷贝快照。
func (r *MeetingRoom) Snapshot() MeetingSnapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	return cloneValue(MeetingSnapshot{
		Topic:    r.opts.Topic,
		Phase:    r.phase,
		Round:    r.round,
		Members:  r.members,
		Messages: r.messages,
		Board:    r.board,
		Budget:   r.budget,
	})
}

// ProcessLogOf 返回某成员的过程日志（从不进入同步上下文）。
func (r *MeetingRoom) ProcessLogOf(memberID string) (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	log, ok := r.processLogs[memberID]
	return log, ok
}

// PendingPermissionRequests 返回等待宿主回答的权限问题（按请求顺序）。
func (r *MeetingRoom) PendingPermissionRequests() []MeetingPermissionRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]MeetingPermissionRequest, 0, len(r.pendingPerms))
	for _, id := range r.permOrder {
		if pending, ok := r.pendingPerms[id]; ok {
			out = append(out, cloneValue(pending.request))
		}
	}
	return out
}

// ResolvePermission 回答一个转发的权限问题；optionID 为 nil 表示拒绝。
// 未知请求或未知选项返回 false，防止过期表面批准它从未见过的东西。
func (r *MeetingRoom) ResolvePermission(requestID string, optionID *string) bool {
	r.mu.Lock()
	pending, ok := r.pendingPerms[requestID]
	if !ok {
		r.mu.Unlock()
		return false
	}
	if optionID != nil {
		valid := false
		for _, option := range pending.request.Options {
			if option.ID == *optionID {
				valid = true
				break
			}
		}
		if !valid {
			r.mu.Unlock()
			return false
		}
	}
	delete(r.pendingPerms, requestID)
	for i, id := range r.permOrder {
		if id == requestID {
			r.permOrder = append(r.permOrder[:i], r.permOrder[i+1:]...)
			break
		}
	}
	r.mu.Unlock()

	pending.resolve <- cloneStringPtr(optionID)
	r.emit(MeetingEvent{Type: "permissionResolved", RequestID: requestID, OptionID: cloneStringPtr(optionID)})
	return true
}

func cloneStringPtr(s *string) *string {
	if s == nil {
		return nil
	}
	v := *s
	return &v
}

func (r *MeetingRoom) requestPermission(ctx context.Context, memberID string, ask MeetingPermissionAsk) *string {
	if ctx.Err() != nil {
		return nil
	}
	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		return nil
	}
	request := MeetingPermissionRequest{
		ID:       nextID("perm"),
		MemberID: memberID,
		Title:    ask.Title,
		Detail:   ask.Detail,
		Options:  ask.Options,
	}
	pending := &pendingPermission{request: request, resolve: make(chan *string, 1)}
	r.pendingPerms[request.ID] = pending
	r.permOrder = append(r.permOrder, request.ID)
	r.mu.Unlock()

	r.emit(MeetingEvent{Type: "permission", Request: ptrClone(request)})

	select {
	case <-ctx.Done():
		r.mu.Lock()
		_, stillPending := r.pendingPerms[request.ID]
		if stillPending {
			delete(r.pendingPerms, request.ID)
			for i, id := range r.permOrder {
				if id == request.ID {
					r.permOrder = append(r.permOrder[:i], r.permOrder[i+1:]...)
					break
				}
			}
		}
		r.mu.Unlock()
		if stillPending {
			r.emit(MeetingEvent{Type: "permissionResolved", RequestID: request.ID, OptionID: nil})
		}
		return nil
	case optionID := <-pending.resolve:
		return optionID
	}
}

func ptrClone[T any](value T) *T {
	c := cloneValue(value)
	return &c
}

// ContextLedgerEntry 是成员同步上下文字节数的一条账目。
type ContextLedgerEntry struct {
	MemberID    string `json:"memberId"`
	SyncedBytes int    `json:"syncedBytes"`
}

// ContextLedger 返回每位成员收到新指令时的同步上下文字节数（不含过程日志）。
func (r *MeetingRoom) ContextLedger(instruction string) []ContextLedgerEntry {
	r.mu.Lock()
	members := cloneValue(r.members)
	r.mu.Unlock()
	out := make([]ContextLedgerEntry, 0, len(members))
	for _, member := range members {
		out = append(out, ContextLedgerEntry{
			MemberID:    member.ID,
			SyncedBytes: len(r.ContextFor(member, instruction)),
		})
	}
	return out
}

// ContextFor 构造成员单次收到的精确上下文：看板 + 已同步正文。
func (r *MeetingRoom) ContextFor(member MeetingMember, instruction string) string {
	r.mu.Lock()
	board := r.board
	messages := append([]MeetingMessage(nil), r.messages...)
	members := append([]MeetingMember(nil), r.members...)
	r.mu.Unlock()

	boardLines := []string{"Goal: " + board.Goal}
	for _, f := range board.Findings {
		boardLines = append(boardLines, "Finding: "+f)
	}
	for _, d := range board.Decisions {
		boardLines = append(boardLines, "Decision: "+d)
	}
	for _, t := range board.Todos {
		boardLines = append(boardLines, "Todo: "+t)
	}
	boardText := strings.Join(boardLines, "\n")

	entries := make([]string, 0, len(messages))
	for _, m := range messages {
		author := m.AuthorID
		if m.AuthorID == "host" {
			author = "Host"
		} else {
			for _, x := range members {
				if x.ID == m.AuthorID {
					author = x.Name
					break
				}
			}
		}
		body := m.Body
		if utf8.RuneCountInString(body) > MeetingContextMessageChars {
			runes := []rune(body)
			body = string(runes[:MeetingContextMessageChars]) + "…"
		}
		entries = append(entries, fmt.Sprintf("[round %d %s] %s: %s", m.Round, m.Phase, author, body))
	}

	// 最新消息最重要，且每轮每人都收整段上下文，因此预算耗尽时丢弃更旧的消息。
	kept := []string{}
	used := 0
	for index := len(entries) - 1; index >= 0; index-- {
		entry := entries[index]
		if used+utf8.RuneCountInString(entry) > MeetingContextChars {
			break
		}
		kept = append([]string{entry}, kept...)
		used += utf8.RuneCountInString(entry) + 2
	}
	omitted := len(entries) - len(kept)
	transcriptParts := []string{}
	if omitted > 0 {
		suffix := "s"
		if omitted == 1 {
			suffix = ""
		}
		transcriptParts = append(transcriptParts, fmt.Sprintf("[%d earlier message%s omitted]", omitted, suffix))
	}
	transcriptParts = append(transcriptParts, kept...)
	transcript := strings.Join(transcriptParts, "\n\n")

	header := fmt.Sprintf("You are %s (%s) in a meeting room. Other members see only the conclusion body you return, never your tool calls or command output. Keep the body to conclusions, evidence summaries and open questions. Pin board items with lines starting FINDING:, DECISION: or TODO:.", member.Name, member.Role)
	if member.WorktreePath != "" {
		branch := member.Branch
		if branch == "" {
			branch = "unknown"
		}
		header += fmt.Sprintf(" Your writable checkout is %s (branch %s); write only inside it. Merging back needs the host's confirmation, so report what you changed in your body.", member.WorktreePath, branch)
	}
	parts := []string{header, "## Board\n" + boardText}
	if transcript != "" {
		parts = append(parts, "## Meeting so far\n"+transcript)
	}
	parts = append(parts, "## Your task this round\n"+instruction)
	return strings.Join(parts, "\n\n")
}

func (r *MeetingRoom) setPhase(phase MeetingPhase) {
	r.mu.Lock()
	r.phase = phase
	round := r.round
	r.mu.Unlock()
	r.emit(MeetingEvent{Type: "phase", Phase: phase, Round: round})
}

func (r *MeetingRoom) post(authorID, body string, phase MeetingPhase) MeetingMessage {
	r.mu.Lock()
	round := r.round
	r.mu.Unlock()

	message := MeetingMessage{
		ID:       nextID("msg"),
		Round:    round,
		Phase:    phase,
		AuthorID: authorID,
		Body:     CapBody(strings.TrimSpace(body)),
		Mentions: r.parseMentionsSnapshot(body),
		TS:       r.now(),
	}

	r.mu.Lock()
	r.messages = append(r.messages, message)
	changed := r.absorbBoardMarkersLocked(&message)
	boardSnapshot := cloneValue(r.board)
	r.mu.Unlock()

	r.emit(MeetingEvent{Type: "message", Message: ptrClone(message)})
	if changed {
		r.emit(MeetingEvent{Type: "board", Board: &boardSnapshot})
	}
	return message
}

func (r *MeetingRoom) parseMentionsSnapshot(text string) []string {
	r.mu.Lock()
	members := append([]MeetingMember(nil), r.members...)
	r.mu.Unlock()
	return ParseMentions(text, members)
}

var boardMarkerPattern = regexp.MustCompile(`(?i)^\s*(FINDING|DECISION|TODO):\s*(.+)$`)

// absorbBoardMarkersLocked 吸收 FINDING/DECISION/TODO 行标记；调用方需持有锁。
func (r *MeetingRoom) absorbBoardMarkersLocked(message *MeetingMessage) bool {
	changed := false
	for _, line := range strings.Split(message.Body, "\n") {
		match := boardMarkerPattern.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		var bucket *[]string
		switch strings.ToUpper(match[1]) {
		case "FINDING":
			bucket = &r.board.Findings
		case "DECISION":
			bucket = &r.board.Decisions
		default:
			bucket = &r.board.Todos
		}
		item := strings.TrimSpace(match[2])
		if item == "" {
			continue
		}
		exists := false
		for _, existing := range *bucket {
			if existing == item {
				exists = true
				break
			}
		}
		if !exists {
			*bucket = append(*bucket, item)
			changed = true
		}
	}
	return changed
}

func (r *MeetingRoom) budgetExhausted() (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.round >= r.budget.MaxRounds {
		return fmt.Sprintf("round limit reached (%d)", r.budget.MaxRounds), true
	}
	if r.budget.MaxUsd != nil && r.budget.SpentUsd >= *r.budget.MaxUsd {
		return fmt.Sprintf("budget reached ($%.2f of $%v)", r.budget.SpentUsd, *r.budget.MaxUsd), true
	}
	if r.budget.MaxTokens != nil && r.budget.SpentTokens >= *r.budget.MaxTokens {
		return fmt.Sprintf("token budget reached (%d of %d)", r.budget.SpentTokens, *r.budget.MaxTokens), true
	}
	return "", false
}

func (r *MeetingRoom) beginRound() bool {
	if reason, exhausted := r.budgetExhausted(); exhausted {
		r.post("system", fmt.Sprintf("Meeting paused: %s.", reason), MeetingPhaseIdle)
		return false
	}
	r.mu.Lock()
	stopped := r.stopped
	if !stopped {
		r.round++
	}
	r.mu.Unlock()
	return !stopped
}

func (r *MeetingRoom) dispatch(targets []int, instruction string, phase MeetingPhase) {
	r.setPhase(phase)

	type dispatchOutcome struct {
		idx      int
		skipped  bool
		memberID string
		name     string
		result   MemberRunResult
		err      error
		aborted  bool
	}
	outcomes := make([]dispatchOutcome, len(targets))
	var wg sync.WaitGroup
	for i, idx := range targets {
		wg.Add(1)
		go func(i, idx int) {
			defer wg.Done()
			r.mu.Lock()
			if r.stopped {
				r.mu.Unlock()
				outcomes[i] = dispatchOutcome{skipped: true}
				return
			}
			member := &r.members[idx]
			ctx, cancel := context.WithCancel(context.Background())
			r.controllers[member.ID] = cancel
			member.Status = MemberStatusWorking
			member.Failure = ""
			workingSnapshot := cloneValue(*member)
			memberID := member.ID
			name := member.Name
			r.mu.Unlock()

			r.emit(MeetingEvent{Type: "member", Member: &workingSnapshot})

			prompt := r.ContextFor(workingSnapshot, instruction)
			runCtx := &MemberRunContext{
				RequestPermission: func(ask MeetingPermissionAsk) *string {
					return r.requestPermission(ctx, memberID, ask)
				},
			}
			result, err := r.runner(ctx, cloneValue(workingSnapshot), prompt, runCtx)
			aborted := ctx.Err() != nil || r.isStopped()
			cancel()
			r.mu.Lock()
			delete(r.controllers, memberID)
			r.mu.Unlock()
			outcomes[i] = dispatchOutcome{
				idx:      idx,
				memberID: memberID,
				name:     name,
				result:   result,
				err:      err,
				aborted:  aborted,
			}
		}(i, idx)
	}
	wg.Wait()

	for _, outcome := range outcomes {
		if outcome.skipped {
			continue
		}
		if outcome.err == nil {
			r.mu.Lock()
			current := &r.members[outcome.idx]
			if outcome.result.SessionID != "" {
				current.SessionID = outcome.result.SessionID
			}
			if outcome.result.ProcessLog != "" {
				r.processLogs[outcome.memberID] += outcome.result.ProcessLog
			}
			if outcome.result.Usage != nil {
				if outcome.result.Usage.Tokens != 0 {
					r.budget.SpentTokens += outcome.result.Usage.Tokens
				}
				if outcome.result.Usage.USD != 0 {
					r.budget.SpentUsd += outcome.result.Usage.USD
				}
			}
			budgetSnapshot := cloneValue(r.budget)
			if outcome.aborted {
				current.Status = MemberStatusStopped
			} else {
				current.Status = MemberStatusReported
				current.RoundsSpoken++
			}
			r.mu.Unlock()

			r.emit(MeetingEvent{Type: "budget", Budget: &budgetSnapshot})
			if !outcome.aborted {
				r.post(outcome.memberID, outcome.result.Body, phase)
			}
			r.mu.Lock()
			finalSnapshot := cloneValue(r.members[outcome.idx])
			r.mu.Unlock()
			r.emit(MeetingEvent{Type: "member", Member: &finalSnapshot})
			continue
		}

		r.mu.Lock()
		current := &r.members[outcome.idx]
		if outcome.aborted {
			current.Status = MemberStatusStopped
		} else {
			current.Status = MemberStatusFailed
			current.Failure = outcome.err.Error()
		}
		failed := current.Status == MemberStatusFailed
		failure := current.Failure
		r.mu.Unlock()
		if failed {
			r.post("system", fmt.Sprintf("%s failed: %s", outcome.name, failure), phase)
		}
		r.mu.Lock()
		finalSnapshot := cloneValue(r.members[outcome.idx])
		r.mu.Unlock()
		r.emit(MeetingEvent{Type: "member", Member: &finalSnapshot})
	}

	if !r.isStopped() {
		r.setPhase(MeetingPhaseIdle)
	}
}

// Start 开始会议：广播主题，成员工作并汇报。
func (r *MeetingRoom) Start() error {
	if !r.beginRound() {
		return nil
	}
	r.post("host", r.opts.Topic, MeetingPhaseBroadcast)
	all := make([]int, len(r.members))
	for i := range r.members {
		all[i] = i
	}
	r.dispatch(all, "Work on the goal from your role's perspective, then report your conclusion body.", MeetingPhaseReport)
	return nil
}

func (r *MeetingRoom) isStopped() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stopped
}

func (r *MeetingRoom) targetsForMentions(mentions []string) []int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(mentions) == 0 {
		all := make([]int, len(r.members))
		for i := range r.members {
			all[i] = i
		}
		return all
	}
	mentionSet := map[string]bool{}
	for _, id := range mentions {
		mentionSet[id] = true
	}
	targets := []int{}
	for i, m := range r.members {
		if mentionSet[m.ID] {
			targets = append(targets, i)
		}
	}
	return targets
}

// HostSay 是宿主插话：@mention 只发给被点名的成员，没有 mention 则全员一轮。
func (r *MeetingRoom) HostSay(text string) error {
	if r.isStopped() {
		return errors.New("Meeting is stopped")
	}
	mentions := r.parseMentionsSnapshot(text)
	if !r.beginRound() {
		r.post("host", text, MeetingPhaseBroadcast)
		return nil
	}
	r.post("host", text, MeetingPhaseBroadcast)
	targets := r.targetsForMentions(mentions)
	r.dispatch(targets, text, MeetingPhaseReport)
	return nil
}

// Review 让每个成员互评其他人的最新汇报。
func (r *MeetingRoom) Review() error {
	if !r.beginRound() {
		return nil
	}
	all := make([]int, len(r.members))
	for i := range r.members {
		all[i] = i
	}
	r.dispatch(all, "Review the other members' reports above. Challenge weak evidence, name disagreements explicitly, and confirm what holds. Report only your review conclusions.", MeetingPhaseReview)
	return nil
}

// Summarize 由一名成员（默认第一位）总结，然后会议进入 done。
func (r *MeetingRoom) Summarize(memberID string) error {
	if !r.beginRound() {
		return nil
	}
	r.mu.Lock()
	target := 0
	for i, m := range r.members {
		if m.ID == memberID {
			target = i
			break
		}
	}
	r.mu.Unlock()
	r.dispatch([]int{target}, "Summarize the meeting: what was decided, what remains open, and the next actions with owners. Pin final items with DECISION: and TODO: lines.", MeetingPhaseSummary)
	if !r.isStopped() {
		r.setPhase(MeetingPhaseDone)
	}
	return nil
}

// StopMember 停止某个成员当前运行；会议继续。
func (r *MeetingRoom) StopMember(memberID string) {
	r.mu.Lock()
	cancel := r.controllers[memberID]
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Stop 停止整个会议：中止所有在飞成员。
func (r *MeetingRoom) Stop() {
	r.mu.Lock()
	r.stopped = true
	requestIDs := append([]string(nil), r.permOrder...)
	r.mu.Unlock()
	for _, requestID := range requestIDs {
		r.ResolvePermission(requestID, nil)
	}
	r.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(r.controllers))
	for _, cancel := range r.controllers {
		cancels = append(cancels, cancel)
	}
	r.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	r.mu.Lock()
	for i := range r.members {
		if r.members[i].Status == MemberStatusWorking {
			r.members[i].Status = MemberStatusStopped
		}
	}
	r.mu.Unlock()
	r.setPhase(MeetingPhaseStopped)
}
