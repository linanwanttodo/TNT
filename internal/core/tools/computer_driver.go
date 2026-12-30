// 文件用途：桌面控制驱动：Linux X11/Wayland 用 xdotool/grim/import，macOS 用 cliclick
// 与 System Events；每个动作是一个二进制加参数列表，输入文本走 stdin 不走参数。
//
// 来源：core/tools/computerDriver.ts
package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// MouseButton 是鼠标按键。
type MouseButton string

const (
	MouseButtonLeft   MouseButton = "left"
	MouseButtonRight  MouseButton = "right"
	MouseButtonMiddle MouseButton = "middle"
)

// ScrollDirection 是滚轮方向。
type ScrollDirection string

const (
	ScrollDirectionUp    ScrollDirection = "up"
	ScrollDirectionDown  ScrollDirection = "down"
	ScrollDirectionLeft  ScrollDirection = "left"
	ScrollDirectionRight ScrollDirection = "right"
)

// CommandRunner 运行一个二进制并返回 stdout 字节。
type CommandRunner interface {
	Run(file string, args []string, input []byte) ([]byte, error)
}

// ExecRunner 是真实进程执行器。
type ExecRunner struct{}

// Run 执行二进制并返回 stdout；失败时把 stderr（或错误消息）放进 TntError。
func (ExecRunner) Run(file string, args []string, input []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, file, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if input != nil {
		cmd.Stdin = bytes.NewReader(input)
	}
	err := cmd.Run()
	if err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = err.Error()
		}
		return nil, util.NewTntError(util.TntErrorReasonUnspecified, fmt.Sprintf("%s failed: %s", filepath.Base(file), detail))
	}
	return stdout.Bytes(), nil
}

// CommandExists 判断命令是否在 PATH 中（Windows 按 PATHEXT 展开）。
func CommandExists(command string, env map[string]string) bool {
	pathValue := env["PATH"]
	delimiter := string(os.PathListSeparator)
	extensions := []string{""}
	if runtime.GOOS == "windows" {
		pathext := env["PATHEXT"]
		if pathext == "" {
			pathext = ".EXE;.CMD;.BAT"
		}
		extensions = strings.Split(pathext, ";")
	}
	if pathValue == "" {
		return false
	}
	for _, dir := range strings.Split(pathValue, delimiter) {
		if dir == "" {
			continue
		}
		for _, extension := range extensions {
			candidate := filepath.Join(dir, command+extension)
			if _, err := os.Stat(candidate); err == nil {
				return true
			}
		}
	}
	return false
}

var xdotoolButtons = map[MouseButton]string{
	MouseButtonLeft:   "1",
	MouseButtonRight:  "3",
	MouseButtonMiddle: "2",
}

var wheelButtons = map[ScrollDirection]string{
	ScrollDirectionUp:    "4",
	ScrollDirectionDown:  "5",
	ScrollDirectionLeft:  "6",
	ScrollDirectionRight: "7",
}

var keyModifiers = map[string]string{
	"ctrl":    "ctrl",
	"control": "ctrl",
	"alt":     "alt",
	"shift":   "shift",
	"super":   "super",
	"meta":    "meta",
	"cmd":     "cmd",
}

var namedKeys = map[string]struct{}{
	"return": {}, "enter": {}, "escape": {}, "esc": {}, "tab": {}, "space": {},
	"backspace": {}, "delete": {}, "insert": {}, "home": {}, "end": {},
	"page_up": {}, "page_down": {}, "pageup": {}, "pagedown": {},
	"up": {}, "down": {}, "left": {}, "right": {},
}

var (
	functionKeyPattern   = regexp.MustCompile(`^f([1-9]|1[0-9]|2[0-4])$`)
	singleKeyCharPattern = regexp.MustCompile(`^[a-z0-9]$`)
)

