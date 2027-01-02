// 导航屏幕接线：把已移植的选择器/面板组件注册进 screens.ScreenRenderers，
// 让 /model（含添加模型向导）、/mcp、/session、/tree、/config 等命令能打开。
//
// 来源：extensions/cli/src/ui/screens/registry.tsx
package ui

import (
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"

	cliconfig "github.com/linanwanttodo/TNT/internal/cli/config"
	"github.com/linanwanttodo/TNT/internal/cli/services"
	"github.com/linanwanttodo/TNT/internal/cli/startup"
	"github.com/linanwanttodo/TNT/internal/cli/ui/screens"
	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

// navKeyToTeaMsg 把 TUI 导航按键还原成 Bubble Tea 按键消息，
// 让以 tea.KeyPressMsg 为输入的组件复用同一套按键逻辑。
func navKeyToTeaMsg(input string, key lo18Key) tea.KeyPressMsg {
	mod := func() tea.KeyMod {
		var m tea.KeyMod
		if key.Ctrl {
			m |= tea.ModCtrl
		}
		if key.Meta {
			m |= tea.ModAlt
		}
		if key.Shift {
			m |= tea.ModShift
		}
		return m
	}()
	switch {
	case key.Escape:
		return tea.KeyPressMsg{Code: tea.KeyEsc}
	case key.Return:
		return tea.KeyPressMsg{Code: tea.KeyEnter, Mod: mod}
	case key.UpArrow:
		return tea.KeyPressMsg{Code: tea.KeyUp, Mod: mod}
	case key.DownArrow:
		return tea.KeyPressMsg{Code: tea.KeyDown, Mod: mod}
	case key.LeftArrow:
		return tea.KeyPressMsg{Code: tea.KeyLeft, Mod: mod}
	case key.RightArrow:
		return tea.KeyPressMsg{Code: tea.KeyRight, Mod: mod}
	case key.Backspace:
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	case key.Delete:
		return tea.KeyPressMsg{Code: tea.KeyDelete}
	case key.ShiftTab:
		return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	case key.Tab:
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case key.Ctrl && input != "":
		runes := []rune(input)
		return tea.KeyPressMsg{Code: runes[0], Mod: mod}
	case input == " ":
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " ", Mod: mod}
	case input != "":
		runes := []rune(input)
		return tea.KeyPressMsg{Code: runes[0], Text: input, Mod: mod}
	case key.Meta:
		return tea.KeyPressMsg{Mod: tea.ModAlt}
	}
	return tea.KeyPressMsg{}
}

// ---- /model ----

type modelNavModel struct {
	selector *ModelSelectorModel
}

func (m *modelNavModel) Render() string { return m.selector.render() }

func (m *modelNavModel) HandleKey(input string, key lo18Key) {
	m.selector.Update(navKeyToTeaMsg(input, key))
}

func (m *modelNavModel) HandleMouse(row, col int, kind string) bool {
	return m.selector.HandleMouse(row, col, kind)
}

// modelNavOptions 注入数据源与回调，测试可直接构造。
type modelNavOptions struct {
	Provider   ModelProvider
	Switch     func(index int) (name string, notice string, err error)
	SwitchSess func(index int) (name string, notice string, err error)
	OnAdd      func()
	OnDelete   func(option ModelOption) error
	OnClose    func()
	OnMessage  func(string)
	Columns    int
	Thinking   session.ReasoningDepth
	Selected   string
}

