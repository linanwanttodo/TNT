// 指令文件 @include 展开的单元测试（翻译自 core/prompt/instructionIncludes.vitest.ts）。
package prompt

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeInstruction(t *testing.T, dir, name, content string) string {
	t.Helper()
	filePath := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filePath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return filePath
}

func TestInstructionIncludeReplacement(t *testing.T) {
	dir := t.TempDir()
	root := writeInstruction(t, dir, "AGENTS.md", "Build with npm.\n\n@docs/testing.md\n")
	writeInstruction(t, dir, "docs/testing.md", "Run the vitest gate before committing.")

	text := LoadInstructionFile(root)
	if !strings.Contains(text, "Run the vitest gate before committing.") {
		t.Errorf("text = %q", text)
	}
	if strings.Contains(text, "@docs/testing.md") {
		t.Errorf("include not replaced: %q", text)
	}
}

func TestInstructionIncludeWindowsTargets(t *testing.T) {
	if got := IncludeTargets(`See @C:\Users\me\docs\shared.md for the rules`); !reflect.DeepEqual(got, []string{`C:\Users\me\docs\shared.md`}) {
		t.Errorf("windows targets = %v", got)
	}
	if got := IncludeTargets("@docs/testing.md and @author"); !reflect.DeepEqual(got, []string{"docs/testing.md", "author"}) {
		t.Errorf("targets = %v", got)
	}
}

func TestInstructionIncludeAbsolute(t *testing.T) {
	dir := t.TempDir()
	child := writeInstruction(t, dir, "shared.md", "Shared rule.")
	root := writeInstruction(t, dir, "AGENTS.md", "See @"+child)
	if text := LoadInstructionFile(root); !strings.Contains(text, "Shared rule.") {
		t.Errorf("text = %q", text)
	}
}

func TestInstructionIncludeHome(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	writeInstruction(t, dir, "global.md", "Home rule.")
	root := writeInstruction(t, dir, "AGENTS.md", "See @~/global.md")
	if text := LoadInstructionFile(root); !strings.Contains(text, "Home rule.") {
		t.Errorf("text = %q", text)
	}
}

func TestInstructionIncludeLevelsAndDepth(t *testing.T) {
	dir := t.TempDir()
	writeInstruction(t, dir, "a.md", "A @b.md")
	writeInstruction(t, dir, "b.md", "B @c.md")
	writeInstruction(t, dir, "c.md", "C")
	if text := LoadInstructionFile(filepath.Join(dir, "a.md")); !strings.Contains(text, "A B C") {
		t.Errorf("multi-level text = %q", text)
	}

	levels := MaxIncludeDepth + 3
	root := ""
	for level := levels; level >= 1; level-- {
		next := level + 1
		content := fmt.Sprintf("MARKER_L%d ends here", level)
		if next <= levels {
			content = fmt.Sprintf("MARKER_L%d @l%d.md", level, next)
		}
		root = writeInstruction(t, dir, fmt.Sprintf("l%d.md", level), content)
	}
	text := LoadInstructionFile(root)
	for level := 1; level <= MaxIncludeDepth; level++ {
		if !strings.Contains(text, fmt.Sprintf("MARKER_L%d", level)) {
			t.Errorf("missing marker L%d", level)
		}
	}
	for level := MaxIncludeDepth + 1; level <= levels; level++ {
		if strings.Contains(text, fmt.Sprintf("MARKER_L%d", level)) {
			t.Errorf("unexpected marker L%d", level)
		}
	}
	if !strings.Contains(text, fmt.Sprintf("includes stop at %d levels", MaxIncludeDepth)) {
		t.Errorf("missing depth note: %q", text)
	}
}

