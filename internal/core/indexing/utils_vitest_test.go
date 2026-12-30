// TagToString / LanceTableNameForTag 测试。
// 来源：core/indexing/utils.vitest.ts
package indexing

import (
	"regexp"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func testTag(directory, branch, artifactID string) core.IndexTag {
	return core.IndexTag{
		BranchAndDir: core.BranchAndDir{Directory: directory, Branch: branch},
		ArtifactID:   artifactID,
	}
}

var longTagHashRe = regexp.MustCompile(`^[a-f0-9]{8}_`)

func TestTagToStringReturnsFullStringUnderLimit(t *testing.T) {
	tag := testTag("/normal/path/to/repo", "main", "12345")
	if got := TagToString(tag); got != "/normal/path/to/repo::main::12345" {
		t.Errorf("TagToString = %q", got)
	}
}

func TestTagToStringTruncatesLongPath(t *testing.T) {
	longPrefix := "/very/long/path/that/will/be/truncated/"
	importantSuffix := "/user/important-project/src/feature"
	longPath := longPrefix + strings.Repeat("x", 200) + importantSuffix
	result := TagToString(testTag(longPath, "feature-branch", "67890"))
	if !strings.Contains(result, "::feature-branch::67890") {
		t.Errorf("missing branch/artifactId: %q", result)
	}
	if len(result) > 240 {
		t.Errorf("length %d > 240", len(result))
	}
	if !longTagHashRe.MatchString(result) {
		t.Errorf("missing hash prefix: %q", result)
	}
	if !strings.Contains(result, importantSuffix) {
		t.Errorf("missing suffix: %q", result)
	}
}

func TestTagToStringPreservesBranchAndArtifactID(t *testing.T) {
	longPath := strings.Repeat("/a", 300)
	result := TagToString(testTag(longPath, "release-v2.0", "build-123"))
	if !strings.Contains(result, "::release-v2.0::build-123") {
		t.Errorf("missing branch/artifactId: %q", result)
	}
	if !longTagHashRe.MatchString(result) {
		t.Errorf("missing hash prefix: %q", result)
	}
	if len(result) > 240 {
		t.Errorf("length %d > 240", len(result))
	}
}

func TestTagToStringUniqueness(t *testing.T) {
	basePath := "/very/long/base/path/that/exceeds/limits/"
	commonSuffix := "/same/ending/path"
	tag1 := testTag(basePath+"different1"+strings.Repeat("x", 100)+commonSuffix, "main", "12345")
	tag2 := testTag(basePath+"different2"+strings.Repeat("y", 100)+commonSuffix, "main", "12345")
	full1 := TagToString(testTag(tag1.Directory, tag1.Branch, tag1.ArtifactID))
	full2 := TagToString(testTag(tag2.Directory, tag2.Branch, tag2.ArtifactID))
	result1 := TagToString(tag1)
	result2 := TagToString(tag2)
	if result1 == result2 {
		t.Errorf("results collide: %q", result1)
	}
	if len(result1) > 240 || len(result2) > 240 {
		t.Errorf("lengths exceed 240: %d %d", len(result1), len(result2))
	}
	if len(full1) > 240 {
		if !longTagHashRe.MatchString(result1) || !longTagHashRe.MatchString(result2) {
			t.Errorf("expected hash prefix: %q %q", result1, result2)
		}
	} else if result1 != full1 || result2 != full2 {
		t.Errorf("expected full strings")
	}
}

func TestTagToStringConsistent(t *testing.T) {
	tag := testTag("/some/very/long/path/that/exceeds/the/maximum/length/limit/for/directory/names/in/the/system", "develop", "test-123")
	if TagToString(tag) != TagToString(tag) {
		t.Error("TagToString not deterministic")
	}
}