// ParseKeyCombo 拆分并校验按键组合，只允许按键与修饰键。
func ParseKeyCombo(raw string) ([]string, error) {
	tokens := make([]string, 0)
	for _, token := range strings.Split(raw, "+") {
		trimmed := strings.TrimSpace(token)
		if trimmed != "" {
			tokens = append(tokens, trimmed)
		}
	}
	if len(tokens) == 0 {
		return nil, util.NewTntError(util.TntErrorReasonUnspecified, "A keypress needs at least one key, for example ctrl+shift+t.")
	}
	result := make([]string, 0, len(tokens))
	for _, token := range tokens {
		lower := strings.ToLower(token)
		if modifier, ok := keyModifiers[lower]; ok {
			result = append(result, modifier)
			continue
		}
		if _, ok := namedKeys[lower]; ok {
			result = append(result, token)
			continue
		}
		if functionKeyPattern.MatchString(lower) {
			result = append(result, token)
			continue
		}
		if singleKeyCharPattern.MatchString(strings.ToLower(token)) {
			result = append(result, token)
			continue
		}
		return nil, util.NewTntError(util.TntErrorReasonUnspecified, fmt.Sprintf(`Unsupported key "%s". Use a letter, a digit, F1-F24 or a named key.`, token))
	}
	return result, nil
}

// Point 是屏幕坐标。
type Point struct {
	X int
	Y int
}

// ComputerBackend 是桌面控制后端。
type ComputerBackend interface {
	Platform() string
	Capture() ([]byte, error)
	Move(point Point) error
	Click(point Point, button MouseButton, count int) error
	Drag(from, to Point, button MouseButton) error
	Type(text string) error
	Key(combo string) error
	Scroll(direction ScrollDirection, amount int, at *Point) error
	CursorPosition() (Point, error)
}

type x11Backend struct {
	platform    string
	runner      CommandRunner
	captureWith string // "import" | "grim"
}

func (b *x11Backend) Platform() string { return b.platform }

func (b *x11Backend) Capture() ([]byte, error) {
	if b.captureWith == "grim" {
		return b.runner.Run("grim", []string{"-t", "png", "-"}, nil)
	}
	return b.runner.Run("import", []string{"-window", "root", "png:-"}, nil)
}

func (b *x11Backend) Move(point Point) error {
	_, err := b.runner.Run("xdotool", []string{"mousemove", "--sync", fmt.Sprintf("%d", point.X), fmt.Sprintf("%d", point.Y)}, nil)
	return err
}

func (b *x11Backend) Click(point Point, button MouseButton, count int) error {
	_, err := b.runner.Run("xdotool", []string{
		"mousemove", "--sync", fmt.Sprintf("%d", point.X), fmt.Sprintf("%d", point.Y),
		"click", "--repeat", fmt.Sprintf("%d", count), xdotoolButtons[button],
	}, nil)
	return err
}

func (b *x11Backend) Drag(from, to Point, button MouseButton) error {
	_, err := b.runner.Run("xdotool", []string{
		"mousemove", "--sync", fmt.Sprintf("%d", from.X), fmt.Sprintf("%d", from.Y),
		"mousedown", xdotoolButtons[button],
		"mousemove", "--sync", fmt.Sprintf("%d", to.X), fmt.Sprintf("%d", to.Y),
		"mouseup", xdotoolButtons[button],
	}, nil)
	return err
}

func (b *x11Backend) Type(text string) error {
	_, err := b.runner.Run("xdotool", []string{"type", "--clearmodifiers", "--file", "-"}, []byte(text))
	return err
}

func (b *x11Backend) Key(combo string) error {
	tokens, err := ParseKeyCombo(combo)
	if err != nil {
		return err
	}
	_, err = b.runner.Run("xdotool", []string{"key", "--clearmodifiers", strings.Join(tokens, "+")}, nil)
	return err
}

func (b *x11Backend) Scroll(direction ScrollDirection, amount int, at *Point) error {
	args := make([]string, 0, 8)
	if at != nil {
		args = append(args, "mousemove", "--sync", fmt.Sprintf("%d", at.X), fmt.Sprintf("%d", at.Y))
	}
	args = append(args, "click", "--repeat", fmt.Sprintf("%d", amount), wheelButtons[direction])
	_, err := b.runner.Run("xdotool", args, nil)
	return err
}

var (
	xdotoolXPattern = regexp.MustCompile(`(?m)^X=(-?\d+)$`)
	xdotoolYPattern = regexp.MustCompile(`(?m)^Y=(-?\d+)$`)
)

