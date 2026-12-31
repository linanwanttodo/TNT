// 一次性迁移到统一设置：config.yaml/config.json 模型、globalContext 的
// sharedConfig 与 selections、*-state.json 开关、多 profile 文件汇聚到
// <globalDir>/settings.json。标记文件保证幂等，写前备份、写后自检、失败回滚。
// 旧文件原地保留（双读窗口仍需要），只填缺口，已有设置值始终优先。
//
// 来源：core/settings/migration.ts
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// MigrationReport 是一次迁移的结果。
type MigrationReport struct {
	Status                string   `json:"status"`
	BackupDir             string   `json:"backupDir,omitempty"`
	MigratedKeys          []string `json:"migratedKeys"`
	Dropped               []string `json:"dropped"`
	Warnings              []string `json:"warnings"`
	PlaintextSecretModels []string `json:"plaintextSecretModels"`
	Error                 string   `json:"error,omitempty"`
}

var (
	migrationMarkerRelative = filepath.Join(".migrations", "unified-settings-v1.json")
	reportRelative          = filepath.Join(".migrations", "unified-settings-v1-report.json")
	profileDirs             = []string{"assistants", "agents", "configs"}
	stateFiles              = []string{
		"memory-state.json",
		"commands-state.json",
		"skills-state.json",
		"subagents-state.json",
	}
	unsafeNamePattern = regexp.MustCompile(`[^A-Za-z0-9._-]+`)
)

func readYamlSafe(file string) map[string]any {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var parsed any
	if err := yaml.Unmarshal(data, &parsed); err != nil {
		return nil
	}
	record, ok := asRecord(parsed)
	if !ok {
		return nil
	}
	return record
}

func fileMtimeMs(file string) float64 {
	info, err := os.Stat(file)
	if err != nil {
		return 0
	}
	return float64(info.ModTime().UnixNano()) / 1e6
}

func migrationTimestamp(now time.Time) string {
	return fmt.Sprintf("%s-%s", now.Format("20060102"), now.Format("150405"))
}

type migrationContext struct {
	target       map[string]any
	migratedKeys map[string]struct{}
	report       *MigrationReport
}

// fillValue 是只填缺口的合并：已有值优先，对象逐 key 合并。
func fillValue(ctx *migrationContext, target map[string]any, key string, value any, topKey string) {
	if value == nil {
		return
	}
	existing, exists := target[key]
	if !exists || existing == nil {
		target[key] = value
		ctx.migratedKeys[topKey] = struct{}{}
		return
	}
	existingMap, existingOK := asRecord(existing)
	valueMap, valueOK := asRecord(value)
	if existingOK && valueOK {
		for subKey, subValue := range valueMap {
			fillValue(ctx, existingMap, subKey, subValue, topKey)
		}
	}
}

func fillTop(ctx *migrationContext, key string, value any) {
	fillValue(ctx, ctx.target, key, value, key)
}

// fillModels 按 name 填充：已有条目优先，新名字按序追加。
func fillModels(ctx *migrationContext, models []map[string]any) {
	if len(models) == 0 {
		return
	}
	existing := []any{}
	if list, ok := anySliceOK(ctx.target["models"]); ok {
		existing = append(existing, list...)
	}
	names := map[any]struct{}{}
	for _, entry := range existing {
		if entryMap, ok := asRecord(entry); ok {
			names[entryMap["name"]] = struct{}{}
		}
	}
	added := false
	for _, model := range models {
		if _, exists := names[model["name"]]; exists {
			continue
		}
		existing = append(existing, model)
		names[model["name"]] = struct{}{}
		added = true
	}
	if added || ctx.target["models"] == nil {
		ctx.target["models"] = existing
		if added {
			ctx.migratedKeys["models"] = struct{}{}
		}
	}
}

// convertModels 把配置文件的模型条目转成设置模型（title→name，保留未知 key，明文 apiKey 原样保留并报告）。
func convertModels(ctx *migrationContext, rawModels any, sourceLabel string) []map[string]any {
	list, ok := anySliceOK(rawModels)
	if !ok {
		return nil
	}
	models := []map[string]any{}
	for _, entry := range list {
		entryMap, ok := asRecord(entry)
		if !ok {
			ctx.report.Warnings = append(ctx.report.Warnings, sourceLabel+": skipped a non-object model entry")
			continue
		}
		name := ""
		if text, ok := entryMap["name"].(string); ok {
			name = text
		} else if text, ok := entryMap["title"].(string); ok {
			name = text
		}
		if name == "" {
			ctx.report.Warnings = append(ctx.report.Warnings, sourceLabel+": skipped a model without a name")
			continue
		}
		model := cloneMap(entryMap)
		model["name"] = name
		delete(model, "title")
		if apiKey, ok := model["apiKey"].(string); ok && apiKey != "" {
			ctx.report.PlaintextSecretModels = append(ctx.report.PlaintextSecretModels, name)
		}
		models = append(models, model)
	}
	return models
}

