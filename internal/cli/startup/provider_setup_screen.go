// 首次配置提供商时的单屏向导（协议 → 线协议 → Base URL → API Key → 模型）。
// TS 版是 Ink/React 组件；Go 版用 Bubble Tea 模型实现同一状态机与按键语义，
// 按键在 Update 中同步处理，因此数字键与紧随其后的 Enter 同一次突发输入也能生效。
//
// 来源：extensions/cli/src/startup/ProviderSetupScreen.tsx
package startup

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/linanwanttodo/TNT/internal/core/auth"
	"github.com/linanwanttodo/TNT/internal/core/i18n"

	cliconfig "github.com/linanwanttodo/TNT/internal/cli/config"
	cliutils "github.com/linanwanttodo/TNT/internal/cli/utils"
)

// SetupStep 是向导当前所处的步骤。
type SetupStep string

const (
	StepProtocol     SetupStep = "protocol"
	StepWireProtocol SetupStep = "wireProtocol"
	StepBaseURL      SetupStep = "baseUrl"
	StepAPIKey       SetupStep = "apiKey"
	StepModel        SetupStep = "model"
)

const (
	// setupAccent 是默认主题的强调色；启动画面在主题 provider 挂载前渲染，直接内联。
	setupAccent = "#5ac8fa"
	// setupCustomEndpointPlaceholder 是自定义网关 Base URL 的占位提示。
	setupCustomEndpointPlaceholder = "https://your-gateway.example.com/v1"
)

// 依赖外部服务/网络的可替换钩子，测试可替换。
var (
	providerFetchModelIDs = func(ctx context.Context, apiBase, apiKey, modelsPath string) ([]string, error) {
		return cliconfig.FetchModelIDs(ctx, cliconfig.FetchModelIDsOptions{
			APIBase:    apiBase,
			APIKey:     apiKey,
			ModelsPath: modelsPath,
		})
	}
	providerProbeAPIBase = func(ctx context.Context, apiBase, modelsPath string) string {
		return cliconfig.ProbeAPIBasePath(apiBase, modelsPath, 0)
	}
	providerStartBrowserLogin = func(ctx context.Context) (cliconfig.BrowserLoginResult, error) {
		return cliconfig.StartBrowserLogin(nil, cliconfig.BrowserLoginOptions{Ctx: ctx})
	}
	providerLoginOpenCode = func(ctx context.Context, options auth.LoginOptions) (auth.OpenCodeLoginSession, error) {
		return auth.LoginOpenCodeConsole(ctx, options)
	}
	providerReadClipboardText = func() (string, bool) {
		return cliutils.ReadClipboardText(cliutils.ReadClipboardOptions{})
	}
)

// ProviderSetupScreenOptions 是向导的回调与挂载方式。
type ProviderSetupScreenOptions struct {
	// OnComplete 在用户确认配置时调用；返回错误会把原因留在界面上并保持向导打开。
	OnComplete func(setup cliconfig.ProviderSetup) error
	OnCancel   func()
	// Embedded 为 true 表示嵌入主 TUI，完成后不调用 tea.Quit。
	// （TS 是 standalone 默认 true，Go 用反向布尔值保留零值即独立运行的语义。）
	Embedded bool
}

type loginState struct {
	Pending bool
	URL     string
	Error   string
}

type deviceLoginState struct {
	Pending  bool
	UserCode string
	URL      string
	Error    string
}

// ProviderSetupScreen 是向导的 Bubble Tea 模型。
type ProviderSetupScreen struct {
	opts ProviderSetupScreenOptions

	step           SetupStep
	protocolIndex  *int
	protocol       cliconfig.ProtocolOption
	wireIndex      *int
	customEndpoint bool
	probing        bool
	baseURL        string
	apiKey         string
	model          string

	availableModels []string
	modelIndex      int
	loadingModels   bool

	saving   bool
	errorMsg string

	browserLogin        loginState
	deviceLogin         deviceLoginState
	browserLoginPending bool
	deviceCancel        context.CancelFunc

	modelsCancel context.CancelFunc
	lastFetchKey string

	// send 由 RunProviderSetupScreen 注入，用于设备码登录过程中推送中间消息。
	send func(tea.Msg)

	done      bool
	cancelled bool
	result    *cliconfig.ProviderSetup

	width  int
	height int
}

