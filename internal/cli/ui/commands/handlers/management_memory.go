// /memory 主处理器：列出 memory 与指令文件、查看旧格式文件内容，
// 以及 add/enable/disable/recall/max/prune/auto/model/remove/undo/consolidate 子命令。
//
// 来源：extensions/cli/src/ui/commands/handlers/managementMemory.ts
package handlers

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/memory"
	"github.com/linanwanttodo/TNT/internal/core/prompt"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// ---------------------------------------------------------------------------
// /memory
// ---------------------------------------------------------------------------

type memoryFile struct {
	label string
	path  string
	kind  string
}

func memoryFiles(deps ManagementDeps) []memoryFile {
	cwd := CwdOf(deps)
	files := []memoryFile{
		{
			label: i18n.T("memory.label.global", nil),
			path:  filepath.Join(util.Env.ContinueHome(), "TNT.md"),
			kind:  "memory",
		},
		{
			label: i18n.T("memory.label.project", nil),
			path:  filepath.Join(cwd, ".tnt", "TNT.md"),
			kind:  "memory",
		},
	}
	_, docFiles := prompt.ProjectDocFiles(cwd)
	for _, file := range docFiles {
		files = append(files, memoryFile{
			label: i18n.T("memory.label.instructions", nil),
			path:  file,
			kind:  "instructions",
		})
	}
	return files
}

type memoryStoreListing struct {
	locations  []memory.MemoryLocation
	summaries  []string
	active     []memoryActiveRow
	archived   int
	duplicates []string
}

type memoryActiveRow struct {
	slug        string
	memoryType  string
	age         string
	description string
	source      string
}

func memoryStores(deps ManagementDeps) memoryStoreListing {
	activeTeam := activeTeamName()
	options := memory.MemoryLocationOptions{
		Home: util.Env.ContinueHome(),
		Cwd:  CwdOf(deps),
	}
	if activeTeam != "" {
		options.ActiveTeam = activeTeam
	}
	locations := memory.MemoryLocations(options)
	today := memory.TodayIso(time.Now())
	result := memoryStoreListing{locations: locations}
	headers := []memory.MemoryHeader{}

	for _, location := range locations {
		if _, err := os.Stat(location.Dir); err != nil {
			continue
		}
		scanned := memory.ScanMemoryDirs([]memory.MemoryLocation{location}, memory.ScanOptions{Today: today})
		result.archived += len(scanned.Archived)
		headers = append(headers, scanned.Headers...)
		retired := ""
		if len(scanned.Archived) > 0 {
			retired = i18n.T("memory.retired", map[string]any{"count": len(scanned.Archived)})
		}
		result.summaries = append(result.summaries, i18n.T("memory.summary", map[string]any{
			"dir":     location.Dir,
			"scope":   string(location.Scope),
			"active":  len(scanned.Headers),
			"retired": retired,
		}))
		for _, header := range scanned.Headers {
			result.active = append(result.active, memoryActiveRow{
				slug:        header.Slug,
				memoryType:  string(header.Type),
				age:         memory.FormatMemoryAge(header.Updated, today),
				description: header.Description,
				source:      header.Source,
			})
		}
	}

	for _, group := range memory.DuplicateGroups(headers) {
		result.duplicates = append(result.duplicates, i18n.T("memory.duplicates", map[string]any{
			"slugs": strings.Join(group.Slugs, ", "),
		}))
	}
	return result
}

