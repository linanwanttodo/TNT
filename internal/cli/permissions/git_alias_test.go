// 配置决定的 git 调用识别：内置子命令按名字判断，其它子命令与配置入口都需人工确认。
// 来源：extensions/cli/src/permissions/gitAlias.test.ts
package permissions

import "testing"

func TestIsConfigDefinedGitSegmentJudgesBuiltins(t *testing.T) {
	for _, segment := range []string{
		"git status",
		"git log --oneline -5",
		"git -C ../other diff",
		"git --no-pager show HEAD",
		"git --git-dir=.git rev-parse HEAD",
		"/usr/bin/git status",
		"git.exe status",
		"git",
		"git --version",
	} {
		if IsConfigDefinedGitSegment(segment) {
			t.Errorf("IsConfigDefinedGitSegment(%q) = true, want false", segment)
		}
	}
}

func TestIsConfigDefinedGitSegmentTreatsUnknownSubcommandAsConfig(t *testing.T) {
	for _, segment := range []string{
		"git wipe",
		"git st",
		"git lfs pull",
		"git -C ../other wipe --all",
		"git --git-dir ../other/.git wipe",
	} {
		if !IsConfigDefinedGitSegment(segment) {
			t.Errorf("IsConfigDefinedGitSegment(%q) = false, want true", segment)
		}
	}
	shape := GitSegmentShapeOf("git wipe --all")
	if shape == nil || shape.Subcommand == "" || shape.Subcommand != "wipe" {
		t.Fatalf("GitSegmentShapeOf(git wipe --all) = %#v, want subcommand wipe", shape)
	}
}

func TestIsConfigDefinedGitSegmentSeesInlineAlias(t *testing.T) {
	cases := []struct {
		segment string
		want    bool
	}{
		{"git -c alias.wipe=clean wipe", true},
		{"git -calias.wipe=clean wipe", true},
		{"git --config-env=alias.wipe=WIPE_DEF wipe", true},
		{"git -c core.pager=evil log", true},
		{"git -c core.hooksPath=/tmp/hooks commit", true},
		{"git -c user.name=ada commit -m x", false},
	}
	for _, tc := range cases {
		if got := IsConfigDefinedGitSegment(tc.segment); got != tc.want {
			t.Errorf("IsConfigDefinedGitSegment(%q) = %v, want %v", tc.segment, got, tc.want)
		}
	}
}

func TestIsConfigDefinedGitSegmentSeesEnvironmentConfig(t *testing.T) {
	cases := []struct {
		segment string
		want    bool
	}{
		{"GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=alias.wipe GIT_CONFIG_VALUE_0=clean git wipe", true},
		{"GIT_CONFIG_GLOBAL=/tmp/evil git status", true},
		{"GIT_PAGER=evil git log", true},
		{"FOO=bar git status", false},
	}
	for _, tc := range cases {
		if got := IsConfigDefinedGitSegment(tc.segment); got != tc.want {
			t.Errorf("IsConfigDefinedGitSegment(%q) = %v, want %v", tc.segment, got, tc.want)
		}
	}
}

func TestIsConfigDefinedGitSegmentLooksThroughWrappers(t *testing.T) {
	for _, segment := range []string{
		"env git wipe",
		"env FOO=bar git wipe",
		"command git wipe",
		"exec git wipe",
		"nohup git wipe",
		"timeout 5 git wipe",
		"timeout -k 2 5 git wipe",
		"nice -n 5 git wipe",
	} {
		if !IsConfigDefinedGitSegment(segment) {
			t.Errorf("IsConfigDefinedGitSegment(%q) = false, want true", segment)
		}
	}
	if IsConfigDefinedGitSegment("env git status") {
		t.Error("env git status should not be config-defined")
	}
}

func TestGitSegmentShapeLeavesOtherProgramsAlone(t *testing.T) {
	if GitSegmentShapeOf("ls -la") != nil {
		t.Error("ls -la is not a git call")
	}
	if GitSegmentShapeOf("gitk --all") != nil {
		t.Error("gitk --all is not a git call")
	}
	if IsConfigDefinedGitSegment("echo git wipe") {
		t.Error("echo git wipe is not a git call")
	}
}