type modelsLoadedMsg struct{ ids []string }
type probeDoneMsg struct{ resolved string }
type browserLoginDoneMsg struct {
	result cliconfig.BrowserLoginResult
	err    error
}
type deviceCodeMsg struct{ info auth.DeviceCodeInfo }
type deviceLoginDoneMsg struct {
	session auth.OpenCodeLoginSession
	err     error
}

// NewProviderSetupScreen 创建向导模型。
func NewProviderSetupScreen(opts ProviderSetupScreenOptions) *ProviderSetupScreen {
	return &ProviderSetupScreen{
		opts:     opts,
		step:     StepProtocol,
		protocol: cliconfig.SETUP_PROTOCOL_CHOICES[0],
	}
}

// Result 返回完成的配置；未完成或已取消时为 nil。
func (s *ProviderSetupScreen) Result() *cliconfig.ProviderSetup {
	return s.result
}

// Cancelled 报告用户是否按 Esc 取消。
func (s *ProviderSetupScreen) Cancelled() bool {
	return s.cancelled
}

func (s *ProviderSetupScreen) Init() tea.Cmd {
	return nil
}

// wizardKey 是把 Bubble Tea 按键归一化后的事件，字段语义对齐 TS 的 Key 对象。
type wizardKey struct {
	name       string
	sequence   string
	insertable bool
	ctrl       bool
	alt        bool
}

func keyFromTea(msg tea.KeyPressMsg) (wizardKey, bool) {
	raw := msg.String()
	switch msg.Code {
	case tea.KeyEnter:
		return wizardKey{name: "enter"}, true
	case tea.KeyEsc:
		return wizardKey{name: "escape"}, true
	case tea.KeyUp:
		return wizardKey{name: "up"}, true
	case tea.KeyDown:
		return wizardKey{name: "down"}, true
	case tea.KeyBackspace:
		return wizardKey{name: "backspace"}, true
	case tea.KeyDelete:
		return wizardKey{name: "delete"}, true
	case tea.KeySpace:
		return wizardKey{name: "space", sequence: " ", insertable: true}, true
	}
	if msg.Text != "" {
		return wizardKey{name: "rune", sequence: msg.Text, insertable: true, alt: msg.Mod.Contains(tea.ModAlt)}, true
	}
	if strings.HasPrefix(raw, "ctrl+") {
		return wizardKey{name: strings.TrimPrefix(raw, "ctrl+"), ctrl: true}, true
	}
	return wizardKey{}, false
}

func isEnterKey(key wizardKey) bool {
	return key.name == "enter" || (key.ctrl && key.name == "j")
}

func (s *ProviderSetupScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		s.width = m.Width
		s.height = m.Height
		return s, nil
	case tea.KeyPressMsg:
		key, ok := keyFromTea(m)
		if !ok {
			return s, nil
		}
		return s, s.handleKey(key)
	case tea.PasteMsg:
		s.insertText(m.Content)
		return s, nil
	case modelsLoadedMsg:
		s.loadingModels = false
		if len(m.ids) > 0 {
			s.availableModels = m.ids
			s.modelIndex = 0
		}
		return s, nil
	case probeDoneMsg:
		s.probing = false
		s.setValueFor(StepBaseURL, m.resolved)
		if s.protocol.FreeTier {
			s.step = StepModel
		} else {
			s.step = StepAPIKey
		}
		return s, s.modelFetchCmd()
	case browserLoginDoneMsg:
		s.browserLoginPending = false
		if m.err != nil {
			s.browserLogin = loginState{Error: m.err.Error()}
			return s, nil
		}
		s.browserLogin = loginState{URL: m.result.URL, Error: m.result.Error}
		if m.result.Key != "" {
			s.setValueFor(StepAPIKey, m.result.Key)
			s.errorMsg = ""
			s.step = StepModel
			return s, s.modelFetchCmd()
		}
		return s, nil
	case deviceCodeMsg:
		s.deviceLogin = deviceLoginState{
			Pending:  true,
			UserCode: m.info.UserCode,
			URL:      m.info.VerificationURL,
		}
		return s, nil
	case deviceLoginDoneMsg:
		s.deviceLogin.Pending = false
		s.deviceCancel = nil
		if m.err != nil {
			s.deviceLogin.Error = m.err.Error()
			return s, nil
		}
		s.deviceLogin = deviceLoginState{}
		s.setValueFor(StepAPIKey, m.session.AccessToken)
		s.errorMsg = ""
		s.step = StepModel
		return s, s.modelFetchCmd()
	}
	return s, nil
}