func baseNameWithoutExt(path string) string {
	base := filepath.Base(path)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

// writeMarkdownEntries 把 rules/prompts 条目写成 Markdown 文件，绝不覆盖已有文件。
func writeMarkdownEntries(ctx *migrationContext, globalDir, kind string, entries any, sourceLabel string) {
	list, ok := anySliceOK(entries)
	if !ok {
		return
	}
	dir := filepath.Join(globalDir, kind)
	for index, entry := range list {
		name := ""
		content := ""
		hasContent := false
		if text, ok := entry.(string); ok {
			content = text
			hasContent = true
			singular := kind
			if strings.HasSuffix(kind, "s") {
				singular = kind[:len(kind)-1]
			}
			name = fmt.Sprintf("%s-%s-%d", baseNameWithoutExt(sourceLabel), singular, index+1)
		} else if entryMap, ok := asRecord(entry); ok {
			if text, ok := entryMap["name"].(string); ok {
				name = text
			}
			var body any
			for _, key := range []string{"content", "prompt", "rule"} {
				if entryMap[key] != nil {
					body = entryMap[key]
					break
				}
			}
			if text, ok := body.(string); ok {
				content = text
				hasContent = content != ""
			}
			if !hasContent {
				if uses, ok := entryMap["uses"].(string); ok {
					ctx.report.Dropped = append(ctx.report.Dropped, fmt.Sprintf("%s: %s[%d] (uses: %s)", sourceLabel, kind, index, uses))
					continue
				}
			}
		}
		if name == "" || !hasContent {
			ctx.report.Dropped = append(ctx.report.Dropped, fmt.Sprintf("%s: %s[%d]", sourceLabel, kind, index))
			continue
		}
		safeName := unsafeNamePattern.ReplaceAllString(name, "-")
		file := filepath.Join(dir, safeName+".md")
		suffix := 2
		for {
			if _, err := os.Stat(file); err != nil {
				break
			}
			file = filepath.Join(dir, fmt.Sprintf("%s-%d.md", safeName, suffix))
			suffix++
		}
		_ = os.MkdirAll(dir, 0o755)
		out := content
		if !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		_ = os.WriteFile(file, []byte(out), 0o644)
		ctx.migratedKeys[kind] = struct{}{}
	}
}

// migrateSharedConfig 把 globalContext 的 sharedConfig 映射到 ui/autocomplete/indexing/telemetry。
func migrateSharedConfig(ctx *migrationContext, sharedConfig map[string]any) {
	ui := map[string]any{}
	for _, key := range []string{
		"fontSize", "codeWrap", "showSessionTabs", "codeBlockToolbarPosition",
		"displayRawMarkdown", "showChatScrollbar", "continueAfterToolRejection",
		"disableSessionTitles",
	} {
		if value, exists := sharedConfig[key]; exists && value != nil {
			ui[key] = value
		}
	}
	if len(ui) > 0 {
		fillTop(ctx, "ui", ui)
	}

	autocomplete := map[string]any{}
	if value, exists := sharedConfig["useAutocompleteCache"]; exists && value != nil {
		autocomplete["useCache"] = value
	}
	if value, exists := sharedConfig["useAutocompleteMultilineCompletions"]; exists && value != nil {
		autocomplete["multiline"] = value
	}
	if value, exists := sharedConfig["disableAutocompleteInFiles"]; exists && value != nil {
		autocomplete["disableInFiles"] = value
	}
	if value, exists := sharedConfig["modelTimeout"]; exists && value != nil {
		autocomplete["timeout"] = value
	}
	if value, exists := sharedConfig["debounceDelay"]; exists && value != nil {
		autocomplete["debounce"] = value
	}
	if len(autocomplete) > 0 {
		fillTop(ctx, "autocomplete", autocomplete)
	}

	if disabled, ok := sharedConfig["disableIndexing"].(bool); ok {
		fillTop(ctx, "indexing", map[string]any{"enabled": !disabled})
	}
	if allowed, ok := sharedConfig["allowAnonymousTelemetry"].(bool); ok {
		fillTop(ctx, "telemetry", map[string]any{"enabled": allowed})
	}

	for _, key := range []string{
		"useChromiumForDocsCrawling", "readResponseTTS", "promptPath",
		"enableExperimentalTools", "onlyUseSystemMessageTools",
		"codebaseToolCallingOnly", "enableStaticContextualization",
	} {
		if value, exists := sharedConfig[key]; exists && value != nil {
			ctx.report.Dropped = append(ctx.report.Dropped, "sharedConfig."+key)
		}
	}
}

func writeMigrationJSON(file string, payload any) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	return util.WriteFileAtomically(file, string(data)+"\n")
}

func writeMarker(globalDir string, marker map[string]any) error {
	return writeMigrationJSON(filepath.Join(globalDir, migrationMarkerRelative), marker)
}