func addMemory(args []string, deps ManagementDeps) SlashCommandResult {
	flags := map[string]string{}
	words := []string{}
	for index := 0; index < len(args); index++ {
		arg := args[index]
		if strings.HasPrefix(arg, "--") {
			name := arg[2:]
			inline := ""
			hasInline := false
			if equals := strings.Index(name, "="); equals >= 0 {
				inline = name[equals+1:]
				name = name[:equals]
				hasInline = true
			}
			if hasInline {
				flags[name] = inline
			} else if (name == "team" || name == "type" || name == "tags") && index+1 < len(args) {
				flags[name] = args[index+1]
				index++
			} else {
				flags[name] = "true"
			}
			continue
		}
		words = append(words, arg)
	}

	description := strings.TrimSpace(strings.Join(words, " "))
	if description == "" {
		return SlashCommandResult{Output: i18n.T("memory.addUsage", nil), LocalOnly: true}
	}

	typeRaw := flags["type"]
	if typeRaw == "" {
		typeRaw = "project"
	}
	if !memory.IsMemoryType(typeRaw) {
		return SlashCommandResult{
			Output:    i18n.T("memory.unknownType", map[string]any{"type": typeRaw}),
			LocalOnly: true,
		}
	}

	team, hasTeam := flags["team"]
	if hasTeam && !memory.IsSafeTeamName(team) {
		return SlashCommandResult{
			Output:    i18n.T("memory.badTeamName", map[string]any{"team": team}),
			LocalOnly: true,
		}
	}
	scope := memory.MemoryScopeProject
	if hasTeam && team != "" {
		scope = memory.MemoryScopeTeam
	} else if flags["global"] == "true" {
		scope = memory.MemoryScopeGlobal
	}

	options := memory.MemoryLocationOptions{
		Home: util.Env.ContinueHome(),
		Cwd:  CwdOf(deps),
	}
	if hasTeam && team != "" {
		options.ActiveTeam = team
	}
	locations := memory.MemoryLocations(options)
	location, found := memory.FindLocation(locations, scope, team)
	if !found {
		return SlashCommandResult{
			Output:    i18n.T("memory.noDirectory", map[string]any{"scope": string(scope)}),
			LocalOnly: true,
		}
	}

	slug := memory.Slugify(description)
	filePath := memory.MemoryFilePath(location, slug)
	if !memory.IsWithinMemoryDir(location.Dir, filePath) {
		return SlashCommandResult{
			Output: i18n.T("memory.outsideDir", map[string]any{
				"file": filePath,
				"dir":  location.Dir,
			}),
			LocalOnly: true,
		}
	}
	if _, err := os.Stat(filePath); err == nil {
		return SlashCommandResult{
			Output:    i18n.T("memory.exists", map[string]any{"file": filePath}),
			LocalOnly: true,
		}
	}

	newMemory := memory.NewMemory{
		Description: description,
		Body:        description,
		Type:        memory.MemoryType(typeRaw),
	}
	if tags, ok := flags["tags"]; ok && tags != "" {
		newMemory.Tags = strings.Split(tags, ",")
	}
	formatted := memory.FormatMemoryFile(newMemory)
	if formatted.Content == nil {
		return SlashCommandResult{
			Output: i18n.T("memory.notWritten", map[string]any{
				"problems": strings.Join(formatted.Problems, "; "),
			}),
			LocalOnly: true,
		}
	}
	if err := os.MkdirAll(location.Dir, 0o755); err != nil {
		return SlashCommandResult{
			Output:    i18n.T("memory.writeFailed", map[string]any{"file": filePath, "error": err.Error()}),
			LocalOnly: true,
		}
	}
	if err := os.WriteFile(filePath, []byte(*formatted.Content), 0o644); err != nil {
		return SlashCommandResult{
			Output:    i18n.T("memory.writeFailed", map[string]any{"file": filePath, "error": err.Error()}),
			LocalOnly: true,
		}
	}
	return SlashCommandResult{
		Output:    i18n.T("memory.written", map[string]any{"file": filePath}),
		LocalOnly: true,
	}
}

func recallSwitch(mode string) SlashCommandResult {
	normalized := strings.ToLower(strings.TrimSpace(mode))
	if normalized != "on" && normalized != "off" {
		stateKey := "memory.stateOff"
		if utils.IsMemoryRecallEnabled() {
			stateKey = "memory.stateOn"
		}
		return SlashCommandResult{
			Output:    i18n.T("memory.recallState", map[string]any{"state": i18n.T(stateKey, nil)}),
			LocalOnly: true,
		}
	}
	utils.SetMemoryRecallEnabled(normalized == "on")
	key := "memory.recallOff"
	if normalized == "on" {
		key = "memory.recallOn"
	}
	return SlashCommandResult{Output: i18n.T(key, nil), LocalOnly: true}
}

