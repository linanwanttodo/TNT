// 文件用途：Computer 工具动作层测试（假后端与假压缩，不接触真实桌面）。
//
// 来源：core/tools/computer.vitest.ts
package tools

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func computerTestPNG(width, height int) []byte {
	buffer := make([]byte, 24)
	copy(buffer[0:], []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a})
	copy(buffer[12:16], []byte("IHDR"))
	binary.BigEndian.PutUint32(buffer[16:20], uint32(width))
	binary.BigEndian.PutUint32(buffer[20:24], uint32(height))
	return buffer
}

type computerTestBackend struct {
	image      []byte
	captures   int
	moves      []Point
	clicks     []computerTestClick
	drags      []computerTestDrag
	types      []string
	keys       []string
	scrolls    []computerTestScroll
	cursor     Point
	captureErr error
}

type computerTestClick struct {
	point  Point
	button MouseButton
	count  int
}

type computerTestDrag struct {
	from, to Point
	button   MouseButton
}

type computerTestScroll struct {
	direction ScrollDirection
	amount    int
	at        *Point
}

func (b *computerTestBackend) Platform() string { return "test" }
func (b *computerTestBackend) Capture() ([]byte, error) {
	b.captures++
	if b.captureErr != nil {
		return nil, b.captureErr
	}
	return b.image, nil
}
func (b *computerTestBackend) Move(point Point) error {
	b.moves = append(b.moves, point)
	return nil
}
func (b *computerTestBackend) Click(point Point, button MouseButton, count int) error {
	b.clicks = append(b.clicks, computerTestClick{point: point, button: button, count: count})
	return nil
}
func (b *computerTestBackend) Drag(from, to Point, button MouseButton) error {
	b.drags = append(b.drags, computerTestDrag{from: from, to: to, button: button})
	return nil
}
func (b *computerTestBackend) Type(text string) error {
	b.types = append(b.types, text)
	return nil
}
func (b *computerTestBackend) Key(combo string) error {
	b.keys = append(b.keys, combo)
	return nil
}
func (b *computerTestBackend) Scroll(direction ScrollDirection, amount int, at *Point) error {
	b.scrolls = append(b.scrolls, computerTestScroll{direction: direction, amount: amount, at: at})
	return nil
}
func (b *computerTestBackend) CursorPosition() (Point, error) { return b.cursor, nil }

func computerTestSetup(t *testing.T, image []byte) *computerTestBackend {
	t.Helper()
	ResetComputerScreen()
	backend := &computerTestBackend{image: image, cursor: Point{X: 5, Y: 6}}
	previousBackend := ComputerDeps.Backend
	previousCompress := ComputerDeps.Compress
	ComputerDeps.Backend = func() (ComputerBackend, error) { return backend, nil }
	ComputerDeps.Compress = func(buffer []byte) (CompressedImage, error) {
		width, height, err := PngSize(buffer)
		if err != nil {
			return CompressedImage{}, err
		}
		return CompressedImage{Buffer: buffer, MimeType: "image/png", Width: width, Height: height, Resized: false}, nil
	}
	t.Cleanup(func() {
		ComputerDeps.Backend = previousBackend
		ComputerDeps.Compress = previousCompress
		ResetComputerScreen()
	})
	return backend
}

func computerRun(args map[string]any) (ToolRunResult, error) {
	if _, ok := args["action"]; !ok {
		args["action"] = "screenshot"
	}
	return ComputerTool.Run(args, nil)
}

