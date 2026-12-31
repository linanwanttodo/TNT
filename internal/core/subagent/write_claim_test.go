package subagent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeWritePaths(t *testing.T) {
	root := t.TempDir()
	claim, err := NormalizeWritePaths(root, []string{"a.txt", "src", "src"})
	if err != nil {
		t.Fatalf("NormalizeWritePaths: %v", err)
	}
	if len(claim.Paths) != 2 {
		t.Fatalf("paths = %v", claim.Paths)
	}
	if !claim.AllowsPath(filepath.Join(root, "src", "b.go")) || !claim.AllowsPath(filepath.Join(root, "a.txt")) {
		t.Fatalf("claim should allow declared paths: %v", claim.Paths)
	}
	if claim.AllowsPath(filepath.Join(root, "other.txt")) {
		t.Fatal("claim should reject undeclared path")
	}
	if !claim.AllowsPath(filepath.Join(root, "src", "deep", "c.go")) {
		t.Fatal("claim should allow descendants of declared directory")
	}

	outside := filepath.Join(t.TempDir(), "outside.txt")
	for _, raw := range [][]string{{""}, {"*.go"}, {"../outside.txt"}, {outside}} {
		if _, err := NormalizeWritePaths(root, raw); err == nil {
			t.Fatalf("expected error for %v", raw)
		}
	}
}

func TestNormalizeWritePathsRejectsSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	link := filepath.Join(root, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	if _, err := NormalizeWritePaths(root, []string{"link/evil.txt"}); err == nil {
		t.Fatal("expected symlink escape to be rejected")
	}
	if _, err := NormalizeWritePaths(root, []string{"link"}); err == nil {
		t.Fatal("declaring a symlink that points outside the workspace must be rejected")
	}
}

func TestWriteClaimOverlapsAndValidation(t *testing.T) {
	root := t.TempDir()
	a, err := NormalizeWritePaths(root, []string{"src/a"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := NormalizeWritePaths(root, []string{"src/a/deep"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := NormalizeWritePaths(root, []string{"docs"})
	if err != nil {
		t.Fatal(err)
	}
	if !a.Overlaps(b) {
		t.Fatal("parent/child claims must overlap")
	}
	if a.Overlaps(c) {
		t.Fatal("disjoint claims must not overlap")
	}
	if err := ValidateNonOverlappingWriteClaims([]WritePathSet{a, c}); err != nil {
		t.Fatalf("disjoint claims should validate: %v", err)
	}
	if err := ValidateNonOverlappingWriteClaims([]WritePathSet{a, c, b}); err == nil {
		t.Fatal("overlapping claims must fail")
	}
	whole, err := WholeWorkspaceWriteClaim(root)
	if err != nil {
		t.Fatal(err)
	}
	if !whole.Overlaps(a) || !whole.Overlaps(WritePathSet{WholeWorkspace: true}) {
		t.Fatal("whole workspace claim must overlap other writers")
	}
}

func TestAuthorizeWritePathUsesContextClaim(t *testing.T) {
	root := t.TempDir()
	claim, err := NormalizeWritePaths(root, []string{"src"})
	if err != nil {
		t.Fatal(err)
	}
	if err := AuthorizeWritePath(context.Background(), filepath.Join(root, "anything.txt")); err != nil {
		t.Fatalf("outside a sub-run writes should pass: %v", err)
	}
	ctx := WithSubagentWriteClaim(context.Background(), claim)
	if err := AuthorizeWritePath(ctx, filepath.Join(root, "src", "x.go")); err != nil {
		t.Fatalf("declared path rejected: %v", err)
	}
	err = AuthorizeWritePath(ctx, filepath.Join(root, "docs", "x.md"))
	if !errors.Is(err, ErrWriteOutsideClaim) {
		t.Fatalf("expected ErrWriteOutsideClaim, got %v", err)
	}
	if SubagentWriteClaim(context.Background()) != nil {
		t.Fatal("no claim should be present outside a sub-run")
	}
}