func recallLimit(raw string, hasRaw bool) SlashCommandResult {
	if hasRaw {
		parsed, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || parsed < 0 || parsed > utils.MaxRecallSetting {
			return SlashCommandResult{
				Output:    i18n.T("memory.maxInvalid", map[string]any{"max": utils.MaxRecallSetting}),
				LocalOnly: true,
			}
		}
		utils.SetMemoryMaxRecall(parsed)
	}
	return SlashCommandResult{
		Output: i18n.T("memory.maxCurrent", map[string]any{
			"max":   utils.MemoryMaxRecall(),
			"limit": utils.MaxRecallSetting,
		}),
		LocalOnly: true,
	}
}

func showLegacyFile(selectorRaw string, files []memoryFile) SlashCommandResult {
	selector := selectorRaw
	index, parseOK := jsParseInt(selector)
	var file *memoryFile
	if parseOK && index >= 1 && index <= len(files) {
		file = &files[index-1]
	} else {
		for i := range files {
			if files[i].path == selector || filepath.Base(files[i].path) == selector {
				file = &files[i]
				break
			}
		}
	}
	if file == nil {
		return SlashCommandResult{
			Output:    i18n.T("memory.showUnknown", map[string]any{"selector": selector}),
			LocalOnly: true,
		}
	}
	if _, err := os.Stat(file.path); err != nil {
		return SlashCommandResult{
			Output: i18n.T("memory.showMissing", map[string]any{
				"path":  file.path,
				"label": file.label,
			}),
			LocalOnly: true,
		}
	}
	data, err := os.ReadFile(file.path)
	if err != nil {
		return SlashCommandResult{
			Output: i18n.T("memory.showMissing", map[string]any{
				"path":  file.path,
				"label": file.label,
			}),
			LocalOnly: true,
		}
	}
	content := string(data)
	runes := []rune(content)
	shown := content
	if len(runes) > 4000 {
		shown = string(runes[:4000]) + "\n" + i18n.T("memory.truncated", map[string]any{"chars": len(runes)})
	}
	return SlashCommandResult{
		Output: i18n.T("memory.showBody", map[string]any{
			"path":  file.path,
			"label": file.label,
			"body":  shown,
		}),
		LocalOnly: true,
	}
}

