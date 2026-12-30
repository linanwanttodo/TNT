// 命令注册表测试（对应 core/commands/registry/registry.vitest.ts）。
//
// 来源：core/commands/registry/registry.vitest.ts
package registry

import (
	"reflect"
	"testing"
)

func descriptor(name string, configure ...func(*CommandDescriptor)) CommandDescriptor {
	d := CommandDescriptor{Name: name, Kind: CommandKindSystem, Source: CommandSourceBuiltin}
	for _, apply := range configure {
		apply(&d)
	}
	return d
}

func intPtr(v int) *int { return &v }

func TestCreateCommandRegistryKeepsFirstClaimAndReportsConflicts(t *testing.T) {
	builtinDesc := descriptor("compact")
	pluginDesc := descriptor("compact", func(d *CommandDescriptor) { d.Source = "plugin" })
	registry := CreateCommandRegistry([]CommandContribution{
		{Source: "builtin", Commands: []CommandDescriptor{builtinDesc}},
		{Source: "plugin", Commands: []CommandDescriptor{pluginDesc}},
	})

	if !reflect.DeepEqual(registry.Commands, []CommandDescriptor{builtinDesc}) {
		t.Fatalf("commands = %+v", registry.Commands)
	}
	got, ok := registry.Get("compact")
	if !ok || got.Name != "compact" {
		t.Fatalf("get(compact) = %+v, %v", got, ok)
	}
	wantConflicts := []CommandConflict{{Name: "compact", Winner: builtinDesc, Losers: []CommandDescriptor{pluginDesc}}}
	if !reflect.DeepEqual(registry.Conflicts, wantConflicts) {
		t.Fatalf("conflicts = %+v", registry.Conflicts)
	}
}

func TestCreateCommandRegistryCaseInsensitive(t *testing.T) {
	registry := CreateCommandRegistry([]CommandContribution{
		{Source: "builtin", Commands: []CommandDescriptor{descriptor("Init")}},
		{Source: "custom", Commands: []CommandDescriptor{descriptor("init", func(d *CommandDescriptor) { d.Source = "custom" })}},
	})
	if len(registry.Commands) != 1 || registry.Commands[0].Name != "Init" {
		t.Fatalf("commands = %+v", registry.Commands)
	}
	if got, ok := registry.Get("INIT"); !ok || got.Name != "Init" {
		t.Fatalf("get(INIT) = %+v, %v", got, ok)
	}
	if got, ok := registry.Get("/init"); !ok || got.Name != "Init" {
		t.Fatalf("get(/init) = %+v, %v", got, ok)
	}
	if registry.Conflicts[0].Name != "init" {
		t.Fatalf("conflict name = %q", registry.Conflicts[0].Name)
	}
}

func TestCreateCommandRegistryAliasOccupiesName(t *testing.T) {
	resume := descriptor("resume", func(d *CommandDescriptor) { d.Aliases = []string{"sessions"} })
	squatter := descriptor("sessions", func(d *CommandDescriptor) { d.Source = "skill" })
	registry := CreateCommandRegistry([]CommandContribution{
		{Source: "builtin", Commands: []CommandDescriptor{resume}},
		{Source: "skill", Commands: []CommandDescriptor{squatter}},
	})
	if got, ok := registry.Get("sessions"); !ok || got.Name != "resume" {
		t.Fatalf("get(sessions) = %+v, %v", got, ok)
	}
	if len(registry.Commands) != 1 || registry.Commands[0].Name != "resume" {
		t.Fatalf("commands = %+v", registry.Commands)
	}
	want := []CommandConflict{{Name: "sessions", Winner: resume, Losers: []CommandDescriptor{squatter}}}
	if !reflect.DeepEqual(registry.Conflicts, want) {
		t.Fatalf("conflicts = %+v", registry.Conflicts)
	}
}

func TestCreateCommandRegistryRejectsCollidingAlias(t *testing.T) {
	clear := descriptor("clear")
	newcomer := descriptor("wipe", func(d *CommandDescriptor) {
		d.Source = "local"
		d.Aliases = []string{"clear"}
	})
	registry := CreateCommandRegistry([]CommandContribution{
		{Source: "builtin", Commands: []CommandDescriptor{clear}},
		{Source: "local", Commands: []CommandDescriptor{newcomer}},
	})
	if len(registry.Commands) != 1 || registry.Commands[0].Name != "clear" {
		t.Fatalf("commands = %+v", registry.Commands)
	}
	if _, ok := registry.Get("wipe"); ok {
		t.Fatal("wipe should not be registered")
	}
	want := []CommandConflict{{Name: "clear", Winner: clear, Losers: []CommandDescriptor{newcomer}}}
	if !reflect.DeepEqual(registry.Conflicts, want) {
		t.Fatalf("conflicts = %+v", registry.Conflicts)
	}
}

