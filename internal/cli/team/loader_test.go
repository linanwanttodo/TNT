// 文件用途：团队名册加载测试（1:1 翻译自 loader.test.ts）：project/global/默认
// 三层合并、缺名/坏 frontmatter/无领队告警、deniedTools/restriction/model 解析、
// 缓存失效与原地编辑感知、默认团队领队保留与重名替换告警。
//
// 来源：extensions/cli/src/team/loader.test.ts
package team

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	coreteam "github.com/linanwanttodo/TNT/internal/core/team"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

type teamLoaderFixture struct {
	projectDir string
	globalRoot string
	logs       func() string
}

func newTeamLoaderFixture(t *testing.T) *teamLoaderFixture {
	t.Helper()
	projectDir := t.TempDir()
	globalRoot := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", globalRoot)
	util.SetSessionLogLevel("warn")
	coreteam.InvalidateTeamCache()
	t.Cleanup(func() {
		coreteam.InvalidateTeamCache()
		util.SetSessionLogLevel("info")
	})
	return &teamLoaderFixture{
		projectDir: projectDir,
		globalRoot: globalRoot,
		logs: func() string {
			raw, _ := os.ReadFile(filepath.Join(globalRoot, "logs", "tnt.log"))
			return string(raw)
		},
	}
}

