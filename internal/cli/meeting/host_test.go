// 会议宿主测试：报告打印与花费、后台回合、停止、@提及、未知角色。
// 阶段 2 的外部 ACP 成员集成用例依赖 core/meeting/node 的 ACP 客户端与工作树，
// 待 14.1 落盘后启用，当前显式跳过。
//
// 来源：extensions/cli/src/meeting/host.test.ts
package meeting

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func hostWith(runner MemberRunner) *MeetingHost {
	return NewMeetingHost(MeetingHostDeps{
		CreateRunner:       func() MemberRunner { return runner },
		RoleIsDispatchable: func(role string) bool { return role != "nope" },
		AvailableRoles:     func() []string { return []string{"explore", "verification", "research"} },
		Cwd:                func() string { return "/tmp" },
		LoadKernels:        func() ([]KernelConfig, []string) { return []KernelConfig{}, nil },
	})
}

func echoRunner(member MeetingMember, prompt string, signal context.Context, runCtx *MemberRunContext) (MemberRunResult, error) {
	return MemberRunResult{
		Body:       member.Name + " reporting.\nFINDING: " + member.Name + " found a thing",
		SessionID:  "child-" + member.Name,
		Usage:      &MemberUsage{Tokens: 100, Usd: 0.01},
		ProcessLog: member.Name + " tool noise that must not sync",
	}, nil
}