func TestCreateCommandRegistryIgnoresRepeatedAliasOnSameCommand(t *testing.T) {
	registry := CreateCommandRegistry([]CommandContribution{{
		Source: "builtin",
		Commands: []CommandDescriptor{
			descriptor("resume", func(d *CommandDescriptor) {
				d.Aliases = []string{"Resume", "sessions", "sessions"}
			}),
		},
	}})
	if len(registry.Commands) != 1 || len(registry.Conflicts) != 0 {
		t.Fatalf("commands=%d conflicts=%d", len(registry.Commands), len(registry.Conflicts))
	}
}

func commandNames(commands []CommandDescriptor) []string {
	names := make([]string, len(commands))
	for i, command := range commands {
		names[i] = command.Name
	}
	return names
}

func TestCreateCommandRegistryFiltersBySurface(t *testing.T) {
	registry := CreateCommandRegistry([]CommandContribution{
		{Source: "builtin", Commands: BuiltinCommandDescriptors},
	})
	vscodeNames := commandNames(registry.ListForSurface("vscode"))
	cliNames := commandNames(registry.ListForSurface("cli"))
	for _, name := range []string{"ide", "exit", "theme"} {
		if contains(vscodeNames, name) {
			t.Fatalf("vscode should not contain %q", name)
		}
	}
	if !contains(vscodeNames, "help") {
		t.Fatal("vscode should contain help")
	}
	for _, name := range []string{"ide", "exit", "theme"} {
		if !contains(cliNames, name) {
			t.Fatalf("cli should contain %q", name)
		}
	}
	if len(cliNames) != len(BuiltinCommandDescriptors) {
		t.Fatalf("cli count = %d, want %d", len(cliNames), len(BuiltinCommandDescriptors))
	}
}