func newModelNavModelWith(opts modelNavOptions) *modelNavModel {
	selectFn := func(option ModelOption, sessionOnly bool) {
		if opts.OnClose != nil {
			opts.OnClose()
		}
		switcher := opts.Switch
		if sessionOnly && opts.SwitchSess != nil {
			switcher = opts.SwitchSess
		}
		if switcher == nil {
			return
		}
		name, notice, err := switcher(option.Index)
		if err != nil {
			if opts.OnMessage != nil {
				opts.OnMessage(err.Error())
			}
			return
		}
		if opts.OnMessage != nil {
			if notice != "" {
				opts.OnMessage(notice)
			}
			opts.OnMessage(i18n.T("models.switched", map[string]any{"model": name}))
		}
	}
	selector := NewModelSelectorModel(ModelSelectorOptions{
		Provider:         opts.Provider,
		OnCancel:         opts.OnClose,
		OnAdd:            opts.OnAdd,
		OnDelete:         opts.OnDelete,
		CurrentEffort:    opts.Thinking,
		Columns:          opts.Columns,
		InitialSelection: opts.Selected,
		OnSelect:         func(option ModelOption) { selectFn(option, false) },
		OnSelectSession:  func(option ModelOption) { selectFn(option, true) },
	})
	return &modelNavModel{selector: selector}
}

// uiSwitchModel 切换运行时模型并持久化选择；错误按 TS 的两条文案分别返回。
func uiSwitchModel(index int) (name string, notice string, err error) {
	return uiSwitchModelWith(index, true)
}

// uiSwitchModelSession 只切换本次会话的模型，不写入配置。
func uiSwitchModelSession(index int) (name string, notice string, err error) {
	return uiSwitchModelWith(index, false)
}

func uiSwitchModelWith(index int, persist bool) (name string, notice string, err error) {
	if _, err := services.Services.Model.SwitchModel(index); err != nil {
		return "", "", errors.New(i18n.T("models.switchFailed", map[string]any{"reason": err.Error()}))
	}
	modelInfo := services.Services.Model.GetModelInfo()
	currentState := services.Services.Model.GetState()
	services.ServiceContainer.Set(services.ServiceNames["MODEL"], currentState)

	if persist && modelInfo != nil && modelInfo.Name != "" {
		name = modelInfo.Name
		configState := services.Services.Config.GetState()
		configPath := coreconfig.DefaultConfigPath()
		if configState.ConfigPath != nil && *configState.ConfigPath != "" {
			configPath = *configState.ConfigPath
		}
		if writeErr := coreconfig.WriteSelectedModelName(name, configPath); writeErr != nil {
			notice = i18n.T("models.selectionSaveFailed", map[string]any{
				"model":  name,
				"reason": writeErr.Error(),
			})
			return name, notice, nil
		}
		selected := name
		configState.SelectedModel = &selected
		services.ServiceContainer.Set(services.ServiceNames["CONFIG"], configState)
	}
	return name, notice, nil
}

func newModelNavModel(props screens.ScreenProps) navScreenModel {
	return newModelNavModelWith(modelNavOptions{
		Provider:   services.Services.Model,
		Switch:     uiSwitchModel,
		SwitchSess: uiSwitchModelSession,
		Thinking:   currentThinkingDepth(),
		OnAdd: func() {
			if props.OpenScreen != nil {
				props.OpenScreen(string(screens.ScreenAddModel))
				return
			}
			if props.CloseCurrentScreen != nil {
				props.CloseCurrentScreen()
			}
		},
		OnDelete: func(option ModelOption) error {
			_, err := services.DeleteDeclaredModel(option.Name)
			return err
		},
		OnClose:   props.CloseCurrentScreen,
		OnMessage: props.ShowSystemMessage,
		Columns:   props.Columns,
		Selected:  props.SelectedModel,
	})
}

// ---- /model 的“添加模型”子步骤 ----

// addModelNavModel 把 onboarding 的 ProviderSetupScreen 嵌入导航屏幕；
// Bubble Tea 命令（模型列表拉取、探测）在后台执行，结果回到主循环再喂回向导。
type addModelNavModel struct {
	screen  *startup.ProviderSetupScreen
	pending chan tea.Msg
	columns int
}

func (m *addModelNavModel) pump(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		if msg := cmd(); msg != nil {
			m.pending <- msg
		}
	}()
}

func (m *addModelNavModel) drain() {
	for {
		select {
		case msg := <-m.pending:
			_, cmd := m.screen.Update(msg)
			m.pump(cmd)
		default:
			return
		}
	}
}