func TestMeetingHost(t *testing.T) {
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(i18n.LocaleEn) })

	t.Run("prints report bodies and spend when waited on, process stays out", func(t *testing.T) {
		host := hostWith(echoRunner)
		output, err := host.Handle(ParseMeetingCommand([]string{"is", "the", "cache", "sound?", "--wait"}))
		if err != nil {
			t.Fatal(err)
		}
		for _, expected := range []string{"explore reporting.", "verification reporting.", "research reporting.", "300 tokens"} {
			if !strings.Contains(output, expected) {
				t.Fatalf("output missing %q:\n%s", expected, output)
			}
		}
		if strings.Contains(output, "tool noise") {
			t.Fatalf("process log leaked into output:\n%s", output)
		}
		log, ok := host.CurrentRoom().processLogOf("explore")
		if !ok || !strings.Contains(log, "tool noise") {
			t.Fatalf("process log = %q", log)
		}
		snapshot := host.CurrentRoom().snapshot()
		if len(snapshot.Board.Findings) != 3 {
			t.Fatalf("findings = %v", snapshot.Board.Findings)
		}
		if snapshot.Budget.SpentTokens != 300 {
			t.Fatalf("spent tokens = %d", snapshot.Budget.SpentTokens)
		}
		status, _ := host.Handle(ParseMeetingCommand([]string{"status"}))
		if strings.Contains(status, "explore reporting.") {
			t.Fatalf("already printed report repeated:\n%s", status)
		}
		if !strings.Contains(status, "FINDING: explore found a thing") {
			t.Fatalf("status missing board finding:\n%s", status)
		}
	})

	t.Run("runs in the background by default and drains reports on status", func(t *testing.T) {
		var mu sync.Mutex
		var releases []func()
		gated := func(member MeetingMember, prompt string, signal context.Context, runCtx *MemberRunContext) (MemberRunResult, error) {
			done := make(chan MemberRunResult, 1)
			mu.Lock()
			releases = append(releases, func() {
				done <- MemberRunResult{Body: member.Name + " done", Usage: &MemberUsage{Tokens: 1}}
			})
			mu.Unlock()
			select {
			case result := <-done:
				return result, nil
			case <-signal.Done():
				return MemberRunResult{}, signal.Err()
			}
		}
		host := hostWith(gated)
		started, _ := host.Handle(ParseMeetingCommand([]string{"topic"}))
		if !strings.Contains(started, "/meeting status") {
			t.Fatalf("started = %q", started)
		}
		if !host.IsRunning() {
			t.Fatal("host should be running")
		}
		review, _ := host.Handle(ParseMeetingCommand([]string{"review"}))
		if !strings.Contains(review, "still running") {
			t.Fatalf("review while busy = %q", review)
		}
		deadline := time.Now().Add(2 * time.Second)
		for {
			mu.Lock()
			count := len(releases)
			mu.Unlock()
			if count >= 3 || time.Now().After(deadline) {
				break
			}
			time.Sleep(2 * time.Millisecond)
		}
		mu.Lock()
		toRelease := append([]func(){}, releases...)
		mu.Unlock()
		for _, release := range toRelease {
			release()
		}
		for host.IsRunning() && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if host.IsRunning() {
			t.Fatal("host should have finished")
		}
		status, _ := host.Handle(ParseMeetingCommand([]string{"status"}))
		if !strings.Contains(status, "done") {
			t.Fatalf("status = %q", status)
		}
	})

	t.Run("stop aborts in-flight members and closes the room", func(t *testing.T) {
		hanging := func(member MeetingMember, prompt string, signal context.Context, runCtx *MemberRunContext) (MemberRunResult, error) {
			<-signal.Done()
			return MemberRunResult{}, &meetingError{"stopped"}
		}
		host := hostWith(hanging)
		_, _ = host.Handle(ParseMeetingCommand([]string{"long", "topic"}))
		if !host.IsRunning() {
			t.Fatal("host should be running")
		}
		stopped, _ := host.Handle(ParseMeetingCommand([]string{"stop"}))
		if !strings.Contains(stopped, "stopped") {
			t.Fatalf("stopped = %q", stopped)
		}
		stopDeadline := time.Now().Add(2 * time.Second)
		for host.IsRunning() && time.Now().Before(stopDeadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if host.IsRunning() {
			t.Fatal("host should have stopped")
		}
		snapshot := host.CurrentRoom().snapshot()
		if snapshot.Phase != "stopped" {
			t.Fatalf("phase = %q", snapshot.Phase)
		}
		for _, member := range snapshot.Members {
			if member.Status != "stopped" {
				t.Fatalf("member %s status = %q, want stopped", member.Name, member.Status)
			}
		}
	})

	t.Run("say with an @mention runs only that member", func(t *testing.T) {
		var mu sync.Mutex
		var calls []string
		counting := func(member MeetingMember, prompt string, signal context.Context, runCtx *MemberRunContext) (MemberRunResult, error) {
			mu.Lock()
			calls = append(calls, member.Name)
			mu.Unlock()
			return MemberRunResult{Body: member.Name + " again"}, nil
		}
		host := hostWith(counting)
		_, _ = host.Handle(ParseMeetingCommand([]string{"topic", "--wait"}))
		mu.Lock()
		calls = nil
		mu.Unlock()
		output, _ := host.Handle(ParseMeetingCommand([]string{"say", "@verification", "recheck", "--wait"}))
		mu.Lock()
		got := append([]string(nil), calls...)
		mu.Unlock()
		if len(got) != 1 || got[0] != "verification" {
			t.Fatalf("calls = %v", got)
		}
		if !strings.Contains(output, "verification again") {
			t.Fatalf("output = %q", output)
		}
	})

	t.Run("refuses unknown roles and rounds without a meeting", func(t *testing.T) {
		host := hostWith(echoRunner)
		review, _ := host.Handle(ParseMeetingCommand([]string{"review"}))
		if !strings.Contains(review, "No meeting") {
			t.Fatalf("review = %q", review)
		}
		output, _ := host.Handle(ParseMeetingCommand([]string{"topic", "--members", "explore,nope"}))
		if !strings.Contains(output, "nope") {
			t.Fatalf("output = %q", output)
		}
		if host.CurrentRoom() != nil {
			t.Fatal("room should not exist")
		}
	})
}

func TestMeetingHostExternalMembers(t *testing.T) {
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(i18n.LocaleEn) })

	t.Run("runs an external member in its worktree, forwards permission, merges on confirm", func(t *testing.T) {
		t.Skip("skip: core/meeting/node ACP 客户端与工作树（14.1）未落盘，mock ACP agent 集成用例待其落盘后启用")
	})

	t.Run("refuses an unknown external kernel before opening a room", func(t *testing.T) {
		host := NewMeetingHost(MeetingHostDeps{
			CreateRunner:       func() MemberRunner { return echoRunner },
			RoleIsDispatchable: func(role string) bool { return true },
			AvailableRoles:     func() []string { return []string{"explore"} },
			LoadKernels:        func() ([]KernelConfig, []string) { return []KernelConfig{}, nil },
		})
		output, _ := host.Handle(ParseMeetingCommand([]string{"topic", "--members", "acp:ghost"}))
		if !strings.Contains(output, `Unknown agent kernel "ghost"`) {
			t.Fatalf("output = %q", output)
		}
		if host.CurrentRoom() != nil {
			t.Fatal("room should not exist")
		}
	})
}
