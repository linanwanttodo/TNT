// 已保存 workflow 脚本：`.tnt/workflows/<name>.ts`（项目）与
// `<globalDir>/workflows/<name>.ts`（用户）。按名称解析时项目脚本遮蔽同名
// 全局脚本（与团队名册一致）；管理列表展示两个作用域，让被遮蔽的文件仍可达。
//
// 文件名对 workflow 名称是权威来源。脚本里的 `meta.name` 是给确认卡片看的
// 文档；与文件名冲突时读取以文件名为准，保存时直接拒绝不一致，避免两者在
// 磁盘上漂移。
//
// 目录根由调用方注入：core 不知道宿主把全局状态放在哪、工作区根是什么。
// 错误带稳定 `code`，带 i18n 的宿主（CLI）因此可以按 code 本地化两个面向用户
// 的校验失败，而不靠字符串匹配。
//
// 来源：core/workflow/saved.ts
package workflow

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// SavedWorkflowScope 是保存作用域。
type SavedWorkflowScope string

const (
	SavedScopeProject SavedWorkflowScope = "project"
	SavedScopeGlobal  SavedWorkflowScope = "global"
)

// SavedWorkflow 是已保存 workflow 的描述。
type SavedWorkflow struct {
	Name     string             `json:"name"`
	Scope    SavedWorkflowScope `json:"scope"`
	FilePath string             `json:"filePath"`
	Meta     *WorkflowMeta      `json:"meta,omitempty"`
}

// SavedWorkflowWithScript 是带脚本正文的读取结果。
type SavedWorkflowWithScript struct {
	SavedWorkflow
	Script string `json:"script"`
}

// SavedWorkflowDirs 是两个作用域的目录根。
type SavedWorkflowDirs struct {
	ProjectDir    string `json:"projectDir"`
	GlobalDirPath string `json:"globalDirPath"`
}

// SavedWorkflowErrorCode 是稳定错误码。
type SavedWorkflowErrorCode string

const (
	SavedErrInvalidName      SavedWorkflowErrorCode = "invalidName"
	SavedErrMetaNameMismatch SavedWorkflowErrorCode = "metaNameMismatch"
	SavedErrNotFound         SavedWorkflowErrorCode = "notFound"
	SavedErrAlreadyExists    SavedWorkflowErrorCode = "alreadyExists"
	SavedErrUnsafePath       SavedWorkflowErrorCode = "unsafePath"
)

// SavedWorkflowError 是保存 workflow 的校验/IO 错误。
type SavedWorkflowError struct {
	Code         SavedWorkflowErrorCode
	Message      string
	WorkflowName string
	MetaName     string
}

func (e *SavedWorkflowError) Error() string { return e.Message }

// WorkflowRunsDirFor 运行账本放在全局已保存脚本旁边，每次运行一个 JSONL。
func WorkflowRunsDirFor(globalDirPath string) string {
	return filepath.Join(globalDirPath, "workflows", "runs")
}

var workflowNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// AssertWorkflowName 校验并返回去掉首尾空白的名称。
func AssertWorkflowName(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if !workflowNamePattern.MatchString(trimmed) || strings.Contains(trimmed, "..") {
		return "", &SavedWorkflowError{
			Code:         SavedErrInvalidName,
			Message:      fmt.Sprintf(`Invalid workflow name "%s": use letters, digits, ".", "_" or "-", starting with a letter or digit.`, name),
			WorkflowName: name,
		}
	}
	return trimmed, nil
}

func dirForScope(dirs SavedWorkflowDirs, scope SavedWorkflowScope) string {
	if scope == SavedScopeProject {
		return dirs.ProjectDir
	}
	return dirs.GlobalDirPath
}

// filePathFor 返回锚定在 dir 内的 `<dir>/<name>.ts` 绝对路径。名称模式已经
// 排除分隔符；解析检查是第二道锁，避免未来改模式时重新打开路径穿越。
func filePathFor(dirs SavedWorkflowDirs, scope SavedWorkflowScope, validName string) (string, error) {
	dir, err := filepath.Abs(dirForScope(dirs, scope))
	if err != nil {
		return "", err
	}
	filePath, err := filepath.Abs(filepath.Join(dir, validName+".ts"))
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(filePath, dir+string(filepath.Separator)) {
		return "", &SavedWorkflowError{
			Code:         SavedErrInvalidName,
			Message:      fmt.Sprintf(`Invalid workflow name "%s": use letters, digits, ".", "_" or "-", starting with a letter or digit.`, validName),
			WorkflowName: validName,
		}
	}
	return filePath, nil
}

