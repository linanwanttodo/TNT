// 只读命令识别与计划模式下的只读强制：可写命令被拒绝并附带解释。
// 来源：extensions/cli/src/permissions/readOnlyCommand.test.ts
package permissions

import (
	"testing"

	coreperm "github.com/linanwanttodo/TNT/internal/core/permissions"
)

func TestIsReadOnlyCommandAcceptsInspection(t *testing.T) {
	readOnly := []string{
		"git status",
		"git log --oneline -5",
		"git diff HEAD~1",
		"git branch -a",
		"git remote -v",
		"git config --get user.email",
		"git stash list",
		"git show HEAD",
		"ls -la",
		"cat package.json",
		"rg -n handler src",
		"grep -rn bar .",
		"find src -name '*.ts'",
		"wc -l README.md",
		"head -20 file.txt",
		"tail -5 file.txt",
		"sed -n 1,10p file.txt",
		"sort -u file.txt",
		"jq . package.json",
		"npm ls",
		"npm --version",
		"pnpm outdated",
		"yarn list",
		"CI=1 git status",
		"/usr/bin/git status",
	}
	for _, command := range readOnly {
		if !IsReadOnlyCommand(command) {
			t.Errorf("IsReadOnlyCommand(%q) = false, want true", command)
		}
	}
}

func TestIsReadOnlyCommandRejectsWriters(t *testing.T) {
	writers := []string{
		"rm -rf src",
		"git commit -m x",
		"git push",
		"git checkout main",
		"git branch -D feature",
		"git tag -a v1 -m release",
		"git stash pop",
		"git worktree add ../x",
		"git config user.email a@b.c",
		"npm install",
		"pnpm add lodash",
		"yarn add chalk",
		"chmod +x script.sh",
		"mkdir -p out",
		"sed -i s/a/b/ file.txt",
		"sed -i.bak s/a/b/ file.txt",
		"find . -delete",
		"find . -exec rm {} +",
		"sort -o out.txt file.txt",
		"git diff --output=out.txt",
		"base64 -o out.b64 file.bin",
		"python -c print(1)",
		"node -e console.log(1)",
		"curl https://example.com",
		"sudo ls",
		"bash -c ls",
		"git",
	}
	for _, command := range writers {
		if IsReadOnlyCommand(command) {
			t.Errorf("IsReadOnlyCommand(%q) = true, want false", command)
		}
	}
}

func TestIsReadOnlyCommandRejectsShellOperators(t *testing.T) {
	for _, command := range []string{
		"echo hi > out.txt",
		"cat a >> b",
		"cat a | tee b",
		"ls && rm x",
		"ls; rm x",
		"ls $(pwd)",
		"ls `pwd`",
		"git status && git push",
		"cat file &",
	} {
		if IsReadOnlyCommand(command) {
			t.Errorf("IsReadOnlyCommand(%q) = true, want false", command)
		}
	}
}

func TestIsReadOnlyCommandTreatsMissingAsUnknown(t *testing.T) {
	for _, input := range []any{nil, "", "   ", "FOO=bar"} {
		if IsReadOnlyCommand(input) {
			t.Errorf("IsReadOnlyCommand(%#v) = true, want false", input)
		}
	}
}

func TestReadOnlyModeEnforcement(t *testing.T) {
	permissions := coreperm.ToolPermissions{Policies: coreperm.PlanModePolicies}

	allowed := CheckToolPermission(
		coreperm.ToolCallRequest{Name: "Bash", Arguments: map[string]any{"command": "git status"}},
		permissions,
	)
	if allowed.Permission != "allow" {
		t.Errorf("git status = %q, want allow", allowed.Permission)
	}

	refused := CheckToolPermission(
		coreperm.ToolCallRequest{Name: "Bash", Arguments: map[string]any{"command": "rm -rf src"}},
		permissions,
	)
	if refused.Permission != "exclude" {
		t.Errorf("rm -rf src = %q, want exclude", refused.Permission)
	}
	if refused.Reason != coreperm.ReadOnlyModeDenial {
		t.Errorf("reason = %q, want ReadOnlyModeDenial", refused.Reason)
	}

	noCommand := CheckToolPermission(
		coreperm.ToolCallRequest{Name: "Bash", Arguments: map[string]any{}},
		permissions,
	)
	if noCommand.Permission != "allow" {
		t.Errorf("Bash without command = %q, want allow", noCommand.Permission)
	}

	for _, tool := range []string{"Write", "Edit", "MultiEdit"} {
		result := CheckToolPermission(
			coreperm.ToolCallRequest{Name: tool, Arguments: map[string]any{"file_path": "x"}},
			permissions,
		)
		if result.Permission != "exclude" {
			t.Errorf("%s = %q, want exclude", tool, result.Permission)
		}
	}

	if got := CheckToolPermission(coreperm.ToolCallRequest{Name: "Read", Arguments: map[string]any{}}, permissions).Permission; got != "allow" {
		t.Errorf("Read = %q, want allow", got)
	}

	agentPolicies := coreperm.ToolPermissions{Policies: []coreperm.ToolPermissionPolicy{
		{Tool: "Bash", Permission: "ask"},
	}}
	if got := CheckToolPermission(
		coreperm.ToolCallRequest{Name: "Bash", Arguments: map[string]any{"command": "rm -rf src"}},
		agentPolicies,
	).Permission; got != "ask" {
		t.Errorf("agent-mode Bash = %q, want ask", got)
	}
}
