// 导航上下文测试：初始状态、切换屏幕、关闭清空、活动判断与状态不可变性。
// 来源：extensions/cli/src/ui/context/NavigationContext.test.tsx
package context

import "testing"

func TestNavigationInitialState(t *testing.T) {
	nav := NewNavigation()
	state := nav.State()
	if state.CurrentScreen != ScreenChat {
		t.Fatalf("currentScreen = %q, want chat", state.CurrentScreen)
	}
	if state.ScreenData != nil {
		t.Fatalf("screenData = %v, want nil", state.ScreenData)
	}
}

func TestNavigationNavigateTo(t *testing.T) {
	nav := NewNavigation()
	nav.NavigateTo(ScreenModel)
	if got := nav.State().CurrentScreen; got != ScreenModel {
		t.Fatalf("currentScreen = %q", got)
	}

	data := map[string]any{"text": "Some data"}
	nav.NavigateTo(ScreenModel, data)
	state := nav.State()
	if state.CurrentScreen != ScreenModel {
		t.Fatalf("currentScreen = %q", state.CurrentScreen)
	}
	got, ok := state.ScreenData.(map[string]any)
	if !ok || got["text"] != "Some data" {
		t.Fatalf("screenData = %v", state.ScreenData)
	}

	for _, screen := range []NavigationScreen{ScreenChat, ScreenModel, ScreenMCP, ScreenJobs} {
		nav.NavigateTo(screen)
		if got := nav.State().CurrentScreen; got != screen {
			t.Fatalf("currentScreen = %q, want %q", got, screen)
		}
	}

	nav.NavigateTo(ScreenModel, map[string]any{"value": 1})
	if got := nav.State().ScreenData.(map[string]any)["value"]; got != 1 {
		t.Fatalf("first data = %v", got)
	}
	nav.NavigateTo(ScreenModel, map[string]any{"value": 2})
	if got := nav.State().ScreenData.(map[string]any)["value"]; got != 2 {
		t.Fatalf("second data = %v", got)
	}
	nav.NavigateTo(ScreenModel)
	if nav.State().ScreenData != nil {
		t.Fatalf("screenData = %v, want nil", nav.State().ScreenData)
	}
}

func TestNavigationCloseCurrentScreen(t *testing.T) {
	nav := NewNavigation()
	nav.NavigateTo(ScreenModel)
	nav.CloseCurrentScreen()
	if got := nav.State().CurrentScreen; got != ScreenChat {
		t.Fatalf("currentScreen = %q", got)
	}

	nav.NavigateTo(ScreenModel, map[string]any{"text": "Test data"})
	if nav.State().ScreenData == nil {
		t.Fatal("expected data")
	}
	nav.CloseCurrentScreen()
	if nav.State().ScreenData != nil {
		t.Fatalf("screenData = %v, want nil", nav.State().ScreenData)
	}

	nav.CloseCurrentScreen()
	if got := nav.State().CurrentScreen; got != ScreenChat {
		t.Fatalf("currentScreen = %q", got)
	}

	for _, screen := range []NavigationScreen{ScreenModel, ScreenMCP, ScreenJobs} {
		nav.NavigateTo(screen)
		if got := nav.State().CurrentScreen; got != screen {
			t.Fatalf("currentScreen = %q", got)
		}
		nav.CloseCurrentScreen()
		if got := nav.State().CurrentScreen; got != ScreenChat {
			t.Fatalf("currentScreen = %q", got)
		}
	}
}

func TestNavigationIsScreenActive(t *testing.T) {
	nav := NewNavigation()
	if !nav.IsScreenActive(ScreenChat) {
		t.Fatal("chat should be active")
	}
	nav.NavigateTo(ScreenModel)
	if !nav.IsScreenActive(ScreenModel) || nav.IsScreenActive(ScreenChat) {
		t.Fatal("model should be active")
	}
	for _, screen := range []NavigationScreen{ScreenJobs, ScreenModel, ScreenMCP, ScreenSession} {
		if screen == ScreenModel {
			continue
		}
		if nav.IsScreenActive(screen) {
			t.Fatalf("%s should be inactive", screen)
		}
	}

	nav = NewNavigation()
	nav.NavigateTo(ScreenJobs)
	if !nav.IsScreenActive(ScreenJobs) {
		t.Fatal("jobs should be active")
	}
	nav.NavigateTo(ScreenModel)
	if nav.IsScreenActive(ScreenJobs) || !nav.IsScreenActive(ScreenModel) {
		t.Fatal("model should be active")
	}
	nav.CloseCurrentScreen()
	if nav.IsScreenActive(ScreenModel) || !nav.IsScreenActive(ScreenChat) {
		t.Fatal("chat should be active")
	}
}

func TestNavigationStateUpdates(t *testing.T) {
	nav := NewNavigation()
	initial := nav.State()
	notified := 0
	unsub := nav.Subscribe(func() { notified++ })
	defer unsub()

	nav.NavigateTo(ScreenModel)
	if nav.State().CurrentScreen != ScreenModel {
		t.Fatal("expected model")
	}
	if notified != 1 {
		t.Fatalf("notified = %d, want 1", notified)
	}
	_ = initial

	nav.NavigateTo(ScreenModel, map[string]any{"custom": "data"})
	stateWithData := nav.State()
	nav.NavigateTo(ScreenModel, map[string]any{"different": "data"})
	if nav.State().CurrentScreen != stateWithData.CurrentScreen {
		t.Fatal("screen changed unexpectedly")
	}
	if m := nav.State().ScreenData.(map[string]any); m["different"] != "data" {
		t.Fatalf("screenData = %v", m)
	}
}

func TestNavigationIntegrationFlow(t *testing.T) {
	nav := NewNavigation()
	called := false
	resolve := func() { called = true }
	nav.NavigateTo(ScreenModel, map[string]any{"text": "Some data", "resolve": resolve})
	state := nav.State()
	if state.CurrentScreen != ScreenModel {
		t.Fatal("expected model")
	}
	data := state.ScreenData.(map[string]any)
	if data["text"] != "Some data" {
		t.Fatalf("data = %v", data)
	}
	data["resolve"].(func())()
	if !called {
		t.Fatal("resolve not called")
	}
	nav.CloseCurrentScreen()
	if nav.State().CurrentScreen != ScreenChat || nav.State().ScreenData != nil {
		t.Fatal("expected chat with nil data")
	}

	nav.NavigateTo(ScreenModel)
	if !nav.IsScreenActive(ScreenModel) {
		t.Fatal("expected model active")
	}
	nav.CloseCurrentScreen()
	if !nav.IsScreenActive(ScreenChat) {
		t.Fatal("expected chat active")
	}
}