func (b *x11Backend) CursorPosition() (Point, error) {
	stdout, err := b.runner.Run("xdotool", []string{"getmouselocation", "--shell"}, nil)
	if err != nil {
		return Point{}, err
	}
	text := string(stdout)
	var x, y int
	xMatch := xdotoolXPattern.FindStringSubmatch(text)
	yMatch := xdotoolYPattern.FindStringSubmatch(text)
	xOK := xMatch != nil
	yOK := yMatch != nil
	if xOK {
		fmt.Sscanf(xMatch[1], "%d", &x)
	}
	if yOK {
		fmt.Sscanf(yMatch[1], "%d", &y)
	}
	if !xOK || !yOK {
		return Point{}, util.NewTntError(util.TntErrorReasonUnspecified, "Could not read the pointer position from xdotool.")
	}
	return Point{X: x, Y: y}, nil
}

type macBackend struct {
	runner CommandRunner
}

func (b *macBackend) Platform() string { return "darwin" }

func (b *macBackend) Capture() ([]byte, error) {
	file := filepath.Join(os.TempDir(), fmt.Sprintf("tnt-screen-%d.png", time.Now().UnixMilli()))
	defer os.Remove(file)
	if _, err := b.runner.Run("screencapture", []string{"-x", "-t", "png", file}, nil); err != nil {
		return nil, err
	}
	return os.ReadFile(file)
}

func (b *macBackend) Move(point Point) error {
	_, err := b.runner.Run("cliclick", []string{fmt.Sprintf("m:%d,%d", point.X, point.Y)}, nil)
	return err
}

func (b *macBackend) Click(point Point, button MouseButton, count int) error {
	if button != MouseButtonLeft {
		verb := "mc"
		if button == MouseButtonRight {
			verb = "rc"
		}
		args := make([]string, 0, count)
		for i := 0; i < count; i++ {
			args = append(args, fmt.Sprintf("%s:%d,%d", verb, point.X, point.Y))
		}
		_, err := b.runner.Run("cliclick", args, nil)
		return err
	}
	verb := "c"
	if count >= 3 {
		verb = "tc"
	} else if count == 2 {
		verb = "dc"
	}
	_, err := b.runner.Run("cliclick", []string{fmt.Sprintf("%s:%d,%d", verb, point.X, point.Y)}, nil)
	return err
}

func (b *macBackend) Drag(from, to Point, button MouseButton) error {
	if button != MouseButtonLeft {
		return util.NewTntError(util.TntErrorReasonUnspecified, "macOS dragging supports the left button only.")
	}
	_, err := b.runner.Run("cliclick", []string{
		fmt.Sprintf("dd:%d,%d", from.X, from.Y),
		fmt.Sprintf("dm:%d,%d", to.X, to.Y),
		fmt.Sprintf("du:%d,%d", to.X, to.Y),
	}, nil)
	return err
}

func (b *macBackend) Type(text string) error {
	encoded, _ := json.Marshal(text)
	_, err := b.runner.Run("osascript", []string{
		"-e",
		fmt.Sprintf(`tell application "System Events" to keystroke %s`, string(encoded)),
	}, nil)
	return err
}

var macModifierNames = map[string]string{
	"ctrl":    "control down",
	"control": "control down",
	"alt":     "option down",
	"shift":   "shift down",
	"super":   "command down",
	"meta":    "command down",
	"cmd":     "command down",
}

var macKeyCodes = map[string]int{
	"return": 36, "enter": 36, "tab": 48, "space": 49, "escape": 53, "esc": 53,
	"delete": 51, "backspace": 51, "home": 115, "end": 119,
	"page_up": 116, "pageup": 116, "page_down": 121, "pagedown": 121,
	"up": 126, "down": 125, "left": 123, "right": 124,
	"f1": 122, "f2": 120, "f3": 99, "f4": 118, "f5": 96, "f6": 97,
	"f7": 98, "f8": 100, "f9": 101, "f10": 109, "f11": 103, "f12": 111,
}

func macKeyCode(key string) (int, error) {
	if code, ok := macKeyCodes[strings.ToLower(key)]; ok {
		return code, nil
	}
	return 0, util.NewTntError(util.TntErrorReasonUnspecified, fmt.Sprintf(`Unsupported macOS key "%s".`, key))
}

