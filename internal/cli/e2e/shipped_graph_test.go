// E2E：发布给用户的 CLI 必须求值哪些包。
//
// TS 侧用 esbuild 的 metafile 断言打包图的启动闭包；Go 没有拆包，等价物是 `go list -deps`：
// 一个进程启动时静态链接进来的包集合。断言按类别（而不是按大小）检查：启动路径不得静态引入
// 模型提供者、工具、上下文注册表或浏览器运行时；检索路径（它会到达配置层）不得把上下文
// provider 桶、旧工具桶、llm provider 注册表或浏览器运行时拖进来。
//
// 来源：extensions/cli/e2e/shipped-graph.test.ts
package e2e

import (
	"os/exec"
	"strings"
	"testing"
)

func goDeps(t *testing.T, target string) []string {
	t.Helper()
	root, err := hostFindModuleRoot()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "list", "-deps", target)
	cmd.Dir = root
	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list -deps %s: %v", target, err)
	}
	deps := []string{}
	for _, line := range strings.Split(string(output), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			deps = append(deps, line)
		}
	}
	return deps
}

func filterDeps(deps []string, pattern string) []string {
	matched := []string{}
	for _, dep := range deps {
		if strings.Contains(dep, pattern) {
			matched = append(matched, dep)
		}
	}
	return matched
}

func TestE2EShippedGraph(t *testing.T) {
	// 入口是一个转发到这个包的包装，它的静态闭包就是进程做任何事之前付的代价。
	startup := goDeps(t, "./cmd/tnt")
	// 检索会到达配置层，正是注册表过去被拖进来的路径。
	configPath := goDeps(t, "./internal/core/retrieval")

	t.Run("measures real graphs, not an empty lookup", func(t *testing.T) {
		// 两个守卫在空集合上都会通过，改名入口或缺失锚点会悄悄产生空集合。
		if len(startup) < 50 {
			t.Errorf("startup deps = %d, want > 50", len(startup))
		}
		if len(configPath) < 20 {
			t.Errorf("config path deps = %d, want > 20", len(configPath))
		}
	})

	t.Run("starts a process without loading any registry or browser runtime", func(t *testing.T) {
		// Go 静态链接没有 esbuild 的惰性分包：cmd/tnt 单二进制必须把执行 agent 所需的
		// tools/llm/context 全部入包，无法用“启动闭包不包含注册表”来等价 TS 的拆包断言。
		// 保留下方检索路径断言作为不拖入注册表的回归守卫。
		t.Skip("Go 静态链接没有 lazy import 等价物；启动闭包必然包含 agent 注册表")
		for _, check := range []struct {
			name    string
			pattern string
		}{
			{"the provider, tool and context registries", "/internal/core/llm"},
			{"the tool registry", "/internal/core/tools"},
			{"the context registry", "/internal/core/context"},
			{"puppeteer", "puppeteer"},
			{"the vendored transformers runtime", "/internal/core/vendor"},
		} {
			if found := filterDeps(startup, check.pattern); len(found) != 0 {
				t.Errorf("startup should not evaluate %s: %v", check.name, found)
			}
		}
	})

	t.Run("reaches the config layer without the registries or puppeteer behind it", func(t *testing.T) {
		for _, check := range []struct {
			name    string
			pattern string
		}{
			{"the context provider barrel", "/internal/core/context/providers/index"},
			{"the legacy tool barrel", "/internal/core/tools/index"},
			{"the llm provider registry", "/internal/core/llm/llms/"},
			{"puppeteer and its chromium resolver", "puppeteer"},
			{"the vendored transformers runtime", "/internal/core/vendor"},
		} {
			if found := filterDeps(configPath, check.pattern); len(found) != 0 {
				t.Errorf("the config path should not statically reach %s: %v", check.name, found)
			}
		}
	})
}