func (m *addModelNavModel) Render() string {
	m.drain()
	body := strings.Split(m.screen.View().Content, "\n")
	return strings.Join(RenderScreenShell(ScreenShellProps{
		Title:   i18n.T("setup.title", nil),
		Body:    body,
		Footer:  i18n.T("setup.confirm", nil),
		Columns: m.columns,
	}), "\n")
}

func (m *addModelNavModel) HandleKey(input string, key lo18Key) {
	m.drain()
	_, cmd := m.screen.Update(navKeyToTeaMsg(input, key))
	m.pump(cmd)
}

func newAddModelNavModel(props screens.ScreenProps) navScreenModel {
	model := &addModelNavModel{pending: make(chan tea.Msg, 8), columns: props.Columns}
	returnToModels := func(selected string) {
		if props.OpenModelScreen != nil {
			props.OpenModelScreen(selected)
			return
		}
		if props.CloseCurrentScreen != nil {
			props.CloseCurrentScreen()
		}
	}
	model.screen = startup.NewProviderSetupScreen(startup.ProviderSetupScreenOptions{
		Embedded: true,
		OnComplete: func(setup cliconfig.ProviderSetup) error {
			result, err := services.ApplyProviderSetup(setup)
			if err != nil {
				return err
			}
			selected := ""
			if result.Selected != nil {
				selected = *result.Selected
			}
			returnToModels(selected)
			if props.ShowSystemMessage != nil {
				props.ShowSystemMessage(i18n.T("models.added", map[string]any{
					"models":   strings.Join(result.Models, ", "),
					"selected": selected,
				}))
			}
			return nil
		},
		OnCancel: func() {
			if props.CloseCurrentScreen != nil {
				props.CloseCurrentScreen()
			}
		},
	})
	if props.Columns > 0 {
		model.screen.Update(tea.WindowSizeMsg{Width: frameInnerWidth(props.Columns)})
	}
	return model
}

// ---- /mcp 与 MCP 市场 ----

type mcpNavModel struct {
	model *MCPSelectorModel
}

func (m *mcpNavModel) Render() string { return m.model.render() }

func (m *mcpNavModel) HandleKey(input string, key lo18Key) {
	m.model.Update(navKeyToTeaMsg(input, key))
}

func newMCPNavModel(props screens.ScreenProps) navScreenModel {
	model := NewMCPSelectorModel(MCPSelectorOptions{
		OnCancel: props.CloseCurrentScreen,
		Columns:  props.Columns,
		OnOpenMarketplace: func() {
			if props.OpenScreen != nil {
				props.OpenScreen(string(screens.ScreenMCPMarket))
			}
		},
	})
	return &mcpNavModel{model: model}
}

type mcpMarketNavModel struct {
	model *MCPMarketplaceModel
}

func (m *mcpMarketNavModel) Render() string { return m.model.render() }

func (m *mcpMarketNavModel) HandleKey(input string, key lo18Key) {
	m.model.Update(navKeyToTeaMsg(input, key))
}

func newMCPMarketNavModel(props screens.ScreenProps) navScreenModel {
	return &mcpMarketNavModel{model: NewMCPMarketplaceModel(MCPMarketplaceOptions{OnCancel: props.CloseCurrentScreen, Columns: props.Columns})}
}

// ---- /session ----

type sessionNavModel struct {
	selector *SessionSelector
}

func (m *sessionNavModel) Render() string { return m.selector.View() }

func (m *sessionNavModel) HandleKey(input string, key lo18Key) {
	m.selector.HandleKey(input, key)
}

