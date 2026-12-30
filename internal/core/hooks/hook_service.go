// HookService：hooks 系统的服务容器集成。从设置文件加载 hook 配置，
// 并提供 fireEvent 方法供各集成点触发 hook。
//
// 来源：core/hooks/HookService.ts
package hooks

import (
	"context"
	"fmt"
	"os"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// HookServiceState 是 HookService 的状态。
type HookServiceState struct {
	// Config 是合并后的 hooks 配置。
	Config HooksConfig
	// Disabled 表示全部 hooks 已禁用（disableAllHooks: true）。
	Disabled bool
	// OnceKeys 记录各会话已执行过的 once handler 身份键。
	OnceKeys map[string]map[string]struct{}
}

// maxOnceKeySessions 是保留 once 去重桶的会话上限。
const maxOnceKeySessions = 128

// HookService 是 hooks 服务。
type HookService struct {
	serviceName   string
	mu            sync.Mutex
	currentState  HookServiceState
	isInitialized bool
	cwd           string
}

// NewHookService 创建 HookService；cwd 初始取进程工作目录。
func NewHookService() *HookService {
	cwd, _ := os.Getwd()
	return &HookService{
		serviceName: "hooks",
		currentState: HookServiceState{
			Config:   HooksConfig{},
			Disabled: false,
			OnceKeys: map[string]map[string]struct{}{},
		},
		cwd: cwd,
	}
}

// DoInitialize 加载 hooks 配置并返回新状态。
func (s *HookService) DoInitialize(cwd ...string) HookServiceState {
	if len(cwd) > 0 && cwd[0] != "" {
		s.cwd = cwd[0]
	}

	loaded := LoadHooksConfig(s.cwd, "")

	eventCount := len(loaded.Hooks)
	handlerCount := 0
	for _, groups := range loaded.Hooks {
		for _, group := range groups {
			handlerCount += len(group.Hooks)
		}
	}
	if handlerCount > 0 {
		util.SessionLog.Debug(fmt.Sprintf("Hooks loaded: %d handler(s) across %d event type(s)", handlerCount, eventCount))
	}

	return HookServiceState{
		Config:   loaded.Hooks,
		Disabled: loaded.Disabled,
		OnceKeys: map[string]map[string]struct{}{},
	}
}

// Initialize 是包装过的初始化入口：设置状态并标记就绪。
func (s *HookService) Initialize(cwd ...string) HookServiceState {
	state := s.DoInitialize(cwd...)
	s.mu.Lock()
	s.currentState = state
	s.isInitialized = true
	s.mu.Unlock()
	return state
}

// GetState 返回当前状态的浅拷贝（对应 BaseService.getState）。
func (s *HookService) GetState() HookServiceState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.currentState
}

// SetState 局部更新状态（对应 BaseService.setState，测试与子类覆写使用）。
func (s *HookService) SetState(update func(*HookServiceState)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	update(&s.currentState)
}

// IsReady 报告服务是否已初始化。
func (s *HookService) IsReady() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.isInitialized
}

// FireEvent 触发一个 hook 事件并返回聚合结果；hooks 禁用或无配置时返回 no-op。
func (s *HookService) FireEvent(ctx context.Context, input HookInput) HookEventResult {
	noop := HookEventResult{Blocked: false, Results: []HookExecutionResult{}}
	state := s.GetState()
	if state.Disabled || len(state.Config) == 0 {
		return noop
	}

	defer func() {
		if recovered := recover(); recovered != nil {
			util.SessionLog.Warn(
				fmt.Sprintf("Hook event %s failed:", input.EventName()),
				map[string]any{"error": fmt.Sprint(recovered)},
			)
		}
	}()

	sessionID := "default"
	base := input.Base()
	if base != nil && base.SessionID != "" {
		sessionID = base.SessionID
	}

	s.mu.Lock()
	onceKeys := s.currentState.OnceKeys[sessionID]
	if onceKeys == nil {
		onceKeys = map[string]struct{}{}
		if len(s.currentState.OnceKeys) >= maxOnceKeySessions {
			// 淘汰最早插入的会话桶（Go map 无序，取任意一个即可，
			// 语义上都是丢弃一个最老会话的去重记忆）。
			for oldest := range s.currentState.OnceKeys {
				delete(s.currentState.OnceKeys, oldest)
				break
			}
		}
		s.currentState.OnceKeys[sessionID] = onceKeys
	}
	config := s.currentState.Config
	cwd := s.cwd
	s.mu.Unlock()

	if base != nil && base.Cwd != "" {
		cwd = base.Cwd
	}
	result := RunHooks(config, input, cwd, onceKeys, ctx)
	if result.Results == nil {
		result.Results = []HookExecutionResult{}
	}
	return result
}

// ReloadConfig 从磁盘重新加载 hooks 配置（例如配置文件变化后）。
func (s *HookService) ReloadConfig() {
	loaded := LoadHooksConfig(s.cwd, "")
	s.SetState(func(state *HookServiceState) {
		state.Config = loaded.Hooks
		state.Disabled = loaded.Disabled
	})
}

// GetCommonFields 返回每个 hook 输入都会携带的会话级公共字段。
func (s *HookService) GetCommonFields(sessionID, transcriptPath, permissionMode string) HookInputBase {
	return HookInputBase{
		SessionID:      sessionID,
		TranscriptPath: transcriptPath,
		Cwd:            s.cwd,
		PermissionMode: permissionMode,
	}
}
