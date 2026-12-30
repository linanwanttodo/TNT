// 服务依赖图无环且可全部解析。
// 来源：extensions/cli/src/services/circular-dependencies.test.ts
package services

import (
	"strings"
	"testing"

	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func TestServiceCircularDependencies(t *testing.T) {
	writeMinimalConfig(t)
	swapServiceContainer(t)

	dependencies := map[string][]string{}
	originalHook := serviceRegistrationHook
	serviceRegistrationHook = func(name string, deps []string) {
		dependencies[name] = append([]string{}, deps...)
	}
	t.Cleanup(func() { serviceRegistrationHook = originalHook })

	// 初始化失败无妨：只需要真实注册的依赖表。
	_ = InitializeServices(coreservices.ServiceInitOptions{Headless: true})

	cycle := detectCircularDependencies(dependencies)
	if len(cycle) > 0 {
		t.Fatalf("Circular dependency detected: %s", strings.Join(cycle, " -> "))
	}

	// 同时验证所有服务理论上可按依赖顺序解析。
	if !canResolveAll(dependencies) {
		t.Fatalf("not all services can be resolved")
	}
}

func detectCircularDependencies(dependencies map[string][]string) []string {
	visited := map[string]bool{}
	recStack := map[string]bool{}
	var cycle []string

	var hasCycle func(node string, path []string) bool
	hasCycle = func(node string, path []string) bool {
		if recStack[node] {
			cycleStart := 0
			for index, item := range path {
				if item == node {
					cycleStart = index
					break
				}
			}
			cycle = append(cycle, path[cycleStart:]...)
			cycle = append(cycle, node)
			return true
		}
		if visited[node] {
			return false
		}
		visited[node] = true
		recStack[node] = true
		for _, dep := range dependencies[node] {
			if hasCycle(dep, append(path, node)) {
				return true
			}
		}
		delete(recStack, node)
		return false
	}

	for service := range dependencies {
		if !visited[service] && hasCycle(service, nil) {
			return cycle
		}
	}
	return nil
}

func canResolveAll(dependencies map[string][]string) bool {
	resolved := map[string]bool{}
	maxIterations := len(dependencies) * 2
	iterations := 0
	for len(resolved) < len(dependencies) && iterations < maxIterations {
		for service, deps := range dependencies {
			if resolved[service] {
				continue
			}
			allResolved := true
			for _, dep := range deps {
				if !resolved[dep] {
					allResolved = false
					break
				}
			}
			if allResolved {
				resolved[service] = true
			}
		}
		iterations++
	}
	return len(resolved) == len(dependencies)
}
