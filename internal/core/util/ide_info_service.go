// IDE 信息服务的简单持有者：宿主启动时注入 uniqueId 与 IDE 信息。
//
// 来源：core/util/IdeInfoService.ts
package util

import "github.com/linanwanttodo/TNT/internal/core"

// IdeInfoService 保存 IDE 标识与信息（对应 TS 的静态字段）。
type IdeInfoService struct {
	UniqueID string
	OS       string
	IdeInfo  *core.IdeInfo
}

// IdeInfoServiceStore 是进程级实例；初始 UniqueID 为 "NOT_UNIQUE"。
var IdeInfoServiceStore = &IdeInfoService{UniqueID: "NOT_UNIQUE"}

// Setup 注入 uniqueId 与 IDE 信息。对应 TS 的 IdeInfoService.setup。
func (s *IdeInfoService) Setup(uniqueID string, ideInfo *core.IdeInfo) {
	s.UniqueID = uniqueID
	s.IdeInfo = ideInfo
}
