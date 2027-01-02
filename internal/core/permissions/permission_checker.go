// 工具调用权限检查：工具名/参数/主题规则匹配、路径解析、动态策略与收窄。
//
// 来源：core/permissions/permissionChecker.ts
package permissions

import (
	"encoding/json"
	"fmt"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"net/url"
	"reflect"
	"regexp"
	"strconv"
	"strings"
)

// ReadOnlyModeDenial 是只读模式拒绝命令时模型读到的说明。
const ReadOnlyModeDenial = "Blocked: this mode is read-only, and the command can modify the project. Ask the user to switch to agent mode to run it."

// DocumentOnlyModeDenial 是文档模式拒绝写入时的说明。
const DocumentOnlyModeDenial = "Blocked: this mode may only write documentation files (.md, .mdx, .markdown, .rst, .txt). Ask the user to switch to agent mode to change code."

// GitAliasAllowNotice 是允许规则命中配置定义的 git 调用时的说明。
const GitAliasAllowNotice = "This git subcommand is defined by config (an alias or an external git program), so an allow rule cannot answer for what it expands to. Approve this call to run it, or use the built-in subcommand it stands for."

// DangerousAllowNotice 是允许规则命中会启动其他程序的命令时的说明。
const DangerousAllowNotice = "This command starts a program that can run arbitrary code, so an allow rule for its first word cannot answer for what it does. Approve this call to run it, or narrow the rule to the exact command."

// ToolNarrowedAllowNotice 是只读工具自身分析否定了允许规则时的说明。
const ToolNarrowedAllowNotice = "This call reaches outside the area this read-only tool can search without a decision from you, so it needs approval despite an allow rule for the tool. Approve it to run it, or keep the call inside the workspace."

// PermissionCheckContext 是宿主注入给检查器的上下文。
type PermissionCheckContext struct {
	Catalog    func(toolName string) *PermissionToolInfo
	Boundary   *WorkspaceBoundary
	PatchPaths func(patch string) []string
}

// OutsideWorkspaceNotice 是策略允许但工作区不包含写入目标时的说明。
func OutsideWorkspaceNotice(filePath any, boundary *WorkspaceBoundary) string {
	if boundary == nil {
		boundary = DefaultWorkspaceBoundary
	}
	named := i18n.T("permissions.outsideWorkspaceDefaultPath", nil)
	if text, ok := filePath.(string); ok && strings.TrimSpace(text) != "" {
		named = text
	}
	return i18n.T("permissions.outsideWorkspaceNotice", map[string]any{"path": named, "root": boundary.Root()})
}

var (
	patchFileSectionPattern = regexp.MustCompile(`^\*\*\* (?:Add|Update|Delete) File:\s*(.+?)\s*$`)
	patchMoveToPattern      = regexp.MustCompile(`^\*\*\* Move to:\s*(.+?)\s*$`)
	bashToolPattern         = regexp.MustCompile(`^Bash\((.+)\)$`)
)

// ExtractPatchPaths 从 ApplyPatch 风格的补丁里提取文件名。
func ExtractPatchPaths(patch string) []string {
	paths := []string{}
	for _, line := range strings.Split(patch, "\n") {
		match := patchFileSectionPattern.FindStringSubmatch(line)
		if match == nil {
			match = patchMoveToPattern.FindStringSubmatch(line)
		}
		if match != nil && match[1] != "" {
			paths = append(paths, match[1])
		}
	}
	return paths
}

func resolvePatchPaths(patch string, patchPaths func(string) []string) []string {
	if patchPaths != nil {
		var extracted []string
		func() {
			defer func() { _ = recover() }()
			extracted = patchPaths(patch)
		}()
		if len(extracted) > 0 {
			return extracted
		}
	}
	return ExtractPatchPaths(patch)
}

func writtenPaths(toolArguments map[string]any, patchPaths func(string) []string) []string {
	if toolArguments == nil {
		return nil
	}
	single, ok := argStringOrNil(toolArguments["filepath"])
	if !ok {
		single, ok = argStringOrNil(toolArguments["file_path"])
	}
	if ok && strings.TrimSpace(single) != "" {
		return []string{single}
	}
	if patch, ok := toolArguments["patch"].(string); ok {
		return resolvePatchPaths(patch, patchPaths)
	}
	return nil
}