func (b *macBackend) Key(combo string) error {
	tokens, err := ParseKeyCombo(combo)
	if err != nil {
		return err
	}
	key := ""
	if len(tokens) > 0 {
		key = tokens[len(tokens)-1]
	}
	modifiers := make([]string, 0, len(tokens))
	for _, token := range tokens[:max(len(tokens)-1, 0)] {
		if name, ok := macModifierNames[strings.ToLower(token)]; ok {
			modifiers = append(modifiers, name)
		} else {
			modifiers = append(modifiers, token+" down")
		}
	}
	using := ""
	if len(modifiers) > 0 {
		using = fmt.Sprintf(" using {%s}", strings.Join(modifiers, ", "))
	}
	var statement string
	if len([]rune(key)) == 1 {
		encoded, _ := json.Marshal(key)
		statement = fmt.Sprintf("keystroke %s%s", string(encoded), using)
	} else {
		code, codeErr := macKeyCode(key)
		if codeErr != nil {
			return codeErr
		}
		statement = fmt.Sprintf("key code %d%s", code, using)
	}
	_, err = b.runner.Run("osascript", []string{
		"-e",
		`tell application "System Events" to ` + statement,
	}, nil)
	return err
}

func (b *macBackend) Scroll(direction ScrollDirection, amount int, at *Point) error {
	return util.NewTntError(util.TntErrorReasonUnspecified, "Scrolling is not implemented on macOS; use keypress with page_up or page_down.")
}

func (b *macBackend) CursorPosition() (Point, error) {
	return Point{}, util.NewTntError(util.TntErrorReasonUnspecified, "cursor_position is not available on macOS.")
}

// DetectOptions 是后端探测选项。
type DetectOptions struct {
	Platform   string
	Env        map[string]string
	Runner     CommandRunner
	HasCommand func(command string, env map[string]string) bool
}

func processEnvMapLocal() map[string]string {
	env := make(map[string]string)
	for _, entry := range os.Environ() {
		if index := strings.IndexByte(entry, '='); index >= 0 {
			env[entry[:index]] = entry[index+1:]
		}
	}
	return env
}

// DetectComputerBackend 根据平台与环境选择桌面控制后端。
func DetectComputerBackend(options DetectOptions) (ComputerBackend, error) {
	platform := options.Platform
	if platform == "" {
		platform = runtime.GOOS
		if platform == "windows" {
			platform = "win32"
		}
	}
	env := options.Env
	if env == nil {
		env = processEnvMapLocal()
	}
	var runner CommandRunner = ExecRunner{}
	if options.Runner != nil {
		runner = options.Runner
	}
	has := options.HasCommand
	if has == nil {
		has = CommandExists
	}
	if platform == "win32" {
		return nil, util.NewTntError(util.TntErrorReasonUnspecified, "Desktop control is not implemented on Windows yet. Use Browser for browser work, or an MCP desktop server.")
	}
	if platform == "darwin" {
		if !has("cliclick", env) {
			return nil, util.NewTntError(util.TntErrorReasonUnspecified, "Desktop control on macOS needs cliclick for the pointer: brew install cliclick.")
		}
		return &macBackend{runner: runner}, nil
	}
	if platform != "linux" {
		return nil, util.NewTntError(util.TntErrorReasonUnspecified, fmt.Sprintf("Desktop control is not supported on %s.", platform))
	}
	if !has("xdotool", env) {
		return nil, util.NewTntError(util.TntErrorReasonUnspecified, "Desktop control on Linux needs xdotool for the pointer and keyboard: install xdotool (it works on X11 and on XWayland windows).")
	}
	_, hasDisplay := env["DISPLAY"]
	waylandDisplay, hasWayland := env["WAYLAND_DISPLAY"]
	if !hasDisplay && !hasWayland {
		return nil, util.NewTntError(util.TntErrorReasonUnspecified, "No DISPLAY or WAYLAND_DISPLAY is set, so there is no desktop to control.")
	}
	if hasWayland && waylandDisplay != "" && has("grim", env) {
		return &x11Backend{platform: "linux-wayland", runner: runner, captureWith: "grim"}, nil
	}
	if has("import", env) {
		return &x11Backend{platform: "linux-x11", runner: runner, captureWith: "import"}, nil
	}
	return nil, util.NewTntError(util.TntErrorReasonUnspecified, "No screenshot tool found: install grim (Wayland) or ImageMagick's import (X11).")
}
