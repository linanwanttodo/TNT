// 系统消息服务：按当前模式与配置动态构建系统消息，并记录上一次分段变化，
// 供缓存计费诊断使用。
//
// 来源：core/services/SystemMessageService.ts
package services

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/agent"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/prompt"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// SystemMessageServiceState 是系统消息服务状态。
type SystemMessageServiceState struct {
	AdditionalRules []string             `json:"additionalRules,omitempty"`
	Format          *config.OutputFormat `json:"format,omitempty"`
	Headless        *bool                `json:"headless,omitempty"`
}

// SystemMessageServiceInitArgs 是服务初始化参数。
type SystemMessageServiceInitArgs struct {
	AdditionalRules []string
	Format          *config.OutputFormat
	Headless        *bool
}

// SystemMessageService 管理动态系统消息。
type SystemMessageService struct {
	BaseService[SystemMessageServiceState]
	lastSections []prompt.SystemMessageSection
	lastChange   string
}

// NewSystemMessageService 创建系统消息服务。
func NewSystemMessageService() *SystemMessageService {
	service := &SystemMessageService{}
	service.InitBase("SystemMessageService", SystemMessageServiceState{})
	return service
}

// DoInitialize 初始化服务。
func (s *SystemMessageService) DoInitialize(args SystemMessageServiceInitArgs) SystemMessageServiceState {
	next := SystemMessageServiceState{AdditionalRules: args.AdditionalRules, Format: args.Format, Headless: args.Headless}
	s.SetCurrentState(next)
	util.GetLogger().Debug("SystemMessageService initialized", map[string]any{
		"hasAdditionalRules": len(args.AdditionalRules) > 0, "format": args.Format, "headless": args.Headless,
	})
	return s.CurrentState()
}

// Initialize 包装初始化。
func (s *SystemMessageService) Initialize(args SystemMessageServiceInitArgs) (SystemMessageServiceState, error) {
	return s.RunInitialize(func() (SystemMessageServiceState, error) {
		return s.DoInitialize(args), nil
	})
}

// GetSystemMessage 返回当前模式与配置下的完整系统消息。
func (s *SystemMessageService) GetSystemMessage(currentMode permissions.PermissionMode) string {
	return prompt.JoinSystemMessageSections(s.GetSystemMessageSections(currentMode))
}

// GetSystemMessageSections 返回构成系统消息的分段。
func (s *SystemMessageService) GetSystemMessageSections(currentMode permissions.PermissionMode) []prompt.SystemMessageSection {
	state := s.CurrentState()
	storedProfile := session.GetSessionPromptProfile()
	profile := ""
	if storedProfile != "" && prompt.IsPromptProfile(storedProfile) {
		profile = storedProfile
	}
	headless := false
	if state.Headless != nil {
		headless = *state.Headless
	}
	sections := agent.BuildSystemMessageSections(currentMode, state.AdditionalRules, state.Format, headless, profile)
	if len(s.lastSections) == 0 {
		s.lastChange = ""
	} else {
		s.lastChange = prompt.DescribeSystemMessageChange(s.lastSections, sections)
	}
	s.lastSections = sections
	util.GetLogger().Debug("Generated fresh system message", map[string]any{"mode": currentMode, "sectionCount": len(sections)})
	return sections
}

// DescribeLastSystemMessageChange 返回上次构建变化的分段描述。
func (s *SystemMessageService) DescribeLastSystemMessageChange() string {
	return s.lastChange
}

// GetDependencies 声明依赖 toolPermissions。
func (s *SystemMessageService) GetDependencies() []string {
	return []string{ServiceNameToolPermissions}
}

// UpdateConfig 更新影响系统消息的配置。
func (s *SystemMessageService) UpdateConfig(config SystemMessageServiceState) {
	s.SetCurrentState(config)
	util.GetLogger().Debug("SystemMessageService config updated", map[string]any{"format": config.Format})
}

// GetState 返回当前状态。
func (s *SystemMessageService) GetState() SystemMessageServiceState {
	return s.CurrentState()
}

var _ = strings.TrimSpace
