// 文档扩展名判定：仅接受白名单扩展名，未知扩展名一律拒绝。
// 来源：extensions/cli/src/permissions/documentPath.test.ts
package permissions

import "testing"

func TestIsDocumentPathAcceptsDocumentation(t *testing.T) {
	for _, filePath := range []string{
		"plan.md",
		"docs/design.mdx",
		"NOTES.markdown",
		"docs/notes.txt",
		"docs/spec.rst",
		"/abs/path/readme.MD",
	} {
		if !IsDocumentPath(filePath) {
			t.Errorf("IsDocumentPath(%q) = false, want true", filePath)
		}
	}
}

func TestIsDocumentPathRefusesSourceAndUnknownExtensions(t *testing.T) {
	for _, filePath := range []string{
		"src/index.ts",
		"main.rs",
		"app.py",
		"Dockerfile",
		"package.json",
		"docs/notes.md.bak",
		"scripts/deploy.sh",
		".hidden",
	} {
		if IsDocumentPath(filePath) {
			t.Errorf("IsDocumentPath(%q) = true, want false", filePath)
		}
	}
}

func TestIsDocumentPathRefusesEmptyAndNonString(t *testing.T) {
	if IsDocumentPath("") || IsDocumentPath("   ") || IsDocumentPath(nil) || IsDocumentPath(42) {
		t.Error("empty or non-string input must be refused")
	}
}
