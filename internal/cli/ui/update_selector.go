// 更新选择器：执行手动更新、切换自动更新开关或返回上一屏。
//
// 来源：extensions/cli/src/ui/UpdateSelector.tsx
package ui

import (
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

// UpdateOption 是选择器中的一行。
type UpdateOption struct {
	ID     string
	Name   string
	Action string // "run" | "toggle-auto" | "back"
}

// UpdateSelectorState 是选择器读到的服务状态。
type UpdateSelectorState struct {
	State string // "loading" | "error" | "ready"
	Error string
	Value *coreservices.UpdateServiceState
}

// UpdateSelectorOptions 注入状态与动作；缺省使用全局更新服务。
type UpdateSelectorOptions struct {
	OnCancel      func()
	State         func() UpdateSelectorState
	PerformUpdate func(auto bool)
	SetAutoUpdate func(value bool)
}

// UpdateSelector 是更新选择器模型。
type UpdateSelector struct {
	opts          UpdateSelectorOptions
	SelectedIndex int
}

// NewUpdateSelector 创建选择器，缺省动作接到 services.UpdateService。
func NewUpdateSelector(opts UpdateSelectorOptions) *UpdateSelector {
	// 缺省状态为空闲；真实服务由调用方注入（TS 用 useService(SERVICE_NAMES.UPDATE)）。
	if opts.State == nil {
		opts.State = func() UpdateSelectorState {
			return UpdateSelectorState{State: "ready"}
		}
	}
	if opts.PerformUpdate == nil {
		opts.PerformUpdate = func(auto bool) {}
	}
	if opts.SetAutoUpdate == nil {
		opts.SetAutoUpdate = func(value bool) {}
	}
	return &UpdateSelector{opts: opts}
}

func (u *UpdateSelector) updateState() *coreservices.UpdateServiceState {
	if u.opts.State == nil {
		return nil
	}
	return u.opts.State().Value
}

// IsWorking 报告更新是否正在检查或进行中。
func (u *UpdateSelector) IsWorking() bool {
	st := u.opts.State()
	if st.State == "loading" {
		return true
	}
	value := st.Value
	if value == nil {
		return false
	}
	return value.Status == coreservices.UpdateStatusChecking || value.Status == coreservices.UpdateStatusUpdating
}

// Error 返回当前错误文案；没有错误时为空串。
func (u *UpdateSelector) Error() string {
	st := u.opts.State()
	if st.State == "error" {
		if st.Error != "" {
			return st.Error
		}
		return i18n.T("update.error", nil)
	}
	if st.Value != nil && st.Value.Status == coreservices.UpdateStatusError {
		if st.Value.Message != "" {
			return st.Value.Message
		}
		return i18n.T("update.failed", nil)
	}
	return ""
}

// LoadingMessage 返回加载态提示。
func (u *UpdateSelector) LoadingMessage() string {
	value := u.updateState()
	if value == nil {
		return i18n.T("update.preparing", nil)
	}
	if value.Message != "" {
		return value.Message
	}
	return i18n.T("update.working", nil)
}

// Options 返回当前选项列表。
func (u *UpdateSelector) Options() []UpdateOption {
	value := u.updateState()
	runLabel := i18n.T("update.run", nil)
	if value != nil && value.LatestVersion != nil && *value.LatestVersion != "" {
		runLabel = i18n.T("update.runVersion", map[string]any{"version": *value.LatestVersion})
	}
	autoLabel := i18n.T("update.autoOn", nil)
	if value != nil && value.AutoUpdate {
		autoLabel = i18n.T("update.autoOff", nil)
	}
	return []UpdateOption{
		{ID: "run-update", Name: runLabel, Action: "run"},
		{ID: "toggle-auto", Name: autoLabel, Action: "toggle-auto"},
		{ID: "back", Name: i18n.T("common.back", nil), Action: "back"},
	}
}

// HandleSelect 执行选中行的动作。
func (u *UpdateSelector) HandleSelect(option UpdateOption) {
	switch option.Action {
	case "run":
		u.opts.PerformUpdate(false)
	case "toggle-auto":
		value := u.updateState()
		newValue := value == nil || !value.AutoUpdate
		u.opts.SetAutoUpdate(newValue)
	case "back":
		if u.opts.OnCancel != nil {
			u.opts.OnCancel()
		}
	}
}

// Title 返回帧标题。
func (u *UpdateSelector) Title() string { return i18n.T("ui.updateTitle", nil) }