// singleLine 去掉粘贴文本里的换行，单行输入框只保留一行内容。
func singleLine(text string) string {
	text = strings.ReplaceAll(text, "\r\n", " ")
	text = strings.ReplaceAll(text, "\r", " ")
	text = strings.ReplaceAll(text, "\n", " ")
	return text
}

// insertText 把粘贴进来的整段文本追加到当前步骤的输入值。
func (s *ProviderSetupScreen) insertText(text string) {
	text = singleLine(text)
	if text == "" || s.step == StepProtocol || s.step == StepWireProtocol {
		return
	}
	s.setValueFor(s.step, s.valueFor(s.step)+text)
	if s.step == StepModel {
		s.modelIndex = 0
	}
}

func (s *ProviderSetupScreen) valueFor(step SetupStep) string {
	switch step {
	case StepBaseURL:
		return s.baseURL
	case StepAPIKey:
		return s.apiKey
	case StepModel:
		return s.model
	}
	return ""
}

func (s *ProviderSetupScreen) setValueFor(step SetupStep, value string) {
	switch step {
	case StepBaseURL:
		s.baseURL = value
	case StepAPIKey:
		s.apiKey = value
	case StepModel:
		s.model = value
	}
	s.errorMsg = ""
}

func (s *ProviderSetupScreen) chooseProtocol(index int) {
	idx := index
	s.protocolIndex = &idx
	s.errorMsg = ""
}

func (s *ProviderSetupScreen) chooseWireProtocol(index int) {
	idx := index
	s.wireIndex = &idx
	s.errorMsg = ""
}

// matchModels 返回已抓取模型列表里包含输入查询的子集；输入即搜索。
func (s *ProviderSetupScreen) matchModels(query string) []string {
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		return s.availableModels
	}
	matches := make([]string, 0, len(s.availableModels))
	for _, id := range s.availableModels {
		if strings.Contains(strings.ToLower(id), needle) {
			matches = append(matches, id)
		}
	}
	return matches
}

// modelFetchCmd 在进入模型步骤且凭据/URL 可用时发起模型列表请求；
// 同一组参数只请求一次，参数变化会取消上一次请求。
func (s *ProviderSetupScreen) modelFetchCmd() tea.Cmd {
	if s.step != StepModel || s.baseURL == "" {
		return nil
	}
	if s.apiKey == "" && !s.protocol.FreeTier {
		return nil
	}
	if s.protocol.ModelsPath == "" {
		return nil
	}
	key := s.protocol.ID + "\x00" + s.baseURL + "\x00" + s.apiKey
	if key == s.lastFetchKey {
		return nil
	}
	s.lastFetchKey = key
	if s.modelsCancel != nil {
		s.modelsCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.modelsCancel = cancel
	s.loadingModels = true
	apiBase, apiKey, modelsPath := s.baseURL, s.apiKey, s.protocol.ModelsPath
	fetch := providerFetchModelIDs
	return func() tea.Msg {
		ids, err := fetch(ctx, apiBase, apiKey, modelsPath)
		if err != nil || len(ids) == 0 {
			return modelsLoadedMsg{}
		}
		return modelsLoadedMsg{ids: ids}
	}
}

func (s *ProviderSetupScreen) finish(setup cliconfig.ProviderSetup) tea.Cmd {
	s.saving = true
	s.errorMsg = ""
	if s.opts.OnComplete != nil {
		if err := s.opts.OnComplete(setup); err != nil {
			s.errorMsg = i18n.T("setup.saveFailed", map[string]any{"reason": err.Error()})
			s.saving = false
			return nil
		}
	}
	s.saving = false
	copied := setup
	s.result = &copied
	s.done = true
	if !s.opts.Embedded {
		return tea.Quit
	}
	return nil
}

func (s *ProviderSetupScreen) cancel() tea.Cmd {
	if s.deviceCancel != nil {
		s.deviceCancel()
		s.deviceCancel = nil
	}
	if s.modelsCancel != nil {
		s.modelsCancel()
		s.modelsCancel = nil
	}
	s.cancelled = true
	s.done = true
	if s.opts.OnCancel != nil {
		s.opts.OnCancel()
	}
	if !s.opts.Embedded {
		return tea.Quit
	}
	return nil
}

func (s *ProviderSetupScreen) beginBrowserLogin() tea.Cmd {
	if s.browserLoginPending {
		return nil
	}
	s.browserLoginPending = true
	s.browserLogin = loginState{Pending: true}
	start := providerStartBrowserLogin
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		result, err := start(ctx)
		return browserLoginDoneMsg{result: result, err: err}
	}
}

