// CLI 权限检查上下文：工具目录与 ApplyPatch 路径提取延迟注册，避免包循环依赖。
//
// 来源：core/permissions/cliCheckContext.ts
package permissions

// cliCatalog 是延迟注册的工具目录查询。
var cliCatalog func(toolName string) *PermissionToolInfo

// cliPatchPaths 是延迟注册的 ApplyPatch 路径提取器。
var cliPatchPaths func(patch string) []string

// RegisterCliToolCatalog 注册 CLI 工具目录与补丁路径提取器。
func RegisterCliToolCatalog(catalog func(toolName string) *PermissionToolInfo, patchPaths func(patch string) []string) {
	cliCatalog = catalog
	cliPatchPaths = patchPaths
}

// CliPermissionCheckContext 是 CLI 检查上下文，未注册目录时不做动态评估。
var CliPermissionCheckContext = PermissionCheckContext{
	Catalog: func(toolName string) *PermissionToolInfo {
		if cliCatalog == nil {
			return nil
		}
		return cliCatalog(toolName)
	},
	Boundary: DefaultWorkspaceBoundary,
	PatchPaths: func(patch string) []string {
		if cliPatchPaths == nil {
			return []string{}
		}
		return cliPatchPaths(patch)
	},
}
