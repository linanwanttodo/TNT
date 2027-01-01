// 终端 UI 的语义颜色令牌与主题解析，内置六套调色板。
//
// 来源：extensions/cli/src/ui/theme/tokens.ts
package theme

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/cli/ui/selection"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// SyntaxTheme 是代码高亮各 token 的颜色（对应 TS 的 SyntaxHighlighterTheme）。
// 独立声明以免 theme 子包反向依赖 ui 包（ui 会引用主题）。
type SyntaxTheme struct {
	Keyword     string `json:"keyword"`
	String      string `json:"string"`
	Comment     string `json:"comment"`
	Number      string `json:"number"`
	Operator    string `json:"operator"`
	Punctuation string `json:"punctuation"`
	Function    string `json:"function"`
	Variable    string `json:"variable"`
	Property    string `json:"property"`
	Class       string `json:"class"`
	Constant    string `json:"constant"`
	Regex       string `json:"regex"`
	Default     string `json:"default"`
}

// ThemeText 是正文文本色。
type ThemeText struct {
	Primary   string `json:"primary"`
	Secondary string `json:"secondary"`
	Subtle    string `json:"subtle"`
	Inverse   string `json:"inverse,omitempty"`
}

// ThemeStatus 是状态色。
type ThemeStatus struct {
	Success string `json:"success"`
	Error   string `json:"error"`
	Warning string `json:"warning"`
	Running string `json:"running"`
	Idle    string `json:"idle"`
}

// ThemeBorder 是边框色。
type ThemeBorder struct {
	Default string `json:"default"`
	Focus   string `json:"focus"`
}

// ThemeBackground 是输入框底色。
type ThemeBackground struct {
	Composer string `json:"composer"`
}

// ThemeTool 是工具调用行的配色。
type ThemeTool struct {
	PendingBackground  string `json:"pendingBackground"`
	SuccessBackground  string `json:"successBackground"`
	ErrorBackground    string `json:"errorBackground"`
	CanceledBackground string `json:"canceledBackground"`
	Output             string `json:"output"`
	Hint               string `json:"hint"`
}

// ThemeDiff 是 diff 视图配色。
type ThemeDiff struct {
	AddBackground  string `json:"addBackground"`
	AddText        string `json:"addText"`
	DelBackground  string `json:"delBackground"`
	DelText        string `json:"delText"`
	ContextText    string `json:"contextText"`
	GutterText     string `json:"gutterText"`
	HunkBackground string `json:"hunkBackground"`
	HunkText       string `json:"hunkText"`
}

// Theme 是终端 UI 的语义颜色令牌。
type Theme struct {
	Text   ThemeText   `json:"text"`
	Status ThemeStatus `json:"status"`
	Border ThemeBorder `json:"border"`
	// Background 是 composer 输入框的表面。
	Background ThemeBackground `json:"background"`
	Accent     string          `json:"accent"`
	User       string          `json:"user"`
	// Claude 是 assistant 身份色，例如工具调用的圆点。
	Claude string `json:"claude"`
	// ClaudeShimmer 是工作中指示器交替到的浅色调。
	ClaudeShimmer string `json:"claudeShimmer"`
	// Permission 是权限确认与问答导航。
	Permission string `json:"permission"`
	// Suggestion 是 composer 里的内联建议。
	Suggestion string `json:"suggestion"`
	// Syntax 是代码块与 diff 上下文行的配色。
	Syntax SyntaxTheme `json:"syntax"`
	// SyntaxName 是语法配色名，显示在主题选择器页脚。
	SyntaxName string    `json:"syntaxName"`
	Tool       ThemeTool `json:"tool"`
	Diff       ThemeDiff `json:"diff"`
}

// BuiltInThemeName 是内置主题名。
type BuiltInThemeName string

// ThemeNames 是六个内置主题名（与 TS 的 ThemeSelector 选项一致）。
var ThemeNames = []string{
	"dark", "light", "dark-colorblind", "light-colorblind", "dark-ansi", "light-ansi",
}

// Themes 把内置主题名映射到配色（对应 getTheme）。
var Themes = map[string]Theme{
	"dark":             DarkTheme,
	"light":            LightTheme,
	"dark-colorblind":  DarkColorblindTheme,
	"light-colorblind": LightColorblindTheme,
	"dark-ansi":        DarkAnsiTheme,
	"light-ansi":       LightAnsiTheme,
}

