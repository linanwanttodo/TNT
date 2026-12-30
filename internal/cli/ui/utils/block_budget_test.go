// 文本块行预算与溢出落盘测试：预算夹取、切分、会话目录安全与保留上限。
// 来源：extensions/cli/src/ui/utils/blockBudget.test.tsx
package utils

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/session"
)

func blockTestLines(count, from int) []string {
	lines := make([]string, count)
	for i := 0; i < count; i++ {
		lines[i] = fmt.Sprintf("line %d", from+i)
	}
	return lines
}

func TestBlockLineBudget(t *testing.T) {
	if got := BlockLineBudget(24); got != 12 {
		t.Fatalf("24 -> %d", got)
	}
	if got := BlockLineBudget(40); got != 20 {
		t.Fatalf("40 -> %d", got)
	}
	if got := BlockLineBudget(80); got != MAX_BLOCK_LINES {
		t.Fatalf("80 -> %d", got)
	}
	if got := BlockLineBudget(200); got != MAX_BLOCK_LINES {
		t.Fatalf("200 -> %d", got)
	}
}

func TestBlockLineBudgetFloor(t *testing.T) {
	for _, rows := range []float64{0, 1, -12} {
		if got := BlockLineBudget(rows); got != 1 {
			t.Fatalf("rows=%v -> %d", rows, got)
		}
	}
	if got := BlockLineBudget(math.NaN()); got != 1 {
		t.Fatalf("NaN -> %d", got)
	}
}

func TestPlanBlock(t *testing.T) {
	block := blockTestLines(7, 0)
	plan := PlanBlock(block, 5)
	if strings.Join(plan.Shown, ",") != "line 0,line 1,line 2,line 3,line 4" {
		t.Fatalf("shown = %v", plan.Shown)
	}
	if strings.Join(plan.Overflow, ",") != "line 5,line 6" {
		t.Fatalf("overflow = %v", plan.Overflow)
	}
	fit := PlanBlock(block, 7)
	if len(fit.Overflow) != 0 || strings.Join(fit.Shown, ",") != strings.Join(block, ",") {
		t.Fatalf("fit = %+v", fit)
	}
}

func setBlockTestGlobalDir(t *testing.T, dir string) {
	t.Helper()
	prev := os.Getenv("TNT_GLOBAL_DIR")
	os.Setenv("TNT_GLOBAL_DIR", dir)
	t.Cleanup(func() {
		if prev == "" {
			os.Unsetenv("TNT_GLOBAL_DIR")
		} else {
			os.Setenv("TNT_GLOBAL_DIR", prev)
		}
	})
}

func noticePath(t *testing.T, notice string) string {
	t.Helper()
	idx := strings.Index(notice, "→")
	if idx < 0 {
		t.Fatalf("notice has no arrow: %q", notice)
	}
	return strings.TrimSpace(notice[idx+len("→") : len(notice)-1])
}

func TestBlockOverflowNotice(t *testing.T) {
	home := t.TempDir()
	globalDir := filepath.Join(home, "global")
	setBlockTestGlobalDir(t, globalDir)

	overflow := blockTestLines(3, 12)
	notice, ok := BlockOverflowNotice(BlockOverflowInput{SessionID: "session-1", ToolName: "Bash", Overflow: overflow})
	if !ok {
		t.Fatal("expected notice")
	}
	written := noticePath(t, notice)
	data, err := os.ReadFile(written)
	if err != nil {
		t.Fatalf("read overflow: %v", err)
	}
	if string(data) != strings.Join(overflow, "\n")+"\n" {
		t.Fatalf("file content = %q", string(data))
	}

	matched, _ := regexp.MatchString(`^\[\+3 lines → `, notice)
	if !matched {
		t.Fatalf("notice = %q", notice)
	}
	notice17, _ := BlockOverflowNotice(BlockOverflowInput{SessionID: "session-1", ToolName: "Bash", Overflow: blockTestLines(17, 4)})
	if !strings.HasPrefix(notice17, "[+17 lines → ") {
		t.Fatalf("notice17 = %q", notice17)
	}

	// 必须落在会话自己的目录。
	scoped := filepath.Join(globalDir, "sessions", "session-1", "block-overflow")
	if filepath.Dir(written) != scoped {
		t.Fatalf("dir = %q, want %q", filepath.Dir(written), scoped)
	}
}

