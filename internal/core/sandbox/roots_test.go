package sandbox

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

func TestWritableRootRegistry(t *testing.T) {
	workspace := t.TempDir()
	t.Cleanup(func() { ResetWritableRoots(workspace) })
	wa := filepath.Join(workspace, "a")
	if AddWritableRoot(workspace, wa) {
		t.Fatal("workspace-internal root must not be registered")
	}
	outside := t.TempDir()
	narrow := filepath.Join(outside, "nested")
	if !AddWritableRoot(workspace, narrow) {
		t.Fatal("outside root was not registered")
	}
	if AddWritableRoot(workspace, narrow) {
		t.Fatal("duplicate root must be rejected")
	}
	if AddWritableRoot(workspace, filepath.Join(narrow, "deeper")) {
		t.Fatal("root covered by an existing root must be rejected")
	}
	if !AddWritableRoot(workspace, outside) {
		t.Fatal("broader root should replace the narrower one")
	}
	roots := DynamicWritableRoots(workspace)
	if len(roots) != 1 || roots[0] != outside {
		t.Fatalf("roots = %v, want [%s]", roots, outside)
	}
}

func TestBuildSandboxArgsBindsDynamicWritableRoots(t *testing.T) {
	workspace := t.TempDir()
	outside := t.TempDir()
	policy := SandboxPolicy{
		Level:         SandboxLevelWorkspaceWrite,
		Workspace:     workspace,
		WritableRoots: []string{outside},
	}
	args := BuildSandboxArgs(policy, workspace)
	joined := strings.Join(args, "\x00")
	if !strings.Contains(joined, "--bind\x00"+outside+"\x00"+outside) {
		t.Fatalf("args do not bind writable root %s: %v", outside, args)
	}

	readOnly := policy
	readOnly.Level = SandboxLevelReadOnly
	if joinedReadOnly := strings.Join(BuildSandboxArgs(readOnly, workspace), "\x00"); strings.Contains(joinedReadOnly, outside) {
		t.Fatalf("read-only level must not bind extra writable roots: %v", readOnly)
	}
}

func TestSandboxPolicyFromEnvReadsRegisteredRoots(t *testing.T) {
	workspace := t.TempDir()
	outside := t.TempDir()
	t.Cleanup(func() { ResetWritableRoots(workspace) })
	AddWritableRoot(workspace, outside)
	ctx := util.RunInWorkspaceScope(context.Background(), workspace, func(ctx context.Context) context.Context { return ctx })
	policy := SandboxPolicyFromEnv(ctx)
	if len(policy.WritableRoots) != 1 || policy.WritableRoots[0] != outside {
		t.Fatalf("WritableRoots = %v, want [%s]", policy.WritableRoots, outside)
	}
}
