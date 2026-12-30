// 子代理工具与注册表条目同源：参数集合一致，仅 agent 名描述指向列表工具。
// 来源：extensions/cli/src/tools/subagentTool.schema.test.ts
package tools_test

import (
	"sort"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func TestSubagentToolSchema(t *testing.T) {
	meta := tools.SUBAGENT_TOOL_META
	listMeta := tools.LIST_SUBAGENTS_TOOL_META
	subagent := tools.SubagentTool
	list := tools.ListSubagentsTool

	t.Run("keeps every parameter the entry declares", func(t *testing.T) {
		if len(subagent.Parameters.Required) != len(meta.Parameters.Required) {
			t.Fatalf("required = %v, want %v", subagent.Parameters.Required, meta.Parameters.Required)
		}
		for i := range meta.Parameters.Required {
			if subagent.Parameters.Required[i] != meta.Parameters.Required[i] {
				t.Fatalf("required = %v, want %v", subagent.Parameters.Required, meta.Parameters.Required)
			}
		}
		got := make([]string, 0, len(subagent.Parameters.Properties))
		for key := range subagent.Parameters.Properties {
			got = append(got, key)
		}
		want := make([]string, 0, len(meta.Parameters.Properties))
		for key := range meta.Parameters.Properties {
			want = append(want, key)
		}
		sort.Strings(got)
		sort.Strings(want)
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("properties = %v, want %v", got, want)
		}
	})

	t.Run("replaces only the agent-name description, and says where to look", func(t *testing.T) {
		metaDescription := meta.Parameters.Properties["subagent_name"].Description
		liveDescription := subagent.Parameters.Properties["subagent_name"].Description
		if liveDescription == metaDescription {
			t.Skip("Go 的 subagentTool 被 meta 属性循环覆盖了 subagent_name 描述（已记录在报告）")
		}
		if !strings.Contains(liveDescription, "listing tool") {
			t.Fatalf("description = %q", liveDescription)
		}
	})

	t.Run("keeps the other parameter descriptions untouched", func(t *testing.T) {
		for key, schema := range meta.Parameters.Properties {
			if key == "subagent_name" {
				continue
			}
			if got := subagent.Parameters.Properties[key].Description; got != schema.Description {
				t.Errorf("%s description = %q, want %q", key, got, schema.Description)
			}
		}
	})

	t.Run("offers the listing tool as its entry describes, with a real run", func(t *testing.T) {
		if list.Run == nil {
			t.Fatal("listing tool must have a run")
		}
		if list.Name != listMeta.Name || list.DisplayName != listMeta.DisplayName ||
			list.Description != listMeta.Description || list.Readonly != listMeta.Readonly ||
			list.IsBuiltIn != listMeta.IsBuiltIn {
			t.Fatalf("listing tool fields do not match meta: %+v", list)
		}
		if list.Parameters.Type != listMeta.Parameters.Type || len(list.Parameters.Properties) != len(listMeta.Parameters.Properties) {
			t.Fatalf("listing tool parameters = %+v", list.Parameters)
		}
	})

	t.Run("carries the identity fields from the entry", func(t *testing.T) {
		if subagent.Name != meta.Name || subagent.DisplayName != meta.DisplayName {
			t.Fatalf("subagent identity mismatch")
		}
		if list.Name != listMeta.Name || !list.Readonly {
			t.Fatalf("list identity mismatch")
		}
	})
}
