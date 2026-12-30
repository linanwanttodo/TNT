// CLI 唯一的会议房间宿主：默认后台跑一轮（斜杠命令只返回一次性字符串），
// 报告累积在房间里，`/meeting status` 打印尚未展示的正文；`--wait` 回到等待模式。
// 房间本身（报价、面板、预算、停止链、权限转发）用本地最小实现补齐，
// 待 core/meeting（14.1）落盘后改为直接使用其 MeetingRoom。
//
// 来源：extensions/cli/src/meeting/host.ts
package meeting

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// KernelConfig 是外部 agent 内核的配置。
type KernelConfig struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Command string            `json:"command"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	Source  string            `json:"source,omitempty"`
}

// MeetingMessage / board / budget / snapshot 是房间对外的视图。
type MeetingMessage struct {
	ID       string   `json:"id"`
	Round    int      `json:"round"`
	Phase    string   `json:"phase"`
	AuthorID string   `json:"authorId"`
	Body     string   `json:"body"`
	Mentions []string `json:"mentions"`
	Ts       int64    `json:"ts"`
}

type MeetingBoard struct {
	Goal      string   `json:"goal"`
	Findings  []string `json:"findings"`
	Decisions []string `json:"decisions"`
	Todos     []string `json:"todos"`
}

type MeetingBudget struct {
	MaxRounds   int      `json:"maxRounds"`
	MaxUsd      *float64 `json:"maxUsd,omitempty"`
	MaxTokens   *int     `json:"maxTokens,omitempty"`
	SpentUsd    float64  `json:"spentUsd"`
	SpentTokens int      `json:"spentTokens"`
}

type MeetingPermissionRequest struct {
	ID       string             `json:"id"`
	MemberID string             `json:"memberId"`
	Title    string             `json:"title"`
	Detail   string             `json:"detail,omitempty"`
	Options  []PermissionOption `json:"options"`
}

type MeetingSnapshot struct {
	Topic    string           `json:"topic"`
	Phase    string           `json:"phase"`
	Round    int              `json:"round"`
	Members  []MeetingMember  `json:"members"`
	Messages []MeetingMessage `json:"messages"`
	Board    MeetingBoard     `json:"board"`
	Budget   MeetingBudget    `json:"budget"`
}

const (
	maxBodyBytes               = 16 * 1024
	meetingContextChars        = 24_000
	meetingContextMessageChars = 4_000
)

var boardMarker = regexp.MustCompile(`(?i)^\s*(FINDING|DECISION|TODO):\s*(.+)$`)

func capBody(body string) string {
	if len(body) <= maxBodyBytes {
		return body
	}
	end := maxBodyBytes
	for end > 0 && (body[end]&0xc0) == 0x80 {
		end--
	}
	return body[:end] + fmt.Sprintf("\n[body truncated at %d bytes; full text stays in the member session]", maxBodyBytes)
}

func parseMentions(text string, members []MeetingMember) []string {
	lower := strings.ToLower(text)
	var found []string
	for _, member := range members {
		needle := "@" + strings.ToLower(member.Name)
		search := 0
		for {
			index := strings.Index(lower[search:], needle)
			if index < 0 {
				break
			}
			end := search + index + len(needle)
			if end >= len(text) {
				found = append(found, member.ID)
				break
			}
			next := rune(text[end])
			if !(unicode.IsLetter(next) || unicode.IsDigit(next) || next == '_' || next == '-') {
				found = append(found, member.ID)
				break
			}
			search = end
		}
	}
	return found
}

// MeetingRoomOptions 是本地房间的构造参数。
type MeetingRoomOptions struct {
	Topic     string
	Members   []MeetingMember
	Runner    MemberRunner
	MaxRounds int
	MaxUsd    *float64
	MaxTokens *int
}

type pendingPermission struct {
	request MeetingPermissionRequest
	resolve chan string
}

// meetingRoom 是本地最小会议房间。
type meetingRoom struct {
	options  MeetingRoomOptions
	runner   MemberRunner
	mu       sync.Mutex
	phase    string
	round    int
	members  []MeetingMember
	messages []MeetingMessage
	board    MeetingBoard
	budget   MeetingBudget
	stopped  bool
	msgSeq   int
	permSeq  int
	logs     map[string]string
	pending  map[string]*pendingPermission
	cancels  map[string]context.CancelFunc
}

func newMeetingRoom(options MeetingRoomOptions) (*meetingRoom, error) {
	if len(options.Members) == 0 {
		return nil, errors.New("A meeting needs at least one member")
	}
	members := make([]MeetingMember, len(options.Members))
	for i, member := range options.Members {
		members[i] = member
		members[i].Status = "idle"
		members[i].RoundsSpoken = 0
	}
	maxRounds := options.MaxRounds
	if maxRounds == 0 {
		maxRounds = DefaultMaxRounds
	}
	return &meetingRoom{
		options: options,
		runner:  options.Runner,
		phase:   "idle",
		members: members,
		board:   MeetingBoard{Goal: options.Topic, Findings: []string{}, Decisions: []string{}, Todos: []string{}},
		budget:  MeetingBudget{MaxRounds: maxRounds, MaxUsd: options.MaxUsd, MaxTokens: options.MaxTokens},
		logs:    map[string]string{},
		pending: map[string]*pendingPermission{},
		cancels: map[string]context.CancelFunc{},
	}, nil
}

func (r *meetingRoom) snapshot() MeetingSnapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	members := append([]MeetingMember(nil), r.members...)
	messages := append([]MeetingMessage(nil), r.messages...)
	board := MeetingBoard{
		Goal:      r.board.Goal,
		Findings:  append([]string(nil), r.board.Findings...),
		Decisions: append([]string(nil), r.board.Decisions...),
		Todos:     append([]string(nil), r.board.Todos...),
	}
	budget := r.budget
	return MeetingSnapshot{Topic: r.options.Topic, Phase: r.phase, Round: r.round, Members: members, Messages: messages, Board: board, Budget: budget}
}

func (r *meetingRoom) processLogOf(memberID string) (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	value, ok := r.logs[memberID]
	return value, ok
}

func (r *meetingRoom) pendingPermissionRequests() []MeetingPermissionRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	requests := make([]MeetingPermissionRequest, 0, len(r.pending))
	for _, entry := range r.pending {
		requests = append(requests, entry.request)
	}
	return requests
}

func (r *meetingRoom) resolvePermission(requestID string, optionID *string) bool {
	r.mu.Lock()
	entry := r.pending[requestID]
	if entry == nil {
		r.mu.Unlock()
		return false
	}
	if optionID != nil {
		valid := false
		for _, option := range entry.request.Options {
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
	delete(r.pending, requestID)
	r.mu.Unlock()
	value := ""
	if optionID != nil {
		value = *optionID
	}
	select {
	case entry.resolve <- value:
	default:
	}
	return true
}

func (r *meetingRoom) requestPermission(ctx context.Context, member MeetingMember, ask PermissionAsk) string {
	r.mu.Lock()
	if r.stopped || ctx.Err() != nil {
		r.mu.Unlock()
		return ""
	}
	r.permSeq++
	id := fmt.Sprintf("perm-%d", r.permSeq)
	request := MeetingPermissionRequest{ID: id, MemberID: member.ID, Title: ask.Title, Detail: ask.Detail, Options: ask.Options}
	entry := &pendingPermission{request: request, resolve: make(chan string, 1)}
	r.pending[id] = entry
	r.mu.Unlock()
	select {
	case value := <-entry.resolve:
		return value
	case <-ctx.Done():
		r.mu.Lock()
		delete(r.pending, id)
		r.mu.Unlock()
		return ""
	}
}

func (r *meetingRoom) post(authorID, body, phase string) {
	r.mu.Lock()
	r.msgSeq++
	message := MeetingMessage{
		ID: fmt.Sprintf("msg-%d", r.msgSeq), Round: r.round, Phase: phase, AuthorID: authorID,
		Body: capBody(strings.TrimSpace(body)), Mentions: parseMentions(body, r.members), Ts: time.Now().UnixMilli(),
	}
	r.messages = append(r.messages, message)
	for _, line := range strings.Split(message.Body, "\n") {
		match := boardMarker.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		item := strings.TrimSpace(match[2])
		if item == "" {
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
		duplicate := false
		for _, existing := range *bucket {
			if existing == item {
				duplicate = true
				break
			}
		}
		if !duplicate {
			*bucket = append(*bucket, item)
		}
	}
	r.mu.Unlock()
}

func (r *meetingRoom) setPhase(phase string) {
	r.mu.Lock()
	r.phase = phase
	r.mu.Unlock()
}

func (r *meetingRoom) contextFor(member MeetingMember, instruction string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var boardLines []string
	boardLines = append(boardLines, "Goal: "+r.board.Goal)
	for _, f := range r.board.Findings {
		boardLines = append(boardLines, "Finding: "+f)
	}
	for _, d := range r.board.Decisions {
		boardLines = append(boardLines, "Decision: "+d)
	}
	for _, t := range r.board.Todos {
		boardLines = append(boardLines, "Todo: "+t)
	}
	board := strings.Join(boardLines, "\n")
	entries := make([]string, 0, len(r.messages))
	for _, m := range r.messages {
		author := m.AuthorID
		if m.AuthorID == "host" {
			author = "Host"
		} else {
			for _, candidate := range r.members {
				if candidate.ID == m.AuthorID {
					author = candidate.Name
					break
				}
			}
		}
		body := m.Body
		if runes := []rune(body); len(runes) > meetingContextMessageChars {
			body = string(runes[:meetingContextMessageChars]) + "…"
		}
		entries = append(entries, fmt.Sprintf("[round %d %s] %s: %s", m.Round, m.Phase, author, body))
	}
	kept := []string{}
	used := 0
	for index := len(entries) - 1; index >= 0; index-- {
		entry := entries[index]
		if used+len(entry) > meetingContextChars {
			break
		}
		kept = append([]string{entry}, kept...)
		used += len(entry) + 2
	}
	omitted := len(entries) - len(kept)
	transcriptParts := kept
	if omitted > 0 {
		suffix := "s"
		if omitted == 1 {
			suffix = ""
		}
		transcriptParts = append([]string{fmt.Sprintf("[%d earlier message%s omitted]", omitted, suffix)}, kept...)
	}
	transcript := strings.Join(transcriptParts, "\n\n")
	intro := fmt.Sprintf("You are %s (%s) in a meeting room. Other members see only the conclusion body you return, never your tool calls or command output. Keep the body to conclusions, evidence summaries and open questions. Pin board items with lines starting FINDING:, DECISION: or TODO:.", member.Name, member.Role)
	if member.WorktreePath != "" {
		branch := member.Branch
		if branch == "" {
			branch = "unknown"
		}
		intro += fmt.Sprintf(" Your writable checkout is %s (branch %s); write only inside it. Merging back needs the host's confirmation, so report what you changed in your body.", member.WorktreePath, branch)
	}
	parts := []string{intro, "## Board\n" + board}
	if transcript != "" {
		parts = append(parts, "## Meeting so far\n"+transcript)
	}
	parts = append(parts, "## Your task this round\n"+instruction)
	return strings.Join(parts, "\n\n")
}

func (r *meetingRoom) dispatch(targets []MeetingMember, instruction, phase string) {
	r.setPhase(phase)
	type pendingRun struct {
		member MeetingMember
		ctx    context.Context
		cancel context.CancelFunc
	}
	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		return
	}
	var runs []pendingRun
	for _, member := range targets {
		ctx, cancel := context.WithCancel(context.Background())
		for i := range r.members {
			if r.members[i].ID == member.ID {
				r.members[i].Status = "working"
				r.members[i].Failure = ""
				member = r.members[i]
			}
		}
		r.cancels[member.ID] = cancel
		runs = append(runs, pendingRun{member: member, ctx: ctx, cancel: cancel})
	}
	r.mu.Unlock()
	var wg sync.WaitGroup
	for _, run := range runs {
		wg.Add(1)
		ctx := run.ctx
		cancel := run.cancel
		go func(member MeetingMember) {
			defer wg.Done()
			defer func() {
				cancel()
				r.mu.Lock()
				delete(r.cancels, member.ID)
				r.mu.Unlock()
			}()
			runCtx := &MemberRunContext{
				RequestPermission: func(_ context.Context, ask PermissionAsk) (string, error) {
					return r.requestPermission(ctx, member, ask), nil
				},
			}
			result, err := r.runner(member, r.contextFor(member, instruction), ctx, runCtx)
			r.mu.Lock()
			index := -1
			for i := range r.members {
				if r.members[i].ID == member.ID {
					index = i
					break
				}
			}
			if index < 0 {
				r.mu.Unlock()
				return
			}
			if err == nil {
				if result.SessionID != "" {
					r.members[index].SessionID = result.SessionID
				}
				if result.ProcessLog != "" {
					r.logs[member.ID] += result.ProcessLog
				}
				if result.Usage != nil {
					r.budget.SpentTokens += result.Usage.Tokens
					r.budget.SpentUsd += result.Usage.Usd
				}
				if ctx.Err() != nil || r.stopped {
					r.members[index].Status = "stopped"
				} else {
					r.members[index].Status = "reported"
					r.members[index].RoundsSpoken++
				}
				body := result.Body
				name := r.members[index].Name
				r.mu.Unlock()
				if ctx.Err() == nil && !r.isStopped() {
					r.post(name, body, phase)
				}
				return
			}
			if ctx.Err() != nil || r.stopped {
				r.members[index].Status = "stopped"
				r.mu.Unlock()
				return
			}
			r.members[index].Status = "failed"
			r.members[index].Failure = err.Error()
			name := r.members[index].Name
			r.mu.Unlock()
			r.post("system", fmt.Sprintf("%s failed: %s", name, err.Error()), phase)
		}(run.member)
	}
	wg.Wait()
	if !r.isStopped() {
		r.setPhase("idle")
	}
}

func (r *meetingRoom) isStopped() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stopped
}

func (r *meetingRoom) budgetExhausted() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.round >= r.budget.MaxRounds {
		return fmt.Sprintf("round limit reached (%d)", r.budget.MaxRounds)
	}
	if r.budget.MaxUsd != nil && r.budget.SpentUsd >= *r.budget.MaxUsd {
		return fmt.Sprintf("budget reached ($%.2f of $%.2f)", r.budget.SpentUsd, *r.budget.MaxUsd)
	}
	if r.budget.MaxTokens != nil && r.budget.SpentTokens >= *r.budget.MaxTokens {
		return fmt.Sprintf("token budget reached (%d of %d)", r.budget.SpentTokens, *r.budget.MaxTokens)
	}
	return ""
}

func (r *meetingRoom) beginRound() bool {
	if exhausted := r.budgetExhausted(); exhausted != "" {
		r.post("system", "Meeting paused: "+exhausted+".", "idle")
		return false
	}
	if r.isStopped() {
		return false
	}
	r.mu.Lock()
	r.round++
	r.mu.Unlock()
	return true
}

func (r *meetingRoom) start() {
	if !r.beginRound() {
		return
	}
	r.post("host", r.options.Topic, "broadcast")
	r.dispatch(r.snapshot().Members, "Work on the goal from your role's perspective, then report your conclusion body.", "report")
}

func (r *meetingRoom) hostSay(text string) error {
	if r.isStopped() {
		return errors.New("Meeting is stopped")
	}
	snapshot := r.snapshot()
	mentions := parseMentions(text, snapshot.Members)
	if !r.beginRound() {
		r.post("host", text, "broadcast")
		return nil
	}
	r.post("host", text, "broadcast")
	targets := snapshot.Members
	if len(mentions) > 0 {
		mentioned := map[string]bool{}
		for _, id := range mentions {
			mentioned[id] = true
		}
		targets = nil
		for _, member := range snapshot.Members {
			if mentioned[member.ID] {
				targets = append(targets, member)
			}
		}
	}
	r.dispatch(targets, text, "report")
	return nil
}

func (r *meetingRoom) review() {
	if !r.beginRound() {
		return
	}
	r.dispatch(r.snapshot().Members, "Review the other members' reports above. Challenge weak evidence, name disagreements explicitly, and confirm what holds. Report only your review conclusions.", "review")
}

func (r *meetingRoom) summarize(memberID string) {
	if !r.beginRound() {
		return
	}
	snapshot := r.snapshot()
	summarizer := snapshot.Members[0]
	for _, member := range snapshot.Members {
		if memberID != "" && member.ID == memberID {
			summarizer = member
			break
		}
	}
	r.dispatch([]MeetingMember{summarizer}, "Summarize the meeting: what was decided, what remains open, and the next actions with owners. Pin final items with DECISION: and TODO: lines.", "summary")
	if !r.isStopped() {
		r.setPhase("done")
	}
}

func (r *meetingRoom) stopMember(memberID string) {
	r.mu.Lock()
	cancel := r.cancels[memberID]
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (r *meetingRoom) stop() {
	r.mu.Lock()
	r.stopped = true
	requests := make([]string, 0, len(r.pending))
	for id := range r.pending {
		requests = append(requests, id)
	}
	r.mu.Unlock()
	for _, id := range requests {
		r.resolvePermission(id, nil)
	}
	r.mu.Lock()
	for _, cancel := range r.cancels {
		cancel()
	}
	for i := range r.members {
		// 未收尾的成员（含尚未进入 working 的）在房间停止后都记为 stopped。
		if r.members[i].Status == "working" || r.members[i].Status == "idle" {
			r.members[i].Status = "stopped"
		}
	}
	r.mu.Unlock()
	r.setPhase("stopped")
}

// MemberWorktree / MergePlan 是工作树管理视图。
type MemberWorktree struct {
	Path   string
	Branch string
}

type MergePlan struct {
	MemberID     string
	Branch       string
	ChangedFiles []string
	DiffStat     string
	Conflicts    []string
	Empty        bool
}

// WorktreeManager 用真实 git worktree 为成员隔离工作区。
// shortcut: core/meeting/node/worktree（14.1）尚未落盘，这里实现最小 git 版本；
// 落盘后改为复用其 WorktreeManager。
type WorktreeManager struct {
	repoRoot string
	roomID   string
	members  map[string]MemberWorktree
}

// NewWorktreeManager 创建某房间的工作树管理器。
func NewWorktreeManager(repoRoot, roomID string) *WorktreeManager {
	return &WorktreeManager{repoRoot: repoRoot, roomID: roomID, members: map[string]MemberWorktree{}}
}

func (m *WorktreeManager) git(args ...string) (string, error) {
	command := exec.Command("git", args...)
	command.Dir = m.repoRoot
	output, err := command.Output()
	return string(output), err
}

// IsUsable 报告仓库是否是 git 检出且能建工作树。
func (m *WorktreeManager) IsUsable() bool {
	output, err := m.git("rev-parse", "--is-inside-work-tree")
	return err == nil && strings.TrimSpace(output) == "true"
}

// CreateFor 为成员创建独立分支的工作树。
func (m *WorktreeManager) CreateFor(memberID string) (MemberWorktree, error) {
	branch := fmt.Sprintf("tnt-meeting-%s-%s", m.roomID, memberID)
	base, err := m.git("rev-parse", "HEAD")
	if err != nil || strings.TrimSpace(base) == "" {
		return MemberWorktree{}, errors.New("cannot resolve HEAD for a member worktree")
	}
	dir := filepath.Join(os.TempDir(), "tnt-meeting-"+m.roomID, memberID)
	if _, err := m.git("worktree", "add", "-b", branch, dir); err != nil {
		return MemberWorktree{}, err
	}
	worktree := MemberWorktree{Path: dir, Branch: branch}
	m.members[memberID] = worktree
	return worktree, nil
}

// Get 返回成员的工作树。
func (m *WorktreeManager) Get(memberID string) (MemberWorktree, bool) {
	worktree, ok := m.members[memberID]
	return worktree, ok
}

// PlanMerge 预览把成员分支合回当前分支的结果。
func (m *WorktreeManager) PlanMerge(memberID string) (*MergePlan, error) {
	worktree, ok := m.members[memberID]
	if !ok {
		return nil, errors.New("unknown member worktree")
	}
	diff, err := m.git("diff", "--name-only", "HEAD..."+worktree.Branch)
	if err != nil {
		return nil, err
	}
	stat, _ := m.git("diff", "--stat", "HEAD..."+worktree.Branch)
	var files []string
	for _, line := range strings.Split(strings.TrimSpace(diff), "\n") {
		if line != "" {
			files = append(files, line)
		}
	}
	return &MergePlan{MemberID: memberID, Branch: worktree.Branch, ChangedFiles: files, DiffStat: strings.TrimSpace(stat), Conflicts: []string{}, Empty: len(files) == 0}, nil
}

// ApplyMerge 把成员分支合并回当前分支。
func (m *WorktreeManager) ApplyMerge(memberID string) (*MergePlan, error) {
	plan, err := m.PlanMerge(memberID)
	if err != nil {
		return nil, err
	}
	if _, err := m.git("merge", "--no-ff", plan.Branch); err != nil {
		return nil, err
	}
	return plan, nil
}

// AcpMemberSession 是外部内核成员会话。
// shortcut: core/meeting/node/acpMember（14.1）未落盘，这里保留宿主接缝。
type AcpMemberSession struct {
	kernel KernelConfig
	cwd    string
}

// NewAcpMemberSession 创建外部成员会话。
func NewAcpMemberSession(kernel KernelConfig, cwd string) *AcpMemberSession {
	return &AcpMemberSession{kernel: kernel, cwd: cwd}
}

// Dispose 释放会话。
func (s *AcpMemberSession) Dispose() {}

// Run 运行外部成员；ACP 客户端未移植前直接报错。
func (s *AcpMemberSession) Run(member MeetingMember, prompt string, signal context.Context, runCtx *MemberRunContext) (MemberRunResult, error) {
	return MemberRunResult{}, errors.New("external ACP member sessions are not ported yet")
}

func resolveKernel(kernels []KernelConfig, id string) (KernelConfig, error) {
	for _, kernel := range kernels {
		if kernel.ID == id {
			return kernel, nil
		}
	}
	return KernelConfig{}, fmt.Errorf("Unknown agent kernel %q", id)
}

// MeetingHostDeps 是宿主的依赖。
type MeetingHostDeps struct {
	CreateRunner          func() MemberRunner
	RoleIsDispatchable    func(role string) bool
	AvailableRoles        func() []string
	LoadKernels           func() ([]KernelConfig, []string)
	Cwd                   func() string
	CreateAcpSession      func(kernel KernelConfig, cwd string) *AcpMemberSession
	CreateWorktreeManager func(repoRoot, roomID string) *WorktreeManager
}

// MeetingHost 是 CLI 的会议房间宿主。
type MeetingHost struct {
	deps         MeetingHostDeps
	room         *meetingRoom
	worktrees    *WorktreeManager
	acpSessions  map[string]*AcpMemberSession
	mu           sync.Mutex
	running      chan struct{}
	printedCount int
}

// NewMeetingHost 创建宿主。
func NewMeetingHost(deps MeetingHostDeps) *MeetingHost {
	return &MeetingHost{deps: deps, acpSessions: map[string]*AcpMemberSession{}}
}

// CurrentRoom 返回当前房间（检查用）。
func (h *MeetingHost) CurrentRoom() *meetingRoom { return h.room }

// IsRunning 报告是否有回合在跑。
func (h *MeetingHost) IsRunning() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.running != nil
}

// Handle 处理一条 `/meeting` 命令并返回展示文本。
func (h *MeetingHost) Handle(command MeetingCommand) (string, error) {
	switch command.Kind {
	case "error":
		return i18n.T("meeting.invalidArgs", map[string]any{"detail": command.Detail}) + "\n" + i18n.T("meeting.usage", nil), nil
	case "start":
		return h.start(command), nil
	case "status":
		return h.status(), nil
	case "stop":
		return h.stop(command.Member), nil
	case "say":
		return h.runRound(command.Wait, func(room *meetingRoom) error { return room.hostSay(command.Text) }), nil
	case "review":
		return h.runRound(command.Wait, func(room *meetingRoom) error { room.review(); return nil }), nil
	case "summary":
		return h.runRound(command.Wait, func(room *meetingRoom) error { room.summarize(""); return nil }), nil
	case "merge":
		return h.merge(command.Member, command.Confirm), nil
	case "permissions":
		return h.permissions(), nil
	case "approve":
		return h.answerPermission(command.RequestID, command.OptionID), nil
	case "deny":
		return h.answerPermission(command.RequestID, nil), nil
	}
	return "", nil
}

func (h *MeetingHost) cwd() string {
	if h.deps.Cwd != nil {
		return h.deps.Cwd()
	}
	dir, _ := os.Getwd()
	return dir
}

type memberSpec struct {
	kind   string
	role   string
	kernel *KernelConfig
}

func (h *MeetingHost) start(command MeetingCommand) string {
	if h.IsRunning() {
		return i18n.T("meeting.alreadyRunning", nil)
	}
	var kernels []KernelConfig
	var kernelErrors []string
	if h.deps.LoadKernels != nil {
		kernels, kernelErrors = h.deps.LoadKernels()
	} else {
		kernels, kernelErrors = LoadMeetingKernels(h.cwd(), nil)
	}
	var unknownRoles []string
	var specs []memberSpec
	for _, spec := range command.Members {
		if strings.HasPrefix(spec, "acp:") {
			kernel, err := resolveKernel(kernels, spec[4:])
			if err != nil {
				lines := append([]string{err.Error()}, kernelErrors...)
				return strings.Join(lines, "\n")
			}
			specs = append(specs, memberSpec{kind: "acp", role: "external", kernel: &kernel})
		} else if h.deps.RoleIsDispatchable(spec) {
			specs = append(specs, memberSpec{kind: "native", role: spec})
		} else {
			unknownRoles = append(unknownRoles, spec)
		}
	}
	if len(unknownRoles) > 0 {
		return i18n.T("meeting.unknownRole", map[string]any{
			"roles":     strings.Join(unknownRoles, ", "),
			"available": strings.Join(h.deps.AvailableRoles(), ", "),
		})
	}
	seen := map[string]int{}
	var members []MeetingMember
	for _, spec := range specs {
		base := spec.role
		if spec.kind == "acp" && spec.kernel != nil {
			base = spec.kernel.ID
		}
		seen[base]++
		name := base
		if seen[base] > 1 {
			name = fmt.Sprintf("%s-%d", base, seen[base])
		}
		member := MeetingMember{ID: name, Name: name, Role: spec.role, Kind: spec.kind}
		if spec.kernel != nil {
			member.KernelID = spec.kernel.ID
			member.KernelName = spec.kernel.Name
		}
		members = append(members, member)
	}

	h.disposeSessions()
	h.worktrees = nil
	notes := append([]string(nil), kernelErrors...)
	if command.Isolate {
		manager := h.deps.CreateWorktreeManager
		var worktrees *WorktreeManager
		if manager != nil {
			worktrees = manager(h.cwd(), fmt.Sprintf("room-%d", time.Now().UnixMilli()))
		} else {
			worktrees = NewWorktreeManager(h.cwd(), fmt.Sprintf("room-%d", time.Now().UnixMilli()))
		}
		if worktrees.IsUsable() {
			h.worktrees = worktrees
			for i := range members {
				worktree, err := worktrees.CreateFor(members[i].ID)
				if err == nil {
					members[i].WorktreePath = worktree.Path
					members[i].Branch = worktree.Branch
				}
			}
			notes = append(notes, i18n.T("meeting.isolatedNote", nil))
		} else {
			notes = append(notes, i18n.T("meeting.notGitNote", nil))
		}
	} else {
		notes = append(notes, i18n.T("meeting.sharedNote", nil))
	}

	nativeRunner := h.deps.CreateRunner()
	runner := func(member MeetingMember, prompt string, signal context.Context, runCtx *MemberRunContext) (MemberRunResult, error) {
		if member.Kind == "acp" {
			return h.acpSessionFor(member, specs, members).Run(member, prompt, signal, runCtx)
		}
		return nativeRunner(member, prompt, signal, runCtx)
	}
	room, err := newMeetingRoom(MeetingRoomOptions{
		Topic: command.Topic, Members: members, Runner: runner,
		MaxRounds: command.MaxRounds, MaxUsd: command.MaxUsd, MaxTokens: command.MaxTokens,
	})
	if err != nil {
		return err.Error()
	}
	h.room = room
	h.printedCount = 0

	names := make([]string, 0, len(members))
	for _, member := range members {
		label := member.Name
		if member.Kind == "acp" {
			label += " (" + member.KernelName + ")"
		}
		names = append(names, label)
	}
	header := strings.Join(append([]string{
		i18n.T("meeting.started", map[string]any{"topic": command.Topic, "members": strings.Join(names, ", "), "rounds": command.MaxRounds}),
	}, notes...), "\n")
	done := h.launch(func() error { room.start(); return nil })
	if !command.Wait {
		return header + "\n" + i18n.T("meeting.hint", nil)
	}
	<-done
	parts := []string{header}
	if reports := h.drainReports(); reports != "" {
		parts = append(parts, reports)
	}
	if footer := h.footer(); footer != "" {
		parts = append(parts, footer)
	}
	return strings.Join(parts, "\n\n")
}

func (h *MeetingHost) acpSessionFor(member MeetingMember, specs []memberSpec, members []MeetingMember) *AcpMemberSession {
	if session, ok := h.acpSessions[member.ID]; ok {
		return session
	}
	index := -1
	for i, candidate := range members {
		if candidate.ID == member.ID {
			index = i
			break
		}
	}
	var kernel *KernelConfig
	if index >= 0 && index < len(specs) {
		kernel = specs[index].kernel
	}
	if kernel == nil {
		panic(fmt.Sprintf("Member %s has no external kernel.", member.Name))
	}
	cwd := member.WorktreePath
	if cwd == "" {
		cwd = h.cwd()
	}
	var session *AcpMemberSession
	if h.deps.CreateAcpSession != nil {
		session = h.deps.CreateAcpSession(*kernel, cwd)
	} else {
		session = NewAcpMemberSession(*kernel, cwd)
	}
	h.acpSessions[member.ID] = session
	return session
}

func (h *MeetingHost) disposeSessions() {
	for _, session := range h.acpSessions {
		session.Dispose()
	}
	h.acpSessions = map[string]*AcpMemberSession{}
}

func (h *MeetingHost) permissions() string {
	if h.room == nil {
		return i18n.T("meeting.noMeeting", nil)
	}
	pending := h.room.pendingPermissionRequests()
	if len(pending) == 0 {
		return i18n.T("meeting.noPermissions", nil)
	}
	snapshot := h.room.snapshot()
	blocks := make([]string, 0, len(pending))
	for _, request := range pending {
		memberName := request.MemberID
		for _, member := range snapshot.Members {
			if member.ID == request.MemberID {
				memberName = member.Name
				break
			}
		}
		options := make([]string, 0, len(request.Options))
		for _, option := range request.Options {
			options = append(options, option.ID)
		}
		lines := []string{fmt.Sprintf("%s - %s: %s", request.ID, memberName, request.Title)}
		if request.Detail != "" {
			lines = append(lines, "  "+request.Detail)
		}
		lines = append(lines, "  options: "+strings.Join(options, ", "))
		lines = append(lines, fmt.Sprintf("  /meeting approve %s [option] | /meeting deny %s", request.ID, request.ID))
		blocks = append(blocks, strings.Join(lines, "\n"))
	}
	return strings.Join(blocks, "\n\n")
}

func (h *MeetingHost) answerPermission(requestID string, optionID *string) string {
	if h.room == nil {
		return i18n.T("meeting.noMeeting", nil)
	}
	var pending *MeetingPermissionRequest
	for _, request := range h.room.pendingPermissionRequests() {
		if request.ID == requestID {
			copy := request
			pending = &copy
			break
		}
	}
	if pending == nil {
		return i18n.T("meeting.unknownPermission", map[string]any{"id": requestID})
	}
	var chosen *string
	if optionID != nil {
		chosen = optionID
	} else {
		for _, option := range pending.Options {
			if strings.HasPrefix(option.Kind, "allow") {
				value := option.ID
				chosen = &value
				break
			}
		}
		if chosen == nil && len(pending.Options) > 0 {
			value := pending.Options[0].ID
			chosen = &value
		}
	}
	if !h.room.resolvePermission(requestID, chosen) {
		option := "null"
		if optionID != nil {
			option = *optionID
		}
		ids := make([]string, 0, len(pending.Options))
		for _, option := range pending.Options {
			ids = append(ids, option.ID)
		}
		return i18n.T("meeting.unknownPermissionOption", map[string]any{"id": requestID, "option": option, "options": strings.Join(ids, ", ")})
	}
	if chosen != nil {
		return i18n.T("meeting.permissionApproved", map[string]any{"id": requestID, "option": *chosen})
	}
	return i18n.T("meeting.permissionDenied", map[string]any{"id": requestID})
}

func (h *MeetingHost) merge(memberName string, confirm bool) string {
	if h.room == nil {
		return i18n.T("meeting.noMeeting", nil)
	}
	if h.IsRunning() {
		return i18n.T("meeting.busy", nil)
	}
	snapshot := h.room.snapshot()
	var member *MeetingMember
	for i := range snapshot.Members {
		if strings.EqualFold(snapshot.Members[i].Name, memberName) {
			member = &snapshot.Members[i]
			break
		}
	}
	if member == nil {
		return i18n.T("meeting.unknownMember", map[string]any{"name": memberName})
	}
	if h.worktrees == nil {
		return i18n.T("meeting.noWorktree", map[string]any{"name": member.Name})
	}
	if _, ok := h.worktrees.Get(member.ID); !ok {
		return i18n.T("meeting.noWorktree", map[string]any{"name": member.Name})
	}
	if !confirm {
		plan, err := h.worktrees.PlanMerge(member.ID)
		if err != nil {
			return err.Error()
		}
		if plan.Empty {
			return i18n.T("meeting.mergeEmpty", map[string]any{"name": member.Name})
		}
		clean := i18n.T("meeting.mergeClean", map[string]any{"name": member.Name})
		if len(plan.Conflicts) > 0 {
			clean = i18n.T("meeting.mergeConflicts", map[string]any{"files": strings.Join(plan.Conflicts, ", ")})
		}
		return strings.Join([]string{
			i18n.T("meeting.mergePlan", map[string]any{"name": member.Name, "branch": plan.Branch, "files": strings.Join(plan.ChangedFiles, ", ")}),
			plan.DiffStat,
			clean,
		}, "\n")
	}
	plan, err := h.worktrees.ApplyMerge(member.ID)
	if err != nil {
		return err.Error()
	}
	return i18n.T("meeting.merged", map[string]any{"name": member.Name, "files": strings.Join(plan.ChangedFiles, ", ")})
}

func (h *MeetingHost) runRound(wait bool, launch func(room *meetingRoom) error) string {
	if h.room == nil {
		return i18n.T("meeting.noMeeting", nil)
	}
	if h.IsRunning() {
		return i18n.T("meeting.busy", nil)
	}
	if h.room.snapshot().Phase == "stopped" {
		return i18n.T("meeting.noMeeting", nil)
	}
	room := h.room
	done := h.launch(func() error { return launch(room) })
	if !wait {
		return i18n.T("meeting.roundStarted", nil) + "\n" + i18n.T("meeting.hint", nil)
	}
	<-done
	parts := []string{}
	if reports := h.drainReports(); reports != "" {
		parts = append(parts, reports)
	}
	if footer := h.footer(); footer != "" {
		parts = append(parts, footer)
	}
	return strings.Join(parts, "\n\n")
}

func (h *MeetingHost) launch(run func() error) chan struct{} {
	done := make(chan struct{})
	h.mu.Lock()
	h.running = done
	h.mu.Unlock()
	go func() {
		defer func() {
			_ = recover()
			h.mu.Lock()
			if h.running == done {
				h.running = nil
			}
			h.mu.Unlock()
			close(done)
		}()
		_ = run()
	}()
	return done
}

func (h *MeetingHost) status() string {
	if h.room == nil {
		return i18n.T("meeting.noMeeting", nil) + "\n" + i18n.T("meeting.usage", nil)
	}
	snapshot := h.room.snapshot()
	lines := []string{
		i18n.T("meeting.statusHeader", map[string]any{
			"topic": snapshot.Topic, "phase": snapshot.Phase, "round": snapshot.Round, "maxRounds": snapshot.Budget.MaxRounds,
		}),
	}
	for _, member := range snapshot.Members {
		label := member.Role
		if member.Kind == "acp" {
			label = member.KernelName
		}
		line := fmt.Sprintf("  %s (%s) - %s", member.Name, label, member.Status)
		if member.Branch != "" {
			line += " - " + member.Branch
		}
		if member.SessionID != "" {
			line += " - " + member.SessionID
		}
		if member.Failure != "" {
			line += "\n    failed: " + member.Failure
		}
		lines = append(lines, line)
	}
	lines = append(lines, i18n.T("meeting.budgetLine", map[string]any{
		"tokens": snapshot.Budget.SpentTokens, "usd": fmt.Sprintf("%.4f", snapshot.Budget.SpentUsd),
	}))
	var board []string
	for _, item := range snapshot.Board.Findings {
		board = append(board, "  FINDING: "+item)
	}
	for _, item := range snapshot.Board.Decisions {
		board = append(board, "  DECISION: "+item)
	}
	for _, item := range snapshot.Board.Todos {
		board = append(board, "  TODO: "+item)
	}
	if len(board) > 0 {
		lines = append(lines, i18n.T("meeting.boardHeader", nil))
		lines = append(lines, board...)
	}
	pending := h.room.pendingPermissionRequests()
	if len(pending) > 0 {
		lines = append(lines, "", i18n.T("meeting.permissionsWaiting", map[string]any{"count": len(pending)}), h.permissions())
	}
	reports := h.drainReports()
	if reports == "" {
		reports = i18n.T("meeting.noNewReports", nil)
	}
	lines = append(lines, "", reports)
	if h.IsRunning() {
		lines = append(lines, i18n.T("meeting.hint", nil))
	}
	return strings.Join(lines, "\n")
}

func (h *MeetingHost) stop(memberName string) string {
	if h.room == nil {
		return i18n.T("meeting.noMeeting", nil)
	}
	if memberName != "" {
		snapshot := h.room.snapshot()
		var member *MeetingMember
		for i := range snapshot.Members {
			if strings.EqualFold(snapshot.Members[i].Name, memberName) {
				member = &snapshot.Members[i]
				break
			}
		}
		if member == nil {
			return i18n.T("meeting.unknownMember", map[string]any{"name": memberName})
		}
		h.room.stopMember(member.ID)
		return i18n.T("meeting.memberStopped", map[string]any{"name": member.Name})
	}
	h.room.stop()
	h.disposeSessions()
	parts := []string{i18n.T("meeting.stopped", nil)}
	if reports := h.drainReports(); reports != "" {
		parts = append(parts, reports)
	}
	return strings.Join(parts, "\n\n")
}

func (h *MeetingHost) drainReports() string {
	if h.room == nil {
		return ""
	}
	snapshot := h.room.snapshot()
	if h.printedCount > len(snapshot.Messages) {
		h.printedCount = 0
	}
	fresh := snapshot.Messages[h.printedCount:]
	h.printedCount = len(snapshot.Messages)
	var formatted []string
	for _, message := range fresh {
		if message.AuthorID == "host" {
			continue
		}
		formatted = append(formatted, formatMessage(message, snapshot))
	}
	return strings.Join(formatted, "\n\n")
}

func (h *MeetingHost) footer() string {
	if h.room == nil {
		return ""
	}
	snapshot := h.room.snapshot()
	return i18n.T("meeting.budgetLine", map[string]any{
		"tokens": snapshot.Budget.SpentTokens, "usd": fmt.Sprintf("%.4f", snapshot.Budget.SpentUsd),
	})
}

func formatMessage(message MeetingMessage, snapshot MeetingSnapshot) string {
	author := message.AuthorID
	if message.AuthorID != "system" {
		for _, member := range snapshot.Members {
			if member.ID == message.AuthorID {
				author = member.Name
				break
			}
		}
	}
	return fmt.Sprintf("[round %d - %s]\n%s", message.Round, author, message.Body)
}

// MeetingHostSingleton 是斜杠命令驱动的进程级房间。
var MeetingHostSingleton = NewMeetingHost(MeetingHostDeps{
	CreateRunner:       CreateDefaultMemberRunner,
	RoleIsDispatchable: RoleIsDispatchable,
	AvailableRoles:     BuiltInRoleNames,
})

var _ = boardMarker
