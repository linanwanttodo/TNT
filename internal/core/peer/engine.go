// Peer 探索：同一模型的多个复制体并行探索一个问题，通过受限看板同步结论，由 lead 综合。
// 引擎负责调度、预算与停止；复制体如何运行由调用方注入 runner。
// 预算形状：replicas x rounds 次复制体调用加 1 次 lead 调用；调用数在派发前先对照上限检查，
// 超预算请求不花任何模型调用并明确说明。
// 来源：core/peer/engine.ts
package peer

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// PeerLimitsConfig 是 peer 探索的数值上限。
type PeerLimitsConfig struct {
	MinReplicas               int
	MaxReplicas               int
	DefaultReplicas           int
	MinRounds                 int
	MaxRounds                 int
	DefaultRounds             int
	DefaultMaxStepsPerReplica int
	MaxStepsPerReplica        int
	DefaultMessageCapBytes    int
	MaxMessageCapBytes        int
	SummaryCapBytes           int
	DefaultDeadlineMs         int
	MaxDeadlineMs             int
	MaxTaskBytes              int
	MaxAngleBytes             int
}

// PeerLimits 对应 TS 的 PEER_LIMITS。
var PeerLimits = PeerLimitsConfig{
	MinReplicas:               2,
	MaxReplicas:               5,
	DefaultReplicas:           3,
	MinRounds:                 1,
	MaxRounds:                 3,
	DefaultRounds:             2,
	DefaultMaxStepsPerReplica: 40,
	MaxStepsPerReplica:        200,
	DefaultMessageCapBytes:    8 * 1024,
	MaxMessageCapBytes:        16 * 1024,
	SummaryCapBytes:           8 * 1024,
	DefaultDeadlineMs:         10 * 60 * 1000,
	MaxDeadlineMs:             30 * 60 * 1000,
	MaxTaskBytes:              32 * 1024,
	MaxAngleBytes:             512,
}

// DefaultPeerAngles 是未指定角度时复制体的不同视角。
var DefaultPeerAngles = []string{
	"the most direct approach: what the evidence in the workspace supports first",
	"alternatives and trade-offs: other plausible approaches and what each costs",
	"risks and edge cases: how the obvious answer breaks, and what would falsify it",
	"verification: what can be checked, measured or reproduced to settle the question",
	"prior art in this codebase: existing patterns, helpers and conventions that apply",
}

// PeerRequest 是调用方传入的原始请求。
type PeerRequest struct {
	Task               string   `json:"task"`
	Angles             []string `json:"angles,omitempty"`
	Replicas           *int     `json:"replicas,omitempty"`
	Rounds             *int     `json:"rounds,omitempty"`
	MaxStepsPerReplica *int     `json:"maxStepsPerReplica,omitempty"`
	MaxTotalCalls      *int     `json:"maxTotalCalls,omitempty"`
	MessageCapBytes    *int     `json:"messageCapBytes,omitempty"`
	DeadlineMs         *int     `json:"deadlineMs,omitempty"`
}

// NormalizedPeerRequest 是校验/规范化后的请求。
type NormalizedPeerRequest struct {
	Task               string   `json:"task"`
	Angles             []string `json:"angles"`
	Replicas           int      `json:"replicas"`
	Rounds             int      `json:"rounds"`
	MaxStepsPerReplica int      `json:"maxStepsPerReplica"`
	MaxTotalCalls      int      `json:"maxTotalCalls"`
	PlannedCalls       int      `json:"plannedCalls"`
	MessageCapBytes    int      `json:"messageCapBytes"`
	DeadlineMs         int      `json:"deadlineMs"`
	Notes              []string `json:"notes"`
}

func clampInteger(value *int, fallback, min, max int, label string, notes *[]string) int {
	if value == nil {
		return fallback
	}
	rounded := *value
	clamped := rounded
	if clamped > max {
		clamped = max
	}
	if clamped < min {
		clamped = min
	}
	if clamped != rounded {
		*notes = append(*notes, fmt.Sprintf("%s clamped from %d to %d", label, rounded, clamped))
	}
	return clamped
}

