// 服务 hook 取出的生命周期处理器必须按事件逐个归还：只取不还会把闭包留在
// 已卸载的状态上，直到长会话耗完容器 50 个监听器的警告。
//
// 来源：extensions/cli/src/ui/hooks/useServiceSubscriptions.test.ts
package hooks

import (
	"os"
	"regexp"
	"testing"
)

var serviceHookEvents = []string{"loading", "ready", "error", "changed"}

func countServiceHandlers(source, method, event string) int {
	pattern := `container\.` + method + `\([^)]*:` + event + `"`
	return len(regexp.MustCompile(pattern).FindAllString(source, -1))
}

func TestServiceHookLifecycleHandlersAreReturnedPerEvent(t *testing.T) {
	source, err := os.ReadFile("use_service.go")
	if err != nil {
		t.Fatalf("read use_service.go: %v", err)
	}
	text := string(source)
	for _, event := range serviceHookEvents {
		taken := countServiceHandlers(text, "On", event)
		givenBack := countServiceHandlers(text, "Off", event)
		if taken == 0 {
			t.Fatalf("event %s: no On calls found", event)
		}
		if givenBack != taken {
			t.Fatalf("event %s: On=%d Off=%d, want equal", event, taken, givenBack)
		}
	}
}