func argStringOrNil(value any) (string, bool) {
	if value == nil {
		return "", false
	}
	text, ok := value.(string)
	return text, ok
}

// MatchesToolPattern 判断工具名是否匹配模式（支持通配符与 Bash(...) 规则）。
func MatchesToolPattern(toolName, pattern string, toolArguments map[string]any, permission PermissionPolicy) bool {
	if pattern == "*" {
		return true
	}
	if pattern == toolName {
		return true
	}
	if match := bashToolPattern.FindStringSubmatch(pattern); match != nil {
		if toolName == "Bash" && toolArguments != nil {
			if commandValue, ok := toolArguments["command"]; ok && isTruthy(commandValue) {
				commandPattern := strings.TrimSpace(match[1])
				command := jsString(commandValue)
				if permission == PermissionAllow || permission == "" {
					return BashCommandMatches(command, commandPattern)
				}
				return BashCommandMatchesAnySegment(command, commandPattern)
			}
		}
		return false
	}
	if strings.Contains(pattern, "*") || strings.Contains(pattern, "?") {
		return globToRegexp(pattern).MatchString(toolName)
	}
	return false
}

func isTruthy(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case string:
		return v != ""
	case bool:
		return v
	case float64:
		return v != 0
	case int:
		return v != 0
	default:
		return true
	}
}

// jsString 等价于 JS 的 String(value ?? "")：数组用逗号连接，布尔/数字按其 JS 文本。
func jsString(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case bool:
		if v {
			return "true"
		}
		return "false"
	case float64:
		return strconv.FormatFloat(v, 'g', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(v), 'g', -1, 32)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case json.Number:
		return v.String()
	case []any:
		parts := make([]string, len(v))
		for i, item := range v {
			if item == nil {
				parts[i] = ""
			} else {
				parts[i] = jsString(item)
			}
		}
		return strings.Join(parts, ",")
	case map[string]any:
		return "[object Object]"
	default:
		return fmt.Sprint(value)
	}
}

var permissionPathArgumentKeys = map[string]struct{}{
	"filepath": {}, "file_path": {}, "path": {}, "dirpath": {},
}

func globMatches(pattern, value string) bool {
	return globToRegexp(pattern).MatchString(value)
}

func toPosix(value string) string {
	return strings.ReplaceAll(value, "\\", "/")
}

var driveAbsolutePattern = regexp.MustCompile(`^[A-Za-z]:/`)

func normalizePathPattern(pattern string) string {
	posix := toPosix(strings.TrimSpace(pattern))
	absolute := strings.HasPrefix(posix, "/") || driveAbsolutePattern.MatchString(posix)
	stack := []string{}
	for _, segment := range strings.Split(posix, "/") {
		if segment == "" || segment == "." {
			continue
		}
		if segment == ".." && len(stack) > 0 {
			last := stack[len(stack)-1]
			if last != ".." && !strings.ContainsAny(last, "*?") {
				stack = stack[:len(stack)-1]
				continue
			}
		}
		stack = append(stack, segment)
	}
	joined := strings.Join(stack, "/")
	if absolute {
		if strings.HasPrefix(posix, "/") {
			return "/" + joined
		}
		return joined
	}
	if joined == "" {
		return "."
	}
	return joined
}

func staticPrefixSegments(pattern string) []string {
	segments := []string{}
	for _, segment := range strings.Split(pattern, "/") {
		if segment == "" {
			continue
		}
		if strings.ContainsAny(segment, "*?") {
			break
		}
		segments = append(segments, segment)
	}
	return segments
}

