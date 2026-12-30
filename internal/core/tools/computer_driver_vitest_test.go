// 文件用途：桌面控制驱动后端探测与命令构造测试（假 runner，不执行真实程序）。
//
// 来源：core/tools/computerDriver.vitest.ts
package tools

import (
	"reflect"
	"strings"
	"testing"
)

type driverTestCall struct {
	file  string
	args  []string
	input []byte
}

type driverTestRunner struct {
	calls []driverTestCall
	data  []byte
}

func (r *driverTestRunner) Run(file string, args []string, input []byte) ([]byte, error) {
	r.calls = append(r.calls, driverTestCall{file: file, args: append([]string(nil), args...), input: input})
	return r.data, nil
}

func driverRunner(data string) *driverTestRunner {
	return &driverTestRunner{data: []byte(data)}
}

func driverAlwaysHas(string, map[string]string) bool { return true }

func TestParseKeyCombo(t *testing.T) {
	t.Run("accepts modifiers, characters and named keys", func(t *testing.T) {
		got, err := ParseKeyCombo("ctrl+shift+t")
		if err != nil || !reflect.DeepEqual(got, []string{"ctrl", "shift", "t"}) {
			t.Fatalf("ctrl+shift+t = %v, %v", got, err)
		}
		got, err = ParseKeyCombo("Control+F5")
		if err != nil || !reflect.DeepEqual(got, []string{"ctrl", "F5"}) {
			t.Fatalf("Control+F5 = %v, %v", got, err)
		}
		got, err = ParseKeyCombo("Return")
		if err != nil || !reflect.DeepEqual(got, []string{"Return"}) {
			t.Fatalf("Return = %v, %v", got, err)
		}
	})

	t.Run("refuses anything that is not a key", func(t *testing.T) {
		for _, bad := range []string{"--help", "ctrl+;", "super+rm -rf", ""} {
			if _, err := ParseKeyCombo(bad); err == nil {
				t.Fatalf("expected %q to be refused", bad)
			}
		}
	})
}