func chmodQuiet(file string, mode os.FileMode) {
	_ = os.Chmod(file, mode)
}

// writeReport 持久化迁移报告（可能含明文密钥模型名），0600 写在标记旁边。
func writeReport(globalDir string, report MigrationReport) {
	file := filepath.Join(globalDir, reportRelative)
	if err := writeMigrationJSON(file, report); err != nil {
		return
	}
	chmodQuiet(file, 0o600)
}

func collectProfileFiles(base string) []string {
	found := []string{}
	for _, dir := range profileDirs {
		profileDir := filepath.Join(base, dir)
		info, err := os.Lstat(profileDir)
		if err != nil || !info.IsDir() {
			continue
		}
		entries, err := os.ReadDir(profileDir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !profileYAMLPattern.MatchString(entry.Name()) {
				continue
			}
			file := filepath.Join(profileDir, entry.Name())
			if IsRegularFile(file) {
				found = append(found, file)
			}
		}
	}
	sort.Strings(found)
	return found
}

func migrationSourceFiles(globalDir, cwd string, fixedSources []string) []string {
	sourceFiles := append([]string{}, fixedSources...)
	for _, base := range []string{globalDir, filepath.Join(cwd, ".tnt")} {
		for _, dir := range profileDirs {
			entries, err := os.ReadDir(filepath.Join(base, dir))
			if err != nil {
				continue
			}
			for _, entry := range entries {
				if profileYAMLPattern.MatchString(entry.Name()) {
					sourceFiles = append(sourceFiles, filepath.Join(base, dir, entry.Name()))
				}
			}
		}
	}
	return sourceFiles
}

func retryAfterFailedMarker(priorMarker map[string]any, sourceFiles []string) bool {
	at, ok := priorMarker["at"].(string)
	if !ok {
		return true
	}
	parsed, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return true
	}
	failedAtMs := float64(parsed.UnixNano()) / 1e6
	for _, file := range sourceFiles {
		if fileMtimeMs(file) > failedAtMs {
			return true
		}
	}
	return false
}

