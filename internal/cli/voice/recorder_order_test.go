// Linux 录音后端优先顺序与缺失录音程序的安装提示测试。
package voice

import (
	"strings"
	"testing"
)

func TestLinuxRecorderPrefersPulseAndAlsa(t *testing.T) {
	candidates := RecorderCandidates("linux")
	got := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		got = append(got, candidate.Command)
	}
	want := []string{"parecord", "arecord", "sox", "rec", "ffmpeg"}
	if len(got) != len(want) {
		t.Fatalf("candidates = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("candidates = %v, want %v", got, want)
		}
	}
}

func TestNoRecorderErrorHints(t *testing.T) {
	linux := NoRecorderError("linux").Error()
	for _, want := range []string{"parecord", "arecord", "sox", "ffmpeg"} {
		if !strings.Contains(linux, want) {
			t.Errorf("linux hint %q missing %q", linux, want)
		}
	}
	if !strings.Contains(NoRecorderError("darwin").Error(), "sox") {
		t.Errorf("darwin hint missing sox")
	}
}
