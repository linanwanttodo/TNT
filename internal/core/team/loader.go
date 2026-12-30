// 团队名册加载：`.tnt/teams/<team>/<member>.md`（项目）与
// `<globalDir>/teams/<team>/<member>.md`（全局）。项目副本胜过全局副本，
// 两者都胜过编译进 CLI 的默认团队（default_teams.go）。
//
// 名册同时是 workflow 的角色模板库：workflow 脚本通过 agentType 按名称派发
// 任意成员，成员的 restriction/deniedTools/model 走同一条派发链。领队与
// intercom 的团队运行是旧接口，原样冻结。
//
// 来源：core/team/loader.ts
package team

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/markdown"
)

// TeamMember 是团队名册里的一个角色。
type TeamMember struct {
	Name        string              `json:"name"`
	Description string              `json:"description"`
	Team        string              `json:"team"`
	Lead        bool                `json:"lead"`
	Restriction SubagentRestriction `json:"restriction,omitempty"`
	DeniedTools []string            `json:"deniedTools,omitempty"`
	// BuiltInRef 引用一个内置 agent 而不是携带提示词；系统消息与 restriction
	// 在派发时从内置注册表解析，名册因此可以复用出厂人设而不复制其文本。
	BuiltInRef string `json:"builtInRef,omitempty"`
	// Model 是该成员运行时使用的模型名，派发时按名解析；未设表示继承会话模型。
	Model         string `json:"model,omitempty"`
	SystemMessage string `json:"systemMessage"`
	Source        string `json:"source"`
}

// TeamDefinition 是一个团队名册。
type TeamDefinition struct {
	Name    string       `json:"name"`
	Members []TeamMember `json:"members"`
	Lead    TeamMember   `json:"lead"`
}

type teamRoot struct {
	dir    string
	source string
}

// teamSearchRoots 返回名册搜索根：项目优先，其次全局。
func teamSearchRoots(cwd string) []teamRoot {
	return []teamRoot{
		{dir: filepath.Join(cwd, ".tnt", "teams"), source: "project"},
		{dir: filepath.Join(util.Env.ContinueHome(), "teams"), source: "global"},
	}
}

var (
	teamCacheMu sync.Mutex
	teamCache   *struct {
		fingerprint string
		result      []TeamDefinition
	}
)

func fingerprintMemberFile(memberPath string) string {
	stat, err := os.Stat(memberPath)
	if err != nil {
		return memberPath + ":missing"
	}
	if !stat.Mode().IsRegular() {
		return memberPath + ":skipped"
	}
	return memberPath + ":" + itoa(stat.ModTime().UnixNano()) + ":" + itoa(stat.Size())
}

func itoa(value int64) string {
	return strconv.FormatInt(value, 10)
}

func sortedDirEntries(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	return names
}

func fingerprintRoots(roots []teamRoot) string {
	parts := []string{}
	for _, root := range roots {
		stat, err := os.Stat(root.dir)
		if err != nil {
			parts = append(parts, root.dir+":missing")
			continue
		}
		parts = append(parts, root.dir+":"+itoa(stat.ModTime().UnixNano())+":"+itoa(stat.Size()))
		// 根目录自身的 stat 不会因团队目录里的成员文件原地编辑而变化，
		// 所以成员文件要再往下一层逐个指纹。
		for _, teamName := range sortedDirEntries(root.dir) {
			teamDir := filepath.Join(root.dir, teamName)
			teamStat, err := os.Stat(teamDir)
			if err != nil || !teamStat.IsDir() {
				continue
			}
			for _, file := range sortedDirEntries(teamDir) {
				parts = append(parts, fingerprintMemberFile(filepath.Join(teamDir, file)))
			}
		}
	}
	return strings.Join(parts, "|")
}

var restrictions = []SubagentRestriction{RestrictionReadonly, RestrictionNoWrites}

func parseRestriction(raw any) SubagentRestriction {
	text, ok := raw.(string)
	if !ok {
		return ""
	}
	for _, restriction := range restrictions {
		if string(restriction) == text {
			return restriction
		}
	}
	return ""
}