func (s *ProviderSetupScreen) beginOpenCodeLogin() tea.Cmd {
	if s.deviceLogin.Pending {
		return nil
	}
	if s.deviceCancel != nil {
		s.deviceCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.deviceCancel = cancel
	s.deviceLogin = deviceLoginState{Pending: true}
	send := s.send
	login := providerLoginOpenCode
	return func() tea.Msg {
		session, err := login(ctx, auth.LoginOptions{
			OnDeviceCode: func(info auth.DeviceCodeInfo) {
				if send != nil {
					send(deviceCodeMsg{info: info})
				}
			},
		})
		return deviceLoginDoneMsg{session: session, err: err}
	}
}

func (s *ProviderSetupScreen) submit(current SetupStep, value string) tea.Cmd {
	if current == StepBaseURL {
		raw := strings.TrimSpace(value)
		if raw == "" {
			raw = s.protocol.DefaultAPIBase
		}
		// 网关常被写成不带 scheme 的主机名，URL 解析器会把它当路径。
		lower := strings.ToLower(raw)
		withScheme := raw
		if raw != "" && !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
			withScheme = "https://" + raw
		}
		normalized := cliconfig.NormalizeAPIBase(s.protocol.ID, withScheme)
		if !isHTTPURL(normalized) {
			s.errorMsg = i18n.T("setup.invalidBaseUrl", nil)
			return nil
		}
		s.setValueFor(StepBaseURL, normalized)
		s.setValueFor(StepModel, "")
		s.errorMsg = ""
		if cliconfig.HasAPIPath(normalized) {
			if s.protocol.FreeTier {
				s.step = StepModel
			} else {
				s.step = StepAPIKey
			}
			return s.modelFetchCmd()
		}
		// 裸主机：先探测 /v1 还是根路径，再决定是否要求 API Key。
		s.probing = true
		probeBase := normalized
		modelsPath := s.protocol.ModelsPath
		if modelsPath == "" {
			modelsPath = "/models"
		}
		probe := providerProbeAPIBase
		return func() tea.Msg {
			return probeDoneMsg{resolved: probe(context.Background(), probeBase, modelsPath)}
		}
	}

	if current == StepAPIKey {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			if s.protocol.Login == "openrouter" {
				return s.beginBrowserLogin()
			}
			if s.protocol.Login == "opencode" {
				return s.beginOpenCodeLogin()
			}
			s.errorMsg = i18n.T("setup.apiKeyRequired", nil)
			return nil
		}
		s.setValueFor(StepAPIKey, trimmed)
		s.errorMsg = ""
		s.step = StepModel
		return s.modelFetchCmd()
	}

	if current == StepModel {
		typed := strings.TrimSpace(value)
		matches := s.matchModels(typed)
		highlighted := typed
		if typed != "" && !containsString(s.availableModels, typed) && len(matches) > 0 {
			highlighted = matches[min(s.modelIndex, len(matches)-1)]
		}
		selected := highlighted
		if selected == "" {
			selected = typed
		}
		if selected == "" {
			selected = cliconfig.GetDefaultModel(s.protocol.ID, s.valueFor(StepBaseURL))
		}
		if selected == "" {
			s.errorMsg = i18n.T("setup.modelRequired", nil)
			return nil
		}
		return s.finish(cliconfig.ProviderSetup{
			Protocol: s.protocol.ID,
			APIBase:  s.valueFor(StepBaseURL),
			APIKey:   s.valueFor(StepAPIKey),
			Model:    selected,
		})
	}
	return nil
}

