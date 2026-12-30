// 提示词模板序列化测试。
//
// 来源：core/config/util.vitest.ts
package config

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestSerializePromptTemplates(t *testing.T) {
	if got := SerializePromptTemplates(nil); got != nil {
		t.Fatalf("nil input must return nil, got %v", got)
	}

	functionTemplate := func(history []core.ChatMessage, other map[string]string) any { return "Generated" }
	got := SerializePromptTemplates(map[string]core.PromptTemplate{
		"template1": functionTemplate,
	})
	if len(got) != 1 || got["template1"] != "" {
		t.Fatalf("function template must serialize to empty string: %v", got)
	}

	stringTemplates := map[string]core.PromptTemplate{
		"template1": "This is a static template",
		"template2": "Another static template",
	}
	got = SerializePromptTemplates(stringTemplates)
	if got["template1"] != "This is a static template" || got["template2"] != "Another static template" {
		t.Fatalf("string templates changed: %v", got)
	}

	mixed := SerializePromptTemplates(map[string]core.PromptTemplate{
		"function": functionTemplate,
		"string":   "This is a static template",
	})
	if mixed["function"] != "" || mixed["string"] != "This is a static template" {
		t.Fatalf("mixed templates wrong: %v", mixed)
	}
}
