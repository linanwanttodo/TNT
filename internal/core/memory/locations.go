// 记忆的存放位置：三个作用域对应三个目录。
// 项目记忆优先于同名团队记忆，两者都优先于全局记忆。
//
// 来源：core/memory/locations.ts
package memory

import "path/filepath"

// MemoryLocation 描述一个记忆目录及其作用域。
type MemoryLocation struct {
	Dir   string
	Scope MemoryScope
	// Team 只在 scope 为 team 时有值。
	Team string
}

// ArchiveDir 是归档子目录名。
const ArchiveDir = "archive"

// GlobalMemoryDir 返回全局记忆目录：<home>/memory。
func GlobalMemoryDir(home string) string {
	return filepath.Join(home, "memory")
}

// ProjectMemoryDir 返回项目记忆目录：<cwd>/.tnt/memory。
func ProjectMemoryDir(cwd string) string {
	return filepath.Join(cwd, ".tnt", "memory")
}

// TeamMemoryDir 返回团队记忆目录：<home>/teams/<team>/memory。
func TeamMemoryDir(home, team string) string {
	return filepath.Join(home, "teams", team, "memory")
}

// MemoryLocationOptions 是 MemoryLocations 的输入。
type MemoryLocationOptions struct {
	Home       string
	Cwd        string
	ActiveTeam string
}

// MemoryLocations 返回作用域从最具体到最宽泛的目录列表。
// 扫描时同名 slug 以先出现的为准，因此这个顺序就是优先级。
func MemoryLocations(options MemoryLocationOptions) []MemoryLocation {
	locations := []MemoryLocation{
		{Dir: ProjectMemoryDir(options.Cwd), Scope: MemoryScopeProject},
	}
	if options.ActiveTeam != "" {
		locations = append(locations, MemoryLocation{
			Dir:   TeamMemoryDir(options.Home, options.ActiveTeam),
			Scope: MemoryScopeTeam,
			Team:  options.ActiveTeam,
		})
	}
	locations = append(locations, MemoryLocation{
		Dir:   GlobalMemoryDir(options.Home),
		Scope: MemoryScopeGlobal,
	})
	return locations
}

// ArchiveDirOf 返回一个记忆目录的归档目录。
func ArchiveDirOf(location MemoryLocation) string {
	return filepath.Join(location.Dir, ArchiveDir)
}
