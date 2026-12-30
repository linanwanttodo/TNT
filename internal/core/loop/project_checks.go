// 项目检查发现：先读 package.json 声明的脚本，再依次探测 Cargo / Gradle / Go /
// justfile / Makefile / Python 的清单，得到模型应当运行的项目检查列表。
// 清单缺失、损坏或为空都表示项目没有声明检查，不是一次失败的轮次。
//
// 来源：core/loop/projectChecks.ts
package loop

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
)

func readTextIfFile(filePath string) (string, bool) {
	info, err := os.Stat(filePath)
	if err != nil || info.IsDir() {
		return "", false
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		return "", false
	}
	return string(data), true
}

func pathExists(filePath string) bool {
	_, err := os.Stat(filePath)
	return err == nil
}

func isDirectory(filePath string) bool {
	info, err := os.Stat(filePath)
	return err == nil && info.IsDir()
}

func cargoChecks(root string) []ProjectCheck {
	if _, ok := readTextIfFile(filepath.Join(root, "Cargo.toml")); !ok {
		return nil
	}
	return []ProjectCheck{{
		ID:       "cargo:test",
		Kind:     CheckKindTest,
		Command:  "cargo test",
		Required: true,
	}}
}

func gradleChecks(root string) []ProjectCheck {
	manifests := []string{"build.gradle", "build.gradle.kts", "settings.gradle", "settings.gradle.kts"}
	found := false
	for _, name := range manifests {
		if _, ok := readTextIfFile(filepath.Join(root, name)); ok {
			found = true
			break
		}
	}
	if !found {
		return nil
	}
	// 优先用项目自带的 wrapper（那是项目钉住的版本）；没有则用 PATH 上的 gradle。
	unixWrapper := pathExists(filepath.Join(root, "gradlew"))
	windowsWrapper := pathExists(filepath.Join(root, "gradlew.bat"))
	var gradle string
	if runtime.GOOS == "windows" {
		switch {
		case windowsWrapper:
			gradle = "gradlew.bat"
		case unixWrapper:
			gradle = "gradlew"
		default:
			gradle = "gradle"
		}
	} else {
		switch {
		case unixWrapper:
			gradle = "./gradlew"
		case windowsWrapper:
			gradle = "./gradlew.bat"
		default:
			gradle = "gradle"
		}
	}
	return []ProjectCheck{
		{ID: "gradle:test", Kind: CheckKindTest, Command: gradle + " test", Required: true},
		{ID: "gradle:build", Kind: CheckKindBuild, Command: gradle + " build", Required: false},
	}
}

func goChecks(root string) []ProjectCheck {
	if _, ok := readTextIfFile(filepath.Join(root, "go.mod")); !ok {
		return nil
	}
	return []ProjectCheck{
		{ID: "go:test", Kind: CheckKindTest, Command: "go test ./...", Required: true},
		{ID: "go:vet", Kind: CheckKindLint, Command: "go vet ./...", Required: false},
		{ID: "go:build", Kind: CheckKindBuild, Command: "go build ./...", Required: false},
	}
}

// pythonManifests 是一个目录成为 Python 项目的标记文件。
var pythonManifests = []string{
	"pyproject.toml",
	"setup.py",
	"setup.cfg",
	"tox.ini",
	"pytest.ini",
	"requirements.txt",
	"requirements-dev.txt",
	"Pipfile",
	"poetry.lock",
	"uv.lock",
}

var pytestTableRe = regexp.MustCompile(`(?i)\[tool\.pytest`)
var ruffTableRe = regexp.MustCompile(`(?i)\[tool\.ruff`)
var mypyTableRe = regexp.MustCompile(`(?i)\[tool\.mypy`)
var testFileRe = regexp.MustCompile(`^test_.*\.py$|_test\.py$`)
var justTestRe = regexp.MustCompile(`(?m)^test[^:\n]*:`)
var makeTestRe = regexp.MustCompile(`(?m)^test[ \t]*:`)

// usesPytest 判断项目是否以 pytest 跑测试：配置了工具，或布局遵循 pytest 约定。
func usesPytest(root string, pyproject string) bool {
	if pytestTableRe.MatchString(pyproject) {
		return true
	}
	if pathExists(filepath.Join(root, "pytest.ini")) || pathExists(filepath.Join(root, "tox.ini")) {
		return true
	}
	if isDirectory(filepath.Join(root, "tests")) {
		return true
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if testFileRe.MatchString(entry.Name()) {
			return true
		}
	}
	return false
}

func pythonChecks(root string) []ProjectCheck {
	manifest := ""
	for _, name := range pythonManifests {
		if _, ok := readTextIfFile(filepath.Join(root, name)); ok {
			manifest = name
			break
		}
	}
	if manifest == "" {
		return nil
	}
	pyproject, _ := readTextIfFile(filepath.Join(root, "pyproject.toml"))
	if !usesPytest(root, pyproject) {
		return nil
	}
	checks := []ProjectCheck{{
		ID:       "pytest:test",
		Kind:     CheckKindTest,
		Command:  "pytest",
		Required: true,
	}}
	if ruffTableRe.MatchString(pyproject) {
		checks = append(checks, ProjectCheck{
			ID:       "ruff:lint",
			Kind:     CheckKindLint,
			Command:  "ruff check .",
			Required: false,
		})
	}
	if mypyTableRe.MatchString(pyproject) {
		checks = append(checks, ProjectCheck{
			ID:       "mypy:typecheck",
			Kind:     CheckKindTypecheck,
			Command:  "mypy",
			Required: false,
		})
	}
	return checks
}

func justChecks(root string) []ProjectCheck {
	for _, name := range []string{"justfile", "Justfile", ".justfile"} {
		contents, ok := readTextIfFile(filepath.Join(root, name))
		if ok && justTestRe.MatchString(contents) {
			return []ProjectCheck{{
				ID:       "just:test",
				Kind:     CheckKindTest,
				Command:  "just test",
				Required: true,
			}}
		}
	}
	return nil
}

func makeChecks(root string) []ProjectCheck {
	for _, name := range []string{"Makefile", "makefile", "GNUmakefile"} {
		contents, ok := readTextIfFile(filepath.Join(root, name))
		if ok && makeTestRe.MatchString(contents) {
			return []ProjectCheck{{
				ID:       "make:test",
				Kind:     CheckKindTest,
				Command:  "make test",
				Required: true,
			}}
		}
	}
	return nil
}

func fallbackChecks(root string) []ProjectCheck {
	// 显式声明测试目标的清单比约定更强，所以先于 Python 猜测。
	sources := [][]ProjectCheck{
		cargoChecks(root),
		gradleChecks(root),
		goChecks(root),
		justChecks(root),
		makeChecks(root),
		pythonChecks(root),
	}
	for _, checks := range sources {
		if len(checks) > 0 {
			return checks
		}
	}
	return nil
}

// LoadProjectChecks 读取项目声明的检查列表：package.json 脚本优先，之后才是其它清单。
func LoadProjectChecks(root string) []ProjectCheck {
	packagePath := filepath.Join(root, "package.json")
	if _, ok := readTextIfFile(packagePath); ok {
		data, err := os.ReadFile(packagePath)
		if err != nil {
			return nil
		}
		var parsed any
		if err := json.Unmarshal(data, &parsed); err != nil {
			return nil
		}
		checks := ProjectChecksFromPackageJSON(parsed)
		if len(checks) > 0 {
			return checks
		}
	}
	return fallbackChecks(root)
}