func newSessionNavModelWith(sessions []session.ExtendedSessionMetadata, props screens.ScreenProps) *sessionNavModel {
	columns := props.Columns
	if columns <= 0 {
		columns = CurrentTerminalSize().Columns
	}
	selector := NewSessionSelector(SessionSelectorProps{
		Sessions: sessions,
		Columns:  columns,
		Rows:     CurrentTerminalSize().Rows,
		OnSelect: func(sessionID string) {
			if props.SelectSession != nil {
				props.SelectSession(sessionID)
				return
			}
			if props.CloseCurrentScreen != nil {
				props.CloseCurrentScreen()
			}
		},
		OnExit: props.CloseCurrentScreen,
	})
	return &sessionNavModel{selector: selector}
}

func newSessionNavModel(props screens.ScreenProps) navScreenModel {
	return newSessionNavModelWith(session.ListSessions(0), props)
}

// ---- /tree ----

type treeNavModel struct {
	selector *TreeSelector
	columns  int
}

func (m *treeNavModel) Render() string {
	columns := m.columns
	if columns <= 0 {
		columns = CurrentTerminalSize().Columns
	}
	return strings.Join(RenderScreenShell(ScreenShellProps{
		Title:   i18n.T("tree.title", nil),
		Body:    m.selector.Lines(),
		Footer:  i18n.T("tree.hint", nil),
		Columns: columns,
	}), "\n")
}

func (m *treeNavModel) HandleKey(input string, key lo18Key) {
	m.selector.HandleKey(input, navInputKey(input, key))
}

func newTreeNavModelWith(load func() *session.SessionTreeView, props screens.ScreenProps) *treeNavModel {
	selector := NewTreeSelector(TreeSelectorOptions{
		LoadTree: load,
		OnExit:   props.CloseCurrentScreen,
		OnSelect: func(entryID string, mode BranchMove) {
			if props.SelectTreeEntry != nil {
				props.SelectTreeEntry(entryID, string(mode))
				return
			}
			if props.CloseCurrentScreen != nil {
				props.CloseCurrentScreen()
			}
		},
		TerminalRows:    30,
		TerminalColumns: 100,
	})
	return &treeNavModel{selector: selector}
}

func newTreeNavModel(props screens.ScreenProps) navScreenModel {
	return newTreeNavModelWith(func() *session.SessionTreeView {
		sessionID := session.GetCurrentSessionID()
		if sessionID == "" {
			return nil
		}
		return session.SessionStoreSingleton.ReadTree(sessionID)
	}, props)
}

// ---- /config ----

type configNavModel struct {
	model *ConfigSelectorModel
}

func (m *configNavModel) Render() string { return m.model.render() }

func (m *configNavModel) HandleKey(input string, key lo18Key) {
	m.model.Update(navKeyToTeaMsg(input, key))
}

func newConfigNavModelWith(ports *ConfigSelectorOptions, props screens.ScreenProps) *configNavModel {
	opts := ConfigSelectorOptions{OnCancel: props.CloseCurrentScreen, Columns: props.Columns}
	if ports != nil {
		opts.Ports = ports.Ports
	}
	return &configNavModel{model: NewConfigSelectorModel(opts)}
}

func newConfigNavModel(props screens.ScreenProps) navScreenModel {
	return newConfigNavModelWith(nil, props)
}

func init() {
	screens.ScreenRenderers[screens.ScreenModel] = func(props screens.ScreenProps) any { return newModelNavModel(props) }
	screens.ScreenRenderers[screens.ScreenAddModel] = func(props screens.ScreenProps) any { return newAddModelNavModel(props) }
	screens.ScreenRenderers[screens.ScreenMCP] = func(props screens.ScreenProps) any { return newMCPNavModel(props) }
	screens.ScreenRenderers[screens.ScreenMCPMarket] = func(props screens.ScreenProps) any { return newMCPMarketNavModel(props) }
	screens.ScreenRenderers[screens.ScreenSession] = func(props screens.ScreenProps) any { return newSessionNavModel(props) }
	screens.ScreenRenderers[screens.ScreenTree] = func(props screens.ScreenProps) any { return newTreeNavModel(props) }
	screens.ScreenRenderers[screens.ScreenConfig] = func(props screens.ScreenProps) any { return newConfigNavModel(props) }
}
