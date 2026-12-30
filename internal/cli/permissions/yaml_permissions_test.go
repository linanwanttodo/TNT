// YAML 权限配置转换与 Edit 工具匹配的 parity 测试。
// 来源：extensions/cli/src/permissions/yamlPermissions.test.ts
package permissions

import (
	"reflect"
	"testing"

	corepermissions "github.com/linanwanttodo/TNT/internal/core/permissions"
)

// 注：TS 测试用 vi.mock("fs") 屏蔽了旧 permissions.yaml 的读取路径；本用例只覆盖
// yamlConfigToPolicies 与权限检查，不触发任何文件访问，因此无需 mock fs。
func TestYAMLPermissionsAllowsEditWhenListed(t *testing.T) {
	config := PermissionsYamlConfig{
		Allow:   []string{"Edit"},
		Ask:     []string{},
		Exclude: []string{},
	}
	policies := YAMLConfigToPolicies(config)

	want := []corepermissions.ToolPermissionPolicy{{Tool: "Edit", Permission: corepermissions.PermissionAllow}}
	if !reflect.DeepEqual(policies, want) {
		t.Fatalf("policies = %+v, 期望 %+v", policies, want)
	}

	editCall := corepermissions.ToolCallRequest{Name: "Edit", Arguments: map[string]any{"filepath": "test.txt"}}
	if got := corepermissions.CheckToolPermissionCLI(editCall, corepermissions.ToolPermissions{Policies: policies}).Permission; got != corepermissions.PermissionAllow {
		t.Fatalf("Edit permission = %q, 期望 allow", got)
	}

	// 旧工具名不再生效，落到默认 ask。
	legacyReplace := corepermissions.ToolCallRequest{Name: "search_and_replace_in_file", Arguments: map[string]any{"filepath": "test.txt"}}
	if got := corepermissions.CheckToolPermissionCLI(legacyReplace, corepermissions.ToolPermissions{Policies: policies}).Permission; got != corepermissions.PermissionAsk {
		t.Fatalf("search_and_replace_in_file permission = %q, 期望 ask", got)
	}
	legacyEdit := corepermissions.ToolCallRequest{Name: "edit_file", Arguments: map[string]any{"filepath": "test.txt"}}
	if got := corepermissions.CheckToolPermissionCLI(legacyEdit, corepermissions.ToolPermissions{Policies: policies}).Permission; got != corepermissions.PermissionAsk {
		t.Fatalf("edit_file permission = %q, 期望 ask", got)
	}
}

func TestYAMLPermissionsUseExactToolNamesWithoutNormalization(t *testing.T) {
	editName := "Edit"
	multiEditName := "MultiEdit"
	if editName != "Edit" || multiEditName != "MultiEdit" {
		t.Fatalf("工具名应原样保留，实际 %q / %q", editName, multiEditName)
	}
	policies := YAMLConfigToPolicies(PermissionsYamlConfig{Allow: []string{editName, multiEditName}})
	want := []corepermissions.ToolPermissionPolicy{
		{Tool: "Edit", Permission: corepermissions.PermissionAllow},
		{Tool: "MultiEdit", Permission: corepermissions.PermissionAllow},
	}
	if !reflect.DeepEqual(policies, want) {
		t.Fatalf("policies = %+v, 期望 %+v", policies, want)
	}
}