func TestComputerDriverLinuxBackend(t *testing.T) {
	t.Run("captures through import and drives the pointer with xdotool", func(t *testing.T) {
		runner := driverRunner("")
		backend, err := DetectComputerBackend(DetectOptions{
			Platform:   "linux",
			Env:        map[string]string{"DISPLAY": ":1"},
			Runner:     runner,
			HasCommand: driverAlwaysHas,
		})
		if err != nil {
			t.Fatalf("detect: %v", err)
		}
		if _, err := backend.Capture(); err != nil {
			t.Fatalf("capture: %v", err)
		}
		if err := backend.Move(Point{X: 10, Y: 20}); err != nil {
			t.Fatalf("move: %v", err)
		}
		if err := backend.Click(Point{X: 1, Y: 2}, MouseButtonRight, 2); err != nil {
			t.Fatalf("click: %v", err)
		}
		if err := backend.Drag(Point{X: 1, Y: 2}, Point{X: 30, Y: 40}, MouseButtonLeft); err != nil {
			t.Fatalf("drag: %v", err)
		}
		if err := backend.Type("hello; rm -rf /"); err != nil {
			t.Fatalf("type: %v", err)
		}
		if err := backend.Key("ctrl+t"); err != nil {
			t.Fatalf("key: %v", err)
		}
		if err := backend.Scroll(ScrollDirectionUp, 3, &Point{X: 5, Y: 6}); err != nil {
			t.Fatalf("scroll: %v", err)
		}
		want := []driverTestCall{
			{file: "import", args: []string{"-window", "root", "png:-"}},
			{file: "xdotool", args: []string{"mousemove", "--sync", "10", "20"}},
			{file: "xdotool", args: []string{"mousemove", "--sync", "1", "2", "click", "--repeat", "2", "3"}},
			{file: "xdotool", args: []string{"mousemove", "--sync", "1", "2", "mousedown", "1", "mousemove", "--sync", "30", "40", "mouseup", "1"}},
			{file: "xdotool", args: []string{"type", "--clearmodifiers", "--file", "-"}, input: []byte("hello; rm -rf /")},
			{file: "xdotool", args: []string{"key", "--clearmodifiers", "ctrl+t"}},
			{file: "xdotool", args: []string{"mousemove", "--sync", "5", "6", "click", "--repeat", "3", "4"}},
		}
		if !reflect.DeepEqual(runner.calls, want) {
			t.Fatalf("calls = %#v", runner.calls)
		}
	})

	t.Run("reads the pointer position from the shell output", func(t *testing.T) {
		backend, err := DetectComputerBackend(DetectOptions{
			Platform:   "linux",
			Env:        map[string]string{"DISPLAY": ":1"},
			Runner:     driverRunner("X=12\nY=34\nWINDOW=1\n"),
			HasCommand: driverAlwaysHas,
		})
		if err != nil {
			t.Fatalf("detect: %v", err)
		}
		point, err := backend.CursorPosition()
		if err != nil {
			t.Fatalf("cursor: %v", err)
		}
		if point != (Point{X: 12, Y: 34}) {
			t.Fatalf("point = %+v", point)
		}
	})

	t.Run("prefers grim for capture on Wayland", func(t *testing.T) {
		runner := driverRunner("")
		backend, err := DetectComputerBackend(DetectOptions{
			Platform:   "linux",
			Env:        map[string]string{"WAYLAND_DISPLAY": "wayland-0", "DISPLAY": ":1"},
			Runner:     runner,
			HasCommand: driverAlwaysHas,
		})
		if err != nil {
			t.Fatalf("detect: %v", err)
		}
		if backend.Platform() != "linux-wayland" {
			t.Fatalf("platform = %q", backend.Platform())
		}
		if _, err := backend.Capture(); err != nil {
			t.Fatalf("capture: %v", err)
		}
		if runner.calls[0].file != "grim" || !reflect.DeepEqual(runner.calls[0].args, []string{"-t", "png", "-"}) {
			t.Fatalf("call = %+v", runner.calls[0])
		}
	})

	t.Run("explains which binary is missing", func(t *testing.T) {
		_, err := DetectComputerBackend(DetectOptions{
			Platform:   "linux",
			Env:        map[string]string{"DISPLAY": ":1"},
			HasCommand: func(name string, _ map[string]string) bool { return name != "xdotool" },
		})
		if err == nil || !strings.Contains(err.Error(), "xdotool") {
			t.Fatalf("err = %v", err)
		}
		_, err = DetectComputerBackend(DetectOptions{
			Platform:   "linux",
			Env:        map[string]string{"DISPLAY": ":1"},
			HasCommand: func(name string, _ map[string]string) bool { return name == "xdotool" },
		})
		if err == nil || !(strings.Contains(err.Error(), "grim") || strings.Contains(err.Error(), "import")) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("refuses a session with no display", func(t *testing.T) {
		_, err := DetectComputerBackend(DetectOptions{
			Platform:   "linux",
			Env:        map[string]string{},
			Runner:     driverRunner(""),
			HasCommand: driverAlwaysHas,
		})
		if err == nil || !strings.Contains(err.Error(), "DISPLAY") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestComputerDriverOtherPlatforms(t *testing.T) {
	t.Run("refuses Windows with a product-level reason", func(t *testing.T) {
		_, err := DetectComputerBackend(DetectOptions{Platform: "win32", HasCommand: driverAlwaysHas})
		if err == nil || !strings.Contains(err.Error(), "not implemented on Windows") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("names the macOS pointer dependency", func(t *testing.T) {
		_, err := DetectComputerBackend(DetectOptions{
			Platform:   "darwin",
			HasCommand: func(string, map[string]string) bool { return false },
		})
		if err == nil || !strings.Contains(err.Error(), "cliclick") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("builds cliclick and System Events commands on macOS", func(t *testing.T) {
		runner := driverRunner("")
		backend, err := DetectComputerBackend(DetectOptions{
			Platform:   "darwin",
			Env:        map[string]string{},
			Runner:     runner,
			HasCommand: driverAlwaysHas,
		})
		if err != nil {
			t.Fatalf("detect: %v", err)
		}
		if err := backend.Move(Point{X: 1, Y: 2}); err != nil {
			t.Fatalf("move: %v", err)
		}
		if err := backend.Click(Point{X: 3, Y: 4}, MouseButtonLeft, 2); err != nil {
			t.Fatalf("click: %v", err)
		}
		if err := backend.Drag(Point{X: 1, Y: 1}, Point{X: 9, Y: 9}, MouseButtonLeft); err != nil {
			t.Fatalf("drag: %v", err)
		}
		if err := backend.Type("hi"); err != nil {
			t.Fatalf("type: %v", err)
		}
		if err := backend.Key("ctrl+Return"); err != nil {
			t.Fatalf("key: %v", err)
		}
		want := []driverTestCall{
			{file: "cliclick", args: []string{"m:1,2"}},
			{file: "cliclick", args: []string{"dc:3,4"}},
			{file: "cliclick", args: []string{"dd:1,1", "dm:9,9", "du:9,9"}},
			{file: "osascript", args: []string{"-e", `tell application "System Events" to keystroke "hi"`}},
			{file: "osascript", args: []string{"-e", `tell application "System Events" to key code 36 using {control down}`}},
		}
		if !reflect.DeepEqual(runner.calls, want) {
			t.Fatalf("calls = %#v", runner.calls)
		}
	})

	t.Run("does not pretend to scroll on macOS", func(t *testing.T) {
		backend, err := DetectComputerBackend(DetectOptions{
			Platform:   "darwin",
			Env:        map[string]string{},
			Runner:     driverRunner(""),
			HasCommand: driverAlwaysHas,
		})
		if err != nil {
			t.Fatalf("detect: %v", err)
		}
		err = backend.Scroll(ScrollDirectionDown, 1, nil)
		if err == nil || !strings.Contains(err.Error(), "page_down") {
			t.Fatalf("err = %v", err)
		}
	})
}

type panicRunner struct{ called bool }

func (r *panicRunner) Run(string, []string, []byte) ([]byte, error) {
	r.called = true
	return nil, nil
}

func TestComputerDriverCommandProbing(t *testing.T) {
	runner := &panicRunner{}
	_, err := DetectComputerBackend(DetectOptions{
		Platform:   "linux",
		Env:        map[string]string{"DISPLAY": ":1"},
		Runner:     runner,
		HasCommand: func(string, map[string]string) bool { return false },
	})
	if err == nil {
		t.Fatalf("expected error")
	}
	if runner.called {
		t.Fatalf("runner should not be called")
	}
}