func TestComputerScreenshot(t *testing.T) {
	t.Run("returns the capture as an image attached to the conversation", func(t *testing.T) {
		image := computerTestPNG(1920, 1080)
		computerTestSetup(t, image)
		result, err := computerRun(map[string]any{"action": "screenshot"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		toolResult, ok := result.(ToolResult)
		if !ok {
			t.Fatalf("result type = %T", result)
		}
		if toolResult.Content != "Captured the desktop at 1920x1080." {
			t.Fatalf("content = %q", toolResult.Content)
		}
		want := []ToolImage{{MimeType: "image/png", Data: base64.StdEncoding.EncodeToString(image)}}
		if !reflect.DeepEqual(toolResult.Images, want) {
			t.Fatalf("images = %+v", toolResult.Images)
		}
	})

	t.Run("maps displayed coordinates back to the native desktop", func(t *testing.T) {
		captured := computerTestPNG(3200, 2400)
		backend := computerTestSetup(t, captured)
		ComputerDeps.Compress = func(buffer []byte) (CompressedImage, error) {
			return CompressedImage{Buffer: computerTestPNG(1600, 1200), MimeType: "image/png", Width: 1600, Height: 1200, Resized: true}, nil
		}
		result, err := computerRun(map[string]any{"action": "screenshot"})
		if err != nil {
			t.Fatalf("screenshot: %v", err)
		}
		if toolResult, ok := result.(ToolResult); ok {
			if !strings.Contains(toolResult.Content, "Captured the desktop at 3200x2400.") || !strings.Contains(toolResult.Content, "Displayed at 1600x1200") {
				t.Fatalf("content = %q", toolResult.Content)
			}
		}
		if _, err := computerRun(map[string]any{"action": "click", "x": 800, "y": 600}); err != nil {
			t.Fatalf("click: %v", err)
		}
		wantClick := computerTestClick{point: Point{X: 1600, Y: 1200}, button: MouseButtonLeft, count: 1}
		if len(backend.clicks) != 1 || backend.clicks[0] != wantClick {
			t.Fatalf("clicks = %+v", backend.clicks)
		}
		_, err = computerRun(map[string]any{"action": "click", "x": 1600, "y": 10})
		if err == nil || !strings.Contains(err.Error(), "outside the last screenshot (1600x1200)") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("refuses a capture that is not a PNG", func(t *testing.T) {
		computerTestSetup(t, []byte("not a png"))
		_, err := computerRun(map[string]any{"action": "screenshot"})
		if err == nil || !strings.Contains(err.Error(), "PNG") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("writes a requested workspace path and refuses one outside it", func(t *testing.T) {
		workspace := t.TempDir()
		realWorkspace, err := filepath.EvalSymlinks(workspace)
		if err != nil {
			t.Fatalf("eval symlinks: %v", err)
		}
		t.Chdir(realWorkspace)
		computerTestSetup(t, computerTestPNG(800, 600))
		target := filepath.Join(realWorkspace, fmt.Sprintf(".tmp-computer-%d.png", os.Getpid()))
		if _, err := computerRun(map[string]any{"action": "screenshot", "filepath": target}); err != nil {
			t.Fatalf("screenshot: %v", err)
		}
		if _, err := os.Stat(target); err != nil {
			t.Fatalf("target missing: %v", err)
		}
		_ = os.Remove(target)
		outside := filepath.Join(os.TempDir(), "x.png")
		_, err = computerRun(map[string]any{"action": "screenshot", "filepath": outside})
		if err == nil || !strings.Contains(err.Error(), "inside the workspace") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestComputerInput(t *testing.T) {
	t.Run("validates coordinates against the last screenshot", func(t *testing.T) {
		backend := computerTestSetup(t, computerTestPNG(800, 600))
		if _, err := computerRun(map[string]any{"action": "screenshot"}); err != nil {
			t.Fatalf("screenshot: %v", err)
		}
		result, err := computerRun(map[string]any{"action": "click", "x": 10, "y": 20})
		if err != nil {
			t.Fatalf("click: %v", err)
		}
		if text, _ := result.(string); !strings.Contains(text, "Clicked left once at (10, 20).") {
			t.Fatalf("result = %v", result)
		}
		if len(backend.clicks) != 1 || backend.clicks[0] != (computerTestClick{point: Point{X: 10, Y: 20}, button: MouseButtonLeft, count: 1}) {
			t.Fatalf("clicks = %+v", backend.clicks)
		}
		if _, err := computerRun(map[string]any{"action": "click", "x": 900, "y": 20}); err == nil || !strings.Contains(err.Error(), "outside the last screenshot (800x600)") {
			t.Fatalf("err = %v", err)
		}
		if _, err := computerRun(map[string]any{"action": "click", "x": -1, "y": 0}); err == nil || !strings.Contains(err.Error(), "outside the screen") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("passes the button and click count through", func(t *testing.T) {
		backend := computerTestSetup(t, computerTestPNG(800, 600))
		result, err := computerRun(map[string]any{"action": "click", "x": 1, "y": 2, "button": "right", "count": 2})
		if err != nil {
			t.Fatalf("click: %v", err)
		}
		if text, _ := result.(string); !strings.Contains(text, "Clicked right 2 times") {
			t.Fatalf("result = %v", result)
		}
		if len(backend.clicks) != 1 || backend.clicks[0] != (computerTestClick{point: Point{X: 1, Y: 2}, button: MouseButtonRight, count: 2}) {
			t.Fatalf("clicks = %+v", backend.clicks)
		}
	})

	t.Run("moves, drags and reads the pointer", func(t *testing.T) {
		backend := computerTestSetup(t, computerTestPNG(800, 600))
		result, err := computerRun(map[string]any{"action": "move", "x": 3, "y": 4})
		if err != nil || !strings.Contains(result.(string), "(3, 4)") {
			t.Fatalf("move = %v, %v", result, err)
		}
		result, err = computerRun(map[string]any{"action": "drag", "x": 1, "y": 2, "to_x": 30, "to_y": 40})
		if err != nil || !strings.Contains(result.(string), "Dragged from (1, 2) to (30, 40)") {
			t.Fatalf("drag = %v, %v", result, err)
		}
		result, err = computerRun(map[string]any{"action": "cursor_position"})
		if err != nil || !strings.Contains(result.(string), "(5, 6)") {
			t.Fatalf("cursor = %v, %v", result, err)
		}
		wantDrag := computerTestDrag{from: Point{X: 1, Y: 2}, to: Point{X: 30, Y: 40}, button: MouseButtonLeft}
		if len(backend.drags) != 1 || backend.drags[0] != wantDrag {
			t.Fatalf("drags = %+v", backend.drags)
		}
	})

	t.Run("types text and presses a key combination", func(t *testing.T) {
		backend := computerTestSetup(t, computerTestPNG(800, 600))
		result, err := computerRun(map[string]any{"action": "type", "text": "hello"})
		if err != nil || !strings.Contains(result.(string), "Typed 5 character(s)") {
			t.Fatalf("type = %v, %v", result, err)
		}
		result, err = computerRun(map[string]any{"action": "keypress", "keys": "ctrl+t"})
		if err != nil || !strings.Contains(result.(string), "Pressed ctrl+t") {
			t.Fatalf("keypress = %v, %v", result, err)
		}
		if !reflect.DeepEqual(backend.types, []string{"hello"}) || !reflect.DeepEqual(backend.keys, []string{"ctrl+t"}) {
			t.Fatalf("backend calls types=%v keys=%v", backend.types, backend.keys)
		}
	})

	t.Run("scrolls by the requested direction and amount", func(t *testing.T) {
		backend := computerTestSetup(t, computerTestPNG(800, 600))
		result, err := computerRun(map[string]any{"action": "scroll", "direction": "down", "amount": 5, "x": 2, "y": 3})
		if err != nil || !strings.Contains(result.(string), "Scrolled down 5 step(s) at (2, 3)") {
			t.Fatalf("scroll = %v, %v", result, err)
		}
		if len(backend.scrolls) != 1 || backend.scrolls[0].direction != ScrollDirectionDown || backend.scrolls[0].amount != 5 || backend.scrolls[0].at == nil || *backend.scrolls[0].at != (Point{X: 2, Y: 3}) {
			t.Fatalf("scrolls = %+v", backend.scrolls)
		}
	})

	t.Run("waits without calling the desktop backend", func(t *testing.T) {
		backend := computerTestSetup(t, computerTestPNG(800, 600))
		result, err := computerRun(map[string]any{"action": "wait", "ms": 0})
		if err != nil || result != "Waited 0 ms." {
			t.Fatalf("wait = %v, %v", result, err)
		}
		if backend.captures != 0 {
			t.Fatalf("capture was called")
		}
	})
}

func TestComputerArgumentChecks(t *testing.T) {
	t.Run("rejects unknown actions and bad arguments", func(t *testing.T) {
		computerTestSetup(t, computerTestPNG(800, 600))
		cases := []struct {
			args map[string]any
			want string
		}{
			{map[string]any{"action": "fly"}, "Unknown computer action"},
			{map[string]any{"action": "click", "x": 1}, "must be a number"},
			{map[string]any{"action": "click", "x": 1, "y": 2, "button": "back"}, "button must be"},
			{map[string]any{"action": "click", "x": 1, "y": 2, "count": 4}, "between 1 and 3"},
			{map[string]any{"action": "type", "text": ""}, "non-empty"},
			{map[string]any{"action": "scroll", "direction": "sideways"}, "direction must be"},
			{map[string]any{"action": "scroll", "direction": "down", "amount": 99}, "between 1 and 50"},
			{map[string]any{"action": "wait", "ms": 20_000}, "between 0 and 10000"},
		}
		for _, tc := range cases {
			_, err := computerRun(tc.args)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("args %v: err = %v, want %q", tc.args, err, tc.want)
			}
		}
	})

	t.Run("reads dimensions only from a real PNG header", func(t *testing.T) {
		width, height, err := PngSize(computerTestPNG(1280, 720))
		if err != nil || width != 1280 || height != 720 {
			t.Fatalf("pngSize = %d,%d,%v", width, height, err)
		}
		if _, _, err := PngSize(make([]byte, 30)); err == nil || !strings.Contains(err.Error(), "PNG") {
			t.Fatalf("err = %v", err)
		}
	})
}
