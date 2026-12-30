// ConfigHandler：profile 发现/选择/切换与配置重载的级联入口。
// 来源：core/config/ConfigHandler.ts
package config

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ProfileDescription 别名导出（TS 的 export type { ProfileDescription }）。
type (
	// ProfileDescriptionAlias 保持导出名与 TS 一致。
	ProfileDescriptionAlias = ProfileDescription
)

// ConfigUpdateFunction 是配置更新监听器。
type ConfigUpdateFunction func(payload ConfigResult[core.TntConfig])

// placeholderLocalProfileLoader 是 03.2 LocalProfileLoader 未落盘前的占位加载器。
type placeholderLocalProfileLoader struct {
	description ProfileDescription
}

func (l *placeholderLocalProfileLoader) Description() ProfileDescription { return l.description }
func (l *placeholderLocalProfileLoader) DoLoadConfig(ctx context.Context) (ConfigResult[core.TntConfig], error) {
	return ConfigResult[core.TntConfig]{
		Errors:                []ConfigValidationError{{Fatal: true, Message: "profile loader is not available yet"}},
		ConfigLoadInterrupted: true,
	}, nil
}
func (l *placeholderLocalProfileLoader) SetIsActive(isActive bool) {}

// NewLocalProfileLoaderHook 构造本地 profile 加载器。
// shortcut: 待 03.2 profile/LocalProfileLoader.go 落盘后注入真实实现。
var NewLocalProfileLoaderHook = func(ide core.IDE, llmLogger core.ILLMLogger, override *DefinitionFile) IProfileLoader {
	description := ProfileDescription{
		ID:       "local",
		FullSlug: FullSlug{},
		IconURL:  "",
		Title:    "Main Config",
		URI:      localPathToUri(getPrimaryConfigFilePath()),
	}
	if override != nil {
		description.ID = override.Path
		description.Title = getUriPathBasename(override.Path)
		description.URI = override.Path
	}
	return &placeholderLocalProfileLoader{description: description}
}

// ConfigHandler 是配置加载的对外门面。
type ConfigHandler struct {
	ide           core.IDE
	llmLogger     core.ILLMLogger
	globalContext *util.GlobalContext

	globalLocalProfileManager *ProfileLifecycleManager
	profiles                  []*ProfileLifecycleManager

	CurrentProfile     *ProfileLifecycleManager
	TotalConfigReloads int

	// IsInitialized 在首次配置加载（或失败）后关闭。
	IsInitialized chan struct{}
	initOnce      sync.Once

	cascadeCtx    context.Context
	cascadeCancel context.CancelFunc

	workspaceMu   sync.Mutex
	workspaceDirs []string

	updateListeners            []ConfigUpdateFunction
	additionalContextProviders []core.IContextProvider
	listenersMu                sync.Mutex
}

// NewConfigHandler 创建配置处理器并异步触发首次级联初始化。
func NewConfigHandler(ide core.IDE, llmLogger core.ILLMLogger) *ConfigHandler {
	handler := &ConfigHandler{
		ide:           ide,
		llmLogger:     llmLogger,
		globalContext: &util.GlobalContext{},
		IsInitialized: make(chan struct{}),
	}
	handler.globalLocalProfileManager = NewProfileLifecycleManager(NewLocalProfileLoaderHook(ide, llmLogger, nil), ide)
	handler.cascadeCtx, handler.cascadeCancel = context.WithCancel(context.Background())
	go func() {
		_ = handler.cascadeInit(handler.cascadeCtx, "Config handler initialization")
	}()
	return handler
}

// ProfileDescriptions 返回全部 profile 的描述。
func (h *ConfigHandler) ProfileDescriptions() []ProfileDescription {
	list := make([]ProfileDescription, 0, len(h.profiles))
	for _, profile := range h.profiles {
		list = append(list, profile.ProfileDescription())
	}
	return list
}

func (h *ConfigHandler) emitInit() {
	h.initOnce.Do(func() {
		close(h.IsInitialized)
	})
}

func (h *ConfigHandler) abortCascade() {
	if h.cascadeCancel != nil {
		h.cascadeCancel()
	}
	h.cascadeCtx, h.cascadeCancel = context.WithCancel(context.Background())
}

