// 技能来源的占位加载器：`/skills` 父命令由内置加载器提供并追加已安装技能名，
// 本加载器只保留来源顺序，不贡献命令。
//
// 来源：extensions/cli/src/ui/commands/loaders/skillCommands.ts
package loaders

// SkillCommandLoader 是技能来源的占位加载器。
type SkillCommandLoader struct{}

// NewSkillCommandLoader 创建技能占位加载器。
func NewSkillCommandLoader() *SkillCommandLoader { return &SkillCommandLoader{} }

// Source 返回 "skill"。
func (SkillCommandLoader) Source() CommandSource { return SourceSkill }

// LoadCommands 不贡献命令。
func (SkillCommandLoader) LoadCommands(_ CommandLoadContext) ([]SlashCommand, error) {
	return []SlashCommand{}, nil
}
