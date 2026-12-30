// Hook 处理器类型分发守卫测试：executeHandler 里的每个声明类型都必须落到对应实现。
//
// 来源：extensions/cli/src/hooks/handlerTypesDispatch.test.ts
package hooks

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"
)

// declaredHandlerTypes 是 HookHandler 契约里的处理器类型。
// TS 从 types.ts 的联合类型字面量读取；Go 用单一结构体承载 JSON，
// 没有可解析的联合声明，因此把契约清单留在这里，新增类型必须同时补上分发与实现。
var declaredHandlerTypes = func() []string {
	types := []string{"command", "http", "prompt", "agent"}
	sort.Strings(types)
	return types
}()

// handlerImplementationName 是类型对应的 execute<Name>Hook 函数后缀。
var handlerImplementationName = map[string]string{
	"command": "Command",
	"http":    "HTTP",
	"prompt":  "Prompt",
	"agent":   "Agent",
}

func hookCoreDir(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate test file")
	}
	return filepath.Join(filepath.Dir(file), "..", "..", "core", "hooks")
}

// executeHandlerBody 截出 executeHandler 函数体的花括号内容。
func executeHandlerBody(runner string) string {
	start := strings.Index(runner, "func executeHandler(")
	if start < 0 {
		return ""
	}
	open := strings.Index(runner[start:], "{")
	if open < 0 {
		return ""
	}
	open += start
	depth := 0
	for closeIdx := open; closeIdx < len(runner); closeIdx++ {
		switch runner[closeIdx] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return runner[open:closeIdx]
			}
		}
	}
	return ""
}

func TestHandlerTypesDispatchReadsTheDispatchBody(t *testing.T) {
	coreDir := hookCoreDir(t)
	raw, err := os.ReadFile(filepath.Join(coreDir, "hook_runner.go"))
	if err != nil {
		t.Fatalf("read hook_runner.go: %v", err)
	}
	body := executeHandlerBody(string(raw))
	if len(body) <= 100 {
		t.Fatalf("executeHandler body length = %d, want > 100", len(body))
	}
	if len(declaredHandlerTypes) < 4 {
		t.Fatalf("declared handler types = %v, want at least 4", declaredHandlerTypes)
	}
}

func TestHandlerTypesDispatchEveryDeclaredType(t *testing.T) {
	coreDir := hookCoreDir(t)
	raw, err := os.ReadFile(filepath.Join(coreDir, "hook_runner.go"))
	if err != nil {
		t.Fatalf("read hook_runner.go: %v", err)
	}
	runner := string(raw)
	body := executeHandlerBody(runner)

	undispatched := make([]string, 0)
	for _, handlerType := range declaredHandlerTypes {
		label, ok := handlerImplementationName[handlerType]
		if !ok {
			undispatched = append(undispatched, handlerType)
			continue
		}
		reachesIt := regexp.MustCompile(`case "` + handlerType + `":[\s\S]{0,160}execute` + label + `Hook\(`).MatchString(body)
		implemented := regexp.MustCompile(`func\s+execute` + label + `Hook\b`).MatchString(runner)
		if !reachesIt || !implemented {
			undispatched = append(undispatched, handlerType)
		}
	}
	if len(undispatched) > 0 {
		t.Fatalf("handler types not dispatched to an implementation: %v", undispatched)
	}
}
