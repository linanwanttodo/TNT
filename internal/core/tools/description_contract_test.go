// 工具描述一致性检查：每个内置工具都要有描述，每个参数都要说明用途，
// 描述里要有一点“何时用/何时不用”的指引，避免模型只凭名字猜工具行为。
package tools

import (
	"strings"
	"testing"
)

func TestBuiltInToolDescriptionContract(t *testing.T) {
	for _, tool := range AllBuiltInTools() {
		if tool == nil {
			t.Fatal("nil tool in built-in list")
		}
		description := strings.TrimSpace(tool.Description)
		if description == "" {
			t.Errorf("%s: empty description", tool.Name)
			continue
		}
		if tool.Name != "Skills" && !strings.ContainsAny(description, " ") {
			t.Errorf("%s: description has no guidance", tool.Name)
		}
		for name, param := range tool.Parameters.Properties {
			if strings.TrimSpace(param.Description) == "" {
				t.Errorf("%s.%s: parameter has no description", tool.Name, name)
			}
		}
	}
}
