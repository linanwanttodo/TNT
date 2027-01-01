// 加载动画测试：单 glyph 帧、隐藏为空、braille 帧集、逐帧推进与回绕、
// 减少动态效果时冻结首帧、环境变量解析。
//
// 来源：extensions/cli/src/ui/LoadingAnimation.test.tsx
package ui

import (
	"reflect"
	"testing"
)

func tnt250BoolPtr(value bool) *bool { return &value }

func TestTNT250LoadingAnimation(t *testing.T) {
	t.Run("draws a single glyph rather than a cluster", func(t *testing.T) {
		model := NewLoadingAnimationModel(LoadingAnimationOptions{ReducedMotion: tnt250BoolPtr(true)})
		frame := model.View().Content
		if frame != SpinnerFrames[0] {
			t.Fatalf("frame = %q, want %q", frame, SpinnerFrames[0])
		}
		if len([]rune(frame)) != 1 {
			t.Fatalf("frame rune len = %d, want 1", len([]rune(frame)))
		}
	})

	t.Run("draws nothing when hidden", func(t *testing.T) {
		model := NewLoadingAnimationModel(LoadingAnimationOptions{Visible: tnt250BoolPtr(false)})
		if model.View().Content != "" {
			t.Fatalf("hidden frame = %q, want empty", model.View().Content)
		}
	})

	t.Run("uses the gemini braille dot set", func(t *testing.T) {
		want := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
		if !reflect.DeepEqual(SpinnerFrames, want) {
			t.Fatalf("SpinnerFrames = %q", SpinnerFrames)
		}
		seen := map[string]bool{}
		for _, frame := range SpinnerFrames {
			if seen[frame] {
				t.Fatalf("duplicate frame %q", frame)
			}
			seen[frame] = true
			if len([]rune(frame)) != 1 {
				t.Fatalf("frame %q rune len = %d", frame, len([]rune(frame)))
			}
		}
		if len(seen) != len(SpinnerFrames) {
			t.Fatalf("unique frames = %d, want %d", len(seen), len(SpinnerFrames))
		}
	})

	t.Run("advances one frame per interval and wraps", func(t *testing.T) {
		model := NewLoadingAnimationModel(LoadingAnimationOptions{ReducedMotion: tnt250BoolPtr(false)})
		if model.View().Content != SpinnerFrames[0] {
			t.Fatalf("initial frame = %q", model.View().Content)
		}
		model.Update(loadingAnimationTickMsg{})
		if model.View().Content != SpinnerFrames[1] {
			t.Fatalf("after one tick = %q, want %q", model.View().Content, SpinnerFrames[1])
		}
		for i := 0; i < len(SpinnerFrames)-1; i++ {
			model.Update(loadingAnimationTickMsg{})
		}
		if model.View().Content != SpinnerFrames[0] {
			t.Fatalf("after full cycle = %q, want %q", model.View().Content, SpinnerFrames[0])
		}
	})

	t.Run("holds a static frame under reduced motion", func(t *testing.T) {
		t.Setenv("TNT_REDUCED_MOTION", "1")
		model := NewLoadingAnimationModel(LoadingAnimationOptions{})
		if model.View().Content != SpinnerFrames[0] {
			t.Fatalf("initial frame = %q", model.View().Content)
		}
		for i := 0; i < 6; i++ {
			model.Update(loadingAnimationTickMsg{})
		}
		if model.View().Content != SpinnerFrames[0] {
			t.Fatalf("under reduced motion frame = %q, want %q", model.View().Content, SpinnerFrames[0])
		}
	})

	t.Run("parses the reduced-motion switch from the environment", func(t *testing.T) {
		cases := []struct {
			env  map[string]string
			want bool
		}{
			{map[string]string{}, false},
			{map[string]string{"TNT_REDUCED_MOTION": "1"}, true},
			{map[string]string{"TNT_REDUCED_MOTION": "TRUE"}, true},
			{map[string]string{"TNT_REDUCED_MOTION": "yes"}, true},
			{map[string]string{"TNT_REDUCED_MOTION": "0"}, false},
		}
		for _, tc := range cases {
			if got := PrefersReducedMotion(tc.env); got != tc.want {
				t.Fatalf("PrefersReducedMotion(%v) = %v, want %v", tc.env, got, tc.want)
			}
		}
	})
}