func pathRuleMatches(candidate, pattern string, boundary *WorkspaceBoundary) bool {
	if strings.TrimSpace(candidate) == "" || strings.TrimSpace(pattern) == "" {
		return false
	}
	normalized := normalizePathPattern(pattern)
	candidateAbsolute := toPosix(boundary.ResolvePath(candidate))

	if strings.HasPrefix(normalized, "/") || driveAbsolutePattern.MatchString(normalized) {
		staticSegments := staticPrefixSegments(normalized)
		absolutePattern := normalized
		if len(staticSegments) > 0 {
			prefix := strings.Join(staticSegments, "/")
			if strings.HasPrefix(normalized, "/") {
				prefix = "/" + prefix
			}
			parts := strings.Split(normalized, "/")
			skip := len(staticSegments)
			if strings.HasPrefix(normalized, "/") {
				skip++
			}
			rest := parts[skip:]
			absolutePattern = strings.Join(append([]string{toPosix(boundary.ResolvePath(prefix))}, rest...), "/")
		}
		return globMatches(absolutePattern, candidateAbsolute)
	}

	if normalized == ".." || strings.HasPrefix(normalized, "../") {
		for _, relative := range boundary.RelativePaths(candidate) {
			if globMatches(normalized, relative) {
				return true
			}
		}
		return false
	}

	firstSegment := strings.Split(normalized, "/")[0]
	if strings.ContainsAny(firstSegment, "*?") {
		if globMatches(normalized, candidateAbsolute) {
			return true
		}
		for _, relative := range boundary.RelativePaths(candidate) {
			if globMatches(normalized, relative) {
				return true
			}
		}
		return false
	}

	staticSegments := staticPrefixSegments(normalized)
	if len(staticSegments) > 0 {
		prefixRelative := boundary.RelativePaths(strings.Join(staticSegments, "/"))[0]
		if prefixRelative == ".." || strings.HasPrefix(prefixRelative, "../") {
			rest := strings.Split(normalized, "/")[len(staticSegments):]
			absolutePattern := strings.Join(append([]string{toPosix(boundary.ResolvePath(strings.Join(staticSegments, "/")))}, rest...), "/")
			return globMatches(absolutePattern, candidateAbsolute)
		}
	}

	for _, relative := range boundary.RelativePaths(candidate) {
		if relative != ".." && !strings.HasPrefix(relative, "../") && globMatches(normalized, relative) {
			return true
		}
	}
	return false
}

// MatchesArgumentsContext 是参数匹配的上下文。
type MatchesArgumentsContext struct {
	Boundary   *WorkspaceBoundary
	ToolName   string
	PatchPaths func(patch string) []string
}

func resolveArgumentValue(args map[string]any, key string) (any, string) {
	alias := ""
	switch key {
	case "file_path":
		alias = "filepath"
	case "filepath":
		alias = "file_path"
	}
	value, hasValue := args[key]
	if !hasValue || value == nil {
		if alias != "" {
			if aliasValue, ok := args[alias]; ok && aliasValue != nil {
				return aliasValue, alias
			}
		}
	}
	sourceKey := key
	if !hasValue {
		if alias != "" {
			if _, aliasPresent := args[alias]; aliasPresent {
				sourceKey = alias
			}
		}
	}
	if value == nil && key == "pattern" {
		for _, name := range []string{"filepath", "file_path", "path", "dirpath", "url", "query"} {
			if candidate, ok := args[name]; ok && candidate != nil {
				return candidate, name
			}
		}
	}
	return value, sourceKey
}

func isPatchArgumentsRule(key string, pattern any, args map[string]any, context MatchesArgumentsContext) bool {
	if _, ok := pattern.(string); !ok {
		return false
	}
	if key == "patch" {
		return true
	}
	if key == "pattern" {
		if context.ToolName == "ApplyPatch" {
			return true
		}
		if args != nil {
			if _, ok := args["patch"].(string); ok {
				return true
			}
		}
	}
	return false
}

func matchesPatchArguments(args map[string]any, pattern string, permission PermissionPolicy, context MatchesArgumentsContext, boundary *WorkspaceBoundary) bool {
	if args == nil {
		return false
	}
	patch, ok := args["patch"].(string)
	if !ok {
		return false
	}
	paths := resolvePatchPaths(patch, context.PatchPaths)
	if len(paths) == 0 {
		return permission != PermissionAllow
	}
	if permission == PermissionAllow {
		for _, file := range paths {
			if !pathRuleMatches(file, pattern, boundary) {
				return false
			}
		}
		return true
	}
	for _, file := range paths {
		if pathRuleMatches(file, pattern, boundary) {
			return true
		}
	}
	return false
}