// NormalizePeerRequest 校验并把调用方数字夹到合法范围；调整会记录在 Notes。
func NormalizePeerRequest(raw PeerRequest) (NormalizedPeerRequest, error) {
	task := strings.TrimSpace(raw.Task)
	if task == "" {
		return NormalizedPeerRequest{}, fmt.Errorf("Peer needs a non-empty task.")
	}
	if UTF8Bytes(task) > PeerLimits.MaxTaskBytes {
		return NormalizedPeerRequest{}, fmt.Errorf("Peer task is %d bytes; the cap is %d. Summarize the question instead of pasting context into it.", UTF8Bytes(task), PeerLimits.MaxTaskBytes)
	}

	notes := []string{}
	replicas := clampInteger(raw.Replicas, PeerLimits.DefaultReplicas, PeerLimits.MinReplicas, PeerLimits.MaxReplicas, "replicas", &notes)
	rounds := clampInteger(raw.Rounds, PeerLimits.DefaultRounds, PeerLimits.MinRounds, PeerLimits.MaxRounds, "rounds", &notes)
	maxSteps := clampInteger(raw.MaxStepsPerReplica, PeerLimits.DefaultMaxStepsPerReplica, 1, PeerLimits.MaxStepsPerReplica, "maxStepsPerReplica", &notes)
	messageCap := clampInteger(raw.MessageCapBytes, PeerLimits.DefaultMessageCapBytes, 256, PeerLimits.MaxMessageCapBytes, "messageCapBytes", &notes)
	deadlineMs := clampInteger(raw.DeadlineMs, PeerLimits.DefaultDeadlineMs, 1, PeerLimits.MaxDeadlineMs, "deadlineMs", &notes)

	plannedCalls := replicas*rounds + 1
	maxTotalCalls := plannedCalls
	if raw.MaxTotalCalls != nil {
		maxTotalCalls = *raw.MaxTotalCalls
	}
	if maxTotalCalls < plannedCalls {
		return NormalizedPeerRequest{}, fmt.Errorf(
			"Peer budget exceeded before dispatch: %d replicas x %d rounds + 1 lead = %d model calls, over the ceiling of %d. Lower replicas or rounds, or raise max_total_calls. No calls were made.",
			replicas, rounds, plannedCalls, maxTotalCalls,
		)
	}

	givenAngles := []string{}
	for _, angle := range raw.Angles {
		if angle == "" {
			continue
		}
		trimmed := strings.TrimSpace(angle)
		if trimmed == "" {
			continue
		}
		truncated, _ := TruncateToBytes(trimmed, PeerLimits.MaxAngleBytes)
		givenAngles = append(givenAngles, truncated)
	}
	angles := make([]string, replicas)
	for index := 0; index < replicas; index++ {
		if len(givenAngles) > 0 {
			angles[index] = givenAngles[index%len(givenAngles)]
		} else {
			angles[index] = DefaultPeerAngles[index%len(DefaultPeerAngles)]
		}
	}

	return NormalizedPeerRequest{
		Task:               task,
		Angles:             angles,
		Replicas:           replicas,
		Rounds:             rounds,
		MaxStepsPerReplica: maxSteps,
		MaxTotalCalls:      maxTotalCalls,
		PlannedCalls:       plannedCalls,
		MessageCapBytes:    messageCap,
		DeadlineMs:         deadlineMs,
		Notes:              notes,
	}, nil
}

// PeerReplicaCall 是一次复制体/lead 调用描述。
type PeerReplicaCall struct {
	Role     string // replica | lead
	Replica  int    // 0 基复制体索引；lead 为 -1
	Round    int
	Prompt   string
	MaxSteps int
	Ctx      context.Context
}

// PeerReplicaOutcome 是 runner 返回的结果。
type PeerReplicaOutcome struct {
	Success  bool
	Response string
	Error    string
}

// PeerReplicaRunner 执行一次复制体/lead 调用。
type PeerReplicaRunner func(call PeerReplicaCall) (PeerReplicaOutcome, error)

// PeerRunStatus 是整体运行状态。
type PeerRunStatus = string

const (
	PeerStatusCompleted PeerRunStatus = "completed"
	PeerStatusPartial   PeerRunStatus = "partial"
	PeerStatusFailed    PeerRunStatus = "failed"
	PeerStatusCancelled PeerRunStatus = "cancelled"
	PeerStatusTimedOut  PeerRunStatus = "timed-out"
)

// PeerReplicaReport 是单个复制体的报告。
type PeerReplicaReport struct {
	Replica         int    `json:"replica"`
	Angle           string `json:"angle"`
	Status          string `json:"status"` // completed | degraded | failed | cancelled
	RoundsCompleted int    `json:"roundsCompleted"`
	Error           string `json:"error,omitempty"`
}