func parseMember(filePath, content, team, source string) *TeamMember {
	ruleFrontmatter, markdownBody := markdown.ParseMarkdownRule(content)
	// 团队名册声明了规则 schema 不认识的字段；frontmatter 仍是 YAML，按无类型
	// 记录读取。
	frontmatter := map[string]any(ruleFrontmatter)
	name, _ := frontmatter["name"].(string)
	if name == "" {
		util.SessionLog.Warn("Team member "+filePath+" has no name: skipping", nil)
		return nil
	}

	restrictionRaw, hasRestriction := frontmatter["restriction"]
	restriction := parseRestriction(restrictionRaw)
	if hasRestriction && restriction == "" {
		util.SessionLog.Warn(
			"Team member "+filePath+` declares unknown restriction "`+toString(restrictionRaw)+`": ignoring it`,
			nil,
		)
	}

	var deniedTools []string
	if deniedToolsRaw, exists := frontmatter["deniedTools"]; exists {
		switch value := deniedToolsRaw.(type) {
		case []any:
			for _, entry := range value {
				deniedTools = append(deniedTools, toString(entry))
			}
		case string:
			for _, tool := range strings.Split(value, ",") {
				if trimmed := strings.TrimSpace(tool); trimmed != "" {
					deniedTools = append(deniedTools, trimmed)
				}
			}
		}
	}

	model := ""
	if modelRaw, exists := frontmatter["model"]; exists {
		if text, ok := modelRaw.(string); ok {
			model = strings.TrimSpace(text)
		} else {
			util.SessionLog.Warn(
				"Team member "+filePath+` declares an invalid model "`+toString(modelRaw)+`": ignoring it`,
				nil,
			)
		}
	}

	description := ""
	if rawDescription, exists := frontmatter["description"]; exists {
		if text, ok := rawDescription.(string); ok {
			description = text
		} else {
			description = firstMarkdownLine(markdownBody)
		}
	} else {
		description = firstMarkdownLine(markdownBody)
	}
	lead, _ := frontmatter["lead"].(bool)

	return &TeamMember{
		Name:          name,
		Description:   description,
		Team:          team,
		Lead:          lead,
		Restriction:   restriction,
		DeniedTools:   deniedTools,
		Model:         model,
		SystemMessage: markdownBody,
		Source:        source,
	}
}

func firstMarkdownLine(body string) string {
	lines := strings.Split(strings.TrimSpace(body), "\n")
	if len(lines) > 0 {
		return lines[0]
	}
	return ""
}