func TestInstructionIncludeSharedAndCycles(t *testing.T) {
	dir := t.TempDir()
	root := writeInstruction(t, dir, "l1.md", "MARKER_ONE @l2.md and @shared.md")
	writeInstruction(t, dir, "l2.md", "MARKER_TWO @shared.md")
	writeInstruction(t, dir, "shared.md", "MARKER_SHARED")
	text := LoadInstructionFile(root)
	if got := strings.Count(text, "MARKER_SHARED"); got != 2 {
		t.Errorf("shared count = %d, text = %q", got, text)
	}
	if strings.Contains(text, "circular") {
		t.Error("shared include should not be circular")
	}

	cycleDir := t.TempDir()
	cycleRoot := writeInstruction(t, cycleDir, "l1.md", "MARKER_ONE @l2.md")
	writeInstruction(t, cycleDir, "l2.md", "MARKER_TWO @l1.md")
	cycleText := LoadInstructionFile(cycleRoot)
	if strings.Count(cycleText, "MARKER_ONE") != 1 || !strings.Contains(cycleText, "MARKER_TWO") || !strings.Contains(cycleText, "circular") {
		t.Errorf("cycle text = %q", cycleText)
	}

	selfDir := t.TempDir()
	selfRoot := writeInstruction(t, selfDir, "l1.md", "MARKER_ONE @l1.md")
	selfText := LoadInstructionFile(selfRoot)
	if !strings.Contains(selfText, "circular") || strings.Count(selfText, "MARKER_ONE") != 1 {
		t.Errorf("self text = %q", selfText)
	}
}

func TestInstructionIncludeMissingAndProse(t *testing.T) {
	dir := t.TempDir()
	root := writeInstruction(t, dir, "a.md", "See @missing.md for the rule.")
	text := LoadInstructionFile(root)
	if !strings.Contains(text, "@missing.md") || !strings.Contains(text, "@missing.md in") || !strings.Contains(text, "does not exist") {
		t.Errorf("missing text = %q", text)
	}

	proseDir := t.TempDir()
	proseRoot := writeInstruction(t, proseDir, "a.md", "Written by @author.\n\n```\n@docs/testing.md\n```\n\nCall @api.example.com sparingly.\n")
	writeInstruction(t, proseDir, "docs/testing.md", "MUST NOT APPEAR")
	proseText := LoadInstructionFile(proseRoot)
	for _, want := range []string{"Written by @author.", "@docs/testing.md", "@api.example.com"} {
		if !strings.Contains(proseText, want) {
			t.Errorf("missing %q in %q", want, proseText)
		}
	}
	if strings.Contains(proseText, "MUST NOT APPEAR") || strings.Contains(proseText, "does not exist") {
		t.Errorf("unexpected include in %q", proseText)
	}
}

func TestInstructionIncludeNonTextAndLimits(t *testing.T) {
	dir := t.TempDir()
	root := writeInstruction(t, dir, "a.md", "Diagram: @flow.pdf")
	writeInstruction(t, dir, "flow.pdf", "%PDF-1.4 not really a diagram")
	text := LoadInstructionFile(root)
	if !strings.Contains(text, "flow.pdf is not a text file") || strings.Contains(text, "PDF-1.4") {
		t.Errorf("pdf text = %q", text)
	}

	binDir := t.TempDir()
	binRoot := writeInstruction(t, binDir, "a.md", "Data: @blob.md")
	writeInstruction(t, binDir, "blob.md", "prefix\x00binary")
	binText := LoadInstructionFile(binRoot)
	if !strings.Contains(binText, "blob.md is not a text file") || strings.Contains(binText, "binary") {
		t.Errorf("binary text = %q", binText)
	}

	hugeDir := t.TempDir()
	hugeRoot := writeInstruction(t, hugeDir, "a.md", "Long: @huge.md")
	writeInstruction(t, hugeDir, "huge.md", strings.Repeat("x", 1024*1024+10))
	hugeText := LoadInstructionFile(hugeRoot)
	if !strings.Contains(hugeText, "so it was not read") || strings.Contains(hugeText, "xxxxx") {
		t.Errorf("huge text = %q", hugeText)
	}

	truncDir := t.TempDir()
	truncRoot := writeInstruction(t, truncDir, "a.md", "Keep "+strings.Repeat("y", MaxInstructionChars)+" drop "+strings.Repeat("z", 4000))
	truncText := LoadInstructionFile(truncRoot)
	if !strings.Contains(truncText, "[Truncated:") || !strings.Contains(truncText, "The limit is") || !strings.Contains(truncText, "Keep") {
		t.Errorf("trunc text = %q", truncText)
	}
	if strings.Contains(truncText, "zzz") || len([]rune(truncText)) >= MaxInstructionChars+300 {
		t.Errorf("trunc length = %d", len([]rune(truncText)))
	}

	plainDir := t.TempDir()
	plainRoot := writeInstruction(t, plainDir, "a.md", "Just rules.\n")
	if got := LoadInstructionFile(plainRoot); got != "Just rules." {
		t.Errorf("plain text = %q", got)
	}
}