func (f *teamLoaderFixture) writeMember(t *testing.T, dir, team, file, frontmatter, body string) {
	t.Helper()
	memberDir := filepath.Join(dir, ".tnt", "teams", team)
	if err := os.MkdirAll(memberDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\n" + frontmatter + "\n---\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(memberDir, file), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (f *teamLoaderFixture) writeGlobalMember(t *testing.T, team, file, frontmatter, body string) {
	t.Helper()
	memberDir := filepath.Join(f.globalRoot, "teams", team)
	if err := os.MkdirAll(memberDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\n" + frontmatter + "\n---\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(memberDir, file), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func findTeam(teams []coreteam.TeamDefinition, name string) *coreteam.TeamDefinition {
	for i := range teams {
		if teams[i].Name == name {
			return &teams[i]
		}
	}
	return nil
}

func findTeamMember(team *coreteam.TeamDefinition, name string) *coreteam.TeamMember {
	if team == nil {
		return nil
	}
	for i := range team.Members {
		if team.Members[i].Name == name {
			return &team.Members[i]
		}
	}
	return nil
}

const architectMemberFrontmatter = `name: architect
description: System design
team: dev
lead: true
restriction: readonly
`

const plainMemberFrontmatter = `name: architect
description: System design
team: dev
lead: false
`

const leadMemberFrontmatter = `name: lead
description: Leads the team
team: dev
lead: true
`

func TestLoadTeamsMergesThreeLayersProjectWins(t *testing.T) {
	f := newTeamLoaderFixture(t)
	f.writeMember(t, f.projectDir, "dev", "architect.md", architectMemberFrontmatter, "project body")
	f.writeGlobalMember(t, "dev", "architect.md", architectMemberFrontmatter, "global body")
	f.writeGlobalMember(t, "dev", "reviewer.md", `name: reviewer
description: Reviews diffs
team: dev
lead: false
`, "global reviewer body")

	dev := findTeam(coreteam.LoadTeams(f.projectDir), "dev")
	if dev == nil {
		t.Fatal("dev team missing")
	}
	architect := findTeamMember(dev, "architect")
	if architect == nil || architect.SystemMessage != "project body" || architect.Source != "project" {
		t.Fatalf("architect = %#v", architect)
	}
	reviewer := findTeamMember(dev, "reviewer")
	if reviewer == nil || reviewer.Source != "global" {
		t.Fatalf("reviewer = %#v", reviewer)
	}
}

func TestLoadFileTeamsSkipsNamelessFileAndWarns(t *testing.T) {
	f := newTeamLoaderFixture(t)
	f.writeMember(t, f.projectDir, "dev", "nameless.md", `description: Missing a name
team: dev
`, "body")
	teams := coreteam.LoadFileTeams(f.projectDir)
	dev := findTeam(teams, "dev")
	if dev != nil && len(dev.Members) != 0 {
		t.Fatalf("dev members = %d", len(dev.Members))
	}
	if f.logs() == "" {
		t.Fatal("expected warning log")
	}
}

func TestLoadFileTeamsSkipsMalformedFrontmatterAndWarns(t *testing.T) {
	f := newTeamLoaderFixture(t)
	memberDir := filepath.Join(f.projectDir, ".tnt", "teams", "dev")
	if err := os.MkdirAll(memberDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(memberDir, "broken.md"), []byte("not frontmatter at all"), 0o644); err != nil {
		t.Fatal(err)
	}
	teams := coreteam.LoadFileTeams(f.projectDir)
	if len(teams) != 0 {
		t.Fatalf("teams = %d", len(teams))
	}
	if f.logs() == "" {
		t.Fatal("expected warning log")
	}
}

func TestLoadFileTeamsRejectsTeamWithoutLead(t *testing.T) {
	f := newTeamLoaderFixture(t)
	f.writeMember(t, f.projectDir, "dev", "architect.md", plainMemberFrontmatter, "body")
	teams := coreteam.LoadFileTeams(f.projectDir)
	if findTeam(teams, "dev") != nil {
		t.Fatal("dev team should be rejected")
	}
	if f.logs() == "" {
		t.Fatal("expected warning log")
	}
}

func TestLoadTeamsParsesDeniedToolsAndRestriction(t *testing.T) {
	f := newTeamLoaderFixture(t)
	f.writeMember(t, f.projectDir, "dev", "lead.md", `name: lead
description: Leads the team
team: dev
lead: true
deniedTools: Exit, AskQuestion
`, "body")
	dev := findTeam(coreteam.LoadTeams(f.projectDir), "dev")
	if dev == nil {
		t.Fatal("dev team missing")
	}
	if !reflect.DeepEqual(dev.Lead.DeniedTools, []string{"Exit", "AskQuestion"}) {
		t.Fatalf("deniedTools = %v", dev.Lead.DeniedTools)
	}
	if dev.Lead.Restriction != "" {
		t.Fatalf("restriction = %q", dev.Lead.Restriction)
	}
}

func TestLoadTeamsParsesMemberModel(t *testing.T) {
	f := newTeamLoaderFixture(t)
	f.writeMember(t, f.projectDir, "dev", "lead.md", `name: lead
description: Leads the team
team: dev
lead: true
model: cheap-model
`, "body")
	dev := findTeam(coreteam.LoadTeams(f.projectDir), "dev")
	if dev == nil || dev.Lead.Model != "cheap-model" {
		t.Fatalf("dev = %#v", dev)
	}
}

func TestLoadTeamsLeavesEmptyModelUnset(t *testing.T) {
	f := newTeamLoaderFixture(t)
	f.writeMember(t, f.projectDir, "dev", "lead.md", `name: lead
description: Leads the team
team: dev
lead: true
model: ""
`, "body")
	dev := findTeam(coreteam.LoadTeams(f.projectDir), "dev")
	if dev == nil || dev.Lead.Model != "" {
		t.Fatalf("dev = %#v", dev)
	}
}

func TestLoadTeamsIgnoresNonStringModelAndWarns(t *testing.T) {
	f := newTeamLoaderFixture(t)
	f.writeMember(t, f.projectDir, "dev", "lead.md", `name: lead
description: Leads the team
team: dev
lead: true
model: 42
`, "body")
	dev := findTeam(coreteam.LoadTeams(f.projectDir), "dev")
	if dev == nil || dev.Lead.Model != "" {
		t.Fatalf("dev = %#v", dev)
	}
	if !strings.Contains(f.logs(), "invalid model") {
		t.Fatalf("logs = %s", f.logs())
	}
}

func TestLoadTeamsKeepsModelThroughLayering(t *testing.T) {
	f := newTeamLoaderFixture(t)
	implementer := func() *coreteam.TeamMember {
		dev := findTeam(coreteam.LoadTeams(f.projectDir), "dev")
		return findTeamMember(dev, "implementer")
	}
	f.writeGlobalMember(t, "dev", "implementer.md", `name: implementer
description: Global implementer
team: dev
lead: false
model: global-model
`, "global body")
	if got := implementer(); got == nil || got.Model != "global-model" || got.Source != "global" {
		t.Fatalf("implementer = %#v", got)
	}
	f.writeMember(t, f.projectDir, "dev", "implementer.md", `name: implementer
description: Project implementer
team: dev
lead: false
model: project-model
`, "project body")
	if got := implementer(); got == nil || got.Model != "project-model" || got.SystemMessage != "project body" || got.Source != "project" {
		t.Fatalf("implementer = %#v", got)
	}
}

func TestLoadTeamsSeesFileAddedAfterInvalidateTeamCache(t *testing.T) {
	f := newTeamLoaderFixture(t)
	dev := func() *coreteam.TeamDefinition {
		return coreteam.GetTeam("dev", f.projectDir)
	}
	f.writeMember(t, f.projectDir, "dev", "lead.md", leadMemberFrontmatter, "lead body")
	if got := dev(); got == nil || got.Lead.Name != "lead" {
		t.Fatalf("dev = %#v", got)
	}
	coreteam.InvalidateTeamCache()
	f.writeMember(t, f.projectDir, "dev", "second.md", `name: second
description: Second member
team: dev
`, "second body")
	second := findTeamMember(dev(), "second")
	if second == nil || second.SystemMessage != "second body" {
		t.Fatalf("second = %#v", second)
	}
}

func TestLoadTeamsSeesInPlaceEditWithoutInvalidation(t *testing.T) {
	f := newTeamLoaderFixture(t)
	dev := func() *coreteam.TeamDefinition {
		return coreteam.GetTeam("dev", f.projectDir)
	}
	f.writeMember(t, f.projectDir, "dev", "lead.md", leadMemberFrontmatter, "first body")
	if got := dev(); got == nil || got.Lead.SystemMessage != "first body" {
		t.Fatalf("first lead = %#v", got)
	}
	f.writeMember(t, f.projectDir, "dev", "lead.md", leadMemberFrontmatter, "second body")
	if got := dev(); got == nil || got.Lead.SystemMessage != "second body" {
		t.Fatalf("second lead = %#v", got)
	}
}

func TestLoadTeamsFileRosterWithoutLeadAugmentsDefaultTeam(t *testing.T) {
	f := newTeamLoaderFixture(t)
	sec := func() *coreteam.TeamDefinition {
		return coreteam.GetTeam("sec", f.projectDir)
	}
	if got := sec(); got == nil || got.Lead.Name != "security-review" {
		t.Fatalf("sec lead = %#v", got)
	}
	f.writeMember(t, f.projectDir, "sec", "verification.md", `name: verification
description: User's own verifier
team: sec
lead: false
`, "user verifier body")
	got := sec()
	if got == nil || got.Lead.Name != "security-review" {
		t.Fatalf("sec lead = %#v", got)
	}
	verification := findTeamMember(got, "verification")
	if verification == nil || verification.Source != "project" {
		t.Fatalf("verification = %#v", verification)
	}
}

func TestLoadTeamsUserEntryReplacesSameNamedDefaultWithWarning(t *testing.T) {
	f := newTeamLoaderFixture(t)
	f.writeMember(t, f.projectDir, "sec", "verification.md", `name: verification
description: User's own verifier
team: sec
lead: false
`, "user verifier body")
	sec := findTeam(coreteam.LoadTeams(f.projectDir), "sec")
	if sec == nil {
		t.Fatal("sec team missing")
	}
	verifiers := []coreteam.TeamMember{}
	for _, member := range sec.Members {
		if member.Name == "verification" {
			verifiers = append(verifiers, member)
		}
	}
	if len(verifiers) != 1 || verifiers[0].Source != "project" {
		t.Fatalf("verifiers = %#v", verifiers)
	}
	if !strings.Contains(strings.ToLower(f.logs()), "duplicate") {
		t.Fatalf("logs = %s", f.logs())
	}
}