func matchesArgumentPattern(argValue, pattern any) bool {
	if patternString, ok := pattern.(string); ok && strings.ContainsAny(patternString, "*?") {
		stringValue := ""
		if argValue != nil {
			stringValue = jsString(argValue)
		}
		return globToRegexp(patternString).MatchString(stringValue)
	}
	if patternString, ok := pattern.(string); ok {
		valueString, ok := argValue.(string)
		return ok && valueString == patternString
	}
	if pattern == nil {
		return argValue == nil
	}
	return reflect.DeepEqual(argValue, pattern)
}

// MatchesArguments 检查工具调用参数是否匹配模式。
func MatchesArguments(args map[string]any, patterns map[string]any, permission PermissionPolicy, context MatchesArgumentsContext) bool {
	if patterns == nil {
		return true
	}
	if context.Boundary == nil {
		context.Boundary = DefaultWorkspaceBoundary
	}
	for key, pattern := range patterns {
		argValue, argSourceKey := resolveArgumentValue(args, key)

		if key == "command" && permission != "" {
			if patternString, ok := pattern.(string); ok {
				command := ""
				if argValue != nil {
					command = jsString(argValue)
				}
				var matches bool
				if permission == PermissionAllow {
					matches = BashCommandMatches(command, patternString)
				} else {
					matches = BashCommandMatchesAnySegment(command, patternString)
				}
				if !matches {
					return false
				}
				continue
			}
		}

		if patternString, ok := pattern.(string); ok && patternString == "*" {
			continue
		}

		if isPatchArgumentsRule(key, pattern, args, context) {
			patternString := pattern.(string)
			if !matchesPatchArguments(args, patternString, permission, context, context.Boundary) {
				return false
			}
			continue
		}

		if patternString, ok := pattern.(string); ok {
			if _, isPathKey := permissionPathArgumentKeys[argSourceKey]; isPathKey {
				valueString, ok := argValue.(string)
				if !ok || !pathRuleMatches(valueString, patternString, context.Boundary) {
					return false
				}
				continue
			}
		}

		if !matchesArgumentPattern(argValue, pattern) {
			return false
		}
	}
	return true
}

func pathSubjectValues(args map[string]any, patchPaths func(string) []string) ([]string, bool) {
	seen := map[string]struct{}{}
	values := []string{}
	add := func(value string) {
		if _, ok := seen[value]; !ok {
			seen[value] = struct{}{}
			values = append(values, value)
		}
	}
	if args != nil {
		for _, key := range []string{"filepath", "file_path", "path", "dirpath"} {
			if value, ok := args[key].(string); ok && strings.TrimSpace(value) != "" {
				add(value)
			}
		}
		if paths, ok := args["paths"].([]any); ok {
			for _, item := range paths {
				if value, ok := item.(string); ok && strings.TrimSpace(value) != "" {
					add(value)
				}
			}
		}
	}
	patchPresent := false
	if args != nil {
		if patch, ok := args["patch"].(string); ok {
			patchPresent = true
			for _, value := range resolvePatchPaths(patch, patchPaths) {
				if strings.TrimSpace(value) != "" {
					add(value)
				}
			}
		}
	}
	return values, patchPresent
}

func domainSubjectValues(toolName string, args map[string]any) []string {
	if args == nil {
		return nil
	}
	if toolName == "Fetch" {
		if rawURL, ok := args["url"].(string); ok {
			parsed, err := url.Parse(rawURL)
			if err != nil {
				return nil
			}
			hostname := strings.ToLower(parsed.Hostname())
			if hostname == "" {
				return nil
			}
			return []string{hostname}
		}
		return nil
	}
	if toolName == "WebSearch" {
		if domains, ok := args["domains"].([]any); ok {
			values := []string{}
			for _, item := range domains {
				if value, ok := item.(string); ok && strings.TrimSpace(value) != "" {
					values = append(values, strings.ToLower(strings.TrimSpace(value)))
				}
			}
			return values
		}
	}
	return nil
}