// GetWorkspaceID 返回工作区目录拼接成的 id（缓存到下次级联刷新）。
func (h *ConfigHandler) GetWorkspaceID(ctx context.Context) (string, error) {
	h.workspaceMu.Lock()
	if h.workspaceDirs != nil {
		dirs := h.workspaceDirs
		h.workspaceMu.Unlock()
		return strings.Join(dirs, "&"), nil
	}
	h.workspaceMu.Unlock()
	dirs, err := h.ide.GetWorkspaceDirs(ctx)
	if err != nil {
		return "", err
	}
	h.workspaceMu.Lock()
	h.workspaceDirs = dirs
	h.workspaceMu.Unlock()
	return strings.Join(dirs, "&"), nil
}

func (h *ConfigHandler) cascadeInit(ctx context.Context, reason string) error {
	cascadeCtx := ctx
	h.workspaceMu.Lock()
	h.workspaceDirs = nil
	h.workspaceMu.Unlock()
	h.globalLocalProfileManager = NewProfileLifecycleManager(NewLocalProfileLoaderHook(h.ide, h.llmLogger, nil), h.ide)

	profiles, errs, err := h.loadProfiles(cascadeCtx)
	if err != nil {
		if cascadeCtx.Err() != nil {
			return nil
		}
		h.emitInit()
		return err
	}

	workspaceID, err := h.GetWorkspaceID(cascadeCtx)
	if err != nil {
		if cascadeCtx.Err() != nil {
			return nil
		}
		h.emitInit()
		return err
	}

	selectedProfiles := h.selectedProfilesByWorkspace()
	currentSelection := selectedProfiles[workspaceID]
	var fallback *ProfileLifecycleManager
	if len(profiles) > 0 {
		fallback = profiles[0]
	}
	var selectedProfile *ProfileLifecycleManager
	if currentSelection != "" {
		for _, profile := range profiles {
			if profile.ProfileDescription().ID == currentSelection {
				selectedProfile = profile
				break
			}
		}
		if selectedProfile == nil {
			selectedProfile = fallback
		}
	} else {
		selectedProfile = fallback
	}

	if cascadeCtx.Err() != nil {
		return nil
	}

	if selectedProfile != nil {
		selectedProfiles[workspaceID] = selectedProfile.ProfileDescription().ID
		_ = h.globalContext.Update("lastSelectedProfileForWorkspace", selectedProfiles)
	}

	h.profiles = profiles
	h.CurrentProfile = selectedProfile

	h.ReloadConfig(cascadeCtx, reason, errs)
	return nil
}

func (h *ConfigHandler) selectedProfilesByWorkspace() map[string]string {
	result := map[string]string{}
	value, ok := h.globalContext.Get("lastSelectedProfileForWorkspace")
	if !ok || value == nil {
		return result
	}
	if raw, ok := value.(map[string]any); ok {
		for key, item := range raw {
			if text, ok := item.(string); ok {
				result[key] = text
			}
		}
	}
	return result
}

func (h *ConfigHandler) loadProfiles(ctx context.Context) ([]*ProfileLifecycleManager, []ConfigValidationError, error) {
	profiles, err := h.GetLocalProfiles(ctx, LoadAssistantFilesOptions{IncludeGlobal: true, IncludeWorkspace: true})
	if err != nil {
		return nil, []ConfigValidationError{{
			Fatal:   true,
			Message: "Error loading local assistants:\n" + err.Error(),
		}}, nil
	}
	return profiles, nil, nil
}

