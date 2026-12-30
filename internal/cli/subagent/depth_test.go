// 委派深度测试（对应 extensions/cli/src/subagent/depth.test.ts）。
//
// 来源：extensions/cli/src/subagent/depth.test.ts
package subagent

import (
	"errors"
	"math"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/subagent"
)

func intPtrDepth(v int) *int { return &v }

func TestDelegationDepth(t *testing.T) {
	t.Run("starts a top-level agent at depth zero", func(t *testing.T) {
		if subagent.DelegationDepthOf(nil, nil) != 0 {
			t.Fatal("nil header depth != 0")
		}
		if subagent.DelegationDepthOf(&subagent.DelegationDepthHeader{}, nil) != 0 {
			t.Fatal("empty header depth != 0")
		}
	})

	t.Run("combines the persisted depth with the runtime depth, taking the larger", func(t *testing.T) {
		if got := subagent.DelegationDepthOf(&subagent.DelegationDepthHeader{DelegationDepth: intPtrDepth(2)}, intPtrDepth(1)); got != 2 {
			t.Fatalf("got %d", got)
		}
		if got := subagent.DelegationDepthOf(&subagent.DelegationDepthHeader{DelegationDepth: intPtrDepth(1)}, intPtrDepth(3)); got != 3 {
			t.Fatalf("got %d", got)
		}
	})

	t.Run("does not let a resumed child restart the count", func(t *testing.T) {
		if got := subagent.DelegationDepthOf(&subagent.DelegationDepthHeader{DelegationDepth: intPtrDepth(1)}, intPtrDepth(0)); got != 1 {
			t.Fatalf("got %d", got)
		}
	})

	t.Run("allows one level of delegation by default", func(t *testing.T) {
		parent := subagent.DelegationContext{
			DelegationDepth:    0,
			MaxDelegationDepth: subagent.DEFAULT_MAX_SUBAGENT_DEPTH,
		}
		if !subagent.CanDelegate(parent) {
			t.Fatal("canDelegate = false")
		}
		depth, err := subagent.ResolveChildDepth(parent, nil)
		if err != nil || depth != 1 {
			t.Fatalf("depth=%d err=%v", depth, err)
		}
	})

	t.Run("refuses to delegate past the limit", func(t *testing.T) {
		child := subagent.DelegationContext{DelegationDepth: 1, MaxDelegationDepth: 1}
		if subagent.CanDelegate(child) {
			t.Fatal("canDelegate = true")
		}
		var depthErr *subagent.SubagentDepthError
		if _, err := subagent.ResolveChildDepth(child, nil); err == nil || !errors.As(err, &depthErr) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("counts from the persisted depth, not the runtime depth", func(t *testing.T) {
		context := subagent.DelegationContext{DelegationDepth: 0, MaxDelegationDepth: 1}
		var depthErr *subagent.SubagentDepthError
		if _, err := subagent.ResolveChildDepth(context, &subagent.DelegationDepthHeader{DelegationDepth: intPtrDepth(1)}); err == nil || !errors.As(err, &depthErr) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("allows a raised limit to permit deeper delegation", func(t *testing.T) {
		context := subagent.DelegationContext{DelegationDepth: 1, MaxDelegationDepth: 2}
		depth, err := subagent.ResolveChildDepth(context, nil)
		if err != nil || depth != 2 {
			t.Fatalf("depth=%d err=%v", depth, err)
		}
	})

	t.Run("rejects a depth that is no longer a safe integer", func(t *testing.T) {
		maxSafe := int(math.MaxInt64)
		// TS 的 MAX_SAFE_INTEGER 是 2^53-1；Go 侧用同值的 int。
		maxSafe = 1<<53 - 1
		context := subagent.DelegationContext{
			DelegationDepth:    maxSafe,
			MaxDelegationDepth: maxSafe,
		}
		_, err := subagent.ResolveChildDepth(context, nil)
		if err == nil {
			t.Fatal("err = nil")
		}
	})
}

func TestSummonedTeamRunDepth(t *testing.T) {
	max := subagent.TEAM_RUN_MAX_SUBAGENT_DEPTH

	t.Run("lets the lead at depth 1 dispatch a member at depth 2", func(t *testing.T) {
		lead := subagent.DelegationContext{DelegationDepth: 1, MaxDelegationDepth: max}
		if !subagent.CanDelegate(lead) {
			t.Fatal("canDelegate = false")
		}
		depth, err := subagent.ResolveChildDepth(lead, nil)
		if err != nil || depth != 2 {
			t.Fatalf("depth=%d err=%v", depth, err)
		}
	})

	t.Run("does not let a member at depth 2 delegate a third level", func(t *testing.T) {
		member := subagent.DelegationContext{DelegationDepth: 2, MaxDelegationDepth: max}
		if subagent.CanDelegate(member) {
			t.Fatal("canDelegate = true")
		}
		var depthErr *subagent.SubagentDepthError
		if _, err := subagent.ResolveChildDepth(member, nil); err == nil || !errors.As(err, &depthErr) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("keeps an ordinary dispatch at one level", func(t *testing.T) {
		if subagent.DEFAULT_MAX_SUBAGENT_DEPTH != 1 {
			t.Fatalf("default = %d", subagent.DEFAULT_MAX_SUBAGENT_DEPTH)
		}
		if max != 2 {
			t.Fatalf("team run max = %d", max)
		}
	})
}