// PeerRunResult 是一次 peer 探索的结果。
type PeerRunResult struct {
	Status        PeerRunStatus       `json:"status"`
	Summary       string              `json:"summary"`
	SummarySource string              `json:"summarySource"` // lead | fallback | none
	Replicas      []PeerReplicaReport `json:"replicas"`
	CallsUsed     int                 `json:"callsUsed"`
	PlannedCalls  int                 `json:"plannedCalls"`
	RoundsRun     int                 `json:"roundsRun"`
	Board         PeerBoardStats      `json:"board"`
	Notes         []string            `json:"notes"`
}

type peerCallResult struct {
	aborted bool
	outcome PeerReplicaOutcome
}

// runCall 执行一次调用，并在中止时立即落定（即使 runner 无视信号）。
func runCall(runner PeerReplicaRunner, call PeerReplicaCall) peerCallResult {
	if call.Ctx != nil && call.Ctx.Err() != nil {
		return peerCallResult{aborted: true}
	}
	ch := make(chan peerCallResult, 1)
	go func() {
		outcome, err := runner(call)
		if err != nil {
			outcome = PeerReplicaOutcome{Success: false, Response: "", Error: err.Error()}
		}
		ch <- peerCallResult{outcome: outcome}
	}()
	if call.Ctx == nil {
		return <-ch
	}
	select {
	case <-call.Ctx.Done():
		return peerCallResult{aborted: true}
	case result := <-ch:
		return result
	}
}

type peerRunState struct {
	request NormalizedPeerRequest
	board   *PeerBoard
	reports []PeerReplicaReport
	alive   map[int]bool
	notes   []string
}

func recordOutcome(state *peerRunState, replica, round int, callResult peerCallResult, stopReason string) {
	report := &state.reports[replica]
	if callResult.aborted {
		if report.RoundsCompleted > 0 {
			report.Status = "degraded"
		} else {
			report.Status = "cancelled"
		}
		if stopReason == "timed-out" {
			report.Error = fmt.Sprintf("cut off by the %dms deadline in round %d", state.request.DeadlineMs, round)
		} else {
			report.Error = fmt.Sprintf("stopped in round %d", round)
		}
		delete(state.alive, replica)
		return
	}
	outcome := callResult.outcome
	if outcome.Success && strings.TrimSpace(outcome.Response) != "" {
		posted := state.board.Post(PeerBoardPostInput{
			From:    replica,
			Round:   round,
			Kind:    PeerBoardEntryConclusion,
			Content: outcome.Response,
		})
		if posted.Truncated {
			state.notes = append(state.notes, fmt.Sprintf("peer-%d round %d conclusion truncated at the %d-byte board cap", replica+1, round, state.request.MessageCapBytes))
		}
		report.RoundsCompleted = round
		report.Status = "completed"
		report.Error = ""
		return
	}
	errorText := strings.TrimSpace(outcome.Error)
	if errorText == "" {
		errorText = "replica returned no conclusion"
	}
	report.Error = fmt.Sprintf("round %d: %s", round, errorText)
	if report.RoundsCompleted > 0 {
		report.Status = "degraded"
	} else {
		report.Status = "failed"
	}
	delete(state.alive, replica)
	state.board.Post(PeerBoardPostInput{
		From:    replica,
		Round:   round,
		Kind:    PeerBoardEntryFailure,
		Content: "No conclusion. " + errorText,
	})
	state.notes = append(state.notes, fmt.Sprintf("peer-%d failed in round %d: %s", replica+1, round, errorText))
}

func fallbackDigest(state *peerRunState) string {
	perReplica := PeerLimits.SummaryCapBytes / state.request.Replicas
	if perReplica < 512 {
		perReplica = 512
	}
	latest := state.board.LatestByReplica()
	keys := make([]int, 0, len(latest))
	for from := range latest {
		keys = append(keys, from)
	}
	sort.Ints(keys)
	parts := []string{}
	for _, from := range keys {
		entry := latest[from]
		if entry.Kind != PeerBoardEntryConclusion {
			continue
		}
		truncated, _ := TruncateToBytes(entry.Content, perReplica)
		parts = append(parts, fmt.Sprintf("[peer-%d]\n%s", from+1, truncated))
	}
	return strings.Join(parts, "\n\n")
}

