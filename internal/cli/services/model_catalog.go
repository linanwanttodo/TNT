// 表面可提供的聊天模型列表与切换：TUI 走 React hook 和全屏选择器，
// web UI 与其它无终端表面需要同样两件事，配方只写一份——模型列表，
// 以及一个把服务容器和已保存选择都留在下一轮读取状态的切换动作。
//
// 来源：extensions/cli/src/services/modelCatalog.ts
package services

import (
	"fmt"
	"strings"

	cliConfig "github.com/linanwanttodo/TNT/internal/cli/config"
	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ChatModelOption 是列表中的一项，带是否当前在用的标记。
type ChatModelOption struct {
	Index    int    `json:"index"`
	Name     string `json:"name"`
	Provider string `json:"provider"`
	Current  bool   `json:"current"`
}

// 以下函数变量是测试注入点（对应 TS 测试里对模块的 vi.mock）。
var (
	modelCatalogListFn         = func() []coreservices.ChatModelInfo { return modelService.GetAvailableChatModels() }
	modelCatalogCurrentIndexFn = func() int { return modelService.GetCurrentModelIndex() }
	modelCatalogSwitchFn       = func(index int) (coreservices.ModelServiceState, error) { return modelService.SwitchModel(index) }
	modelCatalogModelInfoFn    = func() *struct{ Provider, Name string } { return modelService.GetModelInfo() }
	modelCatalogConfigStateFn  = configService.GetState
	modelCatalogContainerSetFn = func(name string, value any) { coreservices.ServiceContainerInstance.Set(name, value) }
	modelCatalogReadDeclaredFn = func() ([]DeclaredModel, error) {
		return ReadDeclaredModels()
	}
	modelCatalogAddDeclaredFn = func(input ModelConfigInput) (ModelConfigMutationResult, error) {
		return AddDeclaredModel(input)
	}
	modelCatalogUpdateDeclaredFn = func(name string, patch ModelConfigPatch) (ModelConfigMutationResult, error) {
		return UpdateDeclaredModel(name, patch)
	}
	modelCatalogDefaultPathFn   = coreconfig.DefaultConfigPath
	modelCatalogWriteSelectedFn = coreconfig.WriteSelectedModelName
)

// ListChatModels 返回当前助手提供的聊天模型（SwitchChatModel 的索引来源）；
// 没有加载助手时为空。
func ListChatModels() []ChatModelOption {
	current := modelCatalogCurrentIndexFn()
	models := modelCatalogListFn()
	options := make([]ChatModelOption, 0, len(models))
	for _, model := range models {
		options = append(options, ChatModelOption{
			Index:    model.Index,
			Name:     model.Name,
			Provider: model.Provider,
			Current:  model.Index == current,
		})
	}
	return options
}

// SwitchChatModel 把进程切换到另一个聊天模型（/model 界面的行为），返回切换后的模型。
// 索引不在列表里或模型服务无法切换时返回错误。
func SwitchChatModel(index int) (ChatModelOption, error) {
	options := ListChatModels()
	var target *ChatModelOption
	for i := range options {
		if options[i].Index == index {
			target = &options[i]
			break
		}
	}
	if target == nil {
		return ChatModelOption{}, fmt.Errorf("%s", i18n.T("services.noChatModelAtIndex", map[string]any{
			"index": index,
			"count": len(options),
		}))
	}

	state, err := modelCatalogSwitchFn(index)
	if err != nil {
		return ChatModelOption{}, err
	}
	modelCatalogContainerSetFn(coreservices.ServiceNameModel, state)

	info := modelCatalogModelInfoFn()
	if info != nil && info.Name != "" {
		// 写不回选择时进程仍然已经切到该模型，只是终端保存的选择保持原样。
		try(func() {
			configState := modelCatalogConfigStateFn()
			path := ""
			if configState.ConfigPath != nil {
				path = *configState.ConfigPath
			}
			if path == "" {
				path = modelCatalogDefaultPathFn()
			}
			if err := modelCatalogWriteSelectedFn(info.Name, path); err != nil {
				util.SessionLog.Debug("Failed to save the selected model:", map[string]any{"error": err})
				return
			}
			nextState := configState
			name := info.Name
			nextState.SelectedModel = &name
			modelCatalogContainerSetFn(coreservices.ServiceNameConfig, nextState)
		})
	}

	chosen := *target
	chosen.Current = true
	return chosen, nil
}

// try 执行 fn 并吞掉其 panic，对应 TS 侧对失败保存的 try/catch 降级。
func try(fn func()) {
	defer func() { _ = recover() }()
	fn()
}

// ProviderSetupModelIDs 返回 provider setup 声明的模型 id；
// 该字段用空格分隔多个 id，一次 setup 可在一家 provider 下注册整个家族。
func ProviderSetupModelIDs(setup cliConfig.ProviderSetup) []string {
	return strings.Fields(setup.Model)
}

// ApplyProviderSetupResult 是应用 provider setup 的结果。
type ApplyProviderSetupResult struct {
	Models   []string `json:"models"`
	Selected *string  `json:"selected"`
}

// ApplyProviderSetup 把 setup 声明的每个模型写入 config.yaml，并切到第一个。
// store 负责校验、写入并重载模型服务，因此解析完成时条目已可选择。
// 已声明的模型改为更新其条目而不是因重名失败：向导也用来修正 key、URL 或 provider。
func ApplyProviderSetup(setup cliConfig.ProviderSetup) (ApplyProviderSetupResult, error) {
	apiBase := cliConfig.NormalizeAPIBase(setup.Protocol, setup.APIBase)
	provider := cliConfig.MapProtocolToProvider(setup.Protocol, apiBase)
	rawIDs := ProviderSetupModelIDs(setup)
	ids := make([]string, 0, len(rawIDs))
	seenIDs := map[string]struct{}{}
	for _, id := range rawIDs {
		if _, ok := seenIDs[id]; ok {
			continue
		}
		seenIDs[id] = struct{}{}
		ids = append(ids, id)
	}
	useResponsesAPI := cliConfig.ResponsesAPIFlagFor(setup.Protocol, apiBase)

	entries, err := modelCatalogReadDeclaredFn()
	if err != nil {
		return ApplyProviderSetupResult{}, err
	}
	declared := map[string]DeclaredModel{}
	for _, entry := range entries {
		declared[entry.Name] = entry
	}

	var apiKeyPtr *string
	if setup.APIKey != "" {
		apiKeyPtr = &setup.APIKey
	}
	var apiBasePtr *string
	if apiBase != "" {
		apiBasePtr = &apiBase
	}

	for _, id := range ids {
		existing, ok := declared[id]
		if ok {
			// 修正 URL 或 key 不能把同时担任其它角色的模型降级，
			// 也不能覆盖手工调整过的上下文长度。
			roles := append([]string{}, existing.Roles...)
			roles = appendUnique(roles, "chat")
			modelID := id
			if _, err := modelCatalogUpdateDeclaredFn(id, ModelConfigPatch{
				Model:           &modelID,
				Provider:        &provider,
				APIKey:          apiKeyPtr,
				APIBase:         apiBasePtr,
				Roles:           roles,
				UseResponsesAPI: useResponsesAPI,
			}); err != nil {
				return ApplyProviderSetupResult{}, err
			}
		} else {
			contextLength := cliConfig.DefaultContextLength
			if _, err := modelCatalogAddDeclaredFn(ModelConfigInput{
				Name:            id,
				Model:           id,
				Provider:        provider,
				APIKey:          apiKeyPtr,
				APIBase:         apiBasePtr,
				Roles:           []string{"chat"},
				ContextLength:   &contextLength,
				UseResponsesAPI: useResponsesAPI,
			}); err != nil {
				return ApplyProviderSetupResult{}, err
			}
		}
	}

	options := ListChatModels()
	var target *ChatModelOption
	for i := range options {
		if _, ok := seenIDs[options[i].Name]; ok {
			target = &options[i]
			break
		}
	}
	if target == nil {
		joined := strings.Join(ids, ", ")
		if joined == "" {
			joined = "(none)"
		}
		return ApplyProviderSetupResult{}, fmt.Errorf("%s", i18n.T("models.reloadFailed", map[string]any{"models": joined}))
	}
	chosen, err := SwitchChatModel(target.Index)
	if err != nil {
		return ApplyProviderSetupResult{}, err
	}
	selected := chosen.Name
	return ApplyProviderSetupResult{Models: ids, Selected: &selected}, nil
}

func appendUnique(list []string, value string) []string {
	for _, item := range list {
		if item == value {
			return list
		}
	}
	return append(list, value)
}
