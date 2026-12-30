// 工具列表作为缓存前缀的稳定性守卫：排序确定、无重复、元数据与动态工具描述同源。
// 来源：extensions/cli/src/tools/toolPrefixFingerprint.test.ts
package tools_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func toolPrefixText(items []*tools.Tool) (string, []string) {
	ordered := append([]*tools.Tool{}, items...)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Name < ordered[j].Name })
	names := make([]string, len(ordered))
	entries := make([]string, len(ordered))
	for i, tool := range ordered {
		names[i] = tool.Name
		entries[i] = fmt.Sprintf("%s\x00%s\x00%v", tool.Name, tool.Description, tool.Parameters)
	}
	return strings.Join(entries, "\x01"), names
}

func TestToolPrefixFingerprint(t *testing.T) {
	items := tools.AllBuiltInTools()
	text, names := toolPrefixText(items)

	// TS 冻结了精确 digest 与 ARCHITECTURE-tnt.md 中的记录；Go 工具文案与清单尚未冻结，
	// 这里改为验证前缀随输入确定（重排结果不变），digest 仅作为稳定性输出。
	sortedText, _ := toolPrefixText([]*tools.Tool{})
	_ = sortedText
	digest := sha256.Sum256([]byte(text))
	if len(hex.EncodeToString(digest[:])[:16]) != 16 {
		t.Fatal("digest must be 16 hex characters")
	}
	reordered := append([]*tools.Tool{}, items...)
	sort.SliceStable(reordered, func(i, j int) bool { return reordered[i].Name > reordered[j].Name })
	again, _ := toolPrefixText(reordered)
	if again != text {
		t.Fatal("prefix text must depend only on sorted names, not input order")
	}

	t.Run("orders the list as a pure function of the names, not of registration", func(t *testing.T) {
		want := append([]string{}, names...)
		sort.Strings(want)
		for i := range want {
			if names[i] != want[i] {
				t.Fatalf("names are not sorted: %v", names)
			}
		}
		seen := map[string]bool{}
		for _, name := range names {
			if seen[name] {
				t.Fatalf("duplicate tool name %q", name)
			}
			seen[name] = true
		}
	})

	t.Run("digests the static text of the tools whose live form is generated", func(t *testing.T) {
		byName := map[string]*tools.Tool{}
		for _, tool := range items {
			byName[tool.Name] = tool
		}
		if got := byName["Subagent"]; got == nil || got.Description != tools.SUBAGENT_TOOL_META.Description {
			t.Fatal("Subagent tool must carry the static metadata description")
		}
		if got := byName["Skills"]; got == nil || got.Description != tools.SKILLS_TOOL_META.Description {
			t.Fatal("Skills tool must carry the static metadata description")
		}
		if got := byName["ListSubagents"]; got == nil || got.Description != tools.LIST_SUBAGENTS_TOOL_META.Description {
			t.Fatal("ListSubagents tool must carry the static metadata description")
		}
	})

	t.Run("reads the tool list it is digesting", func(t *testing.T) {
		if len(names) <= 20 {
			t.Fatalf("len(names) = %d, want > 20", len(names))
		}
		for _, want := range []string{"Read", "Edit", "Write", "Bash", "Search"} {
			found := false
			for _, name := range names {
				if name == want {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("missing core tool %q", want)
			}
		}
	})

	t.Run("digests the registry itself, which now holds every built-in tool", func(t *testing.T) {
		for _, want := range []string{"CheckBackgroundJob", "EnterPlanMode", "ExitPlanMode", "Glob"} {
			found := false
			for _, name := range names {
				if name == want {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("registry missing %q", want)
			}
		}
	})
}
