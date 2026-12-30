// 语音输入辅助函数测试：电平条与录音计时格式。
//
// 来源：extensions/cli/src/ui/hooks/useVoiceInput.helpers.test.ts
package hooks

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/voice"
)

func TestWaveformBarsPadsAndScales(t *testing.T) {
	bars := voice.WaveformBars([]float64{0, 0.5, 1})
	if len(bars) != 12 {
		t.Fatalf("len(bars) = %d, want 12", len(bars))
	}
	if !strings.HasSuffix(bars, "@") {
		t.Fatalf("bars = %q, want @ suffix", bars)
	}
	if bars[0] != ' ' {
		t.Fatalf("bars[0] = %q, want space", string(bars[0]))
	}

	recent := voice.WaveformBars([]float64{1, 1, 1, 1}, 2)
	if recent != "@@" {
		t.Fatalf("recent = %q, want @@", recent)
	}
}

func TestFormatVoiceElapsed(t *testing.T) {
	cases := []struct {
		seconds  float64
		expected string
	}{
		{7, "0:07"},
		{67, "1:07"},
		{0, "0:00"},
	}
	for _, tc := range cases {
		if got := voice.FormatVoiceElapsed(tc.seconds); got != tc.expected {
			t.Fatalf("FormatVoiceElapsed(%v) = %q, want %q", tc.seconds, got, tc.expected)
		}
	}
}