// GetLocalProfiles 收集全局与工作区的本地 profile（.tnt/assistants、agents、configs）。
func (h *ConfigHandler) GetLocalProfiles(ctx context.Context, options LoadAssistantFilesOptions) ([]*ProfileLifecycleManager, error) {
	localProfiles := []*ProfileLifecycleManager{}
	if options.IncludeGlobal {
		localProfiles = append(localProfiles, h.globalLocalProfileManager)
	}
	if options.IncludeWorkspace {
		yamlOptions := options
		yamlOptions.FileExtType = "yaml"
		allFiles := []DefinitionFile{}
		for _, subDir := range []string{"assistants", "agents", "configs"} {
			files, err := GetAllDotTntDefinitionFiles(ctx, h.ide, yamlOptions, subDir)
			if err != nil {
				return nil, err
			}
			allFiles = append(allFiles, files...)
		}
		for i := range allFiles {
			assistant := allFiles[i]
			loader := NewLocalProfileLoaderHook(h.ide, h.llmLogger, &assistant)
			localProfiles = append(localProfiles, NewProfileLifecycleManager(loader, h.ide))
		}
	}
	return localProfiles, nil
}

// RefreshAll 外部触发全部级联刷新。
func (h *ConfigHandler) RefreshAll(ctx context.Context, reason *string) error {
	text := "External refresh all"
	if reason != nil && *reason != "" {
		text = *reason
	}
	return h.cascadeInit(ctx, text)
}

// UpdateIdeSettings 在 IDE 设置变化时中止旧级联并重新初始化。
func (h *ConfigHandler) UpdateIdeSettings(ctx context.Context, ideSettings core.IdeSettings) error {
	h.abortCascade()
	return h.cascadeInit(h.cascadeCtx, "IDE settings update")
}

// SetSelectedProfileId 校验 id、保存选择并切换 profile。
func (h *ConfigHandler) SetSelectedProfileId(ctx context.Context, profileId string) error {
	if h.CurrentProfile != nil && profileId == h.CurrentProfile.ProfileDescription().ID {
		return nil
	}
	var profile *ProfileLifecycleManager
	for _, candidate := range h.profiles {
		if candidate.ProfileDescription().ID == profileId {
			profile = candidate
			break
		}
	}
	if profile == nil {
		return fmt.Errorf("Profile %s not found", profileId)
	}
	workspaceID, err := h.GetWorkspaceID(ctx)
	if err != nil {
		return err
	}
	selectedProfiles := h.selectedProfilesByWorkspace()
	selectedProfiles[workspaceID] = profileId
	_ = h.globalContext.Update("lastSelectedProfileForWorkspace", selectedProfiles)
	h.CurrentProfile = profile
	h.ReloadConfig(ctx, "Selected profile changed", nil)
	return nil
}

// ReloadConfig 级联底层：重载当前 profile 的配置并通知监听者。
func (h *ConfigHandler) ReloadConfig(ctx context.Context, reason string, injectErrors []ConfigValidationError) ConfigResult[core.TntConfig] {
	h.TotalConfigReloads++
	if h.CurrentProfile == nil {
		out := ConfigResult[core.TntConfig]{
			Config:                nil,
			Errors:                injectErrors,
			ConfigLoadInterrupted: true,
		}
		h.notifyConfigListeners(out)
		return out
	}
	for _, profile := range h.profiles {
		if profile.ProfileDescription().ID != h.CurrentProfile.ProfileDescription().ID {
			profile.ClearConfig()
		}
	}
	h.listenersMu.Lock()
	additional := append([]core.IContextProvider{}, h.additionalContextProviders...)
	h.listenersMu.Unlock()
	result := h.CurrentProfile.ReloadConfig(ctx, additional)
	errs := result.Errors
	if injectErrors != nil {
		errs = append(append([]ConfigValidationError{}, injectErrors...), errs...)
	}
	notify := ConfigResult[core.TntConfig]{
		Config:                result.Config,
		Errors:                errs,
		ConfigLoadInterrupted: result.ConfigLoadInterrupted,
	}
	h.notifyConfigListeners(notify)
	h.emitInit()
	if len(errs) > 0 {
		util.GetLogger().Error("Errors loading config: ", errs)
	}
	if len(errs) == 0 {
		notify.Errors = nil
	}
	return notify
}

func (h *ConfigHandler) notifyConfigListeners(result ConfigResult[core.TntConfig]) {
	h.listenersMu.Lock()
	listeners := append([]ConfigUpdateFunction{}, h.updateListeners...)
	h.listenersMu.Unlock()
	for _, listener := range listeners {
		listener(result)
	}
}

