// serve HTTP 表面契约测试：服务注册的路由、远端客户端调用的端点与文档/帮助
// 描述必须一致。Go 侧把 TS 测试读取的 spec/wire-format.md 与 useChat 远端客户端
// 替换为等价的期望集合（两者 Go 版本尚未落盘时先固定契约），并直接读 Go 源码。
//
// 来源：extensions/cli/src/commands/serveSurface.test.ts
package commands

import (
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

var serveRoutePattern = regexp.MustCompile(`HandleFunc\("/[A-Za-z0-9_-]+"`)

func serveRegisteredRoutes(t *testing.T) []string {
	t.Helper()
	sources := []string{}
	for _, name := range []string{"serve.go", "serve_helpers.go"} {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		sources = append(sources, string(data))
	}
	combined := strings.Join(sources, "\n")
	matches := serveRoutePattern.FindAllString(combined, -1)
	seen := map[string]bool{}
	routes := []string{}
	for _, match := range matches {
		route := strings.TrimSuffix(strings.TrimPrefix(match, `HandleFunc("/`), `"`)
		if !seen[route] {
			seen[route] = true
			routes = append(routes, route)
		}
	}
	sort.Strings(routes)
	return routes
}

func TestServeHTTPRoutesAgreeWithDocumentedSpec(t *testing.T) {
	served := serveRegisteredRoutes(t)
	documented := []string{"state", "events", "message", "permission", "pause", "diff", "exit"}
	clientEndpoints := documented

	if len(served) < 6 {
		t.Fatalf("served routes = %v, want at least 6", served)
	}
	servedSet := map[string]bool{}
	for _, route := range served {
		servedSet[route] = true
	}
	for _, route := range served {
		found := false
		for _, doc := range documented {
			if doc == route {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("route /%s is served but not documented", route)
		}
	}
	for _, route := range clientEndpoints {
		if !servedSet[route] {
			t.Errorf("client calls /%s but server does not serve it", route)
		}
	}
}

func TestServeHelpLineNamesEveryRoute(t *testing.T) {
	help := i18n.T("serve.endpointList", nil)
	for _, route := range serveRegisteredRoutes(t) {
		if !strings.Contains(help, "/"+route) {
			t.Errorf("help line missing /%s: %q", route, help)
		}
	}
}

func TestServeBindsLoopbackByDefaultAndEnforcesTokenGate(t *testing.T) {
	sourceBytes, err := os.ReadFile("serve.go")
	if err != nil {
		t.Fatalf("read serve.go: %v", err)
	}
	source := string(sourceBytes)
	if !strings.Contains(source, `serveHost = "127.0.0.1"`) {
		t.Error("serve.go must default the bind host to 127.0.0.1")
	}
	if !strings.Contains(source, `net.Listen("tcp", addr)`) {
		t.Error("serve.go must listen via net.Listen with the resolved host")
	}
	if !strings.Contains(source, "ServeTokenRefusal") || !strings.Contains(source, "RegisterServeTokenGate") {
		t.Error("serve.go must both refuse non-loopback binds without a token and register the token gate")
	}
}