func contains(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func byName() map[string]CommandDescriptor {
	m := map[string]CommandDescriptor{}
	for _, command := range BuiltinCommandDescriptors {
		m[command.Name] = command
	}
	return m
}

func subNames(command CommandDescriptor) []string {
	names := make([]string, len(command.Subcommands))
	for i, sub := range command.Subcommands {
		names[i] = sub.Name
	}
	return names
}

func TestBuiltinDescriptorsCover55UniqueNames(t *testing.T) {
	if len(BuiltinCommandDescriptors) != 55 {
		t.Fatalf("builtin count = %d, want 55", len(BuiltinCommandDescriptors))
	}
	seen := map[string]bool{}
	for _, command := range BuiltinCommandDescriptors {
		if seen[command.Name] {
			t.Fatalf("duplicate builtin name %q", command.Name)
		}
		seen[command.Name] = true
		if command.Source != "builtin" || command.DescriptionKey == "" {
			t.Fatalf("command %q missing source/descriptionKey: %+v", command.Name, command)
		}
	}
}

func TestBuiltinDescriptorsMarkPromptCommands(t *testing.T) {
	names := []string{}
	for _, command := range BuiltinCommandDescriptors {
		if command.Kind == CommandKindPrompt {
			names = append(names, command.Name)
		}
	}
	if !reflect.DeepEqual(names, []string{"init", "import-skill"}) {
		t.Fatalf("prompt commands = %v", names)
	}
}

func TestBuiltinDescriptorsImmediateAndCliSurfaces(t *testing.T) {
	m := byName()
	if !m["clear"].Immediate {
		t.Fatal("clear should be immediate")
	}
	cliOnly := []string{"ide", "exit", "theme", "config", "vim", "debug", "usage", "lsp", "ssh"}
	for _, name := range cliOnly {
		if !reflect.DeepEqual(m[name].Surfaces, []string{"cli"}) {
			t.Fatalf("%s surfaces = %v, want [cli]", name, m[name].Surfaces)
		}
	}
	for _, command := range BuiltinCommandDescriptors {
		if !contains(cliOnly, command.Name) && command.Surfaces != nil {
			t.Fatalf("%s surfaces = %v, want nil", command.Name, command.Surfaces)
		}
	}
}

func TestBuiltinDescriptorsSubcommands(t *testing.T) {
	m := byName()
	if got := subNames(m["think"]); !reflect.DeepEqual(got, []string{"off", "low", "medium", "high", "xhigh", "max", "default"}) {
		t.Fatalf("think subcommands = %v", got)
	}
	if m["think"].Subcommands[3].DescriptionKey != "thought.level.high" {
		t.Fatalf("think high descriptionKey = %q", m["think"].Subcommands[3].DescriptionKey)
	}
	if got := subNames(m["mcp"]); !reflect.DeepEqual(got, []string{"list", "market", "search", "install", "remove", "enable", "disable"}) {
		t.Fatalf("mcp subcommands = %v", got)
	}
	if got := subNames(m["plugins"]); !reflect.DeepEqual(got, []string{"list", "install", "uninstall", "update", "search", "enable", "disable", "marketplace"}) {
		t.Fatalf("plugins subcommands = %v", got)
	}
	if got := subNames(m["meeting"]); !reflect.DeepEqual(got, []string{"status", "say", "review", "summary", "stop", "merge", "permissions"}) {
		t.Fatalf("meeting subcommands = %v", got)
	}
	if m["meeting"].Subcommands[0].DescriptionKey != "meeting.sub.status" {
		t.Fatalf("meeting status descriptionKey = %q", m["meeting"].Subcommands[0].DescriptionKey)
	}
	for _, name := range []string{"context", "permissions", "memory", "hooks", "skills", "agents"} {
		if m[name].Surfaces != nil {
			t.Fatalf("%s should be available on every surface", name)
		}
		if m[name].DescriptionKey != "cmd."+name {
			t.Fatalf("%s descriptionKey = %q", name, m[name].DescriptionKey)
		}
	}
	if m["config"].DescriptionKey != "cmd.config" {
		t.Fatalf("config descriptionKey = %q", m["config"].DescriptionKey)
	}
	if got := subNames(m["permissions"]); !reflect.DeepEqual(got, []string{"list", "add", "remove", "mode"}) {
		t.Fatalf("permissions subcommands = %v", got)
	}
	if got := subNames(m["config"]); !reflect.DeepEqual(got, []string{"list", "get", "set", "unset"}) {
		t.Fatalf("config subcommands = %v", got)
	}
	if got := subNames(m["hooks"]); !reflect.DeepEqual(got, []string{"list", "enable", "disable"}) {
		t.Fatalf("hooks subcommands = %v", got)
	}
	if got := subNames(m["skills"]); !reflect.DeepEqual(got, []string{"list", "enable", "disable"}) {
		t.Fatalf("skills subcommands = %v", got)
	}
	wantLanguage := []CommandSubcommand{{Name: "en"}, {Name: "zh-CN"}}
	if !reflect.DeepEqual(m["language"].Subcommands, wantLanguage) {
		t.Fatalf("language subcommands = %+v", m["language"].Subcommands)
	}
}

func TestRemoteDescriptors(t *testing.T) {
	if got := commandNames(RemoteCommandDescriptors); !reflect.DeepEqual(got, []string{"exit", "diff", "apply"}) {
		t.Fatalf("remote descriptors = %v", got)
	}
	for _, command := range RemoteCommandDescriptors {
		if command.Source != "remote" || command.Kind != CommandKindSystem ||
			len(command.Surfaces) != 1 || command.Surfaces[0] != "cli" {
			t.Fatalf("bad remote descriptor: %+v", command)
		}
	}
}

func filterNames(commands []CommandDescriptor, query string, limit *int) []string {
	return commandNames(FilterCommands(commands, query, limit))
}

func TestFilterCommandsRanksByMatchKind(t *testing.T) {
	commands := []CommandDescriptor{
		descriptor("reindex"),
		descriptor("resume", func(d *CommandDescriptor) { d.Aliases = []string{"sessions"} }),
		descriptor("rename"),
		descriptor("index"),
		descriptor("secret", func(d *CommandDescriptor) { d.Hidden = true }),
	}
	if got := filterNames(commands, "in", nil); !reflect.DeepEqual(got, []string{"index", "reindex"}) {
		t.Fatalf("filter in = %v", got)
	}
	if got := filterNames(commands, "re", nil); !reflect.DeepEqual(got, []string{"reindex", "resume", "rename"}) {
		t.Fatalf("filter re = %v", got)
	}
	if got := filterNames(commands, "sess", nil); !reflect.DeepEqual(got, []string{"resume"}) {
		t.Fatalf("filter sess = %v", got)
	}
	aliasCommands := []CommandDescriptor{
		descriptor("resume", func(d *CommandDescriptor) { d.Aliases = []string{"sessions"} }),
		descriptor("search"),
	}
	if got := filterNames(aliasCommands, "se", nil); !reflect.DeepEqual(got, []string{"search", "resume"}) {
		t.Fatalf("filter se = %v", got)
	}
}

func TestFilterCommandsHiddenAndLimit(t *testing.T) {
	commands := []CommandDescriptor{
		descriptor("reindex"),
		descriptor("resume", func(d *CommandDescriptor) { d.Aliases = []string{"sessions"} }),
		descriptor("rename"),
		descriptor("index"),
		descriptor("secret", func(d *CommandDescriptor) { d.Hidden = true }),
	}
	if got := FilterCommands(commands, "secret", nil); len(got) != 0 {
		t.Fatalf("hidden should not complete: %+v", got)
	}
	if got := filterNames(commands, "", nil); !reflect.DeepEqual(got, []string{"reindex", "resume", "rename", "index"}) {
		t.Fatalf("empty query = %v", got)
	}
	if got := FilterCommands(commands, "/", intPtr(2)); len(got) != 2 {
		t.Fatalf("limit 2 returned %d", len(got))
	}
	if got := filterNames(commands, "re", intPtr(1)); !reflect.DeepEqual(got, []string{"reindex"}) {
		t.Fatalf("limit 1 = %v", got)
	}
	if got := filterNames(commands, "/RE", nil); !reflect.DeepEqual(got, []string{"reindex", "resume", "rename"}) {
		t.Fatalf("case-insensitive query = %v", got)
	}
}

func TestParseSlashInputBasics(t *testing.T) {
	parsed := ParseSlashInput("/clear")
	want := &ParsedSlashInput{Name: "clear", NormalizedName: "clear", Args: []string{}, RawArgs: ""}
	if !reflect.DeepEqual(parsed, want) {
		t.Fatalf("parse '/clear' = %+v", parsed)
	}
	parsed = ParseSlashInput("/think high now")
	want = &ParsedSlashInput{Name: "think", NormalizedName: "think", Args: []string{"high", "now"}, RawArgs: "high now"}
	if !reflect.DeepEqual(parsed, want) {
		t.Fatalf("parse '/think high now' = %+v", parsed)
	}
}

func TestParseSlashInputCase(t *testing.T) {
	parsed := ParseSlashInput("/Init")
	if parsed.Name != "Init" || parsed.NormalizedName != "init" {
		t.Fatalf("parsed = %+v", parsed)
	}
}

func TestParseSlashInputQuotesAndEscapes(t *testing.T) {
	cases := []struct {
		input string
		args  []string
	}{
		{`/title "my session" draft`, []string{"my session", "draft"}},
		{`/title 'my session'`, []string{"my session"}},
		{`/title "say \"hi\""`, []string{`say "hi"`}},
		{`/title "unterminated`, []string{"unterminated"}},
		{`/title ""`, []string{""}},
		{`/import C:\path\file`, []string{`C:\path\file`}},
		{`/import C:\Users\me\my file.txt`, []string{`C:\Users\me\my`, "file.txt"}},
		{`/title my\ session`, []string{`my\`, "session"}},
		{`/import trailing\`, []string{`trailing\`}},
		{`/import "C:\path\file"`, []string{`C:\path\file`}},
		{`/title "a\\b"`, []string{`a\b`}},
		{`/title 'C:\path\file'`, []string{`C:\path\file`}},
	}
	for _, tc := range cases {
		parsed := ParseSlashInput(tc.input)
		if parsed == nil {
			t.Fatalf("parse %q returned nil", tc.input)
		}
		if !reflect.DeepEqual(parsed.Args, tc.args) {
			t.Fatalf("parse %q args = %#v, want %#v", tc.input, parsed.Args, tc.args)
		}
	}
}

func TestParseSlashInputReturnsNilForNonSlash(t *testing.T) {
	for _, input := range []string{"hello", " /clear", "run /clear", "", "/", "/ clear"} {
		if got := ParseSlashInput(input); got != nil {
			t.Fatalf("parse %q = %+v, want nil", input, got)
		}
	}
}

func TestParseSlashInputPathLike(t *testing.T) {
	parsed := ParseSlashInput("/usr/bin")
	if parsed == nil || parsed.Name != "usr" || parsed.NormalizedName != "usr" || parsed.RawArgs != "/bin" {
		t.Fatalf("parsed = %+v", parsed)
	}
	if got := ParseSlashInput("/my-plugin:deploy prod"); got == nil || got.Name != "my-plugin:deploy" {
		t.Fatalf("colon name parsed = %+v", got)
	}
}
