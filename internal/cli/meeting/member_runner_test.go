// 原生成员运行器测试：结果映射、中止桥接、错误与未知角色。
//
// 来源：extensions/cli/src/meeting/memberRunner.test.ts
package meeting

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func runnerMember() MeetingMember {
	return MeetingMember{ID: "explore", Name: "explore", Role: "explore", Status: "working", RoundsSpoken: 0}
}

func runnerDeps(execute func(ctx context.Context, options SubAgentOptions) (SubAgentResult, error)) NativeMemberRunnerDeps {
	return NativeMemberRunnerDeps{
		ResolveAgent: func(role string) any {
			if role == "explore" {
				return map[string]any{"name": role}
			}
			return nil
		},
		Execute:         execute,
		ParentSessionID: func() string { return "parent-1" },
		UsageForChild: func(childSessionID string) *MemberUsage {
			if childSessionID == "child-1" {
				return &MemberUsage{Tokens: 1200, Usd: 0.03}
			}
			return nil
		},
	}
}

func TestCreateNativeMemberRunner(t *testing.T) {
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(i18n.LocaleEn) })

	t.Run("maps body, session, usage and process log from the dispatch", func(t *testing.T) {
		var seenPrompt, seenParent string
		execute := func(ctx context.Context, options SubAgentOptions) (SubAgentResult, error) {
			seenPrompt = options.Prompt
			seenParent = options.ParentSessionID
			if options.OnOutputUpdate != nil {
				options.OnOutputUpdate("tool output\nfinal answer")
			}
			return SubAgentResult{Success: true, Response: "final answer", ChildSessionID: "child-1"}, nil
		}
		runner := CreateNativeMemberRunner(runnerDeps(execute))
		result, err := runner(runnerMember(), "brief", context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if result.Body != "final answer" || result.SessionID != "child-1" || result.ProcessLog != "tool output\nfinal answer" {
			t.Fatalf("unexpected result: %+v", result)
		}
		if result.Usage == nil || result.Usage.Tokens != 1200 || result.Usage.Usd != 0.03 {
			t.Fatalf("usage = %+v", result.Usage)
		}
		if seenPrompt != "brief" || seenParent != "parent-1" {
			t.Fatalf("execute args = %q %q", seenPrompt, seenParent)
		}
	})

	t.Run("bridges the room signal into the executor's abort controller", func(t *testing.T) {
		var seenCtx context.Context
		execute := func(ctx context.Context, options SubAgentOptions) (SubAgentResult, error) {
			seenCtx = ctx
			select {} // 永不结束，模拟忽略信号的提供方
		}
		runner := CreateNativeMemberRunner(runnerDeps(execute))
		signal, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() {
			_, err := runner(runnerMember(), "brief", signal, nil)
			done <- err
		}()
		time.Sleep(5 * time.Millisecond)
		cancel()
		select {
		case err := <-done:
			if err == nil || !strings.Contains(err.Error(), "stopped") {
				t.Fatalf("expected stopped error, got %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("runner did not reject on abort")
		}
		deadline := time.Now().Add(time.Second)
		for seenCtx == nil && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		if seenCtx == nil || seenCtx.Err() == nil {
			t.Fatalf("executor context was not aborted: %v", seenCtx)
		}
	})

	t.Run("throws the dispatch error so the room can mark the member failed", func(t *testing.T) {
		execute := func(ctx context.Context, options SubAgentOptions) (SubAgentResult, error) {
			return SubAgentResult{Success: false, Error: "provider exploded"}, nil
		}
		runner := CreateNativeMemberRunner(runnerDeps(execute))
		_, err := runner(runnerMember(), "brief", context.Background(), nil)
		if err == nil || !strings.Contains(err.Error(), "provider exploded") {
			t.Fatalf("expected provider error, got %v", err)
		}
	})

	t.Run("rejects an unknown role before dispatching", func(t *testing.T) {
		called := false
		execute := func(ctx context.Context, options SubAgentOptions) (SubAgentResult, error) {
			called = true
			return SubAgentResult{}, nil
		}
		runner := CreateNativeMemberRunner(runnerDeps(execute))
		member := runnerMember()
		member.Role = "nope"
		member.Name = "nope"
		_, err := runner(member, "brief", context.Background(), nil)
		if err == nil || !strings.Contains(err.Error(), "unknown meeting member role") {
			t.Fatalf("expected unknown role error, got %v", err)
		}
		if called {
			t.Fatal("execute must not be called for an unknown role")
		}
	})
}
