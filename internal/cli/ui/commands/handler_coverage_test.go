// 用户看到的命令列表与分发器查询的处理器表在两个地方构建，可能以两种方式不一致：
// 内置命令没有处理器（名字被展示但敲下去没反应），或处理器没有内置命令
// （能用但不在帮助里出现）。两个集合都从运行中的模块读取，检查实际分发行为。
//
// 来源：extensions/cli/src/ui/commands/handlerCoverage.test.ts
package commands

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/ui/commands/handlers"
)

func handlerCoverageHandlerNames() map[string]struct{} {
	names := map[string]struct{}{}
	for name := range handlers.CreateCommandHandlers() {
		names[name] = struct{}{}
	}
	return names
}

func builtinSlashCommandNames201() []string {
	names := make([]string, 0, len(BuiltinSlashCommands))
	for _, command := range BuiltinSlashCommands {
		names = append(names, command.Name)
	}
	return names
}

func contains201(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func TestHandlerCoverageKeepsJetBrainsUnderIdeOnly(t *testing.T) {
	builtinNames := builtinSlashCommandNames201()
	handlerNames := handlerCoverageHandlerNames()

	if !contains201(builtinNames, "ide") {
		t.Fatal("builtin commands missing ide")
	}
	if contains201(builtinNames, "idea") {
		t.Fatal("builtin commands should not contain idea")
	}
	if _, ok := handlerNames["ide"]; !ok {
		t.Fatal("handlers missing ide")
	}
	if _, ok := handlerNames["idea"]; ok {
		t.Fatal("handlers should not contain idea")
	}
}

func TestHandlerCoverageHandlesEveryAdvertisedCommand(t *testing.T) {
	builtinNames := builtinSlashCommandNames201()
	handlerNames := handlerCoverageHandlerNames()

	unhandled := []string{}
	for _, name := range builtinNames {
		if _, ok := handlerNames[name]; !ok {
			unhandled = append(unhandled, name)
		}
	}
	if len(unhandled) > 0 {
		t.Fatalf("builtin commands without handler: %v", unhandled)
	}
}

func TestHandlerCoverageKeepsWorkingCommandsDocumented(t *testing.T) {
	builtinNames := builtinSlashCommandNames201()
	handlerNames := handlerCoverageHandlerNames()

	extra := []string{}
	for name := range handlerNames {
		if !contains201(builtinNames, name) {
			extra = append(extra, name)
		}
	}
	if len(extra) > 0 {
		t.Fatalf("handlers not advertised in builtin list: %v", extra)
	}
}

func TestHandlerCoverageReadsBothSets(t *testing.T) {
	if len(BuiltinSlashCommands) <= 20 {
		t.Fatalf("expected >20 builtin commands, got %d", len(BuiltinSlashCommands))
	}
	if len(handlers.CreateCommandHandlers()) <= 20 {
		t.Fatalf("expected >20 handlers, got %d", len(handlers.CreateCommandHandlers()))
	}
}
