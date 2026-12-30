// Peer 探索引擎测试：规范化、预算拒绝、并行复制体、失败降级、取消与截止时间。
//
// 来源：extensions/cli/src/peer/engine.test.ts
package peer

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	corepeer "github.com/linanwanttodo/TNT/internal/core/peer"
)

func intPointer(value int) *int { return &value }

func normalizedRequest(t *testing.T, raw corepeer.PeerRequest) corepeer.NormalizedPeerRequest {
	t.Helper()
	normalized, err := corepeer.NormalizePeerRequest(raw)
	if err != nil {
		t.Fatal(err)
	}
	return normalized
}

func defaultRequest(t *testing.T) corepeer.NormalizedPeerRequest {
	return normalizedRequest(t, corepeer.PeerRequest{Task: "Should the cache be write-through?"})
}

func TestNormalizePeerRequest(t *testing.T) {
	t.Run("plans replicas x rounds + lead and defaults the angles apart", func(t *testing.T) {
		normalized := defaultRequest(t)
		if normalized.Replicas != 3 || normalized.Rounds != 2 || normalized.PlannedCalls != 7 {
			t.Fatalf("normalized = %+v", normalized)
		}
		seen := map[string]bool{}
		for _, angle := range normalized.Angles {
			seen[angle] = true
		}
		if len(seen) != 3 {
			t.Fatalf("angles = %v", normalized.Angles)
		}
	})

	t.Run("refuses an over-budget plan before any dispatch", func(t *testing.T) {
		_, err := corepeer.NormalizePeerRequest(corepeer.PeerRequest{
			Task: "q", Replicas: intPointer(5), Rounds: intPointer(3), MaxTotalCalls: intPointer(10),
		})
		if err == nil {
			t.Fatal("expected an error")
		}
		if !strings.Contains(err.Error(), "16 model calls") || !strings.Contains(err.Error(), "No calls were made") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("clamps replica and round counts and says so in the notes", func(t *testing.T) {
		normalized := normalizedRequest(t, corepeer.PeerRequest{Task: "q", Replicas: intPointer(99), Rounds: intPointer(0)})
		if normalized.Replicas != 5 || normalized.Rounds != 1 {
			t.Fatalf("normalized = %+v", normalized)
		}
		joined := strings.Join(normalized.Notes, " ")
		if !strings.Contains(joined, "replicas clamped") || !strings.Contains(joined, "rounds clamped") {
			t.Fatalf("notes = %v", normalized.Notes)
		}
	})

	t.Run("rejects an empty task and an oversized one", func(t *testing.T) {
		if _, err := corepeer.NormalizePeerRequest(corepeer.PeerRequest{Task: "  "}); err == nil {
			t.Fatal("empty task should fail")
		}
		if _, err := corepeer.NormalizePeerRequest(corepeer.PeerRequest{Task: strings.Repeat("x", 40_000)}); err == nil {
			t.Fatal("oversized task should fail")
		}
	})

	t.Run("cycles caller angles across replicas", func(t *testing.T) {
		normalized := normalizedRequest(t, corepeer.PeerRequest{Task: "q", Replicas: intPointer(3), Angles: []string{"cost", "correctness"}})
		want := []string{"cost", "correctness", "cost"}
		if strings.Join(normalized.Angles, ",") != strings.Join(want, ",") {
			t.Fatalf("angles = %v", normalized.Angles)
		}
	})
}

func TestRunPeerExplorationWithMockReplicas(t *testing.T) {
	t.Run("runs replicas in parallel, syncs conclusions, and leads", func(t *testing.T) {
		var callsMu sync.Mutex
		var calls []corepeer.PeerReplicaCall
		var inFlight int32
		var maxInFlight int32
		runner := func(call corepeer.PeerReplicaCall) (corepeer.PeerReplicaOutcome, error) {
			callsMu.Lock()
			calls = append(calls, call)
			callsMu.Unlock()
			current := atomic.AddInt32(&inFlight, 1)
			for {
				previous := atomic.LoadInt32(&maxInFlight)
				if current <= previous || atomic.CompareAndSwapInt32(&maxInFlight, previous, current) {
					break
				}
			}
			time.Sleep(5 * time.Millisecond)
			atomic.AddInt32(&inFlight, -1)
			if call.Role == "lead" {
				return corepeer.PeerReplicaOutcome{Success: true, Response: "Synthesis: write-through wins."}, nil
			}
			return corepeer.PeerReplicaOutcome{Success: true, Response: "peer-" + itoaLocal(call.Replica+1) + " round " + itoaLocal(call.Round) + " conclusion"}, nil
		}

		result := corepeer.RunPeerExploration(corepeer.PeerRunOptions{Request: defaultRequest(t), Runner: runner})
		if result.Status != corepeer.PeerStatusCompleted || result.SummarySource != "lead" {
			t.Fatalf("result = %+v", result)
		}
		if !strings.Contains(result.Summary, "write-through wins") || result.CallsUsed != 7 || result.RoundsRun != 2 {
			t.Fatalf("result = %+v", result)
		}
		if maxInFlight != 3 {
			t.Fatalf("maxInFlight = %d, want 3", maxInFlight)
		}

		callsMu.Lock()
		allCalls := append([]corepeer.PeerReplicaCall(nil), calls...)
		callsMu.Unlock()
		var round2 []corepeer.PeerReplicaCall
		for _, call := range allCalls {
			if call.Role == "replica" && call.Round == 2 {
				round2 = append(round2, call)
			}
		}
		if len(round2) != 3 {
			t.Fatalf("round2 calls = %d", len(round2))
		}
		var first *corepeer.PeerReplicaCall
		for i := range round2 {
			if round2[i].Replica == 0 {
				first = &round2[i]
			}
		}
		if first == nil {
			t.Fatal("missing replica 0 round 2 call")
		}
		for _, want := range []string{
			"peer-2 round 1 conclusion",
			"peer-3 round 1 conclusion",
			"Your conclusion from the previous round:\npeer-1 round 1 conclusion",
		} {
			if !strings.Contains(first.Prompt, want) {
				t.Fatalf("replica 0 round 2 prompt missing %q:\n%s", want, first.Prompt)
			}
		}
		var lead *corepeer.PeerReplicaCall
		for i := range allCalls {
			if allCalls[i].Role == "lead" {
				lead = &allCalls[i]
			}
		}
		if lead == nil {
			t.Fatal("missing lead call")
		}
		if !strings.Contains(lead.Prompt, "peer-1 round 2 conclusion") || strings.Contains(lead.Prompt, "round 1 conclusion") {
			t.Fatalf("lead prompt = %q", lead.Prompt)
		}
		digest := corepeer.FormatPeerResult(result)
		if !strings.Contains(digest, "7/7 model calls used") || !strings.Contains(digest, "Lead synthesis:") || strings.Contains(digest, "round 1 conclusion") {
			t.Fatalf("digest = %q", digest)
		}
	})

	t.Run("keeps going when one replica fails and names the missing angle", func(t *testing.T) {
		var promptsMu sync.Mutex
		var prompts []string
		runner := func(call corepeer.PeerReplicaCall) (corepeer.PeerReplicaOutcome, error) {
			promptsMu.Lock()
			prompts = append(prompts, call.Prompt)
			promptsMu.Unlock()
			if call.Role == "lead" {
				return corepeer.PeerReplicaOutcome{Success: true, Response: "synthesis with a gap"}, nil
			}
			if call.Replica == 1 {
				return corepeer.PeerReplicaOutcome{Success: false, Error: "provider 500"}, nil
			}
			return corepeer.PeerReplicaOutcome{Success: true, Response: "peer-" + itoaLocal(call.Replica+1) + " r" + itoaLocal(call.Round)}, nil
		}
		result := corepeer.RunPeerExploration(corepeer.PeerRunOptions{Request: defaultRequest(t), Runner: runner})
		if result.Status != corepeer.PeerStatusPartial {
			t.Fatalf("status = %q", result.Status)
		}
		if result.Replicas[1].Status != "failed" || !strings.Contains(result.Replicas[1].Error, "provider 500") {
			t.Fatalf("replica 1 = %+v", result.Replicas[1])
		}
		if result.Replicas[0].Status != "completed" {
			t.Fatalf("replica 0 = %+v", result.Replicas[0])
		}
		if result.CallsUsed != 6 {
			t.Fatalf("callsUsed = %d", result.CallsUsed)
		}
		promptsMu.Lock()
		allPrompts := append([]string(nil), prompts...)
		promptsMu.Unlock()
		sawFailure, sawGap := false, false
		for _, prompt := range allPrompts {
			if strings.Contains(prompt, "peer-2 failed") {
				sawFailure = true
			}
			if strings.Contains(prompt, "Replicas that failed or were cut short") {
				sawGap = true
			}
		}
		if !sawFailure || !sawGap {
			t.Fatalf("prompts missing failure context: %v", allPrompts)
		}
		if !strings.Contains(corepeer.FormatPeerResult(result), "provider 500") {
			t.Fatal("formatted result should mention the failure")
		}
	})

	t.Run("fails explicitly with no lead call when every replica fails", func(t *testing.T) {
		var leadCalls int32
		runner := func(call corepeer.PeerReplicaCall) (corepeer.PeerReplicaOutcome, error) {
			if call.Role == "lead" {
				atomic.AddInt32(&leadCalls, 1)
			}
			return corepeer.PeerReplicaOutcome{Success: false, Error: "no model"}, nil
		}
		result := corepeer.RunPeerExploration(corepeer.PeerRunOptions{Request: defaultRequest(t), Runner: runner})
		if result.Status != corepeer.PeerStatusFailed || result.Summary != "" || result.SummarySource != "none" {
			t.Fatalf("result = %+v", result)
		}
		if leadCalls != 0 || result.CallsUsed != 3 {
			t.Fatalf("leadCalls = %d callsUsed = %d", leadCalls, result.CallsUsed)
		}
		if !strings.Contains(corepeer.FormatPeerResult(result), "No replica produced a conclusion") {
			t.Fatal("formatted result missing failure text")
		}
	})

	t.Run("falls back to a capped board digest when the lead fails", func(t *testing.T) {
		runner := func(call corepeer.PeerReplicaCall) (corepeer.PeerReplicaOutcome, error) {
			if call.Role == "lead" {
				return corepeer.PeerReplicaOutcome{Success: false, Error: "lead provider down"}, nil
			}
			return corepeer.PeerReplicaOutcome{Success: true, Response: strings.Repeat("finding "+itoaLocal(call.Replica)+" ", 400)}, nil
		}
		result := corepeer.RunPeerExploration(corepeer.PeerRunOptions{
			Request: normalizedRequest(t, corepeer.PeerRequest{Task: "q", Replicas: intPointer(2), Rounds: intPointer(1)}),
			Runner:  runner,
		})
		if result.Status != corepeer.PeerStatusPartial || result.SummarySource != "fallback" {
			t.Fatalf("result = %+v", result)
		}
		if !strings.Contains(strings.Join(result.Notes, " "), "lead synthesis failed") {
			t.Fatalf("notes = %v", result.Notes)
		}
		if len(result.Summary) > 8*1024+64 || !strings.Contains(result.Summary, "[peer-1]") {
			t.Fatalf("summary len = %d", len(result.Summary))
		}
	})

	t.Run("truncates oversized conclusions at the board cap and notes it", func(t *testing.T) {
		runner := func(call corepeer.PeerReplicaCall) (corepeer.PeerReplicaOutcome, error) {
			if call.Role == "lead" {
				return corepeer.PeerReplicaOutcome{Success: true, Response: "ok"}, nil
			}
			return corepeer.PeerReplicaOutcome{Success: true, Response: strings.Repeat("z", 100_000)}, nil
		}
		result := corepeer.RunPeerExploration(corepeer.PeerRunOptions{
			Request: normalizedRequest(t, corepeer.PeerRequest{Task: "q", Replicas: intPointer(2), Rounds: intPointer(1)}),
			Runner:  runner,
		})
		if result.Board.TruncatedMessages != 2 {
			t.Fatalf("truncated = %d", result.Board.TruncatedMessages)
		}
		if result.Board.StoredBytes > 2*8*1024 {
			t.Fatalf("storedBytes = %d", result.Board.StoredBytes)
		}
		if !strings.Contains(strings.Join(result.Notes, " "), "truncated at the 8192-byte") {
			t.Fatalf("notes = %v", result.Notes)
		}
	})

	t.Run("stops every replica in flight when the parent aborts", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		var signalsMu sync.Mutex
		var seenSignals []context.Context
		runner := func(call corepeer.PeerReplicaCall) (corepeer.PeerReplicaOutcome, error) {
			signalsMu.Lock()
			seenSignals = append(seenSignals, call.Ctx)
			signalsMu.Unlock()
			if call.Role == "lead" {
				return corepeer.PeerReplicaOutcome{Success: true, Response: "should not run"}, nil
			}
			if call.Round == 1 {
				return corepeer.PeerReplicaOutcome{Success: true, Response: "r1 peer-" + itoaLocal(call.Replica+1)}, nil
			}
			<-call.Ctx.Done()
			return corepeer.PeerReplicaOutcome{Success: false, Error: "aborted"}, nil
		}
		done := make(chan corepeer.PeerRunResult, 1)
		go func() {
			done <- corepeer.RunPeerExploration(corepeer.PeerRunOptions{Request: defaultRequest(t), Runner: runner, Signal: ctx})
		}()
		time.Sleep(20 * time.Millisecond)
		cancel()
		result := <-done
		if result.Status != corepeer.PeerStatusCancelled {
			t.Fatalf("status = %q", result.Status)
		}
		signalsMu.Lock()
		for _, signal := range seenSignals {
			if signal.Err() == nil {
				t.Fatalf("all seen signals should be aborted")
			}
		}
		signalsMu.Unlock()
		if result.SummarySource != "fallback" || !strings.Contains(result.Summary, "r1 peer-1") {
			t.Fatalf("result = %+v", result)
		}
		for _, report := range result.Replicas {
			if report.Status != "degraded" {
				t.Fatalf("replica %+v should be degraded", report)
			}
		}
	})

	t.Run("settles at the deadline even if a replica ignores its signal", func(t *testing.T) {
		runner := func(call corepeer.PeerReplicaCall) (corepeer.PeerReplicaOutcome, error) {
			time.Sleep(5 * time.Second)
			return corepeer.PeerReplicaOutcome{Success: true, Response: "too late"}, nil
		}
		started := time.Now()
		result := corepeer.RunPeerExploration(corepeer.PeerRunOptions{
			Request: normalizedRequest(t, corepeer.PeerRequest{Task: "q", Replicas: intPointer(2), Rounds: intPointer(1), DeadlineMs: intPointer(30)}),
			Runner:  runner,
		})
		if time.Since(started) >= 2*time.Second {
			t.Fatal("deadline did not settle promptly")
		}
		if result.Status != corepeer.PeerStatusTimedOut {
			t.Fatalf("status = %q", result.Status)
		}
		for _, report := range result.Replicas {
			if report.Status != "cancelled" {
				t.Fatalf("replica %+v should be cancelled", report)
			}
		}
		if result.Summary != "" {
			t.Fatalf("summary = %q", result.Summary)
		}
	})

	t.Run("passes the per-replica step cap to every call", func(t *testing.T) {
		var stepsMu sync.Mutex
		var steps []int
		runner := func(call corepeer.PeerReplicaCall) (corepeer.PeerReplicaOutcome, error) {
			stepsMu.Lock()
			steps = append(steps, call.MaxSteps)
			stepsMu.Unlock()
			return corepeer.PeerReplicaOutcome{Success: true, Response: "done"}, nil
		}
		corepeer.RunPeerExploration(corepeer.PeerRunOptions{
			Request: normalizedRequest(t, corepeer.PeerRequest{Task: "q", MaxStepsPerReplica: intPointer(7)}),
			Runner:  runner,
		})
		if len(steps) != 7 {
			t.Fatalf("steps = %v", steps)
		}
		for _, step := range steps {
			if step != 7 {
				t.Fatalf("steps = %v", steps)
			}
		}
	})
}

func itoaLocal(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
