// streamReveal 的单元测试，逐条对应 TS 的 streamReveal.test.ts。
//
// 来源：extensions/cli/src/ui/streamReveal.test.ts
package ui

import "testing"

func TestStreamRevealEnabled(t *testing.T) {
	if RevealEnabled(map[string]string{}) {
		t.Fatal("default must be off")
	}
	if RevealEnabled(map[string]string{"TNT_STREAM_REVEAL": "0"}) {
		t.Fatal("0 must be off")
	}
	if !RevealEnabled(map[string]string{"TNT_STREAM_REVEAL": "1"}) {
		t.Fatal("1 must be on")
	}
}

func TestStreamRevealNextLengthBounds(t *testing.T) {
	cases := []struct {
		shown, available, elapsed, want int
	}{
		{10, 10, 100, 10},
		{10, 4, 100, 4},
		{0, 5, 10_000, 5},
	}
	for _, tc := range cases {
		if got := NextRevealLength(tc.shown, tc.available, tc.elapsed); got != tc.want {
			t.Fatalf("NextRevealLength(%d,%d,%d) = %d, want %d", tc.shown, tc.available, tc.elapsed, got, tc.want)
		}
	}
	if got := NextRevealLength(0, 5, RevealTickMs); got > 5 {
		t.Fatalf("one tick overshoot: %d", got)
	}
}

func TestStreamRevealCatchesUp(t *testing.T) {
	oneTick := NextRevealLength(0, 200, RevealTickMs)
	threeTicks := NextRevealLength(0, 200, RevealTickMs*3)
	if oneTick <= 1 {
		t.Fatalf("one tick = %d", oneTick)
	}
	if threeTicks <= oneTick {
		t.Fatalf("three ticks = %d, one = %d", oneTick, oneTick)
	}
	if threeTicks > 200 {
		t.Fatalf("three ticks = %d overshoots", threeTicks)
	}
}

func TestStreamRevealMaxCharsBounded(t *testing.T) {
	if RevealMaxChars > 20_000 {
		t.Fatalf("RevealMaxChars = %d", RevealMaxChars)
	}
}
