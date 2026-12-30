// 破坏性命令判定：硬重置、强清、强推等，以及工作区外 rm -rf 的升级。
// 来源：extensions/cli/src/permissions/destructiveCommands.test.ts
package permissions

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIsDestructiveCommandHardReset(t *testing.T) {
	for _, command := range []string{
		"git reset --hard",
		"git reset --hard HEAD~2",
		"git -C repo reset --hard",
		"FOO=1 git reset --hard",
		"/usr/bin/git reset --hard",
	} {
		if !IsDestructiveCommand(command) {
			t.Errorf("IsDestructiveCommand(%q) = false, want true", command)
		}
	}
	for _, command := range []string{"git reset", "git reset --soft HEAD~1"} {
		if IsDestructiveCommand(command) {
			t.Errorf("IsDestructiveCommand(%q) = true, want false", command)
		}
	}
}

func TestIsDestructiveCommandCheckoutDiscard(t *testing.T) {
	for _, command := range []string{
		"git checkout -- src/app.ts",
		"git checkout HEAD -- .",
		"git checkout .",
		"git checkout -f main",
	} {
		if !IsDestructiveCommand(command) {
			t.Errorf("IsDestructiveCommand(%q) = false, want true", command)
		}
	}
	for _, command := range []string{"git checkout main", "git checkout -b feature"} {
		if IsDestructiveCommand(command) {
			t.Errorf("IsDestructiveCommand(%q) = true, want false", command)
		}
	}
}

func TestIsDestructiveCommandForcedClean(t *testing.T) {
	for _, command := range []string{
		"git clean -fd",
		"git clean -f",
		"git clean -df",
		"git clean --force -d",
	} {
		if !IsDestructiveCommand(command) {
			t.Errorf("IsDestructiveCommand(%q) = false, want true", command)
		}
	}
	for _, command := range []string{"git clean -nfd", "git clean -d"} {
		if IsDestructiveCommand(command) {
			t.Errorf("IsDestructiveCommand(%q) = true, want false", command)
		}
	}
}

func TestIsDestructiveCommandRestore(t *testing.T) {
	for _, command := range []string{"git restore src/app.ts", "git restore --worktree ."} {
		if !IsDestructiveCommand(command) {
			t.Errorf("IsDestructiveCommand(%q) = false, want true", command)
		}
	}
	for _, command := range []string{"git restore --staged src/app.ts", "git restore -S src/app.ts"} {
		if IsDestructiveCommand(command) {
			t.Errorf("IsDestructiveCommand(%q) = true, want false", command)
		}
	}
}

func TestIsDestructiveCommandHistoryAndBranch(t *testing.T) {
	destructive := []string{
		"git branch -D old-work",
		"git stash drop",
		"git stash clear",
		"git push --force origin main",
		"git push -f origin main",
		"git push --force-with-lease origin main",
		"git filter-branch --all",
		"git reflog expire --expire=now --all",
		"git gc --prune=now",
	}
	for _, command := range destructive {
		if !IsDestructiveCommand(command) {
			t.Errorf("IsDestructiveCommand(%q) = false, want true", command)
		}
	}
	for _, command := range []string{"git branch -d old-work", "git push origin main"} {
		if IsDestructiveCommand(command) {
			t.Errorf("IsDestructiveCommand(%q) = true, want false", command)
		}
	}
}

func TestIsDestructiveCommandForcedRecursiveRemovalOutside(t *testing.T) {
	outside := filepath.Join(os.TempDir(), "tnt-destructive-outside", "file")
	for _, command := range []string{
		"rm -rf " + outside,
		"rm -rf ..",
		"rm -rf .",
		"rm -r -f " + outside,
		"rm --recursive --force ../elsewhere",
		"rm -rf $HOME/build",
	} {
		if !IsDestructiveCommand(command) {
			t.Errorf("IsDestructiveCommand(%q) = false, want true", command)
		}
	}
	for _, command := range []string{
		"rm -rf node_modules",
		"rm -rf dist cache",
		"rm -r " + outside,
		"rm -f " + outside,
	} {
		if IsDestructiveCommand(command) {
			t.Errorf("IsDestructiveCommand(%q) = true, want false", command)
		}
	}
}

func TestIsDestructiveCommandJudgesChains(t *testing.T) {
	if !IsDestructiveCommand("ls && git reset --hard") {
		t.Error("chain with reset should be destructive")
	}
	if !IsDestructiveCommand("echo hi; git clean -fd") {
		t.Error("chain with clean should be destructive")
	}
	if IsDestructiveCommand("ls && git status") {
		t.Error("ordinary chain should not be destructive")
	}
}

func TestIsDestructiveCommandLeavesOrdinaryCommands(t *testing.T) {
	for _, command := range []string{
		"ls -la",
		"git status",
		"git diff",
		"git commit -m 'test'",
		"git add .",
		"npm install pkg",
		"npm test",
		"echo hello",
	} {
		if IsDestructiveCommand(command) {
			t.Errorf("IsDestructiveCommand(%q) = true, want false", command)
		}
	}
	if IsDestructiveCommand(nil) || IsDestructiveCommand("") {
		t.Error("nil/empty command must not be destructive")
	}
}

func TestIsDestructiveCallOnlyReadsShellTool(t *testing.T) {
	if !IsDestructiveCall("Bash", map[string]any{"command": "git reset --hard"}) {
		t.Error("Bash reset should be destructive")
	}
	if IsDestructiveCall("Search", map[string]any{"command": "git reset --hard"}) {
		t.Error("Search should not be destructive")
	}
	if IsDestructiveCall("Bash", map[string]any{}) {
		t.Error("Bash without command should not be destructive")
	}
}