func stringEntries(value any) []string {
	list, ok := anySliceOK(value)
	if !ok {
		return []string{}
	}
	out := []string{}
	for _, entry := range list {
		if text, ok := entry.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

func loadPriorReport(globalDir string, priorMarker map[string]any, markerPath string, report *MigrationReport) {
	priorReport := ReadSettingsFileSafe(filepath.Join(globalDir, reportRelative))
	if priorReport != nil {
		report.MigratedKeys = stringEntries(priorReport["migratedKeys"])
		report.Dropped = stringEntries(priorReport["dropped"])
		report.Warnings = stringEntries(priorReport["warnings"])
		report.PlaintextSecretModels = stringEntries(priorReport["plaintextSecretModels"])
		if backupDir, ok := priorReport["backupDir"].(string); ok {
			report.BackupDir = backupDir
		}
	}
	if priorMarker["status"] == "failed" {
		priorError := "unknown error"
		if raw, exists := priorMarker["error"]; exists && raw != nil {
			priorError = fmt.Sprint(raw)
		}
		report.Warnings = append(report.Warnings, fmt.Sprintf(
			"previous migration failed (%s); fix the reported problem (migration then retries automatically) or delete %s to retry now",
			priorError, markerPath,
		))
	}
}

func applyProfileTrustGate(report *MigrationReport, cwd string, globalProfileFiles, projectProfileFiles []string, projectTrusted bool) []string {
	if projectTrusted {
		return append(append([]string{}, globalProfileFiles...), projectProfileFiles...)
	}
	for _, file := range projectProfileFiles {
		relative, err := filepath.Rel(cwd, file)
		if err != nil {
			relative = file
		}
		report.Dropped = append(report.Dropped, relative+": skipped, project is not trusted (models/rules/prompts are not promoted to user settings)")
	}
	if len(projectProfileFiles) > 0 {
		report.Warnings = append(report.Warnings, fmt.Sprintf(
			"skipped %d untrusted project profile(s) under %s; trust the project and delete the migration marker to migrate them",
			len(projectProfileFiles), filepath.Join(cwd, ".tnt"),
		))
	}
	return globalProfileFiles
}

func createMigrationContext(existingRaw, existingNormalized map[string]any, report *MigrationReport, settingsNeedsNormalization bool) *migrationContext {
	ctx := &migrationContext{
		target:       cloneMap(existingNormalized),
		migratedKeys: map[string]struct{}{},
		report:       report,
	}
	if settingsNeedsNormalization {
		for key, value := range existingNormalized {
			var rawValue any
			if existingRaw != nil {
				rawValue = existingRaw[key]
			}
			if !jsonEqual(rawValue, value) {
				ctx.migratedKeys[key] = struct{}{}
			}
		}
	}
	return ctx
}

func copyBackupFiles(backupDir string, backupSources [][2]string) {
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return
	}
	chmodQuiet(backupDir, 0o700)
	for _, entry := range backupSources {
		source, name := entry[0], entry[1]
		info, err := os.Stat(source)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		data, err := os.ReadFile(source)
		if err != nil {
			continue
		}
		dest := filepath.Join(backupDir, name)
		if err := os.WriteFile(dest, data, 0o600); err != nil {
			continue
		}
		chmodQuiet(dest, 0o600)
	}
}

func migrateConfigFiles(ctx *migrationContext, report *MigrationReport, globalDir string, files [][2]string) (string, float64) {
	configModel := ""
	configModelMtime := 0.0
	for _, entry := range files {
		file, label := entry[0], entry[1]
		if _, err := os.Stat(file); err != nil {
			continue
		}
		var parsed map[string]any
		if label == "config.yaml" {
			parsed = readYamlSafe(file)
		} else {
			parsed = ReadSettingsFileSafe(file)
		}
		if parsed == nil {
			report.Warnings = append(report.Warnings, label+": could not parse, skipped")
			continue
		}
		fillModels(ctx, convertModels(ctx, parsed["models"], label))
		if providers, ok := asRecord(parsed["providers"]); ok {
			fillTop(ctx, "providers", providers)
			for name, provider := range providers {
				providerMap, ok := asRecord(provider)
				if !ok {
					continue
				}
				if _, isPlain := providerMap["apiKey"].(string); isPlain {
					report.PlaintextSecretModels = append(report.PlaintextSecretModels, "providers."+name)
				}
			}
		}
		if configModel == "" {
			if text, ok := parsed["model"].(string); ok {
				configModel = text
				configModelMtime = fileMtimeMs(file)
			}
		}
		writeMarkdownEntries(ctx, globalDir, "rules", parsed["rules"], label)
		writeMarkdownEntries(ctx, globalDir, "prompts", parsed["prompts"], label)
		for key := range parsed {
			switch key {
			case "models", "providers", "model", "rules", "prompts":
			default:
				report.Dropped = append(report.Dropped, label+": "+key)
			}
		}
	}
	return configModel, configModelMtime
}

func collectModelRoles(ctx *migrationContext, byProfile map[string]any) string {
	chatRoleModel := ""
	modelRoles := map[string]string{}
	profileIDs := make([]string, 0, len(byProfile))
	for id := range byProfile {
		profileIDs = append(profileIDs, id)
	}
	sort.Strings(profileIDs)
	for _, id := range profileIDs {
		selections, ok := asRecord(byProfile[id])
		if !ok {
			continue
		}
		roles := make([]string, 0, len(selections))
		for role := range selections {
			roles = append(roles, role)
		}
		sort.Strings(roles)
		for _, role := range roles {
			name, ok := selections[role].(string)
			if !ok || name == "" {
				continue
			}
			if role == "chat" {
				if chatRoleModel == "" {
					chatRoleModel = name
				}
			} else if _, exists := modelRoles[role]; !exists {
				modelRoles[role] = name
			}
		}
	}
	if len(modelRoles) > 0 {
		top := map[string]any{}
		for role, name := range modelRoles {
			top[role] = name
		}
		fillTop(ctx, "modelRoles", top)
	}
	return chatRoleModel
}

func migrateGlobalContext(ctx *migrationContext, report *MigrationReport, globalContextPath string) (string, string) {
	if _, err := os.Stat(globalContextPath); err != nil {
		return "", ""
	}
	globalContext := ReadSettingsFileSafe(globalContextPath)
	if globalContext == nil {
		report.Warnings = append(report.Warnings, "globalContext.json: could not parse, skipped")
		return "", ""
	}
	if sharedConfig, ok := asRecord(globalContext["sharedConfig"]); ok {
		migrateSharedConfig(ctx, sharedConfig)
	}
	cliSelectedModel := ""
	if text, ok := globalContext["cliSelectedModel"].(string); ok {
		cliSelectedModel = text
	}
	chatRoleModel := ""
	if byProfile, ok := asRecord(globalContext["selectedModelsByProfileId"]); ok {
		chatRoleModel = collectModelRoles(ctx, byProfile)
	}
	return cliSelectedModel, chatRoleModel
}

func migrateStateFiles(ctx *migrationContext, globalDir string) {
	memoryState := ReadSettingsFileSafe(filepath.Join(globalDir, "memory-state.json"))
	if memoryState != nil {
		if enabled, ok := memoryState["enabled"].(bool); ok {
			fillTop(ctx, "memory", map[string]any{"enabled": enabled})
		}
	}
	for _, pair := range [][2]string{{"commands-state.json", "commands"}, {"skills-state.json", "skills"}} {
		state := ReadSettingsFileSafe(filepath.Join(globalDir, pair[0]))
		if state == nil {
			continue
		}
		if list, ok := anySliceOK(state["disabled"]); ok {
			disabled := []any{}
			for _, entry := range list {
				if text, ok := entry.(string); ok {
					disabled = append(disabled, text)
				}
			}
			fillTop(ctx, pair[1], map[string]any{"disabled": disabled})
		}
	}
	subagentsState := ReadSettingsFileSafe(filepath.Join(globalDir, "subagents-state.json"))
	if subagentsState != nil {
		if agents, ok := asRecord(subagentsState["agents"]); ok {
			fillTop(ctx, "subagents", agents)
		}
	}
}

func migrateProfileFile(ctx *migrationContext, report *MigrationReport, globalDir, cwd, file string) {
	parsed := readYamlSafe(file)
	base := cwd
	if strings.HasPrefix(file, globalDir) {
		base = globalDir
	}
	label, err := filepath.Rel(base, file)
	if err != nil {
		label = file
	}
	label = filepath.ToSlash(label)
	if parsed == nil {
		report.Warnings = append(report.Warnings, label+": could not parse, skipped")
		return
	}
	profileName := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	models := convertModels(ctx, parsed["models"], label)
	existingNames := map[string]struct{}{}
	if list, ok := anySliceOK(ctx.target["models"]); ok {
		for _, entry := range list {
			if entryMap, ok := asRecord(entry); ok {
				if name, ok := entryMap["name"].(string); ok {
					existingNames[name] = struct{}{}
				}
			}
		}
	}
	for _, model := range models {
		name, _ := model["name"].(string)
		if _, exists := existingNames[name]; exists {
			renamed := fmt.Sprintf("%s (%s)", name, profileName)
			suffix := 2
			for {
				if _, exists := existingNames[renamed]; !exists {
					break
				}
				renamed = fmt.Sprintf("%s (%s %d)", name, profileName, suffix)
				suffix++
			}
			report.Warnings = append(report.Warnings, fmt.Sprintf("%s: model %q already exists, migrated as %q", label, name, renamed))
			// 让明文密钥报告指向最终名字。
			for i := len(report.PlaintextSecretModels) - 1; i >= 0; i-- {
				if report.PlaintextSecretModels[i] == name {
					report.PlaintextSecretModels[i] = renamed
					break
				}
			}
			model["name"] = renamed
			name = renamed
		}
		existingNames[name] = struct{}{}
	}
	fillModels(ctx, models)
	writeMarkdownEntries(ctx, globalDir, "rules", parsed["rules"], label)
	writeMarkdownEntries(ctx, globalDir, "prompts", parsed["prompts"], label)
	for key := range parsed {
		switch key {
		case "models", "rules", "prompts":
		default:
			report.Dropped = append(report.Dropped, label+": "+key)
		}
	}
}

func writeMigratedSettings(ctx *migrationContext, report *MigrationReport, globalDir, settingsPath string) error {
	expectedModelCount := 0
	if list, ok := anySliceOK(ctx.target["models"]); ok {
		expectedModelCount = len(list)
	}
	if err := os.MkdirAll(globalDir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(ctx.target, "", "  ")
	if err != nil {
		return err
	}
	if err := util.WriteFileAtomically(settingsPath, string(data)+"\n"); err != nil {
		return err
	}
	chmodQuiet(settingsPath, 0o600)

	reread := ReadSettingsFileSafe(settingsPath)
	if reread == nil {
		return errors.New("self-check: settings.json unreadable")
	}
	validated, validationErrors := ValidateSettingsLayer(NormalizeSettingsLayer(reread), ScopeUser)
	for _, validationError := range validationErrors {
		key := validationError.Key
		if key == "" {
			key = "(root)"
		}
		report.Warnings = append(report.Warnings, fmt.Sprintf("self-check: settings field %s will be ignored when loaded: %s", key, validationError.Message))
	}
	actualModelCount := 0
	if list, ok := anySliceOK(validated["models"]); ok {
		actualModelCount = len(list)
	}
	if actualModelCount != expectedModelCount {
		noun := "entries"
		if expectedModelCount-actualModelCount == 1 {
			noun = "entry"
		}
		report.Warnings = append(report.Warnings, fmt.Sprintf(
			"self-check: %d model %s will be ignored when loaded (see field warnings above)",
			expectedModelCount-actualModelCount, noun,
		))
	}
	return nil
}

func hasBaseLegacySources(globalDir, configYamlPath, configJsonPath, configTsPath, globalContextPath string) bool {
	for _, file := range []string{configYamlPath, configJsonPath, configTsPath, globalContextPath} {
		if _, err := os.Stat(file); err == nil {
			return true
		}
	}
	for _, file := range stateFiles {
		if _, err := os.Stat(filepath.Join(globalDir, file)); err == nil {
			return true
		}
	}
	return false
}

func onlyUntrustedProjectProfiles(projectTrusted bool, projectProfileFiles, globalProfileFiles []string, hasBaseLegacySources, settingsNeedsNormalization bool) bool {
	return !projectTrusted && len(projectProfileFiles) > 0 && !hasBaseLegacySources && len(globalProfileFiles) == 0 && !settingsNeedsNormalization
}

func rollbackSettings(backupDir, settingsPath string, existingRaw map[string]any) {
	backedUp := filepath.Join(backupDir, "settings.json")
	if data, err := os.ReadFile(backedUp); err == nil {
		_ = os.WriteFile(settingsPath, data, 0o600)
		return
	}
	if existingRaw == nil {
		if info, err := os.Stat(settingsPath); err == nil && info.Mode().IsRegular() {
			_ = os.Remove(settingsPath)
		}
	}
}

const (
	migrationLockFile    = ".migrations/unified-settings.lock"
	migrationLockStaleMs = 5 * 60 * 1000
)

// acquireMigrationLock 获取跨进程迁移锁；被其他活跃进程持有时返回 nil。
func acquireMigrationLock(globalDir string) func() {
	lockPath := filepath.Join(globalDir, filepath.FromSlash(migrationLockFile))
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o755); err != nil {
		return nil
	}
	for attempt := 0; attempt < 2; attempt++ {
		fd, err := os.OpenFile(lockPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			_, _ = fd.WriteString(fmt.Sprintf("%d %d\n", os.Getpid(), time.Now().UnixMilli()))
			_ = fd.Close()
			return func() {
				_ = os.Remove(lockPath)
			}
		}
		if !os.IsExist(err) {
			return nil
		}
		info, statErr := os.Stat(lockPath)
		if statErr != nil {
			return nil
		}
		age := time.Since(info.ModTime()).Milliseconds()
		if age < migrationLockStaleMs {
			return nil
		}
		// 过期锁：删除后重试一次。
		if removeErr := os.Remove(lockPath); removeErr != nil {
			return nil
		}
	}
	return nil
}

// MigrateUnifiedSettingsOptions 是迁移参数。
type MigrateUnifiedSettingsOptions struct {
	HomeDir          string
	GlobalDir        string
	Cwd              string
	Now              time.Time
	IsProjectTrusted func(cwd string) bool
}

// MigrateUnifiedSettings 运行一次统一设置迁移（带跨进程锁）。
func MigrateUnifiedSettings(opts MigrateUnifiedSettingsOptions) MigrationReport {
	release := acquireMigrationLock(opts.GlobalDir)
	if release == nil {
		return MigrationReport{
			Status:                "already",
			MigratedKeys:          []string{},
			Dropped:               []string{},
			Warnings:              []string{"another process is migrating unified settings; retrying on the next launch"},
			PlaintextSecretModels: []string{},
		}
	}
	defer release()
	return runUnifiedSettingsMigration(opts)
}

func runUnifiedSettingsMigration(opts MigrateUnifiedSettingsOptions) MigrationReport {
	globalDir := opts.GlobalDir
	cwd := opts.Cwd
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	report := &MigrationReport{
		Status:                "nothing",
		MigratedKeys:          []string{},
		Dropped:               []string{},
		Warnings:              []string{},
		PlaintextSecretModels: []string{},
	}

	markerPath := filepath.Join(globalDir, migrationMarkerRelative)
	settingsPath := filepath.Join(globalDir, "settings.json")
	configYamlPath := filepath.Join(globalDir, "config.yaml")
	configJsonPath := filepath.Join(globalDir, "config.json")
	configTsPath := filepath.Join(globalDir, "config.ts")
	globalContextPath := filepath.Join(globalDir, "index", "globalContext.json")

	priorMarker := ReadSettingsFileSafe(markerPath)
	retryAfterFailure := false
	if priorMarker != nil && priorMarker["status"] == "failed" {
		fixedSources := []string{settingsPath, configYamlPath, configJsonPath, configTsPath, globalContextPath}
		for _, file := range stateFiles {
			fixedSources = append(fixedSources, filepath.Join(globalDir, file))
		}
		retryAfterFailure = retryAfterFailedMarker(priorMarker, migrationSourceFiles(globalDir, cwd, fixedSources))
		if retryAfterFailure {
			priorError := "unknown error"
			if raw, exists := priorMarker["error"]; exists && raw != nil {
				priorError = fmt.Sprint(raw)
			}
			report.Warnings = append(report.Warnings, fmt.Sprintf("retrying unified settings migration after a previous failure (%s)", priorError))
		}
	}
	if priorMarker != nil && !retryAfterFailure {
		report.Status = "already"
		loadPriorReport(globalDir, priorMarker, markerPath, report)
		return *report
	}

	globalProfileFiles := collectProfileFiles(globalDir)
	projectProfileFiles := collectProfileFiles(filepath.Join(cwd, ".tnt"))
	projectTrusted := false
	if opts.IsProjectTrusted != nil {
		projectTrusted = opts.IsProjectTrusted(cwd)
	} else {
		projectTrusted = IsProjectExplicitlyTrusted(cwd, globalDir)
	}
	profileFiles := applyProfileTrustGate(report, cwd, globalProfileFiles, projectProfileFiles, projectTrusted)

	existingRaw := ReadSettingsFileSafe(settingsPath)
	existingNormalized := map[string]any{}
	if existingRaw != nil {
		existingNormalized = NormalizeSettingsLayer(existingRaw)
	}
	settingsNeedsNormalization := existingRaw != nil && !jsonEqual(existingRaw, existingNormalized)

	baseLegacySources := hasBaseLegacySources(globalDir, configYamlPath, configJsonPath, configTsPath, globalContextPath)
	hasLegacySource := baseLegacySources || len(profileFiles) > 0 || len(projectProfileFiles) > 0 || settingsNeedsNormalization

	if _, err := os.Stat(settingsPath); err == nil && existingRaw == nil {
		// 现有 settings.json 格式错误：拒绝覆盖，保持文件原样且不写标记。
		report.Status = "failed"
		report.Error = "existing settings file is malformed, refusing to overwrite: " + settingsPath
		report.Warnings = append(report.Warnings, report.Error)
		writeReport(globalDir, *report)
		return *report
	}

	if onlyUntrustedProjectProfiles(projectTrusted, projectProfileFiles, globalProfileFiles, baseLegacySources, settingsNeedsNormalization) {
		writeReport(globalDir, *report)
		return *report
	}

	if !hasLegacySource {
		_ = writeMarker(globalDir, map[string]any{
			"version": 1,
			"status":  "nothing",
			"at":      now.UTC().Format("2006-01-02T15:04:05.000Z"),
		})
		writeReport(globalDir, *report)
		return *report
	}

	backupDir := filepath.Join(globalDir, "backups", migrationTimestamp(now))
	backupSources := [][2]string{
		{configYamlPath, "config.yaml"},
		{configJsonPath, "config.json"},
		{globalContextPath, "globalContext.json"},
		{settingsPath, "settings.json"},
	}
	for _, file := range stateFiles {
		backupSources = append(backupSources, [2]string{filepath.Join(globalDir, file), file})
	}

	ctx := createMigrationContext(existingRaw, existingNormalized, report, settingsNeedsNormalization)

	runErr := func() error {
		copyBackupFiles(backupDir, backupSources)
		report.BackupDir = backupDir

		if _, err := os.Stat(configTsPath); err == nil {
			report.Warnings = append(report.Warnings, "config.ts is executable configuration and cannot be migrated automatically; move its models/settings into settings.json manually, then delete config.ts")
		}

		configModel, configModelMtime := migrateConfigFiles(ctx, report, globalDir, [][2]string{
			{configYamlPath, "config.yaml"},
			{configJsonPath, "config.json"},
		})

		cliSelectedModel, chatRoleModel := migrateGlobalContext(ctx, report, globalContextPath)

		defaultModel := configModel
		if defaultModel == "" {
			defaultModel = cliSelectedModel
		}
		if defaultModel == "" {
			defaultModel = chatRoleModel
		}
		if configModel != "" && cliSelectedModel != "" && configModel != cliSelectedModel {
			cliWins := fileMtimeMs(globalContextPath) > configModelMtime
			if cliWins {
				defaultModel = cliSelectedModel
			} else {
				defaultModel = configModel
			}
			report.Warnings = append(report.Warnings, fmt.Sprintf(
				`default model conflict: config model %q vs cliSelectedModel %q; kept %q (newer file)`,
				configModel, cliSelectedModel, defaultModel,
			))
		}
		if defaultModel != "" {
			fillTop(ctx, "model", defaultModel)
		}

		migrateStateFiles(ctx, globalDir)

		for _, file := range profileFiles {
			migrateProfileFile(ctx, report, globalDir, cwd, file)
		}

		if len(report.PlaintextSecretModels) > 0 {
			report.Warnings = append(report.Warnings, fmt.Sprintf(
				`plaintext apiKey kept in user settings for: %s; consider moving them to {"$secret": "name"} or {"$env": "NAME"}`,
				strings.Join(report.PlaintextSecretModels, ", "),
			))
		}

		if err := writeMigratedSettings(ctx, report, globalDir, settingsPath); err != nil {
			return err
		}

		keys := make([]string, 0, len(ctx.migratedKeys))
		for key := range ctx.migratedKeys {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		report.MigratedKeys = keys
		report.Status = "migrated"
		_ = writeMarker(globalDir, map[string]any{
			"version":               1,
			"status":                "migrated",
			"at":                    now.UTC().Format("2006-01-02T15:04:05.000Z"),
			"backupDir":             backupDir,
			"migratedKeys":          report.MigratedKeys,
			"dropped":               report.Dropped,
			"warnings":              report.Warnings,
			"plaintextSecretModels": report.PlaintextSecretModels,
		})
		writeReport(globalDir, *report)
		return nil
	}()

	if runErr != nil {
		message := runErr.Error()
		rollbackSettings(backupDir, settingsPath, existingRaw)
		report.Status = "failed"
		report.Error = message
		keys := make([]string, 0, len(ctx.migratedKeys))
		for key := range ctx.migratedKeys {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		report.MigratedKeys = keys
		_ = writeMarker(globalDir, map[string]any{
			"version":   1,
			"status":    "failed",
			"at":        now.UTC().Format("2006-01-02T15:04:05.000Z"),
			"backupDir": backupDir,
			"error":     message,
			"dropped":   report.Dropped,
			"warnings":  report.Warnings,
		})
		writeReport(globalDir, *report)
	}
	return *report
}

var guiPrefFields = map[string]string{
	"submitWithCtrlEnter": "boolean",
	"newMessages":         "string",
	"queuedMessages":      "string",
	"usageSummary":        "string",
}

// GuiLocalStoragePrefs 是 GUI localStorage 里的偏好。
type GuiLocalStoragePrefs struct {
	Language           string
	HasLanguage        bool
	FontSize           any
	HasFontSize        bool
	AgentSettingsPrefs map[string]any
}

// MergeGuiLocalStoragePrefsResult 是偏好合并结果。
type MergeGuiLocalStoragePrefsResult struct {
	Applied []string `json:"applied"`
	Ignored []string `json:"ignored"`
}

// MergeGuiLocalStoragePrefsOptions 是偏好合并参数。
type MergeGuiLocalStoragePrefsOptions struct {
	GlobalDir string
	HomeDir   string
	Cwd       string
	Prefs     GuiLocalStoragePrefs
}

// MergeGuiLocalStoragePrefs 把 GUI localStorage 偏好只填缺口地合入 user 设置。
func MergeGuiLocalStoragePrefs(opts MergeGuiLocalStoragePrefsOptions) MergeGuiLocalStoragePrefsResult {
	applied := []string{}
	ignored := []string{}
	settingsPath := filepath.Join(opts.GlobalDir, "settings.json")

	current := map[string]any{}
	if _, err := os.Stat(settingsPath); err == nil {
		parsed := ReadSettingsFileSafe(settingsPath)
		if parsed == nil {
			if opts.Prefs.HasLanguage && opts.Prefs.Language != "" {
				ignored = append(ignored, "language")
			}
			if opts.Prefs.HasFontSize {
				ignored = append(ignored, "ui.fontSize")
			}
			for key := range opts.Prefs.AgentSettingsPrefs {
				ignored = append(ignored, "agentSettingsPrefs."+key)
			}
			return MergeGuiLocalStoragePrefsResult{Applied: applied, Ignored: ignored}
		}
		current = parsed
	}
	normalized := NormalizeSettingsLayer(current)
	ui, hasUI := asRecord(normalized["ui"])
	if hasUI {
		ui = cloneMap(ui)
	} else {
		ui = map[string]any{}
	}
	uiChanged := false

	if opts.Prefs.HasLanguage && opts.Prefs.Language != "" {
		if normalized["language"] == nil {
			language := NormalizeLanguage(opts.Prefs.Language)
			normalized["language"] = language
			normalized["locale"] = language
			applied = append(applied, "language")
		}
	}
	if opts.Prefs.HasFontSize {
		if _, ok := asNumber(opts.Prefs.FontSize); ok {
			if ui["fontSize"] == nil {
				ui["fontSize"] = opts.Prefs.FontSize
				uiChanged = true
				applied = append(applied, "ui.fontSize")
			}
		}
	}
	prefKeys := make([]string, 0, len(opts.Prefs.AgentSettingsPrefs))
	for key := range opts.Prefs.AgentSettingsPrefs {
		prefKeys = append(prefKeys, key)
	}
	sort.Strings(prefKeys)
	for _, key := range prefKeys {
		value := opts.Prefs.AgentSettingsPrefs[key]
		expectedType, known := guiPrefFields[key]
		if !known {
			ignored = append(ignored, "agentSettingsPrefs."+key)
			continue
		}
		if expectedType == "boolean" {
			if _, ok := value.(bool); !ok {
				ignored = append(ignored, "agentSettingsPrefs."+key)
				continue
			}
		} else if _, ok := value.(string); !ok {
			ignored = append(ignored, "agentSettingsPrefs."+key)
			continue
		}
		if ui[key] == nil {
			ui[key] = value
			uiChanged = true
			applied = append(applied, "ui."+key)
		}
	}

	if len(applied) > 0 {
		if uiChanged {
			normalized["ui"] = ui
		}
		_ = os.MkdirAll(opts.GlobalDir, 0o755)
		data, err := json.MarshalIndent(normalized, "", "  ")
		if err == nil {
			if writeErr := util.WriteFileAtomically(settingsPath, string(data)+"\n"); writeErr == nil {
				chmodQuiet(settingsPath, 0o600)
			}
		}
	}
	return MergeGuiLocalStoragePrefsResult{Applied: applied, Ignored: ignored}
}