// OnConfigUpdate 注册配置更新监听器。
func (h *ConfigHandler) OnConfigUpdate(listener ConfigUpdateFunction) {
	h.listenersMu.Lock()
	h.updateListeners = append(h.updateListeners, listener)
	h.listenersMu.Unlock()
}

func (h *ConfigHandler) waitInitialized(ctx context.Context) error {
	select {
	case <-h.IsInitialized:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// GetSerializedConfig 返回浏览器端序列化配置（等待初始化完成）。
func (h *ConfigHandler) GetSerializedConfig(ctx context.Context) ConfigResult[core.BrowserSerializedTntConfig] {
	if err := h.waitInitialized(ctx); err != nil {
		return ConfigResult[core.BrowserSerializedTntConfig]{
			Errors:                []ConfigValidationError{{Fatal: true, Message: err.Error()}},
			ConfigLoadInterrupted: true,
		}
	}
	if h.CurrentProfile == nil {
		return ConfigResult[core.BrowserSerializedTntConfig]{ConfigLoadInterrupted: true}
	}
	h.listenersMu.Lock()
	additional := append([]core.IContextProvider{}, h.additionalContextProviders...)
	h.listenersMu.Unlock()
	return h.CurrentProfile.GetSerializedConfig(ctx, additional)
}

// LoadConfig 返回当前 profile 的运行时配置。
func (h *ConfigHandler) LoadConfig(ctx context.Context) ConfigResult[core.TntConfig] {
	if err := h.waitInitialized(ctx); err != nil {
		return ConfigResult[core.TntConfig]{
			Errors:                []ConfigValidationError{{Fatal: true, Message: err.Error()}},
			ConfigLoadInterrupted: true,
		}
	}
	if h.CurrentProfile == nil {
		return ConfigResult[core.TntConfig]{ConfigLoadInterrupted: true}
	}
	h.listenersMu.Lock()
	additional := append([]core.IContextProvider{}, h.additionalContextProviders...)
	h.listenersMu.Unlock()
	return h.CurrentProfile.LoadConfig(ctx, additional, false)
}

// OpenConfigProfile 打开某个 profile 的配置文件。
func (h *ConfigHandler) OpenConfigProfile(ctx context.Context, profileId *string, sourceFile *string) error {
	openProfileID := ""
	if profileId != nil {
		openProfileID = *profileId
	}
	if openProfileID == "" && h.CurrentProfile != nil {
		openProfileID = h.CurrentProfile.ProfileDescription().ID
	}
	if openProfileID == "" {
		return nil
	}
	var profile *ProfileLifecycleManager
	for _, candidate := range h.profiles {
		if candidate.ProfileDescription().ID == openProfileID {
			profile = candidate
			break
		}
	}
	if profile == nil {
		fmt.Fprintf(os.Stderr, "Profile %s not found\n", openProfileID)
		return nil
	}
	configFile := profile.ProfileDescription().URI
	if sourceFile != nil && *sourceFile != "" {
		configFile = *sourceFile
	}
	return h.ide.OpenFile(ctx, configFile)
}

// RegisterCustomContextProvider 注册额外的上下文提供者并触发重载。
func (h *ConfigHandler) RegisterCustomContextProvider(contextProvider core.IContextProvider) {
	h.listenersMu.Lock()
	h.additionalContextProviders = append(h.additionalContextProviders, contextProvider)
	h.listenersMu.Unlock()
	_ = h.RefreshAll(context.Background(), handlerStringPtr("Custom context provider registered"))
}

// GetAdditionalSubmenuContextProviders 返回 submenu 类型额外提供者的标题。
func (h *ConfigHandler) GetAdditionalSubmenuContextProviders() []string {
	h.listenersMu.Lock()
	providers := append([]core.IContextProvider{}, h.additionalContextProviders...)
	h.listenersMu.Unlock()
	titles := []string{}
	for _, provider := range providers {
		description := provider.Description()
		if description.Type == core.ContextProviderTypeSubmenu {
			titles = append(titles, description.Title)
		}
	}
	return titles
}

func handlerStringPtr(value string) *string { return &value }
