// `tnt skills`：从命令注册表生成一份紧凑的 CLI 速查文档（可被 /skill 加载），
// 并支持预览与安装到项目或全局的 .agents/skills 目录。
package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/output"
	"github.com/linanwanttodo/TNT/internal/version"
)

const cliSkillName = "tnt-cli"

// RenderCLISkill 从 commandSpecs 生成 CLI Skill 文档：一行一条（签名 + 一行说明 + 关键 flag），
// 末尾给出可复制示例。版本号写进文首，便于判断是否需要 `tnt skills update` 刷新。
func RenderCLISkill() string {
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("name: " + cliSkillName + "\n")
	b.WriteString("description: TNT CLI 速查：每个子命令的签名、一行说明、关键 flag 与可复制示例；不知道某个操作怎么调用时先读这里。\n")
	b.WriteString("---\n\n")
	b.WriteString("# TNT CLI 速查（版本 " + version.Version + "）\n\n")
	b.WriteString("本文件由 `tnt skills update` 从命令注册表生成，不要手工编辑；`tnt --version` 变化后重新运行它刷新。\n\n")
	b.WriteString("通用输出选项（写在前面对所有子命令生效，或直接跟在子命令后）：\n\n")
	b.WriteString("- `--json` 机器可读 JSON；`-q` / `--quiet` 每行只打 id；`--format human|json|quiet` 统一指定。\n")
	b.WriteString("- 数据写 stdout；Hint、警告与错误写 stderr。\n\n")
	b.WriteString("## 子命令\n\n")
	for _, spec := range commandSpecs {
		line := "`" + spec.Signature + "` — " + spec.Summary
		if len(spec.Flags) > 0 {
			line += "（关键 flag：" + strings.Join(spec.Flags, " ") + "）"
		}
		if len(spec.Aliases) > 0 {
			line += "；别名：" + strings.Join(spec.Aliases, " ")
		}
		b.WriteString("- " + line + "\n")
	}
	b.WriteString("\n## 示例\n\n")
	for _, spec := range commandSpecs {
		for _, example := range spec.Examples {
			b.WriteString("- `" + example + "`\n")
		}
	}
	return b.String()
}

// cliSkillInstallPath 返回 Skill 的写入路径；global 为真时落在用户主目录下。
func cliSkillInstallPath(global bool) (string, error) {
	if global {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, ".agents", "skills", cliSkillName, "SKILL.md"), nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	return filepath.Join(cwd, ".agents", "skills", cliSkillName, "SKILL.md"), nil
}

const skillsCommandUsage = `Usage: tnt skills <preview|add|update> [--global]

Actions:
  preview              Print the generated CLI cheat sheet
  add [--global]       Write it to .agents/skills/tnt-cli/SKILL.md (or ~/.agents/... with --global)
  update [--global]    Refresh an installed copy in place

Examples:
  tnt skills preview
  tnt skills add
  tnt skills update --global
`

// RunSkillsCLI 是 `tnt skills` 子命令入口；返回进程退出码。
func RunSkillsCLI(args []string, stdout, stderr io.Writer) int {
	action := "preview"
	global := false
	positional := []string{}
	for _, arg := range args {
		switch arg {
		case "--help", "-h":
			fmt.Fprint(stdout, skillsCommandUsage)
			return 0
		case "--global", "-g":
			global = true
		case "-q", "--quiet", "--json":
			// 输出选项由 Run 统一处理；这里接受但不需要额外渲染。
		default:
			if strings.HasPrefix(arg, "-") {
				fmt.Fprintf(stderr, "error: unknown option '%s'\n", arg)
				output.Hintf(stderr, "tnt skills --help")
				return 2
			}
			positional = append(positional, arg)
		}
	}
	if len(positional) > 0 {
		action = positional[0]
	}
	switch action {
	case "preview", "list", "ls":
		fmt.Fprint(stdout, RenderCLISkill())
		return 0
	case "add", "install", "update":
		path, err := cliSkillInstallPath(global)
		if err != nil {
			fmt.Fprintln(stderr, err.Error())
			return 1
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			fmt.Fprintln(stderr, err.Error())
			return 1
		}
		if err := os.WriteFile(path, []byte(RenderCLISkill()), 0o644); err != nil {
			fmt.Fprintln(stderr, err.Error())
			return 1
		}
		fmt.Fprintln(stdout, "Wrote "+path)
		output.Hintf(stderr, "tnt skills update -g  # after upgrading tnt")
		return 0
	default:
		fmt.Fprintf(stderr, "error: unknown skills action '%s'\n", action)
		fmt.Fprint(stderr, skillsCommandUsage)
		return 2
	}
}