// PeerRunOptions 是运行选项。
type PeerRunOptions struct {
	Request    NormalizedPeerRequest
	Runner     PeerReplicaRunner
	Signal     context.Context // 外部停止信号（父轮次中止）；nil 表示无
	OnProgress func(line string)
}

// RunPeerExploration 执行一次 peer 探索并返回结果。
func RunPeerExploration(options PeerRunOptions) PeerRunResult {
	request := options.Request
	runner := options.Runner
	notes := append([]string(nil), request.Notes...)
	board := NewPeerBoard(request.Replicas, request.MessageCapBytes, request.Replicas*request.Rounds)

	// 整轮共享一个 controller：外部停止与截止时间都落在这里，每个调用携带它的信号，
	// 这样停止能到达已在执行的复制体，而不只是拦住下一轮。
	controllerCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var stopMu sync.Mutex
	stopReason := ""
	setStop := func(reason string) {
		stopMu.Lock()
		if stopReason == "" {
			stopReason = reason
		}
		stopMu.Unlock()
	}
	getStop := func() string {
		stopMu.Lock()
		defer stopMu.Unlock()
		return stopReason
	}

	externalStop := make(chan struct{})
	if options.Signal != nil {
		if options.Signal.Err() != nil {
			setStop("cancelled")
			cancel()
		} else {
			go func() {
				select {
				case <-options.Signal.Done():
					setStop("cancelled")
					cancel()
				case <-externalStop:
				}
			}()
		}
	}
	deadline := time.AfterFunc(time.Duration(request.DeadlineMs)*time.Millisecond, func() {
		setStop("timed-out")
		cancel()
	})
	defer func() {
		deadline.Stop()
		close(externalStop)
	}()

	reports := make([]PeerReplicaReport, request.Replicas)
	alive := map[int]bool{}
	for replica, angle := range request.Angles {
		reports[replica] = PeerReplicaReport{Replica: replica, Angle: angle, Status: "failed", RoundsCompleted: 0}
		alive[replica] = true
	}
	state := &peerRunState{request: request, board: board, reports: reports, alive: alive, notes: notes}
	callsUsed := 0
	roundsRun := 0

	for round := 1; round <= request.Rounds; round++ {
		if controllerCtx.Err() != nil || len(state.alive) == 0 {
			break
		}
		roundsRun = round
		participants := make([]int, 0, len(state.alive))
		for replica := range state.alive {
			participants = append(participants, replica)
		}
		sort.Ints(participants)
		if options.OnProgress != nil {
			options.OnProgress(fmt.Sprintf("Peer round %d/%d: %d replica(s) exploring in parallel.", round, request.Rounds, len(participants)))
		}

		type outcomeItem struct {
			replica int
			result  peerCallResult
		}
		outcomes := make([]outcomeItem, len(participants))
		var wg sync.WaitGroup
		callsUsed += len(participants)
		for i, replica := range participants {
			wg.Add(1)
			go func(i, replica int) {
				defer wg.Done()
				ownPrevious := ""
				if round > 1 {
					if entry, ok := board.LatestByReplica()[replica]; ok && entry.Kind == PeerBoardEntryConclusion {
						ownPrevious = entry.Content
					}
				}
				boardSnapshot := ""
				if round > 1 {
					boardSnapshot = board.SnapshotFor(replica)
				}
				prompt := ReplicaPrompt(ReplicaPromptOptions{
					Task:            request.Task,
					Angle:           request.Angles[replica],
					Replicas:        request.Replicas,
					Replica:         replica,
					Round:           round,
					MessageCapBytes: request.MessageCapBytes,
					OwnPrevious:     ownPrevious,
					BoardSnapshot:   boardSnapshot,
				})
				result := runCall(runner, PeerReplicaCall{
					Role:     "replica",
					Replica:  replica,
					Round:    round,
					Prompt:   prompt,
					MaxSteps: request.MaxStepsPerReplica,
					Ctx:      controllerCtx,
				})
				outcomes[i] = outcomeItem{replica: replica, result: result}
			}(i, replica)
		}
		wg.Wait()
		for _, item := range outcomes {
			recordOutcome(state, item.replica, round, item.result, getStop())
		}
	}

	anyConclusion := false
	for _, entry := range board.LatestByReplica() {
		if entry.Kind == PeerBoardEntryConclusion {
			anyConclusion = true
			break
		}
	}
	failures := []string{}
	for _, report := range reports {
		if report.Status == "completed" {
			continue
		}
		line := fmt.Sprintf("- peer-%d (%s): %s", report.Replica+1, report.Angle, report.Status)
		if report.Error != "" {
			line += " - " + report.Error
		}
		failures = append(failures, line)
	}

	summary := ""
	summarySource := "none"

	if anyConclusion && controllerCtx.Err() == nil {
		if options.OnProgress != nil {
			options.OnProgress("Peer lead synthesizing the board.")
		}
		callsUsed++
		leadResult := runCall(runner, PeerReplicaCall{
			Role:     "lead",
			Replica:  -1,
			Round:    roundsRun,
			Prompt:   LeadPrompt(LeadPromptOptions{Task: request.Task, Replicas: request.Replicas, BoardSnapshot: board.SnapshotForLead(), Failures: failures}),
			MaxSteps: request.MaxStepsPerReplica,
			Ctx:      controllerCtx,
		})
		if !leadResult.aborted && leadResult.outcome.Success && strings.TrimSpace(leadResult.outcome.Response) != "" {
			summary, _ = TruncateToBytes(strings.TrimSpace(leadResult.outcome.Response), PeerLimits.SummaryCapBytes)
			summarySource = "lead"
		} else {
			reason := strings.TrimSpace(leadResult.outcome.Error)
			if leadResult.aborted {
				reason = "the run was stopped during synthesis"
			}
			if reason == "" {
				reason = "the lead returned no synthesis"
			}
			state.notes = append(state.notes, fmt.Sprintf("lead synthesis failed (%s); returning the board digest instead", reason))
		}
	}

	if summary == "" && anyConclusion {
		summary = fallbackDigest(state)
		summarySource = "fallback"
	}

	completed := 0
	for _, report := range reports {
		if report.Status == "completed" {
			completed++
		}
	}
	status := PeerStatusFailed
	if stop := getStop(); stop != "" {
		status = stop
	} else if anyConclusion {
		if completed == len(reports) && summarySource == "lead" {
			status = PeerStatusCompleted
		} else {
			status = PeerStatusPartial
		}
	}

	return PeerRunResult{
		Status:        status,
		Summary:       summary,
		SummarySource: summarySource,
		Replicas:      reports,
		CallsUsed:     callsUsed,
		PlannedCalls:  request.PlannedCalls,
		RoundsRun:     roundsRun,
		Board:         board.Stats(),
		Notes:         state.notes,
	}
}