func matchesSubjectRule(policy ToolPermissionPolicy, toolCall ToolCallRequest, boundary *WorkspaceBoundary, patchPaths func(string) []string) bool {
	pattern := policy.SubjectPattern
	if policy.Subject == "" || pattern == "" {
		return false
	}
	args := toolCall.Arguments

	if policy.Subject == "command" {
		if toolCall.Name != "Bash" || args == nil {
			return false
		}
		command, ok := args["command"].(string)
		if !ok || strings.TrimSpace(command) == "" {
			return false
		}
		if policy.Permission == PermissionAllow {
			return BashCommandMatches(command, pattern)
		}
		return BashCommandMatchesAnySegment(command, pattern)
	}

	if policy.Subject == "path" {
		values, patchPresent := pathSubjectValues(args, patchPaths)
		if len(values) == 0 {
			return policy.Permission != PermissionAllow && patchPresent
		}
		matches := make([]bool, len(values))
		for i, value := range values {
			matches[i] = pathRuleMatches(value, pattern, boundary)
		}
		return combineMatches(matches, policy.Permission == PermissionAllow)
	}

	if policy.Subject == "domain" {
		values := domainSubjectValues(toolCall.Name, args)
		if len(values) == 0 {
			return false
		}
		normalizedPattern := strings.ToLower(pattern)
		matches := make([]bool, len(values))
		for i, value := range values {
			matches[i] = globMatches(normalizedPattern, value)
		}
		return combineMatches(matches, policy.Permission == PermissionAllow)
	}
	return false
}

func combineMatches(matches []bool, allow bool) bool {
	if allow {
		for _, match := range matches {
			if !match {
				return false
			}
		}
		return true
	}
	for _, match := range matches {
		if match {
			return true
		}
	}
	return false
}

func matchesPolicy(policy ToolPermissionPolicy, toolCall ToolCallRequest, boundary *WorkspaceBoundary, patchPaths func(string) []string) bool {
	if policy.Subject != "" {
		return matchesSubjectRule(policy, toolCall, boundary, patchPaths)
	}
	return MatchesToolPattern(toolCall.Name, policy.Tool, toolCall.Arguments, policy.Permission) &&
		MatchesArguments(toolCall.Arguments, policy.ArgumentMatches, policy.Permission, MatchesArgumentsContext{
			Boundary:   boundary,
			ToolName:   toolCall.Name,
			PatchPaths: patchPaths,
		})
}

func permissionPolicyToToolPolicy(permission PermissionPolicy) ToolPolicyVerdict {
	switch permission {
	case PermissionAllow:
		return ToolPolicyAllowedWithoutPermission
	case PermissionAsk:
		return ToolPolicyAllowedWithPermission
	case PermissionExclude:
		return ToolPolicyDisabled
	default:
		return ToolPolicyAllowedWithPermission
	}
}

func toolCallCommand(toolCall ToolCallRequest) any {
	if toolCall.Arguments == nil {
		return nil
	}
	return toolCall.Arguments["command"]
}

func narrowDangerousAllow(toolCall ToolCallRequest, matchedPolicy *ToolPermissionPolicy, permission PermissionPolicy, boundary *WorkspaceBoundary) PermissionPolicy {
	if permission != PermissionAllow || (matchedPolicy != nil && matchedPolicy.AllowUnsafeCalls) {
		return permission
	}
	if toolCall.Name != "Bash" {
		return permission
	}
	command := toolCallCommand(toolCall)
	if IsDestructiveCommand(command, boundary) {
		return PermissionAsk
	}
	if HasConfigDefinedGitCommand(command) {
		return PermissionAsk
	}
	if HasDangerousAllowPrefix(command) {
		return PermissionAsk
	}
	return permission
}

func narrowedAllowNotice(command any, boundary *WorkspaceBoundary) string {
	if IsDestructiveCommand(command, boundary) {
		return i18n.T("permissions.destructiveNotice", nil)
	}
	if HasConfigDefinedGitCommand(command) {
		return i18n.T("permissions.gitAliasAllowNotice", nil)
	}
	return i18n.T("permissions.dangerousAllowNotice", nil)
}

func resultReason(command any, basePermission, narrowed PermissionPolicy, boundary *WorkspaceBoundary) string {
	if narrowed != basePermission {
		return narrowedAllowNotice(command, boundary)
	}
	if narrowed == PermissionAsk && HasConfigDefinedGitCommand(command) {
		return i18n.T("permissions.gitAliasAllowNotice", nil)
	}
	return ""
}

