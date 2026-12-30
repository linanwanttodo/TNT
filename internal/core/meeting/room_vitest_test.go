// MeetingRoom 的单元测试，逐条对应 room.vitest.ts。
package meeting

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

var testMembers = []MeetingRoomMemberOption{
	{ID: "a", Name: "explore", Role: "explore"},
	{ID: "b", Name: "verify", Role: "verification"},
}

func scriptedRunner(replies map[string]string, seenPrompts *[]string, mu *sync.Mutex) MemberRunner {
	return func(ctx context.Context, member MeetingMember, prompt string, runCtx *MemberRunContext) (MemberRunResult, error) {
		if seenPrompts != nil {
			mu.Lock()
			*seenPrompts = append(*seenPrompts, prompt)
			mu.Unlock()
		}
		body, ok := replies[member.ID]
		if !ok {
			body = member.Name + " report"
		}
		return MemberRunResult{
			Body:       body,
			SessionID:  "session-" + member.ID,
			Usage:      &MemberUsage{Tokens: 100, USD: 0.01},
			ProcessLog: "TOOLLOG-" + member.ID + ": ran secret-command --flag",
		}, nil
	}
}

func intPtr(v int) *int           { return &v }
func floatPtr(v float64) *float64 { return &v }

func TestMeetingRoomBroadcastsAndPinsBoard(t *testing.T) {
	room, err := NewMeetingRoom(MeetingRoomOptions{
		Topic:   "Ship the parser?",
		Members: testMembers,
		Runner: scriptedRunner(map[string]string{
			"a": "Parser is ready.\nFINDING: tests cover the edge cases",
			"b": "One gap remains.\nTODO: add fuzz case",
		}, nil, nil),
	})
	if err != nil {
		t.Fatalf("NewMeetingRoom: %v", err)
	}
	if err := room.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	snap := room.Snapshot()
	if snap.Round != 1 {
		t.Fatalf("round = %d", snap.Round)
	}
	authors := make([]string, 0, len(snap.Messages))
	for _, m := range snap.Messages {
		authors = append(authors, m.AuthorID)
	}
	if strings.Join(authors, ",") != "host,a,b" {
		t.Fatalf("authors = %v", authors)
	}
	if len(snap.Board.Findings) != 1 || snap.Board.Findings[0] != "tests cover the edge cases" {
		t.Fatalf("findings = %v", snap.Board.Findings)
	}
	if len(snap.Board.Todos) != 1 || snap.Board.Todos[0] != "add fuzz case" {
		t.Fatalf("todos = %v", snap.Board.Todos)
	}
	if snap.Budget.SpentTokens != 200 {
		t.Fatalf("spentTokens = %d", snap.Budget.SpentTokens)
	}
	for _, m := range snap.Members {
		if m.SessionID == "" {
			t.Fatalf("member %s missing session id", m.ID)
		}
	}
}

func TestMeetingRoomNeverSyncsProcessLogs(t *testing.T) {
	prompts := []string{}
	mu := &sync.Mutex{}
	room, err := NewMeetingRoom(MeetingRoomOptions{
		Topic:   "Topic",
		Members: testMembers,
		Runner:  scriptedRunner(map[string]string{}, &prompts, mu),
	})
	if err != nil {
		t.Fatalf("NewMeetingRoom: %v", err)
	}
	if err := room.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := room.Review(); err != nil {
		t.Fatalf("Review: %v", err)
	}
	mu.Lock()
	reviewPrompts := append([]string(nil), prompts[2:]...)
	mu.Unlock()
	if len(reviewPrompts) != 2 {
		t.Fatalf("review prompts len = %d", len(reviewPrompts))
	}
	for _, prompt := range reviewPrompts {
		if !strings.Contains(prompt, "report") {
			t.Fatalf("prompt missing report: %s", prompt)
		}
		if strings.Contains(prompt, "TOOLLOG") || strings.Contains(prompt, "secret-command") {
			t.Fatalf("prompt leaked process log: %s", prompt)
		}
	}
	log, ok := room.ProcessLogOf("a")
	if !ok || !strings.Contains(log, "TOOLLOG-a") {
		t.Fatalf("process log = %q, ok=%v", log, ok)
	}
	data, _ := json.Marshal(room.Snapshot())
	if strings.Contains(string(data), "TOOLLOG") {
		t.Fatalf("snapshot leaked process log")
	}
}

func TestMeetingRoomMentions(t *testing.T) {
	calls := []string{}
	mu := &sync.Mutex{}
	runner := func(ctx context.Context, member MeetingMember, prompt string, runCtx *MemberRunContext) (MemberRunResult, error) {
		mu.Lock()
		calls = append(calls, member.ID)
		mu.Unlock()
		return MemberRunResult{Body: "ok"}, nil
	}
	room, err := NewMeetingRoom(MeetingRoomOptions{Topic: "T", Members: testMembers, Runner: runner})
	if err != nil {
		t.Fatalf("NewMeetingRoom: %v", err)
	}
	if err := room.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	mu.Lock()
	calls = nil
	mu.Unlock()
	if err := room.HostSay("@verify please recheck the gap"); err != nil {
		t.Fatalf("HostSay: %v", err)
	}
	mu.Lock()
	if strings.Join(calls, ",") != "b" {
		t.Fatalf("calls = %v", calls)
	}
	calls = nil
	mu.Unlock()
	if err := room.HostSay("everyone update"); err != nil {
		t.Fatalf("HostSay: %v", err)
	}
	mu.Lock()
	got := append([]string(nil), calls...)
	mu.Unlock()
	sort.Strings(got)
	if strings.Join(got, ",") != "a,b" {
		t.Fatalf("calls = %v", got)
	}
}