func TestBlockOverflowRefusesTraversal(t *testing.T) {
	setBlockTestGlobalDir(t, filepath.Join(t.TempDir(), "global"))
	if _, ok := BlockOverflowNotice(BlockOverflowInput{
		SessionID: "../../etc/passwd",
		ToolName:  "Bash",
		Overflow:  blockTestLines(2, 40),
	}); ok {
		t.Fatal("traversal session id must not produce a notice")
	}
}

func TestBlockOverflowWritesOncePerDistinctOverflow(t *testing.T) {
	setBlockTestGlobalDir(t, filepath.Join(t.TempDir(), "global"))
	overflow := blockTestLines(4, 20)
	first, ok := BlockOverflowNotice(BlockOverflowInput{SessionID: "session-1", ToolName: "Bash", Overflow: overflow})
	if !ok {
		t.Fatal("expected first notice")
	}
	written := noticePath(t, first)
	if err := os.WriteFile(written, []byte("SENTINEL"), 0o644); err != nil {
		t.Fatal(err)
	}
	second, _ := BlockOverflowNotice(BlockOverflowInput{SessionID: "session-1", ToolName: "Bash", Overflow: overflow})
	if second != first {
		t.Fatalf("second notice differs: %q vs %q", second, first)
	}
	data, _ := os.ReadFile(written)
	if string(data) != "SENTINEL" {
		t.Fatalf("existing file overwritten: %q", string(data))
	}
	third, _ := BlockOverflowNotice(BlockOverflowInput{SessionID: "session-1", ToolName: "Bash", Overflow: append(append([]string{}, overflow...), "one more")})
	if third == first {
		t.Fatal("different overflow must get its own file")
	}
}

func TestBlockOverflowNoPathWhenUnwritable(t *testing.T) {
	root := t.TempDir()
	globalDir := filepath.Join(root, "global")
	if err := os.WriteFile(globalDir, []byte("not a directory"), 0o644); err != nil {
		t.Fatal(err)
	}
	setBlockTestGlobalDir(t, globalDir)
	if _, ok := BlockOverflowNotice(BlockOverflowInput{SessionID: "session-1", ToolName: "Bash", Overflow: blockTestLines(2, 30)}); ok {
		t.Fatal("must not print a path it could not write")
	}
}

func TestBlockOverflowEmptyInput(t *testing.T) {
	if _, ok := BlockOverflowNotice(BlockOverflowInput{SessionID: "session-1", ToolName: "Bash", Overflow: []string{}}); ok {
		t.Fatal("empty overflow must return nothing")
	}
}

func TestBlockOverflowBoundsSessionFiles(t *testing.T) {
	globalDir := filepath.Join(t.TempDir(), "global")
	setBlockTestGlobalDir(t, globalDir)
	for index := 0; index < 60; index++ {
		if _, ok := BlockOverflowNotice(BlockOverflowInput{
			SessionID: "session-1",
			ToolName:  fmt.Sprintf("Tool%d", index),
			Overflow:  blockTestLines(2, index*100),
		}); !ok {
			t.Fatalf("index %d failed", index)
		}
	}
	scoped := filepath.Join(globalDir, "sessions", "session-1", "block-overflow")
	entries, err := os.ReadDir(scoped)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 50 {
		t.Fatalf("kept %d files, want 50", len(entries))
	}
}

// TS 原测试末尾两例通过 Ink 渲染 ToolResultSummary 验证预算与提示；
// Go 侧该渲染属 internal/cli/ui.ToolResultSummary（批次 18），对应行为由 ui 包测试覆盖，
// 这里用 getCurrentSession 的会话目录名核对路径形态。
func TestBlockOverflowUsesCurrentSessionDir(t *testing.T) {
	globalDir := filepath.Join(t.TempDir(), "global")
	setBlockTestGlobalDir(t, globalDir)
	cur := session.GetCurrentSession()
	notice, ok := BlockOverflowNotice(BlockOverflowInput{
		SessionID: cur.SessionID,
		ToolName:  "Bash",
		Overflow:  blockTestLines(3, 0),
	})
	if !ok {
		t.Fatal("expected notice")
	}
	written := noticePath(t, notice)
	if !strings.Contains(filepath.ToSlash(written), "/sessions/") || !strings.Contains(filepath.ToSlash(written), "/block-overflow/") {
		t.Fatalf("written path = %q", written)
	}
}