// themeAliases 把旧 TNT 主题名映射到六套内置主题之一。
var themeAliases = map[string]string{
	"light-daltonized": "light-colorblind",
	"dark-daltonized":  "dark-colorblind",
	"colorblind":       "dark-colorblind",
	"tencent-light":    "light",
	"tencent-dark":     "dark",
	"claude":           "dark",
}

// CanonicalThemeName 把旧别名规范化为六套内置名字；其他名字原样返回（小写去空格）。
func CanonicalThemeName(name string) string {
	normalized := strings.ToLower(strings.TrimSpace(name))
	if alias, ok := themeAliases[normalized]; ok {
		return alias
	}
	return normalized
}

// DefaultTheme 是向后兼容的默认主题引用（对应 TS 导出的 `theme` const）。
var DefaultTheme = DarkTheme

// ThemeFileFor 返回某个主题名对应的用户主题文件路径。
func ThemeFileFor(name string) string {
	return filepath.Join(util.GlobalDir(""), "themes", name+".json")
}

// 主题文件按修改时间缓存：每次渲染都会解析配色，而主题文件很小，重读不是特性。
type cachedTheme struct {
	at    int64
	theme Theme
}

var (
	fileThemesMu sync.Mutex
	fileThemes   = map[string]cachedTheme{}
)

// GetTheme 返回与名字匹配的主题；未知或未指定时回退到 DarkTheme。
func GetTheme(name string) Theme {
	if name == "" {
		return DarkTheme
	}
	lowered := strings.ToLower(strings.TrimSpace(name))
	switch lowered {
	case "tencent-dark":
		return TencentDarkTheme
	case "tencent-light":
		return TencentLightTheme
	case "claude":
		return ClaudeTheme
	}
	normalized := CanonicalThemeName(lowered)
	if t, ok := Themes[normalized]; ok {
		return t
	}
	if fromFile, ok := externalTheme(normalized); ok {
		return fromFile
	}
	if resolved := ResolveThemeName(normalized); resolved != normalized {
		if t, ok := Themes[resolved]; ok {
			return t
		}
	}
	return DarkTheme
}

func externalTheme(name string) (Theme, bool) {
	file := ThemeFileFor(name)
	info, err := os.Stat(file)
	if err != nil {
		return Theme{}, false
	}
	modified := info.ModTime().UnixNano()

	fileThemesMu.Lock()
	cached, ok := fileThemes[file]
	fileThemesMu.Unlock()
	if ok && cached.at == modified {
		return cached.theme, true
	}

	overrides, rejected, problem := readThemeFile(file)
	if problem != "" || overrides == nil {
		if problem != "" {
			util.GetLogger().Debug("Theme " + name + ": " + problem)
		}
		return Theme{}, false
	}
	if len(rejected) > 0 {
		// 显式列出：主题文件里拼错的颜色静默不生效正是这种文件的失败模式。
		util.GetLogger().Debug("Theme " + name + ": ignoring " + strings.Join(rejected, ", "))
	}
	merged := mergeTheme(DarkTheme, overrides)
	fileThemesMu.Lock()
	fileThemes[file] = cachedTheme{at: modified, theme: merged}
	fileThemesMu.Unlock()
	return merged, true
}

// ---- 主题文件读取与合并 ----
//
// 18.5 的 external_theme.go 尚未落盘（并行子批次）；这里先保留 1:1 的本地实现。
// shortcut: 与 external_theme.go 的 readThemeFile/mergeTheme 重复，18.5 落盘后改为复用。

var themeGroups = map[string]bool{
	"text": true, "status": true, "border": true, "syntax": true, "tool": true, "diff": true,
}

// 顶层值为单个颜色的令牌（TS 的 SCALAR_TOKENS）。
var themeScalarTokens = map[string]bool{
	"accent": true, "user": true, "claude": true, "claudeShimmer": true, "permission": true, "suggestion": true,
}

func isJSONRecord(value any) (map[string]any, bool) {
	record, ok := value.(map[string]any)
	if !ok || record == nil {
		return nil, false
	}
	return record, true
}

