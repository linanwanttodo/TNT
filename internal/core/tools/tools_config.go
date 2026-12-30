// 文件用途：工具系统全局配置：保存命令行开关对工具可用性的影响（beta 上传制品工具开关）。
//
// 来源：core/tools/toolsConfig.ts
package tools

import "sync/atomic"

// betaUploadArtifactToolEnabled 对应 TS 模块级布尔变量。
var betaUploadArtifactToolEnabled atomic.Bool

// SetBetaUploadArtifactToolEnabled 设置 beta 上传制品工具开关。
func SetBetaUploadArtifactToolEnabled(enabled bool) {
	betaUploadArtifactToolEnabled.Store(enabled)
}

// IsBetaUploadArtifactToolEnabled 返回 beta 上传制品工具是否启用。
func IsBetaUploadArtifactToolEnabled() bool {
	return betaUploadArtifactToolEnabled.Load()
}
