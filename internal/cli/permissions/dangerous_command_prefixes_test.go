// 危险 allow 前缀表与判定：解释器、包运行器、shell、包装程序都必须让 allow 规则失效。
// 来源：extensions/cli/src/permissions/dangerousCommandPrefixes.test.ts
package permissions

import "testing"

func TestDangerousAllowPrefixesFloor(t *testing.T) {
	// 下限：空表会让下面每个拒绝用例因错误原因失败、每个允许用例因错误原因通过。
	if len(DangerousAllowPrefixes) < 25 {
		t.Fatalf("len(DangerousAllowPrefixes) = %d, want >= 25", len(DangerousAllowPrefixes))
	}
}

func TestHasDangerousAllowPrefixFlagsDangerousCommands(t *testing.T) {
	// 第二列是前缀的人类可读标签，与 TS 用例表一致。
	cases := []struct {
		command string
		prefix  string
	}{
		{"python3 -c 'print(1)'", "python3"},
		{"node -e 'process.exit(0)'", "node"},
		{"deno run mod.ts", "deno"},
		{"tsx script.ts", "tsx"},
		{"ruby -e 'puts 1'", "ruby"},
		{"perl -e 'print 1'", "perl"},
		{"php -r 'echo 1;'", "php"},
		{"Rscript analysis.R", "Rscript"},
		{"npx some-cli", "npx"},
		{"bunx some-cli", "bunx"},
		{"pnpm dlx some-cli", "pnpm dlx"},
		{"yarn dlx some-cli", "yarn dlx"},
		{"pipx run tool", "pipx run"},
		{"uvx tool", "uvx"},
		{"npm run postinstall", "npm run"},
		{"pnpm run build", "pnpm run"},
		{"yarn run build", "yarn run"},
		{"bun run build", "bun run"},
		{"bash -lc 'ls'", "bash"},
		{"sh -c 'ls'", "sh"},
		{"zsh -c 'ls'", "zsh"},
		{"fish -c 'ls'", "fish"},
		{"powershell -Command ls", "powershell"},
		{"pwsh -c ls", "pwsh"},
		{"eval 'ls'", "eval"},
		{"exec bash", "exec"},
		{"env FOO=1 python3 tool.py", "env"},
		{"xargs rm", "xargs"},
		{"nohup server", "nohup"},
		{"timeout 5 npm test", "timeout"},
		{"watch ls", "watch"},
		{"busybox sh", "busybox"},
		{"sudo ls", "sudo"},
		{"su -c ls", "su"},
		{"ssh host ls", "ssh"},
		{"scp file host:", "scp"},
		{"rsync -a src/ host:", "rsync"},
		{"curl https://example.com", "curl"},
		{"wget https://example.com/file", "wget"},
		{"nc host 22", "nc"},
	}
	for _, tc := range cases {
		if !HasDangerousAllowPrefix(tc.command) {
			t.Errorf("HasDangerousAllowPrefix(%q [%s]) = false, want true", tc.command, tc.prefix)
		}
	}
}

func TestHasDangerousAllowPrefixTellsRunnerFromPackageManager(t *testing.T) {
	if HasDangerousAllowPrefix("npm install pkg") {
		t.Error("npm install pkg should not be dangerous")
	}
	if HasDangerousAllowPrefix("pnpm install") {
		t.Error("pnpm install should not be dangerous")
	}
	if !HasDangerousAllowPrefix("su") {
		t.Error("su should be dangerous")
	}
	if !HasDangerousAllowPrefix("sudo ls") {
		t.Error("sudo ls should be dangerous")
	}
}

func TestHasDangerousAllowPrefixKeepsOrdinaryCommandsAlone(t *testing.T) {
	for _, command := range []string{
		"ls -la",
		"git status",
		"git commit -m 'test'",
		"npm install pkg",
		"npm test",
		"make test",
		"rm file.txt",
		"echo hello",
	} {
		if HasDangerousAllowPrefix(command) {
			t.Errorf("HasDangerousAllowPrefix(%q) = true, want false", command)
		}
	}
}

func TestHasDangerousAllowPrefixLooksPastAssignmentsAndDirectory(t *testing.T) {
	cases := []struct {
		command string
		want    bool
	}{
		{"FOO=1 BAR=2 python3 tool.py", true},
		{"/usr/bin/python3 tool.py", true},
		{`C:\\Python\\python.exe tool.py`, true},
		{`"python3" tool.py`, true},
		{"FOO=1 BAR=2", false},
	}
	for _, tc := range cases {
		if got := HasDangerousAllowPrefix(tc.command); got != tc.want {
			t.Errorf("HasDangerousAllowPrefix(%q) = %v, want %v", tc.command, got, tc.want)
		}
	}
}

func TestHasDangerousAllowPrefixJudgesEveryChainSegment(t *testing.T) {
	cases := []struct {
		command string
		want    bool
	}{
		{"ls && python3 tool.py", true},
		{"echo hi | bash", true},
		{"ls; node tool.js", true},
		{"ls\npython3 tool.py", true},
		{"ls && pwd", false},
	}
	for _, tc := range cases {
		if got := HasDangerousAllowPrefix(tc.command); got != tc.want {
			t.Errorf("HasDangerousAllowPrefix(%q) = %v, want %v", tc.command, got, tc.want)
		}
	}
}

func TestHasDangerousAllowPrefixHandlesMissingCommand(t *testing.T) {
	for _, input := range []any{nil, "", "   ", 42} {
		if HasDangerousAllowPrefix(input) {
			t.Errorf("HasDangerousAllowPrefix(%#v) = true, want false", input)
		}
	}
}