// HandleMemory 处理 /memory 的全部子命令与默认列表。
func HandleMemory(args []string, depsArgs ...ManagementDeps) SlashCommandResult {
	deps := firstDeps(depsArgs)
	sub := "list"
	if len(args) > 0 && args[0] != "" {
		sub = strings.ToLower(strings.TrimSpace(args[0]))
	}
	if sub == "enable" || sub == "disable" {
		// `enable <slug>` / `disable <slug>` 切换单条记忆；无 slug 时切换注入开关。
		if len(args) > 1 && args[1] != "" {
			return ToggleMemoryEntry(args[1:], deps, sub == "disable")
		}
		utils.SetMemoryEnabled(sub == "enable")
		key := "memory.enableOff"
		if sub == "enable" {
			key = "memory.enableOn"
		}
		return SlashCommandResult{Output: i18n.T(key, nil), LocalOnly: true}
	}
	second := ""
	hasSecond := len(args) > 1
	if hasSecond {
		second = args[1]
	}
	switch sub {
	case "recall":
		return recallSwitch(second)
	case "max":
		return recallLimit(second, hasSecond)
	case "add":
		return addMemory(args[1:], deps)
	case "prune":
		return PruneMemoryEntries(args[1:], deps)
	case "auto":
		return ToggleAutoConsolidation(second)
	case "model":
		return ToggleModelDistillation(second)
	case "remove":
		return RemoveMemoryEntry(args[1:], deps)
	case "undo":
		return UndoMemoryConsolidation()
	case "consolidate":
		return ConsolidateMemoryCommand(deps)
	}

	files := memoryFiles(deps)
	if sub == "show" {
		return showLegacyFile(strings.TrimSpace(second), files)
	}
	lines := make([]string, 0, len(files))
	for index, file := range files {
		detail := i18n.T("memory.notPresent", nil)
		if stat, err := os.Stat(file.path); err == nil {
			if data, err := os.ReadFile(file.path); err == nil {
				content := string(data)
				firstLine := ""
				for _, line := range strings.Split(content, "\n") {
					if strings.TrimSpace(line) != "" {
						firstLine = line
						break
					}
				}
				firstRunes := []rune(firstLine)
				if len(firstRunes) > 80 {
					firstLine = string(firstRunes[:80])
				}
				detail = i18n.T("memory.fileDetail", map[string]any{
					"bytes":     stat.Size(),
					"lines":     strings.Count(content, "\n") + 1,
					"firstLine": firstLine,
				})
			}
		}
		lines = append(lines, i18n.T("memory.fileLine", map[string]any{
			"index":  index + 1,
			"path":   file.path,
			"label":  file.label,
			"detail": detail,
		}))
	}

	store := memoryStores(deps)
	limit := len(store.active)
	if limit > 20 {
		limit = 20
	}
	listed := make([]string, 0, limit)
	for _, entry := range store.active[:limit] {
		descriptionRunes := []rune(entry.description)
		if len(descriptionRunes) > 80 {
			descriptionRunes = descriptionRunes[:80]
		}
		description := string(descriptionRunes)
		if entry.source != "" {
			listed = append(listed, i18n.T("memory.activeRowSource", map[string]any{
				"slug":        entry.slug,
				"type":        entry.memoryType,
				"age":         entry.age,
				"description": description,
				"source":      entry.source,
			}))
		} else {
			listed = append(listed, i18n.T("memory.activeRow", map[string]any{
				"slug":        entry.slug,
				"type":        entry.memoryType,
				"age":         entry.age,
				"description": description,
			}))
		}
	}
	if len(store.active) > len(listed) {
		listed = append(listed, i18n.T("memory.more", map[string]any{
			"count": len(store.active) - len(listed),
		}))
	}

	statePair := func(enabled bool) string {
		if enabled {
			return i18n.T("memory.stateOn", nil)
		}
		return i18n.T("memory.stateOff", nil)
	}
	injectionKey := "memory.injectionOff"
	if utils.IsMemoryEnabled() {
		injectionKey = "memory.injectionOn"
	}
	out := []string{
		i18n.T(injectionKey, nil),
		i18n.T("memory.recallLine", map[string]any{
			"state": statePair(utils.IsMemoryRecallEnabled()),
			"max":   utils.MemoryMaxRecall(),
		}),
		i18n.T("memory.autoState", map[string]any{"state": statePair(utils.IsMemoryAutoEnabled())}),
		i18n.T("memory.modelState", map[string]any{"state": statePair(utils.IsMemoryModelEnabled())}),
		i18n.T("memory.legacyHeader", nil),
	}
	out = append(out, lines...)
	if len(store.summaries) > 0 {
		retired := ""
		if store.archived > 0 {
			retired = i18n.T("memory.storedRetired", map[string]any{"count": store.archived})
		}
		out = append(out, i18n.T("memory.stored", map[string]any{
			"active":  len(store.active),
			"retired": retired,
		}))
		out = append(out, store.summaries...)
		if len(listed) > 0 {
			out = append(out, i18n.T("memory.tableHeader", nil))
			out = append(out, listed...)
		}
	} else {
		out = append(out, i18n.T("memory.storedNone", nil))
	}
	out = append(out, i18n.T("memory.showHint", nil))
	return SlashCommandResult{Output: strings.Join(out, "\n"), LocalOnly: true}
}