func containsString(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func isDigit1To9(key wizardKey) (int, bool) {
	if !key.insertable || len(key.sequence) != 1 {
		return 0, false
	}
	ch := key.sequence[0]
	if ch < '1' || ch > '9' {
		return 0, false
	}
	return int(ch - '1'), true
}

func (s *ProviderSetupScreen) handleProtocolKey(key wizardKey) tea.Cmd {
	if index, ok := isDigit1To9(key); ok {
		if index < len(cliconfig.SETUP_PROTOCOL_CHOICES) {
			s.chooseProtocol(index)
		}
		return nil
	}
	if key.name == "up" {
		if s.protocolIndex == nil {
			s.chooseProtocol(len(cliconfig.SETUP_PROTOCOL_CHOICES) - 1)
		} else {
			s.chooseProtocol(max(0, *s.protocolIndex-1))
		}
		return nil
	}
	if key.name == "down" {
		if s.protocolIndex == nil {
			s.chooseProtocol(0)
		} else {
			s.chooseProtocol(min(len(cliconfig.SETUP_PROTOCOL_CHOICES)-1, *s.protocolIndex+1))
		}
		return nil
	}
	if isEnterKey(key) {
		if s.protocolIndex == nil {
			s.errorMsg = i18n.T("setup.protocolRequired", nil)
			return nil
		}
		selected := cliconfig.SETUP_PROTOCOL_CHOICES[*s.protocolIndex]
		if selected.ID == cliconfig.CUSTOM_PROTOCOL_ID {
			// 自定义网关还什么都不知道：先问线协议，URL 从空开始。
			s.customEndpoint = true
			s.errorMsg = ""
			s.step = StepWireProtocol
			return nil
		}
		s.customEndpoint = false
		s.protocol = selected
		// 厂商预设的 URL 是固定值，直接预填而不是灰色提示。
		s.setValueFor(StepBaseURL, selected.DefaultAPIBase)
		s.setValueFor(StepModel, "")
		s.errorMsg = ""
		s.step = StepBaseURL
	}
	return nil
}

func (s *ProviderSetupScreen) handleWireProtocolKey(key wizardKey) tea.Cmd {
	if index, ok := isDigit1To9(key); ok {
		if index < len(cliconfig.CUSTOM_WIRE_PROTOCOLS) {
			s.chooseWireProtocol(index)
		}
		return nil
	}
	if key.name == "up" {
		if s.wireIndex == nil {
			s.chooseWireProtocol(len(cliconfig.CUSTOM_WIRE_PROTOCOLS) - 1)
		} else {
			s.chooseWireProtocol(max(0, *s.wireIndex-1))
		}
		return nil
	}
	if key.name == "down" {
		if s.wireIndex == nil {
			s.chooseWireProtocol(0)
		} else {
			s.chooseWireProtocol(min(len(cliconfig.CUSTOM_WIRE_PROTOCOLS)-1, *s.wireIndex+1))
		}
		return nil
	}
	if isEnterKey(key) {
		if s.wireIndex == nil {
			s.errorMsg = i18n.T("setup.protocolRequired", nil)
			return nil
		}
		selected := cliconfig.CUSTOM_WIRE_PROTOCOLS[*s.wireIndex]
		s.protocol = selected
		s.setValueFor(StepBaseURL, "")
		s.setValueFor(StepModel, "")
		s.errorMsg = ""
		s.step = StepBaseURL
	}
	return nil
}

func (s *ProviderSetupScreen) handleKey(key wizardKey) tea.Cmd {
	// 保存已经发起时配置已确定，后续按键不能再改动向导。
	if s.saving {
		return nil
	}
	// Esc 在任何步骤都取消，且永远不会被当作输入文本。
	if key.name == "escape" {
		return s.cancel()
	}
	if s.step == StepProtocol {
		return s.handleProtocolKey(key)
	}
	// 探测裸主机需要一点时间，期间的按键属于下一步，不能落进 URL 字段。
	if s.probing {
		return nil
	}
	if s.step == StepWireProtocol {
		return s.handleWireProtocolKey(key)
	}

	var matches []string
	if s.step == StepModel {
		matches = s.matchModels(s.valueFor(StepModel))
		if len(matches) > 0 {
			if key.name == "up" {
				if s.modelIndex <= 0 {
					s.modelIndex = len(matches) - 1
				} else {
					s.modelIndex--
				}
				return nil
			}
			if key.name == "down" {
				s.modelIndex = (s.modelIndex + 1) % len(matches)
				return nil
			}
			if isEnterKey(key) && strings.TrimSpace(s.valueFor(StepModel)) == "" && len(s.availableModels) > 0 {
				return s.submit(StepModel, matches[s.modelIndex%len(matches)])
			}
		}
	}

	if key.ctrl && key.name == "v" {
		if text, ok := providerReadClipboardText(); ok && text != "" {
			s.insertText(text)
		}
		return nil
	}

	if key.ctrl && key.name == "u" {
		s.setValueFor(s.step, "")
		if s.step == StepModel {
			s.modelIndex = 0
		}
		return nil
	}

	if key.name == "backspace" || key.name == "delete" {
		value := s.valueFor(s.step)
		if value != "" {
			_, size := utf8.DecodeLastRuneInString(value)
			s.setValueFor(s.step, value[:len(value)-size])
		} else {
			s.setValueFor(s.step, "")
		}
		if s.step == StepModel {
			s.modelIndex = 0
		}
		return nil
	}

	if isEnterKey(key) {
		return s.submit(s.step, s.valueFor(s.step))
	}

	// 可插入的按键（单个字符或整段粘贴）追加到字段；控制键与 alt 永不写入。
	if key.insertable && key.sequence != "" && !key.ctrl && !key.alt {
		s.insertText(key.sequence)
	}
	return nil
}

func isHTTPURL(value string) bool {
	parsed, err := url.Parse(value)
	if err != nil {
		return false
	}
	return parsed.Scheme == "http" || parsed.Scheme == "https"
}

func (s *ProviderSetupScreen) description() string {
	switch s.step {
	case StepWireProtocol:
		return i18n.T("setup.wireProtocolPrompt", nil)
	case StepBaseURL:
		return i18n.T("setup.baseUrlPrompt", nil)
	case StepAPIKey:
		if s.protocol.Login == "opencode" {
			return i18n.T("setup.opencodeApiKeyPrompt", nil)
		}
		return i18n.T("setup.apiKeyPrompt", nil)
	case StepModel:
		return i18n.T("setup.modelPrompt", nil)
	default:
		return i18n.T("setup.selectProtocol", nil)
	}
}

func (s *ProviderSetupScreen) fieldLabel() string {
	switch s.step {
	case StepWireProtocol, StepProtocol:
		return i18n.T("setup.protocol", nil)
	case StepBaseURL:
		return i18n.T("setup.baseUrl", nil)
	case StepAPIKey:
		return i18n.T("setup.apiKey", nil)
	case StepModel:
		return i18n.T("setup.model", nil)
	}
	return i18n.T("setup.protocol", nil)
}

func (s *ProviderSetupScreen) placeholder() string {
	switch s.step {
	case StepBaseURL:
		if s.customEndpoint {
			return setupCustomEndpointPlaceholder
		}
		if s.protocol.DefaultAPIBase != "" {
			return s.protocol.DefaultAPIBase
		}
		return s.protocol.ExampleAPIBase
	case StepModel:
		if def := cliconfig.GetDefaultModel(s.protocol.ID, s.baseURL); def != "" {
			return def
		}
		if s.protocol.DefaultModel != "" {
			return s.protocol.DefaultModel
		}
		return s.protocol.ExampleModel
	}
	return ""
}

// View 渲染向导界面，使用圆角边框与强调色对齐 TS 的 Ink 版式。
func (s *ProviderSetupScreen) View() tea.View {
	accent := lipgloss.NewStyle().Foreground(lipgloss.Color(setupAccent))
	grayText := lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	formatLine := -1
	lines := []string{
		lipgloss.NewStyle().Bold(true).Render(i18n.T("setup.title", nil)),
		"",
		s.description(),
		"",
	}

	switch s.step {
	case StepProtocol:
		for index, option := range cliconfig.SETUP_PROTOCOL_CHOICES {
			selected := s.protocolIndex != nil && index == *s.protocolIndex
			prefix := "  "
			if selected {
				prefix = "❯ "
			}
			label := option.Label
			if option.ID == cliconfig.CUSTOM_PROTOCOL_ID {
				label = i18n.T("setup.customProvider", nil)
			}
			hint := ""
			if option.ID == cliconfig.CUSTOM_PROTOCOL_ID {
				hint = "  " + i18n.T("setup.customProviderHint", nil)
			} else if option.DefaultAPIBase != "" {
				hint = "  " + option.DefaultAPIBase
			} else if option.ExampleAPIBase != "" {
				hint = "  e.g. " + option.ExampleAPIBase
			}
			row := fmt.Sprintf("%s%d) %s%s", prefix, index+1, label, hint)
			if selected {
				row = accent.Render(row)
			}
			lines = append(lines, row)
		}
	case StepWireProtocol:
		for index, option := range cliconfig.CUSTOM_WIRE_PROTOCOLS {
			selected := s.wireIndex != nil && index == *s.wireIndex
			prefix := "  "
			if selected {
				prefix = "❯ "
			}
			row := fmt.Sprintf("%s%d) %s", prefix, index+1, option.Label)
			if selected {
				row = accent.Render(row)
			}
			lines = append(lines, row)
		}
	default:
		currentValue := s.valueFor(s.step)
		shown := currentValue
		if s.step == StepAPIKey {
			shown = strings.Repeat("*", utf8.RuneCountInString(currentValue))
		}
		lines = append(lines, grayText.Render(s.fieldLabel()))
		field := ""
		if currentValue != "" {
			field = shown + accent.Render("▋")
		} else {
			field = grayText.Render(s.placeholder()) + accent.Render("▋")
		}
		// 输入框固定铺满外框内宽：内容再短也保持同一宽度，便于看清与选中复制。
		fieldWidth := 60
		if s.width > 0 {
			if s.opts.Embedded {
				fieldWidth = max(20, s.width)
			} else {
				fieldWidth = max(20, s.width-6)
			}
		}
		lines = append(lines, lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color(setupAccent)).
			Padding(0, 1).
			Width(fieldWidth).
			Render(field))
	}

	if s.step == StepModel && (s.loadingModels || len(s.availableModels) > 0) {
		matches := s.matchModels(s.valueFor(StepModel))
		lines = append(lines, "")
		header := ""
		if s.loadingModels {
			header = i18n.T("setup.loadingModels", nil)
		} else if len(matches) == len(s.availableModels) {
			header = i18n.T("setup.modelsFound", map[string]any{"count": len(s.availableModels)})
		} else {
			header = i18n.T("setup.modelsMatched", map[string]any{
				"count": len(matches),
				"total": len(s.availableModels),
			})
		}
		lines = append(lines, grayText.Render(header))
		visible := min(8, len(matches))
		first := s.modelIndex - visible + 1
		if first > len(matches)-visible {
			first = len(matches) - visible
		}
		if first < 0 {
			first = 0
		}
		for index := first; index < first+visible; index++ {
			prefix := "  "
			if index == s.modelIndex {
				prefix = "❯ "
			}
			line := prefix + matches[index]
			if index == s.modelIndex {
				line = accent.Render(line)
				formatLine = len(lines)
			} else {
				line = grayText.Render(line)
			}
			lines = append(lines, line)
		}
		if len(s.availableModels) > 0 && len(matches) == 0 {
			lines = append(lines, accent.Render(i18n.T("setup.noMatchingModels", nil)))
		}
		if len(matches) > 8 {
			lines = append(lines, grayText.Render(i18n.T("setup.modelsMore", nil)))
		}
	}

	if s.saving {
		lines = append(lines, "", grayText.Render(i18n.T("setup.saving", nil)))
	}

	if s.browserLogin.Pending {
		lines = append(lines, "", grayText.Render(i18n.T("setup.browserLoginWaiting", nil)))
	} else if s.browserLogin.URL != "" {
		lines = append(lines, "", grayText.Render(i18n.T("setup.browserLoginUrl", nil)), s.browserLogin.URL)
	}
	if s.browserLogin.Error != "" {
		lines = append(lines, "", lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Render(s.browserLogin.Error))
	}

	if s.deviceLogin.Pending || s.deviceLogin.UserCode != "" {
		lines = append(lines, "")
		if s.deviceLogin.UserCode != "" {
			lines = append(lines,
				grayText.Render(i18n.T("setup.deviceLoginCode", nil)),
				lipgloss.NewStyle().Bold(true).Render(s.deviceLogin.UserCode),
				grayText.Render(i18n.T("setup.deviceLoginUrl", nil)),
				s.deviceLogin.URL,
			)
		} else {
			lines = append(lines, grayText.Render(i18n.T("setup.deviceLoginWaiting", nil)))
		}
	}
	if s.deviceLogin.Error != "" {
		lines = append(lines, "", lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Render(s.deviceLogin.Error))
	}

	if s.errorMsg != "" {
		lines = append(lines, "", lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Render(s.errorMsg))
	}

	footer := i18n.T("setup.confirm", nil)
	if s.saving {
		footer = i18n.T("setup.saving", nil)
	} else if s.step == StepProtocol {
		footer = i18n.T("setup.protocolInstructions", nil)
	} else if s.step == StepModel {
		footer = i18n.T("setup.modelInstructions", nil)
	}
	footerLine := len(lines) + 1
	lines = append(lines, "", grayText.Render(footer))

	// 终端高度不足时只显示能放下的内容（按换行后的行数计），并保证当前选中的模型行可见。
	if s.height > 0 && s.width > 0 {
		innerHeight := max(1, s.height-4)
		textWidth := max(1, s.width-4)
		lineHeight := func(line string) int {
			width := lipgloss.Width(line)
			if width <= textWidth {
				return 1
			}
			return (width + textWidth - 1) / textWidth
		}
		totalHeight := 0
		for _, line := range lines {
			totalHeight += lineHeight(line)
		}
		if totalHeight > innerHeight {
			footerWeight := lineHeight(lines[footerLine])
			headEnd := 0
			headWeight := 0
			for headEnd < 4 && headEnd < footerLine {
				weight := lineHeight(lines[headEnd])
				if headWeight+weight+footerWeight+1 > innerHeight {
					break
				}
				headWeight += weight
				headEnd++
			}
			bodyEnd := min(len(lines)-1, footerLine)
			body := lines[headEnd:bodyEnd]
			avail := innerHeight - headWeight - footerWeight
			var visibleBody []string
			if avail > 0 && len(body) > 0 {
				selectedRel := -1
				if formatLine >= 0 && formatLine >= headEnd && formatLine < bodyEnd {
					selectedRel = formatLine - headEnd
				}
				if selectedRel >= 0 {
					start := selectedRel
					weight := lineHeight(body[start])
					for start > 0 && weight+lineHeight(body[start-1]) <= avail {
						start--
						weight += lineHeight(body[start])
					}
					end := start
					weight = 0
					for end < len(body) && weight+lineHeight(body[end]) <= avail {
						weight += lineHeight(body[end])
						end++
					}
					if end <= selectedRel {
						end = min(len(body), selectedRel+1)
						start = max(0, end-1)
					}
					visibleBody = body[start:end]
				} else {
					weight := 0
					end := 0
					for end < len(body) && weight+lineHeight(body[end]) <= avail {
						weight += lineHeight(body[end])
						end++
					}
					visibleBody = body[:end]
				}
			}
			clipped := append([]string{}, lines[:headEnd]...)
			clipped = append(clipped, visibleBody...)
			clipped = append(clipped, lines[bodyEnd:]...)
			lines = clipped
		}
	}

	// 嵌入 TUI 时由共享屏幕外壳负责圆角框/标题/底部提示，这里只回传正文。
	if s.opts.Embedded {
		body := lines
		if len(body) > 0 {
			body = body[1:]
		}
		if len(body) > 0 && strings.Contains(body[len(body)-1], footer) {
			body = body[:len(body)-1]
		}
		return tea.NewView(strings.Join(body, "\n"))
	}

	content := strings.Join(lines, "\n")
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("8")).
		Padding(1)
	// 外框撑满终端，内容顶对齐，其余行留空（以后加更多厂商有地方放）；边框占 2 行 2 列，内边距在 Width/Height 之内。
	if s.width > 0 && s.height > 0 {
		box = box.Width(max(0, s.width)).Height(max(0, s.height))
	}
	return tea.NewView(box.Render(content))
}

// RunProviderSetupScreen 启动独立 Bubble Tea 程序运行向导，返回用户确认的配置或 nil（取消/失败）。
func RunProviderSetupScreen(opts ProviderSetupScreenOptions) *cliconfig.ProviderSetup {
	screen := NewProviderSetupScreen(opts)
	program := tea.NewProgram(screen)
	screen.send = func(msg tea.Msg) { program.Send(msg) }
	result, err := program.Run()
	if err != nil {
		return nil
	}
	final, ok := result.(*ProviderSetupScreen)
	if !ok {
		return nil
	}
	return final.Result()
}