func toString(value any) string {
	switch typed := value.(type) {
	case nil:
		return "null"
	case string:
		return typed
	case bool:
		if typed {
			return "true"
		}
		return "false"
	case int:
		return itoa(int64(typed))
	case int64:
		return itoa(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	}
	return ""
}

func loadMembersFromDir(dir, teamName, source string, taken *orderedMembers) {
	stat, err := os.Stat(dir)
	if err != nil || !stat.IsDir() {
		return
	}
	for _, file := range sortedDirEntries(dir) {
		if !strings.HasSuffix(file, ".md") {
			continue
		}
		fullPath := filepath.Join(dir, file)
		fileStat, err := os.Stat(fullPath)
		if err != nil || !fileStat.Mode().IsRegular() {
			continue
		}
		memberName := strings.TrimSuffix(file, ".md")
		if _, exists := taken.members[memberName]; exists {
			util.SessionLog.Warn("Duplicate team member "+memberName+" at "+fullPath+": keeping the first", nil)
			continue
		}
		content, err := os.ReadFile(fullPath)
		if err != nil {
			util.SessionLog.Warn("Failed to read team member "+fullPath, map[string]any{"error": err.Error()})
			continue
		}
		if member := parseMember(fullPath, string(content), teamName, source); member != nil {
			taken.members[memberName] = member
			taken.order = append(taken.order, memberName)
		}
	}
}

type teamWithOptionalLead struct {
	definition TeamDefinition
	hasLead    bool
}

// loadAllTeams 原样加载每个文件名册，领队也保留（哪怕没有或有多个）：
// 领队契约由调用方应用——loadFileTeams 对独立团队告警，loadTeams 在默认
// 团队之上合并后，默认领队可以补上名册缺的那个。
func loadAllTeams(cwd string) []teamWithOptionalLead {
	roots := teamSearchRoots(cwd)
	byTeam := map[string]*orderedMembers{}
	order := []string{}
	ensure := func(teamName string) *orderedMembers {
		members, ok := byTeam[teamName]
		if !ok {
			members = &orderedMembers{members: map[string]*TeamMember{}}
			byTeam[teamName] = members
			order = append(order, teamName)
		}
		return members
	}
	for _, root := range roots {
		stat, err := os.Stat(root.dir)
		if err != nil || !stat.IsDir() {
			continue
		}
		for _, teamName := range sortedDirEntries(root.dir) {
			teamDir := filepath.Join(root.dir, teamName)
			teamStat, err := os.Stat(teamDir)
			if err != nil || !teamStat.IsDir() {
				continue
			}
			loadMembersFromDir(teamDir, teamName, root.source, ensure(teamName))
		}
	}
	sort.Strings(order)
	teams := make([]teamWithOptionalLead, 0, len(order))
	for _, teamName := range order {
		teamMembers := byTeam[teamName]
		list := make([]TeamMember, 0, len(teamMembers.order))
		for _, name := range teamMembers.order {
			list = append(list, *teamMembers.members[name])
		}
		team := teamWithOptionalLead{definition: TeamDefinition{Name: teamName, Members: list}}
		for _, member := range list {
			if member.Lead {
				team.definition.Lead = member
				team.hasLead = true
				break
			}
		}
		teams = append(teams, team)
	}
	sort.Slice(teams, func(i, j int) bool { return teams[i].definition.Name < teams[j].definition.Name })
	return teams
}

// sortedDirEntriesFromMap 复用目录排序语义：成员按文件名字典序（TS 的
// Map 插入顺序即目录排序顺序）。
type orderedMembers struct {
	order   []string
	members map[string]*TeamMember
}

// LoadFileTeams 只加载文件名册，不含编译进 CLI 的默认团队。名册文件契约
// （分层、告警、领队校验）作用在这个单位上；LoadTeams 再叠默认团队。
func LoadFileTeams(cwd string) []TeamDefinition {
	teams := loadAllTeams(cwd)
	result := []TeamDefinition{}
	for _, team := range teams {
		leadCount := 0
		for _, member := range team.definition.Members {
			if member.Lead {
				leadCount++
			}
		}
		if leadCount == 1 {
			result = append(result, team.definition)
			continue
		}
		if leadCount == 0 {
			util.SessionLog.Warn("Team "+team.definition.Name+" has no lead member: skipping the team", nil)
		} else {
			util.SessionLog.Warn("Team "+team.definition.Name+" has "+itoa(int64(leadCount))+" lead members: skipping the team", nil)
		}
	}
	return result
}

// mergeDefaultTeam 把文件团队叠在同名默认团队上：同名名册成员替换内置成员
// （用户副本胜出）；名册有领队时直接顶掉默认领队；没有则保留默认领队让团队
// 仍可派发。合并后没有或有多个领队的团队被跳过并告警。
func mergeDefaultTeam(def TeamDefinition, file teamWithOptionalLead) *TeamDefinition {
	fileLeads := 0
	for _, member := range file.definition.Members {
		if member.Lead {
			fileLeads++
		}
	}
	members := map[string]TeamMember{}
	order := []string{}
	add := func(member TeamMember) {
		if _, exists := members[member.Name]; !exists {
			order = append(order, member.Name)
		}
		members[member.Name] = member
	}
	for _, member := range def.Members {
		if member.Lead && fileLeads > 0 {
			continue
		}
		add(member)
	}
	for _, member := range file.definition.Members {
		if _, exists := members[member.Name]; exists {
			util.SessionLog.Warn("duplicate team member "+member.Name+" in team "+def.Name+": the roster entry replaces the default", nil)
		}
		add(member)
	}
	list := make([]TeamMember, 0, len(order))
	leadCount := 0
	lead := TeamMember{}
	for _, name := range order {
		member := members[name]
		list = append(list, member)
		if member.Lead {
			leadCount++
			lead = member
		}
	}
	if leadCount != 1 {
		util.SessionLog.Warn("Team "+def.Name+" has "+itoa(int64(leadCount))+" lead members after merging the roster: skipping the team", nil)
		return nil
	}
	return &TeamDefinition{Name: def.Name, Members: list, Lead: lead}
}

// LoadTeams 加载文件名册并叠到默认团队之上，按名称排序。结果按名册根指纹
// 记忆化（每轮派发链与 /team 列表都在关键路径上）。
func LoadTeams(cwd string) []TeamDefinition {
	roots := teamSearchRoots(cwd)
	fingerprint := fingerprintRoots(roots)
	teamCacheMu.Lock()
	if teamCache != nil && teamCache.fingerprint == fingerprint {
		cached := teamCache.result
		teamCacheMu.Unlock()
		return cached
	}
	teamCacheMu.Unlock()

	fileTeams := loadAllTeams(cwd)
	fileByName := map[string]teamWithOptionalLead{}
	for _, team := range fileTeams {
		fileByName[team.definition.Name] = team
	}
	result := []TeamDefinition{}
	for _, def := range DefaultTeams {
		file, exists := fileByName[def.Name]
		if !exists {
			result = append(result, def)
			continue
		}
		delete(fileByName, def.Name)
		if merged := mergeDefaultTeam(def, file); merged != nil {
			result = append(result, *merged)
		}
	}
	for _, team := range fileTeams {
		if _, stillPresent := fileByName[team.definition.Name]; !stillPresent {
			continue
		}
		leadCount := 0
		for _, member := range team.definition.Members {
			if member.Lead {
				leadCount++
			}
		}
		if leadCount == 1 {
			result = append(result, team.definition)
		} else if leadCount == 0 {
			util.SessionLog.Warn("Team "+team.definition.Name+" has no lead member: skipping the team", nil)
		} else {
			util.SessionLog.Warn("Team "+team.definition.Name+" has "+itoa(int64(leadCount))+" lead members: skipping the team", nil)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	teamCacheMu.Lock()
	teamCache = &struct {
		fingerprint string
		result      []TeamDefinition
	}{fingerprint: fingerprint, result: result}
	teamCacheMu.Unlock()
	return result
}

// GetTeam 按名称取团队。
func GetTeam(teamName, cwd string) *TeamDefinition {
	for _, team := range LoadTeams(cwd) {
		if team.Name == teamName {
			copied := team
			return &copied
		}
	}
	return nil
}

// InvalidateTeamCache 显式清空缓存（/team 用）。
func InvalidateTeamCache() {
	teamCacheMu.Lock()
	teamCache = nil
	teamCacheMu.Unlock()
}