// policyJustification 在允许命中且没有别的说明时，把规则作者写下的理由回给模型。
func policyJustification(matchedPolicy *ToolPermissionPolicy, narrowed PermissionPolicy, reason string) string {
	if reason == "" && narrowed == PermissionAllow && matchedPolicy != nil {
		return matchedPolicy.Justification
	}
	return reason
}

func narrowReadOnlyAllow(tool *PermissionToolInfo, matchedPolicy *ToolPermissionPolicy, basePermission PermissionPolicy, evaluatedPolicy ToolPolicyVerdict) PermissionPolicy {
	if basePermission != PermissionAllow || evaluatedPolicy != ToolPolicyAllowedWithPermission {
		return basePermission
	}
	if tool == nil || tool.Readonly == nil || !*tool.Readonly || (matchedPolicy != nil && matchedPolicy.AllowUnsafeCalls) {
		return basePermission
	}
	return PermissionAsk
}

func documentOnlyVerdict(matchedPolicy *ToolPermissionPolicy, toolCall ToolCallRequest, patchPaths func(string) []string) *PermissionCheckResult {
	if matchedPolicy == nil || !matchedPolicy.DocsOnly {
		return nil
	}
	targets := writtenPaths(toolCall.Arguments, patchPaths)
	hasArguments := len(toolCall.Arguments) > 0
	nonDocument := []string{}
	for _, file := range targets {
		if !IsDocumentPath(file) {
			nonDocument = append(nonDocument, file)
		}
	}
	if hasArguments && (len(targets) == 0 || len(nonDocument) > 0) {
		return &PermissionCheckResult{
			Permission:    PermissionExclude,
			MatchedPolicy: matchedPolicy,
			Reason:        i18n.T("permissions.documentOnlyModeDenial", nil),
		}
	}
	return nil
}

func workspaceOnlyVerdict(matchedPolicy *ToolPermissionPolicy, toolCall ToolCallRequest, boundary *WorkspaceBoundary, patchPaths func(string) []string) *PermissionCheckResult {
	if matchedPolicy == nil || !matchedPolicy.WorkspaceOnly {
		return nil
	}
	targets := writtenPaths(toolCall.Arguments, patchPaths)
	hasArguments := len(toolCall.Arguments) > 0
	outside := []string{}
	for _, file := range targets {
		if !boundary.IsWithin(file, "") {
			outside = append(outside, file)
		}
	}
	if hasArguments && (len(targets) == 0 || len(outside) > 0) {
		var first any
		if len(outside) > 0 {
			first = outside[0]
		}
		return &PermissionCheckResult{
			Permission:    PermissionAsk,
			MatchedPolicy: matchedPolicy,
			Reason:        OutsideWorkspaceNotice(first, boundary),
		}
	}
	return nil
}

