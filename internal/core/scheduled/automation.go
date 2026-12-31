// 自动化触发与受控授权：事件触发匹配、触发前的权限门禁与任务级 Code Mode
// 解析，以及禁止自动化在运行中再次触发自动化的自触发保护。
//
// 来源：core/automation/lifecycle.ts、core/automation/event.ts
package scheduled

import (
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
)

// ErrRecursiveTrigger 在自动化运行期间再次发布事件时返回，阻止自触发循环。
var ErrRecursiveTrigger = errors.New("recursive automation trigger is not allowed")

// ErrSchedulerNotLeader 在本调度器未持有领导者锁时发布事件返回。
var ErrSchedulerNotLeader = errors.New("scheduler is not the leader")

// ScheduledAuthorizationPolicy 是宿主对自动化触发的受控授权策略。
type ScheduledAuthorizationPolicy struct {
	// AllowBypassPermissions 为 true 时，任务才可以使用 bypassPermissions 模式。
	// 默认关闭：自动化不能在无人值守时自行跳过权限检查。
	AllowBypassPermissions bool
	// DefaultCodeMode 是任务未显式配置时采用的 Code Mode 开关。
	DefaultCodeMode bool
}

// ScheduledRunAuthorization 是一次触发得到的授权结论。
type ScheduledRunAuthorization struct {
	PermissionMode string
	CodeMode       bool
}

// ValidateEventName 校验事件名：非空、不含空白、不是纯通配。
func ValidateEventName(event string) error {
	trimmed := strings.TrimSpace(event)
	if trimmed == "" {
		return errors.New("event name is required")
	}
	if strings.ContainsAny(trimmed, " \t\r\n") {
		return fmt.Errorf("invalid event name: %s", event)
	}
	if strings.Trim(trimmed, "*?") == "" {
		return fmt.Errorf("invalid event name: %s", event)
	}
	return nil
}

// IsEventTask 报告任务是否由事件触发。
func IsEventTask(task *ScheduledTask) bool {
	return task != nil && task.Event != nil && strings.TrimSpace(*task.Event) != ""
}

// MatchEvent 判断事件名是否匹配任务的事件模式；支持 * 与 ? 通配。
func MatchEvent(pattern, event string) bool {
	trimmed := strings.TrimSpace(pattern)
	if trimmed == "" {
		return false
	}
	if trimmed == event {
		return true
	}
	matched, err := path.Match(trimmed, event)
	return err == nil && matched
}

// AuthorizeScheduledRun 在任务触发前做权限检查并解析本次运行的 Code Mode。
// 非法权限模式与未获宿主放行的 bypassPermissions 会被拒绝。
func AuthorizeScheduledRun(task ScheduledTask, policy ScheduledAuthorizationPolicy) (ScheduledRunAuthorization, error) {
	mode := task.PermissionMode
	if mode == "" {
		mode = string(permissions.PermissionModeAuto)
	} else if _, legacy := legacyPermissionModes[mode]; !permissions.IsPermissionMode(mode) && !legacy {
		return ScheduledRunAuthorization{}, fmt.Errorf("invalid permission mode: %s", mode)
	}
	normalized := NormalizePermissionMode(mode)
	if normalized == string(permissions.PermissionModeBypassPermissions) && !policy.AllowBypassPermissions {
		return ScheduledRunAuthorization{}, errors.New("bypassPermissions is not authorized for automated runs")
	}
	codeMode := policy.DefaultCodeMode
	if task.CodeMode != nil {
		codeMode = *task.CodeMode
	}
	return ScheduledRunAuthorization{PermissionMode: normalized, CodeMode: codeMode}, nil
}

// PublishEvent 触发所有监听该事件的启用任务；自动化运行期间发布会被拒绝。
func (s *Scheduler) PublishEvent(eventName string) ([]string, error) {
	name := strings.TrimSpace(eventName)
	if name == "" {
		return nil, errors.New("event name is required")
	}
	if !s.lock.IsHeld() {
		return nil, ErrSchedulerNotLeader
	}
	s.mu.Lock()
	depth := s.triggerDepth
	s.mu.Unlock()
	if depth > 0 {
		return nil, ErrRecursiveTrigger
	}
	tasks, err := s.store.List()
	if err != nil {
		return nil, err
	}
	triggered := []string{}
	for _, task := range tasks {
		if !task.Enabled || !IsEventTask(&task) {
			continue
		}
		if !MatchEvent(*task.Event, name) {
			continue
		}
		if err := s.startTask(task, "event"); err != nil {
			continue
		}
		triggered = append(triggered, task.ID)
	}
	return triggered, nil
}

// PublishScheduledEvent 向当前宿主的调度器发布事件；没有运行中的宿主时返回错误。
func PublishScheduledEvent(eventName string) ([]string, error) {
	hostMu.Lock()
	current := scheduler
	hostMu.Unlock()
	if current == nil {
		return nil, ErrSchedulerNotLeader
	}
	return current.PublishEvent(eventName)
}

func (s *Scheduler) beginTrigger() {
	s.mu.Lock()
	s.triggerDepth++
	s.mu.Unlock()
}

func (s *Scheduler) endTrigger() {
	s.mu.Lock()
	if s.triggerDepth > 0 {
		s.triggerDepth--
	}
	s.mu.Unlock()
}