func TestMeetingRoomEnforcesBudget(t *testing.T) {
	calls := 0
	mu := &sync.Mutex{}
	runner := func(ctx context.Context, member MeetingMember, prompt string, runCtx *MemberRunContext) (MemberRunResult, error) {
		mu.Lock()
		calls++
		mu.Unlock()
		return MemberRunResult{Body: "ok", Usage: &MemberUsage{USD: 0.6}}, nil
	}
	room, err := NewMeetingRoom(MeetingRoomOptions{
		Topic:     "T",
		Members:   testMembers,
		Runner:    runner,
		MaxRounds: intPtr(10),
		MaxUsd:    floatPtr(1),
	})
	if err != nil {
		t.Fatalf("NewMeetingRoom: %v", err)
	}
	if err := room.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	mu.Lock()
	afterFirst := calls
	mu.Unlock()
	if err := room.HostSay("more"); err != nil {
		t.Fatalf("HostSay: %v", err)
	}
	mu.Lock()
	if calls != afterFirst {
		t.Fatalf("calls = %d, want %d", calls, afterFirst)
	}
	mu.Unlock()
	found := false
	for _, m := range room.Snapshot().Messages {
		if strings.Contains(m.Body, "budget reached") {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing budget reached message")
	}
}

func TestMeetingRoomStopAbortsAndBlocksRounds(t *testing.T) {
	aborted := []string{}
	mu := &sync.Mutex{}
	runner := func(ctx context.Context, member MeetingMember, prompt string, runCtx *MemberRunContext) (MemberRunResult, error) {
		<-ctx.Done()
		mu.Lock()
		aborted = append(aborted, member.ID)
		mu.Unlock()
		return MemberRunResult{}, errors.New("aborted")
	}
	room, err := NewMeetingRoom(MeetingRoomOptions{Topic: "T", Members: testMembers, Runner: runner})
	if err != nil {
		t.Fatalf("NewMeetingRoom: %v", err)
	}
	done := make(chan struct{})
	go func() {
		_ = room.Start()
		close(done)
	}()
	time.Sleep(10 * time.Millisecond)
	room.Stop()
	<-done
	mu.Lock()
	got := append([]string(nil), aborted...)
	mu.Unlock()
	sort.Strings(got)
	if strings.Join(got, ",") != "a,b" {
		t.Fatalf("aborted = %v", got)
	}
	if phase := room.Snapshot().Phase; phase != MeetingPhaseStopped {
		t.Fatalf("phase = %s", phase)
	}
	if err := room.HostSay("again"); err == nil || !strings.Contains(err.Error(), "stopped") {
		t.Fatalf("HostSay error = %v", err)
	}
}

func TestMeetingRoomCapsBodiesAndSummarizes(t *testing.T) {
	room, err := NewMeetingRoom(MeetingRoomOptions{
		Topic:   "T",
		Members: testMembers,
		Runner: scriptedRunner(map[string]string{
			"a": strings.Repeat("x", 40000),
			"b": "short",
		}, nil, nil),
	})
	if err != nil {
		t.Fatalf("NewMeetingRoom: %v", err)
	}
	if err := room.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	var bigBody string
	for _, m := range room.Snapshot().Messages {
		if m.AuthorID == "a" {
			bigBody = m.Body
		}
	}
	if !strings.Contains(bigBody, "body truncated") {
		t.Fatalf("big body not truncated")
	}
	if len(bigBody) >= 17000 {
		t.Fatalf("big body len = %d", len(bigBody))
	}
	if err := room.Summarize("b"); err != nil {
		t.Fatalf("Summarize: %v", err)
	}
	if phase := room.Snapshot().Phase; phase != MeetingPhaseDone {
		t.Fatalf("phase = %s", phase)
	}
}

func TestMeetingRoomMemberFailureIsReported(t *testing.T) {
	runner := func(ctx context.Context, member MeetingMember, prompt string, runCtx *MemberRunContext) (MemberRunResult, error) {
		if member.ID == "a" {
			return MemberRunResult{}, errors.New("model unavailable")
		}
		return MemberRunResult{Body: "fine"}, nil
	}
	room, err := NewMeetingRoom(MeetingRoomOptions{Topic: "T", Members: testMembers, Runner: runner})
	if err != nil {
		t.Fatalf("NewMeetingRoom: %v", err)
	}
	if err := room.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	snap := room.Snapshot()
	var statusA MemberStatus
	for _, m := range snap.Members {
		if m.ID == "a" {
			statusA = m.Status
		}
	}
	if statusA != MemberStatusFailed {
		t.Fatalf("member a status = %s", statusA)
	}
	hasFailure, hasFine := false, false
	for _, m := range snap.Messages {
		if strings.Contains(m.Body, "model unavailable") {
			hasFailure = true
		}
		if m.Body == "fine" {
			hasFine = true
		}
	}
	if !hasFailure || !hasFine {
		t.Fatalf("messages = %+v", snap.Messages)
	}
}
