// 模型 fixture 的 `name` 字段检查：schema 要求 name，缺失时解析失败却往往被更早的
// 断言掩盖。这里扫描 Go 测试/夹具中的 YAML 模型条目，要求同时声明 model 与 name，
// 并用下限避免扫描失效时“找不到坏条目”而误通过。
//
// 来源：extensions/cli/src/config/modelFixtures.test.ts
package config

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var (
	modelEntryRe = regexp.MustCompile(`^\s*-\s+(?:name|model):\s*\S`)
	modelKeyRe   = regexp.MustCompile(`^\s*(?:-\s+)?model:`)
	nameKeyRe    = regexp.MustCompile(`^\s*(?:-\s+)?name:`)
	indentRe     = regexp.MustCompile(`^\s*`)
)

func fixtureEntryBlock(lines []string, start int) []string {
	indent := len(indentRe.FindString(lines[start]))
	var block []string
	for i := start + 1; i < len(lines); i++ {
		line := lines[i]
		if strings.TrimSpace(line) == "" {
			continue
		}
		lineIndent := len(indentRe.FindString(line))
		if regexp.MustCompile(`^\s*-\s`).MatchString(line) && lineIndent <= indent {
			break
		}
		if lineIndent <= indent && !regexp.MustCompile(`^\s*-\s`).MatchString(line) {
			break
		}
		block = append(block, line)
	}
	return block
}

func scanModelFixtureFile(root, file string) (offenders []string, total int) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, 0
	}
	lines := strings.Split(string(raw), "\n")
	for index, line := range lines {
		if !modelEntryRe.MatchString(line) {
			continue
		}
		block := append([]string{line}, fixtureEntryBlock(lines, index)...)
		hasModel := false
		hasName := false
		for _, entry := range block {
			if modelKeyRe.MatchString(entry) {
				hasModel = true
			}
			if nameKeyRe.MatchString(entry) {
				hasName = true
			}
		}
		if !hasModel {
			continue
		}
		total++
		if !hasName {
			relative, err := filepath.Rel(root, file)
			if err != nil {
				relative = file
			}
			offenders = append(offenders, relative+":"+strconv.Itoa(index+1))
		}
	}
	return offenders, total
}

func TestModelFixturesGiveEveryModelTheRequiredName(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	var offenders []string
	total := 0
	err = filepath.WalkDir(filepath.Join(root, "internal"), func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if entry.IsDir() {
			name := entry.Name()
			if name == "node_modules" || name == "dist" || name == "__mocks__" || name == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		lower := strings.ToLower(entry.Name())
		if !strings.HasSuffix(lower, ".go") && !strings.HasSuffix(lower, ".yaml") && !strings.HasSuffix(lower, ".yml") {
			return nil
		}
		found, count := scanModelFixtureFile(root, path)
		offenders = append(offenders, found...)
		total += count
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if total < 8 {
		t.Fatalf("expected at least 8 model fixture entries, found %d", total)
	}
	if len(offenders) != 0 {
		t.Fatalf("model fixtures missing name: %v", offenders)
	}
}