// FormatPeerResult 生成主对话收到的紧凑摘要（复制体转录永不返回）。
func FormatPeerResult(result PeerRunResult) string {
	lines := []string{fmt.Sprintf("Peer exploration %s: %d replicas, %d round(s) run, %d/%d model calls used.", result.Status, len(result.Replicas), result.RoundsRun, result.CallsUsed, result.PlannedCalls)}
	for _, report := range result.Replicas {
		line := fmt.Sprintf("- peer-%d [%s, %d round(s)] %s", report.Replica+1, report.Status, report.RoundsCompleted, report.Angle)
		if report.Error != "" {
			line += " - " + report.Error
		}
		lines = append(lines, line)
	}
	boardLine := fmt.Sprintf("Board: %d message(s), %d bytes stored, per-message cap %d bytes, snapshot bound %d bytes per replica", result.Board.Messages, result.Board.StoredBytes, result.Board.MessageCapBytes, result.Board.SnapshotByteBound)
	if result.Board.TruncatedMessages > 0 {
		boardLine += fmt.Sprintf(", %d truncated", result.Board.TruncatedMessages)
	}
	if result.Board.DroppedMessages > 0 {
		boardLine += fmt.Sprintf(", %d dropped", result.Board.DroppedMessages)
	}
	boardLine += ". Only conclusions were shared between replicas; replica transcripts stay in their child sessions."
	lines = append(lines, boardLine)
	if len(result.Notes) > 0 {
		noteLines := make([]string, 0, len(result.Notes))
		for _, note := range result.Notes {
			noteLines = append(noteLines, "- "+note)
		}
		lines = append(lines, "Notes:\n"+strings.Join(noteLines, "\n"))
	}
	if result.Summary != "" {
		if result.SummarySource == "lead" {
			lines = append(lines, "Lead synthesis:\n"+result.Summary)
		} else {
			lines = append(lines, "Board digest (no lead synthesis):\n"+result.Summary)
		}
	} else {
		lines = append(lines, "No replica produced a conclusion. Treat this exploration as not done; the failures above are the result.")
	}
	return strings.Join(lines, "\n\n")
}