// CheckToolPermission 按顺序求值策略，返回首个匹配策略的权限与收窄结果。
func CheckToolPermission(toolCall ToolCallRequest, permissions ToolPermissions, context PermissionCheckContext) PermissionCheckResult {
	boundary := context.Boundary
	if boundary == nil {
		boundary = DefaultWorkspaceBoundary
	}
	policies := permissions.Policies

	basePermission := PermissionAsk
	var matchedPolicy *ToolPermissionPolicy
	for i := range policies {
		if matchesPolicy(policies[i], toolCall, boundary, context.PatchPaths) {
			basePermission = policies[i].Permission
			matchedPolicy = &policies[i]
			break
		}
	}

	if basePermission == PermissionExclude {
		return PermissionCheckResult{Permission: PermissionExclude, MatchedPolicy: matchedPolicy}
	}

	if toolCall.Name == "Read" && toolCall.Arguments != nil {
		target, ok := toolCall.Arguments["filepath"]
		if !ok || target == nil {
			target = toolCall.Arguments["file_path"]
		}
		if IsWithinAttachmentsDir(target, boundary) {
			return PermissionCheckResult{Permission: PermissionAllow, MatchedPolicy: matchedPolicy}
		}
	}

	if verdict := documentOnlyVerdict(matchedPolicy, toolCall, context.PatchPaths); verdict != nil {
		return *verdict
	}
	if verdict := workspaceOnlyVerdict(matchedPolicy, toolCall, boundary, context.PatchPaths); verdict != nil {
		return *verdict
	}

	directTool := toolCall.Tool
	var tool *PermissionToolInfo
	if directTool != nil && (directTool.EvaluateToolCallPolicy != nil || directTool.Readonly != nil) {
		tool = directTool
	} else {
		if context.Catalog != nil {
			tool = context.Catalog(toolCall.Name)
		}
		if tool == nil {
			tool = directTool
		}
	}

	if tool != nil && tool.EvaluateToolCallPolicy != nil {
		basePolicy := permissionPolicyToToolPolicy(basePermission)
		evaluatedPolicy := tool.EvaluateToolCallPolicy(basePolicy, toolCall.Arguments)

		if evaluatedPolicy == ToolPolicyDisabled {
			return PermissionCheckResult{Permission: PermissionExclude, MatchedPolicy: matchedPolicy}
		}

		readOnlyNarrowed := narrowReadOnlyAllow(tool, matchedPolicy, basePermission, evaluatedPolicy)
		if readOnlyNarrowed != basePermission {
			return PermissionCheckResult{
				Permission:    readOnlyNarrowed,
				MatchedPolicy: matchedPolicy,
				Reason:        i18n.T("permissions.toolNarrowedAllowNotice", nil),
			}
		}

		if matchedPolicy != nil && matchedPolicy.ReadOnlyAllow && basePermission == PermissionAsk {
			command := toolCallCommand(toolCall)
			if commandString, ok := command.(string); ok && strings.TrimSpace(commandString) != "" && IsReadOnlyCommand(commandString) {
				narrowed := narrowDangerousAllow(toolCall, matchedPolicy, PermissionAllow, boundary)
				reason := ""
				if narrowed != PermissionAllow {
					reason = narrowedAllowNotice(command, boundary)
				}
				return PermissionCheckResult{Permission: narrowed, MatchedPolicy: matchedPolicy, Reason: reason}
			}
		}

		if matchedPolicy != nil && matchedPolicy.ReadOnlyOnly {
			command := toolCallCommand(toolCall)
			if commandString, ok := command.(string); ok && strings.TrimSpace(commandString) != "" && !IsReadOnlyCommand(commandString) {
				return PermissionCheckResult{
					Permission:    PermissionExclude,
					MatchedPolicy: matchedPolicy,
					Reason:        i18n.T("permissions.readOnlyModeDenial", nil),
				}
			}
		}

		narrowed := narrowDangerousAllow(toolCall, matchedPolicy, basePermission, boundary)
		return PermissionCheckResult{
			Permission:    narrowed,
			MatchedPolicy: matchedPolicy,
			Reason:        policyJustification(matchedPolicy, narrowed, resultReason(toolCallCommand(toolCall), basePermission, narrowed, boundary)),
		}
	}

	command := toolCallCommand(toolCall)
	if matchedPolicy != nil && matchedPolicy.ReadOnlyOnly {
		if commandString, ok := command.(string); ok && strings.TrimSpace(commandString) != "" && !IsReadOnlyCommand(commandString) {
			return PermissionCheckResult{
				Permission:    PermissionExclude,
				MatchedPolicy: matchedPolicy,
				Reason:        i18n.T("permissions.readOnlyModeDenial", nil),
			}
		}
	}
	if matchedPolicy != nil && matchedPolicy.ReadOnlyAllow && basePermission == PermissionAsk {
		if commandString, ok := command.(string); ok && strings.TrimSpace(commandString) != "" && IsReadOnlyCommand(commandString) {
			narrowed := narrowDangerousAllow(toolCall, matchedPolicy, PermissionAllow, boundary)
			reason := ""
			if narrowed != PermissionAllow {
				reason = narrowedAllowNotice(command, boundary)
			}
			return PermissionCheckResult{Permission: narrowed, MatchedPolicy: matchedPolicy, Reason: reason}
		}
	}

	narrowed := narrowDangerousAllow(toolCall, matchedPolicy, basePermission, boundary)
	return PermissionCheckResult{
		Permission:    narrowed,
		MatchedPolicy: matchedPolicy,
		Reason:        policyJustification(matchedPolicy, narrowed, resultReason(command, basePermission, narrowed, boundary)),
	}
}