// readThemeOverrides 校验并产出覆盖项；与 TS 同一次遍历既校验也产出。
func readThemeOverrides(value any) (map[string]any, []string) {
	rejected := []string{}
	overrides := map[string]any{}
	record, ok := isJSONRecord(value)
	if !ok {
		return overrides, []string{"(root)"}
	}
	for key, entry := range record {
		if themeGroups[key] {
			groupRecord, ok := isJSONRecord(entry)
			if !ok {
				rejected = append(rejected, key)
				continue
			}
			group := map[string]any{}
			for token, colour := range groupRecord {
				if text, ok := colour.(string); ok && strings.TrimSpace(text) != "" {
					group[token] = text
				} else {
					rejected = append(rejected, key+"."+token)
				}
			}
			if len(group) > 0 {
				overrides[key] = group
			}
			continue
		}
		if themeScalarTokens[key] {
			if text, ok := entry.(string); ok {
				overrides[key] = text
				continue
			}
		}
		rejected = append(rejected, key)
	}
	return overrides, rejected
}

// mergeTheme 把可接受的覆盖项深合并到基础配色上。
func mergeTheme(base Theme, overrides map[string]any) Theme {
	merged := base
	baseValue := reflect.ValueOf(&merged).Elem()
	baseType := baseValue.Type()
	for key, entry := range overrides {
		fieldIndex, ok := findThemeField(baseType, key)
		if !ok {
			continue
		}
		target := baseValue.Field(fieldIndex)
		if text, ok := entry.(string); ok {
			if target.Kind() == reflect.String {
				target.SetString(text)
			}
			continue
		}
		group, ok := entry.(map[string]any)
		if !ok || target.Kind() != reflect.Struct {
			continue
		}
		groupType := target.Type()
		for token, colour := range group {
			text, ok := colour.(string)
			if !ok {
				continue
			}
			subIndex, ok := findThemeField(groupType, token)
			if ok && target.Field(subIndex).Kind() == reflect.String {
				target.Field(subIndex).SetString(text)
			}
		}
	}
	return merged
}

func findThemeField(t reflect.Type, jsonName string) (int, bool) {
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		tag := strings.Split(field.Tag.Get("json"), ",")[0]
		if tag == jsonName {
			return i, true
		}
	}
	return -1, false
}

// readThemeFile 读一个主题文件；不是 JSON 时报告而不是抛出。
func readThemeFile(file string) (overrides map[string]any, rejected []string, problem string) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, []string{}, "no theme file at " + file
	}
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, []string{}, file + " is not JSON: " + err.Error()
	}
	overrides, rejected = readThemeOverrides(parsed)
	return overrides, rejected, ""
}

// ---- 主题提供者（对应 TS 的 ThemeProvider / useTheme） ----

// ThemeProvider 持有一个解析后的主题并在切换时通知订阅者；
// 与 TS 的 ThemeProvider 一样，解析主题后把选区色板交给 selection。
type ThemeProvider struct {
	mu        sync.RWMutex
	theme     Theme
	listeners []func()
}

// NewThemeProvider 按主题名创建提供者（空名使用 DarkTheme），并应用选区色板。
func NewThemeProvider(name string) *ThemeProvider {
	p := &ThemeProvider{theme: DarkTheme}
	if name != "" {
		p.theme = GetTheme(name)
	}
	p.applyPalette(p.theme)
	return p
}

// Current 返回当前主题（对应 useTheme）。
func (p *ThemeProvider) Current() Theme {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.theme
}

// SetTheme 替换当前主题、同步选区色板并通知订阅者。
func (p *ThemeProvider) SetTheme(t Theme) {
	p.mu.Lock()
	p.theme = t
	listeners := append([]func(){}, p.listeners...)
	p.mu.Unlock()
	p.applyPalette(t)
	for _, listener := range listeners {
		listener()
	}
}

func (p *ThemeProvider) applyPalette(t Theme) {
	selection.SetSelectionPalette(selection.PaletteFromTheme(t))
}

// Subscribe 订阅主题切换，返回取消订阅函数。
func (p *ThemeProvider) Subscribe(listener func()) func() {
	p.mu.Lock()
	id := len(p.listeners)
	p.listeners = append(p.listeners, listener)
	p.mu.Unlock()
	return func() {
		p.mu.Lock()
		if id < len(p.listeners) {
			p.listeners[id] = func() {}
		}
		p.mu.Unlock()
	}
}
