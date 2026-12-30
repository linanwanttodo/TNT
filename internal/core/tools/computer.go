// 文件用途：Computer 工具：控制用户可见桌面（截图、移动、点击、拖拽、输入、按键、滚动、等待）；
// 坐标以最近一次截图（展示尺寸）为准，并映射回原生像素。
//
// 来源：core/tools/computer.ts
package tools

import (
	"encoding/base64"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

const (
	computerMaxWaitMs      = 10_000
	computerMaxTypeChars   = 20_000
	computerMaxScrollSteps = 50
)

// ComputerDepsConfig 是可替换的后端与压缩实现（测试接缝）。
type ComputerDepsConfig struct {
	Backend  func() (ComputerBackend, error)
	Compress func(buffer []byte) (CompressedImage, error)
}

// ComputerDepsVar 是进程级依赖集合。
var ComputerDeps = &ComputerDepsConfig{
	Backend: func() (ComputerBackend, error) {
		return DetectComputerBackend(DetectOptions{})
	},
	Compress: func(buffer []byte) (CompressedImage, error) {
		return CompressScreenshot(buffer)
	},
}

type computerScreen struct {
	nativeWidth  int
	nativeHeight int
	viewWidth    int
	viewHeight   int
}

var (
	computerScreenMu sync.Mutex
	lastScreen       *computerScreen
)

// ResetComputerScreen 清空记住的屏幕尺寸（测试接缝）。
func ResetComputerScreen() {
	computerScreenMu.Lock()
	lastScreen = nil
	computerScreenMu.Unlock()
}

func computerNumberArg(value any, name string) (int, error) {
	number, ok := asFloat(value)
	if !ok || math.IsNaN(number) || math.IsInf(number, 0) {
		return 0, util.NewTntError(util.TntErrorReasonUnspecified, fmt.Sprintf("Computer %s must be a number.", name))
	}
	return int(math.Round(number)), nil
}

func computerAssertOnScreen(point Point) error {
	if point.X < 0 || point.Y < 0 {
		return util.NewTntError(util.TntErrorReasonUnspecified, fmt.Sprintf("Point %d,%d is outside the screen.", point.X, point.Y))
	}
	computerScreenMu.Lock()
	screen := lastScreen
	computerScreenMu.Unlock()
	if screen == nil {
		return nil
	}
	if point.X >= screen.viewWidth || point.Y >= screen.viewHeight {
		return util.NewTntError(util.TntErrorReasonUnspecified, fmt.Sprintf(
			"Point %d,%d is outside the last screenshot (%dx%d). Take a new screenshot if the screen changed.",
			point.X, point.Y, screen.viewWidth, screen.viewHeight))
	}
	return nil
}

func computerPointArg(args map[string]any, xKey, yKey string) (Point, error) {
	x, err := computerNumberArg(args[xKey], xKey)
	if err != nil {
		return Point{}, err
	}
	y, err := computerNumberArg(args[yKey], yKey)
	if err != nil {
		return Point{}, err
	}
	point := Point{X: x, Y: y}
	if err := computerAssertOnScreen(point); err != nil {
		return Point{}, err
	}
	return point, nil
}

func computerToNative(point Point) Point {
	computerScreenMu.Lock()
	screen := lastScreen
	computerScreenMu.Unlock()
	if screen == nil {
		return point
	}
	nativeX := int(math.Round(float64(point.X) * float64(screen.nativeWidth) / float64(screen.viewWidth)))
	nativeY := int(math.Round(float64(point.Y) * float64(screen.nativeHeight) / float64(screen.viewHeight)))
	if nativeX > screen.nativeWidth-1 {
		nativeX = screen.nativeWidth - 1
	}
	if nativeY > screen.nativeHeight-1 {
		nativeY = screen.nativeHeight - 1
	}
	return Point{X: nativeX, Y: nativeY}
}

func computerButtonArg(value any) (MouseButton, error) {
	if value == nil {
		return MouseButtonLeft, nil
	}
	text, ok := value.(string)
	if ok && (text == "left" || text == "right" || text == "middle") {
		return MouseButton(text), nil
	}
	return "", util.NewTntError(util.TntErrorReasonUnspecified, `Computer button must be "left", "right" or "middle".`)
}

func computerCountArg(value any) (int, error) {
	if value == nil {
		return 1, nil
	}
	count, err := computerNumberArg(value, "count")
	if err != nil {
		return 0, err
	}
	if count < 1 || count > 3 {
		return 0, util.NewTntError(util.TntErrorReasonUnspecified, "Computer count must be between 1 and 3.")
	}
	return count, nil
}

func computerTextArg(value any) (string, error) {
	text, ok := value.(string)
	if !ok || text == "" {
		return "", util.NewTntError(util.TntErrorReasonUnspecified, "Computer text must be a non-empty string.")
	}
	if len([]rune(text)) > computerMaxTypeChars {
		return "", util.NewTntError(util.TntErrorReasonUnspecified, fmt.Sprintf("Computer text may be at most %d characters.", computerMaxTypeChars))
	}
	return text, nil
}

func computerDirectionArg(value any) (ScrollDirection, error) {
	text, ok := value.(string)
	if ok && (text == "up" || text == "down" || text == "left" || text == "right") {
		return ScrollDirection(text), nil
	}
	return "", util.NewTntError(util.TntErrorReasonUnspecified, `Computer direction must be "up", "down", "left" or "right".`)
}

func computerScrollAmountArg(value any) (int, error) {
	if value == nil {
		return 3, nil
	}
	amount, err := computerNumberArg(value, "amount")
	if err != nil {
		return 0, err
	}
	if amount < 1 || amount > computerMaxScrollSteps {
		return 0, util.NewTntError(util.TntErrorReasonUnspecified, fmt.Sprintf("Computer amount must be between 1 and %d.", computerMaxScrollSteps))
	}
	return amount, nil
}

func computerWaitArg(value any) (int, error) {
	if value == nil {
		return 1_000, nil
	}
	ms, err := computerNumberArg(value, "ms")
	if err != nil {
		return 0, err
	}
	if ms < 0 || ms > computerMaxWaitMs {
		return 0, util.NewTntError(util.TntErrorReasonUnspecified, fmt.Sprintf("Computer ms must be between 0 and %d.", computerMaxWaitMs))
	}
	return ms, nil
}

func computerSaveScreenshot(buffer []byte, filepathInput string) (string, error) {
	if filepathInput == "" {
		return "", nil
	}
	absolute := resolveWithinWorkspace(filepathInput)
	if absolute == nil || !isWithinWorkspace(*absolute, "") {
		return "", util.NewTntError(util.TntErrorReasonUnspecified, fmt.Sprintf("Screenshots must be written inside the workspace: %s", filepathInput))
	}
	target := *absolute
	if len(target) < 4 || target[len(target)-4:] != ".png" && target[len(target)-4:] != ".PNG" {
		return "", util.NewTntError(util.TntErrorReasonUnspecified, "A screenshot filepath must end in .png.")
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(target, buffer, 0o644); err != nil {
		return "", err
	}
	relative, err := filepath.Rel(workspaceRoot(), target)
	if err != nil || relative == "" {
		return target, nil
	}
	return relative, nil
}

func runComputerAction(args map[string]any) (ToolRunResult, error) {
	backend, err := ComputerDeps.Backend()
	if err != nil {
		return nil, err
	}
	action, _ := args["action"].(string)
	switch action {
	case "screenshot":
		captured, err := backend.Capture()
		if err != nil {
			return nil, err
		}
		nativeWidth, nativeHeight, err := PngSize(captured)
		if err != nil {
			return nil, err
		}
		image, err := ComputerDeps.Compress(captured)
		if err != nil {
			return nil, err
		}
		viewWidth, viewHeight := image.Width, image.Height
		computerScreenMu.Lock()
		lastScreen = &computerScreen{nativeWidth: nativeWidth, nativeHeight: nativeHeight, viewWidth: viewWidth, viewHeight: viewHeight}
		computerScreenMu.Unlock()
		filepathInput, _ := args["filepath"].(string)
		saved, err := computerSaveScreenshot(image.Buffer, filepathInput)
		if err != nil {
			return nil, err
		}
		scaled := viewWidth != nativeWidth || viewHeight != nativeHeight
		content := fmt.Sprintf("Captured the desktop at %dx%d.", nativeWidth, nativeHeight)
		if scaled {
			content += fmt.Sprintf(" Displayed at %dx%d; coordinates are in the displayed image.", viewWidth, viewHeight)
		}
		if saved != "" {
			content += fmt.Sprintf(" Saved to %s.", saved)
		}
		return ToolResult{
			Content: content,
			Images: []ToolImage{{
				MimeType: image.MimeType,
				Data:     base64.StdEncoding.EncodeToString(image.Buffer),
			}},
		}, nil
	case "cursor_position":
		point, err := backend.CursorPosition()
		if err != nil {
			return nil, err
		}
		return fmt.Sprintf("The pointer is at (%d, %d).", point.X, point.Y), nil
	case "move":
		point, err := computerPointArg(args, "x", "y")
		if err != nil {
			return nil, err
		}
		native := computerToNative(point)
		if err := backend.Move(native); err != nil {
			return nil, err
		}
		return fmt.Sprintf("Moved the pointer to (%d, %d).", native.X, native.Y), nil
	case "click":
		point, err := computerPointArg(args, "x", "y")
		if err != nil {
			return nil, err
		}
		button, err := computerButtonArg(args["button"])
		if err != nil {
			return nil, err
		}
		count, err := computerCountArg(args["count"])
		if err != nil {
			return nil, err
		}
		native := computerToNative(point)
		if err := backend.Click(native, button, count); err != nil {
			return nil, err
		}
		times := fmt.Sprintf("%d times", count)
		if count == 1 {
			times = "once"
		}
		return fmt.Sprintf("Clicked %s %s at (%d, %d).", button, times, native.X, native.Y), nil
	case "drag":
		from, err := computerPointArg(args, "x", "y")
		if err != nil {
			return nil, err
		}
		to, err := computerPointArg(args, "to_x", "to_y")
		if err != nil {
			return nil, err
		}
		button, err := computerButtonArg(args["button"])
		if err != nil {
			return nil, err
		}
		nativeFrom := computerToNative(from)
		nativeTo := computerToNative(to)
		if err := backend.Drag(nativeFrom, nativeTo, button); err != nil {
			return nil, err
		}
		return fmt.Sprintf("Dragged from (%d, %d) to (%d, %d) with the %s button.", nativeFrom.X, nativeFrom.Y, nativeTo.X, nativeTo.Y, button), nil
	case "type":
		text, err := computerTextArg(args["text"])
		if err != nil {
			return nil, err
		}
		if err := backend.Type(text); err != nil {
			return nil, err
		}
		return fmt.Sprintf("Typed %d character(s).", len([]rune(text))), nil
	case "keypress":
		keys, err := computerTextArg(args["keys"])
		if err != nil {
			return nil, err
		}
		if err := backend.Key(keys); err != nil {
			return nil, err
		}
		return "Pressed " + keys + ".", nil
	case "scroll":
		direction, err := computerDirectionArg(args["direction"])
		if err != nil {
			return nil, err
		}
		amount, err := computerScrollAmountArg(args["amount"])
		if err != nil {
			return nil, err
		}
		var at *Point
		if args["x"] != nil && args["y"] != nil {
			point, err := computerPointArg(args, "x", "y")
			if err != nil {
				return nil, err
			}
			native := computerToNative(point)
			at = &native
		}
		if err := backend.Scroll(direction, amount, at); err != nil {
			return nil, err
		}
		suffix := ""
		if at != nil {
			suffix = fmt.Sprintf(" at (%d, %d)", at.X, at.Y)
		}
		return fmt.Sprintf("Scrolled %s %d step(s)%s.", direction, amount, suffix), nil
	case "wait":
		ms, err := computerWaitArg(args["ms"])
		if err != nil {
			return nil, err
		}
		if ms > 0 {
			time.Sleep(time.Duration(ms) * time.Millisecond)
		}
		return fmt.Sprintf("Waited %d ms.", ms), nil
	default:
		return nil, util.NewTntError(util.TntErrorReasonUnspecified, fmt.Sprintf("Unknown computer action: %s.", action))
	}
}

// ComputerTool 是 Computer 工具定义。
var ComputerTool = &Tool{
	Name:        "Computer",
	DisplayName: "Computer",
	Description: `Control the user's visible desktop: capture the screen, move the pointer, click, drag, type, press keys, scroll, and wait. Coordinates are pixels in the most recent screenshot, so take a screenshot before the first click and after the screen changes.
The screen is the user's real session; this tool never starts a hidden desktop. Linux needs xdotool for input and grim (Wayland) or ImageMagick's import (X11) for capture; macOS needs cliclick; Windows desktop control is not implemented.
Screenshots are attached to the conversation as an image, like a pasted one; an optional workspace filepath also writes a .png copy.`,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"action"},
		Properties: map[string]ParameterSchema{
			"action": {
				Type:        "string",
				Enum:        []string{"screenshot", "cursor_position", "move", "click", "drag", "type", "keypress", "scroll", "wait"},
				Description: "screenshot, cursor_position, move, click, drag, type, keypress, scroll or wait",
			},
			"x":      {Type: "number", Description: "Pointer x in screenshot pixels"},
			"y":      {Type: "number", Description: "Pointer y in screenshot pixels"},
			"to_x":   {Type: "number", Description: "Drag destination x"},
			"to_y":   {Type: "number", Description: "Drag destination y"},
			"button": {Type: "string", Enum: []string{"left", "right", "middle"}, Description: "Mouse button, default left"},
			"count":  {Type: "number", Description: "Click count, 1 to 3; default 1"},
			"text":   {Type: "string", Description: "Text to type"},
			"keys":   {Type: "string", Description: `Key combination such as "ctrl+shift+t" or "Return"`},
			"direction": {
				Type:        "string",
				Enum:        []string{"up", "down", "left", "right"},
				Description: "Scroll direction",
			},
			"amount": {Type: "number", Description: "Scroll steps, 1 to 50; default 3"},
			"ms":     {Type: "number", Description: "Wait time in milliseconds, capped at 10000"},
			"filepath": {
				Type:        "string",
				Description: "Optional workspace .png path for the screenshot; defaults to a temp file",
			},
		},
	},
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySelf,
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		return runComputerAction(args)
	},
}
