// TUI 启动顺序与守卫测试，对应 TS 的 index.probeOrdering.test.ts。
//
// TS 版用 vi.mock 替换 Ink 的 render、主题探测与信号处理模块；
// Go 版替换 ui.go 里的同名钩子。
//
// 来源：extensions/cli/src/ui/index.probeOrdering.test.ts
package ui

import (
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func restoreUIHooks(t *testing.T) {
	t.Helper()
	origProbe := probeTerminalIsDarkFn
	origDetected := detectedTerminalIsDarkFn
	origSetDetected := setDetectedTerminalIsDarkFn
	origAlternate := alternateScreenEnabledFn
	origEnter := enterAlternateScreenFn
	origLeave := leaveAlternateScreenFn
	origHeaders := isHeadlessModeFn
	origTTY := isTTYlessFn
	origServices := initializeServicesFn
	origOnboarding := initializeWithOnboardingFn
	origRender := renderGuardedTUIFn
	origSetUnmount := setTUIUnmountFn
	origEnableSigint := enableSigintHandlerFn
	origDetect := detectCapabilitiesFn
	origAmbiguous := areAmbiguousCharactersWideFn
	origSetAmbiguous := setAmbiguousCharactersWideFn
	origDisableWrap := shouldDisableLineWrappingFn
	origDisableFn := disableLineWrappingFn
	origEnableFn := enableLineWrappingFn
	t.Cleanup(func() {
		probeTerminalIsDarkFn = origProbe
		detectedTerminalIsDarkFn = origDetected
		setDetectedTerminalIsDarkFn = origSetDetected
		alternateScreenEnabledFn = origAlternate
		enterAlternateScreenFn = origEnter
		leaveAlternateScreenFn = origLeave
		isHeadlessModeFn = origHeaders
		isTTYlessFn = origTTY
		initializeServicesFn = origServices
		initializeWithOnboardingFn = origOnboarding
		renderGuardedTUIFn = origRender
		setTUIUnmountFn = origSetUnmount
		enableSigintHandlerFn = origEnableSigint
		detectCapabilitiesFn = origDetect
		areAmbiguousCharactersWideFn = origAmbiguous
		setAmbiguousCharactersWideFn = origSetAmbiguous
		shouldDisableLineWrappingFn = origDisableWrap
		disableLineWrappingFn = origDisableFn
		enableLineWrappingFn = origEnableFn
	})
	isHeadlessModeFn = func() bool { return false }
	isTTYlessFn = func() bool { return false }
	initializeServicesFn = func(opts coreservices.ServiceInitOptions) error { return nil }
}

func TestStartTUIChatThemeProbeOrdering(t *testing.T) {
	restoreUIHooks(t)

	order := []string{}
	probeCalls := 0
	renderCalls := 0
	probeTerminalIsDarkFn = func(stdin *os.File, stdout io.Writer) bool {
		order = append(order, "probe")
		probeCalls++
		return true
	}
	_ = probeTerminalIsDarkFn
	detectedTerminalIsDarkFn = func() (bool, bool) { return false, false }
	setDetectedTerminalIsDarkFn = func(bool) {}
	alternateScreenEnabledFn = func() bool { return false }
	enterAlternateScreenFn = func() {}
	leaveAlternateScreenFn = func() {}
	setTUIUnmountFn = func(func()) {}
	enableSigintHandlerFn = func() {}
	renderGuardedTUIFn = func(node any, options TUIRenderOptions) (*TUIView, error) {
		order = append(order, "render")
		renderCalls++
		return &TUIView{Unmount: func() {}}, nil
	}

	view, err := StartTUIChat(StartTUIChatOptions{SkipOnboarding: true, CustomStdin: os.Stdin})
	if err != nil {
		t.Fatalf("start failed: %v", err)
	}
	defer view.Unmount()

	if probeCalls != 1 {
		t.Fatalf("probe calls: got %d", probeCalls)
	}
	if renderCalls != 1 {
		t.Fatalf("render calls: got %d", renderCalls)
	}
	if strings.Join(order, ",") != "probe,render" {
		t.Fatalf("order: got %v", order)
	}
}

func TestStartTUIChatRenderError(t *testing.T) {
	restoreUIHooks(t)
	detectedTerminalIsDarkFn = func() (bool, bool) { return false, false }
	setDetectedTerminalIsDarkFn = func(bool) {}
	alternateScreenEnabledFn = func() bool { return false }
	unmountRegistered := false
	setTUIUnmountFn = func(func()) { unmountRegistered = true }
	enableSigintHandlerFn = func() {}
	renderGuardedTUIFn = func(node any, options TUIRenderOptions) (*TUIView, error) {
		return nil, errors.New("render failed")
	}

	_, err := StartTUIChat(StartTUIChatOptions{SkipOnboarding: true, CustomStdin: os.Stdin})
	if err == nil || err.Error() != "render failed" {
		t.Fatalf("expected render error, got %v", err)
	}
	if unmountRegistered {
		t.Fatal("unmount must not be registered when render fails")
	}
}

func TestStartTUIChatDiagnosticsRouting(t *testing.T) {
	// TS 版验证 console.debug/console.error/process.stderr 的诊断被导向日志而不是输入框。
	// Go 侧没有 patchConsole（Ink 概念）；对应职责在 19 批的 tuiOutput 落盘后测试。
	t.Skip("Go 侧无 Ink patchConsole 等价物；诊断路由由 19 批 tuiOutput 负责")
}