func isSymlink(path string) bool {
	st, err := os.Lstat(path)
	if err != nil {
		return false
	}
	return st.Mode()&os.ModeSymlink != 0
}

func readSavedDir(dir string, scope SavedWorkflowScope) []SavedWorkflow {
	// 被做成符号链接的 workflows 目录（例如仓库里种下的链接）不能让作用域
	// 目录之外的脚本浮现出来。
	for _, candidate := range []string{dir, filepath.Dir(dir)} {
		if isSymlink(candidate) {
			return nil
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	found := []SavedWorkflow{}
	for _, entry := range names {
		if !strings.HasSuffix(entry, ".ts") {
			continue
		}
		name := entry[:len(entry)-len(".ts")]
		if !workflowNamePattern.MatchString(name) || strings.Contains(name, "..") {
			continue
		}
		filePath := filepath.Join(dir, entry)
		stat, err := os.Lstat(filePath)
		if err != nil || stat.Mode()&os.ModeSymlink != 0 || !stat.Mode().IsRegular() {
			continue
		}
		var meta *WorkflowMeta
		if content, err := os.ReadFile(filePath); err == nil {
			if parsed := ParseWorkflowMeta(string(content)); parsed != nil {
				copied := *parsed
				copied.Name = name
				meta = &copied
			}
		}
		found = append(found, SavedWorkflow{Name: name, Scope: scope, FilePath: filePath, Meta: meta})
	}
	return found
}

// ListSavedWorkflows 列出全部已保存 workflow，项目作用域按名称遮蔽全局。
func ListSavedWorkflows(dirs SavedWorkflowDirs) []SavedWorkflow {
	byName := map[string]SavedWorkflow{}
	for _, workflow := range readSavedDir(dirs.GlobalDirPath, SavedScopeGlobal) {
		byName[workflow.Name] = workflow
	}
	for _, workflow := range readSavedDir(dirs.ProjectDir, SavedScopeProject) {
		byName[workflow.Name] = workflow
	}
	result := make([]SavedWorkflow, 0, len(byName))
	for _, workflow := range byName {
		result = append(result, workflow)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result
}

// ListAllSavedWorkflows 列出两个作用域的全部 workflow（不遮蔽），供需要触达
// 被项目同名文件遮住的全局文件的管理界面使用。
func ListAllSavedWorkflows(dirs SavedWorkflowDirs) []SavedWorkflow {
	result := append(
		readSavedDir(dirs.ProjectDir, SavedScopeProject),
		readSavedDir(dirs.GlobalDirPath, SavedScopeGlobal)...,
	)
	sort.Slice(result, func(i, j int) bool {
		if result[i].Name != result[j].Name {
			return result[i].Name < result[j].Name
		}
		return result[i].Scope < result[j].Scope
	})
	return result
}

// ReadSavedWorkflow 按名称读取，返回 nil 表示没有。
func ReadSavedWorkflow(name string, dirs SavedWorkflowDirs) (*SavedWorkflowWithScript, error) {
	valid, err := AssertWorkflowName(name)
	if err != nil {
		return nil, err
	}
	for _, workflow := range ListSavedWorkflows(dirs) {
		if workflow.Name != valid {
			continue
		}
		content, err := os.ReadFile(workflow.FilePath)
		if err != nil {
			return nil, err
		}
		return &SavedWorkflowWithScript{SavedWorkflow: workflow, Script: string(content)}, nil
	}
	return nil, nil
}

// ReadSavedWorkflowInScope 在指定作用域读取，忽略遮蔽。
func ReadSavedWorkflowInScope(name string, scope SavedWorkflowScope, dirs SavedWorkflowDirs) (*SavedWorkflowWithScript, error) {
	valid, err := AssertWorkflowName(name)
	if err != nil {
		return nil, err
	}
	filePath, err := filePathFor(dirs, scope, valid)
	if err != nil {
		return nil, err
	}
	if err := assertNoSymlinkDir(filepath.Dir(filePath), valid); err != nil {
		return nil, err
	}
	info, err := assertRegularFile(filePath, valid)
	if err != nil {
		return nil, err
	}
	if info == nil {
		return nil, &SavedWorkflowError{
			Code:         SavedErrNotFound,
			Message:      fmt.Sprintf(`No saved workflow "%s" in %s scope.`, valid, scope),
			WorkflowName: valid,
		}
	}
	content, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
	script := string(content)
	meta := ParseWorkflowMeta(script)
	if meta != nil {
		copied := *meta
		copied.Name = valid
		meta = &copied
	}
	return &SavedWorkflowWithScript{
		SavedWorkflow: SavedWorkflow{Name: valid, Scope: scope, FilePath: filePath, Meta: meta},
		Script:        script,
	}, nil
}

// assertNoSymlinkDir 拒绝写穿符号链接的 workflows 目录（或其父目录，例如
// 仓库里种下的 `.tnt` 链接指向 `~/.tnt` 或别处）：保存必须落在作用域指定的
// 目录，而不是链接指向的地方。
func assertNoSymlinkDir(dir string, validName string) error {
	for _, candidate := range []string{dir, filepath.Dir(dir)} {
		st, err := os.Lstat(candidate)
		if err != nil {
			continue
		}
		if st.Mode()&os.ModeSymlink != 0 {
			return &SavedWorkflowError{
				Code:         SavedErrUnsafePath,
				Message:      fmt.Sprintf(`Refusing to access workflow "%s": %s is a symbolic link.`, validName, candidate),
				WorkflowName: validName,
			}
		}
	}
	return nil
}

// assertRegularFile：目标本身必须是普通文件，绝不是符号链接——经链接读取、
// 删除或移动都会碰到 workflows 目录之外的东西。不存在时返回 (nil, nil)。
func assertRegularFile(filePath string, validName string) (os.FileInfo, error) {
	st, err := os.Lstat(filePath)
	if err != nil {
		return nil, nil
	}
	if st.Mode()&os.ModeSymlink != 0 || !st.Mode().IsRegular() {
		return nil, &SavedWorkflowError{
			Code:         SavedErrUnsafePath,
			Message:      fmt.Sprintf(`Refusing to access workflow "%s": %s is not a regular file.`, validName, filePath),
			WorkflowName: validName,
		}
	}
	return st, nil
}

// SaveWorkflowOptions 是保存选项。
type SaveWorkflowOptions struct {
	Overwrite bool
}

// SaveWorkflow 把脚本保存到 name 下。脚本的 `meta.name` 与文件名不一致时拒绝，
// 这样保存下来的 workflow 总是回应它自己 meta 声明的名称。覆盖需要显式开启；
// 符号链接目标即便开启覆盖也拒绝。
func SaveWorkflow(name string, script string, scope SavedWorkflowScope, dirs SavedWorkflowDirs, options SaveWorkflowOptions) (*SavedWorkflow, error) {
	valid, err := AssertWorkflowName(name)
	if err != nil {
		return nil, err
	}
	meta := ParseWorkflowMeta(script)
	if meta != nil && meta.Name != valid {
		return nil, &SavedWorkflowError{
			Code:         SavedErrMetaNameMismatch,
			Message:      fmt.Sprintf(`Workflow meta.name "%s" does not match the file name "%s"; rename one of them.`, meta.Name, valid),
			WorkflowName: valid,
			MetaName:     meta.Name,
		}
	}
	filePath, err := filePathFor(dirs, scope, valid)
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(filePath)
	if err := assertNoSymlinkDir(dir, valid); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	if err := assertNoSymlinkDir(dir, valid); err != nil {
		return nil, err
	}

	existing, statErr := os.Lstat(filePath)
	if statErr == nil {
		if existing.Mode()&os.ModeSymlink != 0 {
			return nil, &SavedWorkflowError{
				Code:         SavedErrUnsafePath,
				Message:      fmt.Sprintf(`Refusing to save workflow "%s": %s is a symbolic link.`, valid, filePath),
				WorkflowName: valid,
			}
		}
		if !existing.Mode().IsRegular() {
			return nil, &SavedWorkflowError{
				Code:         SavedErrUnsafePath,
				Message:      fmt.Sprintf(`Refusing to save workflow "%s": %s is not a regular file.`, valid, filePath),
				WorkflowName: valid,
			}
		}
		if !options.Overwrite {
			return nil, &SavedWorkflowError{
				Code:         SavedErrAlreadyExists,
				Message:      fmt.Sprintf(`A saved workflow "%s" already exists in %s scope.`, valid, scope),
				WorkflowName: valid,
			}
		}
	}
	if statErr != nil {
		// O_EXCL：lstat 之后才种下的链接也要失败，而不是跟随。
		file, err := os.OpenFile(filePath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return nil, err
		}
		_, writeErr := file.WriteString(script)
		closeErr := file.Close()
		if writeErr != nil {
			return nil, writeErr
		}
		if closeErr != nil {
			return nil, closeErr
		}
	} else {
		// 同目录临时文件 + rename 原子替换：rename 换的是目录项，从不写穿链接。
		tempPath := filepath.Join(dir, fmt.Sprintf(".%s.%d.%d.tmp", valid, os.Getpid(), nowMs()))
		file, err := os.OpenFile(tempPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return nil, err
		}
		_, writeErr := file.WriteString(script)
		closeErr := file.Close()
		if writeErr == nil {
			writeErr = closeErr
		}
		if writeErr != nil {
			_ = os.Remove(tempPath)
			return nil, writeErr
		}
		if err := os.Rename(tempPath, filePath); err != nil {
			_ = os.Remove(tempPath)
			return nil, err
		}
	}
	return &SavedWorkflow{Name: valid, Scope: scope, FilePath: filePath, Meta: meta}, nil
}

// DeleteSavedWorkflow 删除指定作用域的文件。
func DeleteSavedWorkflow(name string, scope SavedWorkflowScope, dirs SavedWorkflowDirs) error {
	valid, err := AssertWorkflowName(name)
	if err != nil {
		return err
	}
	filePath, err := filePathFor(dirs, scope, valid)
	if err != nil {
		return err
	}
	if err := assertNoSymlinkDir(filepath.Dir(filePath), valid); err != nil {
		return err
	}
	info, err := assertRegularFile(filePath, valid)
	if err != nil {
		return err
	}
	if info == nil {
		return &SavedWorkflowError{
			Code:         SavedErrNotFound,
			Message:      fmt.Sprintf(`No saved workflow "%s" in %s scope.`, valid, scope),
			WorkflowName: valid,
		}
	}
	return os.Remove(filePath)
}

// MoveSavedWorkflow 在作用域之间移动（项目→全局提升，或反之）。目标已有同名
// 文件时拒绝；任何失败都不动源文件。
func MoveSavedWorkflow(name string, fromScope SavedWorkflowScope, toScope SavedWorkflowScope, dirs SavedWorkflowDirs) (*SavedWorkflow, error) {
	valid, err := AssertWorkflowName(name)
	if err != nil {
		return nil, err
	}
	if fromScope == toScope {
		return nil, &SavedWorkflowError{
			Code:         SavedErrAlreadyExists,
			Message:      fmt.Sprintf(`Saved workflow "%s" is already in %s scope.`, valid, toScope),
			WorkflowName: valid,
		}
	}
	sourcePath, err := filePathFor(dirs, fromScope, valid)
	if err != nil {
		return nil, err
	}
	destPath, err := filePathFor(dirs, toScope, valid)
	if err != nil {
		return nil, err
	}
	if err := assertNoSymlinkDir(filepath.Dir(sourcePath), valid); err != nil {
		return nil, err
	}
	info, err := assertRegularFile(sourcePath, valid)
	if err != nil {
		return nil, err
	}
	if info == nil {
		return nil, &SavedWorkflowError{
			Code:         SavedErrNotFound,
			Message:      fmt.Sprintf(`No saved workflow "%s" in %s scope.`, valid, fromScope),
			WorkflowName: valid,
		}
	}
	content, err := os.ReadFile(sourcePath)
	if err != nil {
		return nil, err
	}
	if _, statErr := os.Lstat(destPath); statErr == nil {
		return nil, &SavedWorkflowError{
			Code:         SavedErrAlreadyExists,
			Message:      fmt.Sprintf(`A saved workflow "%s" already exists in %s scope; delete or rename it first.`, valid, toScope),
			WorkflowName: valid,
		}
	}
	if err := assertNoSymlinkDir(filepath.Dir(destPath), valid); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return nil, err
	}
	if err := assertNoSymlinkDir(filepath.Dir(destPath), valid); err != nil {
		return nil, err
	}
	// 先写后删：项目与全局目录可能跨文件系统，rename 会以 EXDEV 失败。
	file, err := os.OpenFile(destPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return nil, err
	}
	_, writeErr := file.Write(content)
	closeErr := file.Close()
	if writeErr == nil {
		writeErr = closeErr
	}
	if writeErr != nil {
		return nil, writeErr
	}
	if err := os.Remove(sourcePath); err != nil {
		return nil, err
	}
	script := string(content)
	meta := ParseWorkflowMeta(script)
	if meta != nil {
		copied := *meta
		copied.Name = valid
		meta = &copied
	}
	return &SavedWorkflow{Name: valid, Scope: toScope, FilePath: destPath, Meta: meta}, nil
}

// IsSavedWorkflowError 用 code 匹配错误。
func IsSavedWorkflowError(err error, code SavedWorkflowErrorCode) (*SavedWorkflowError, bool) {
	var savedErr *SavedWorkflowError
	if errors.As(err, &savedErr) && savedErr.Code == code {
		return savedErr, true
	}
	return nil, false
}
