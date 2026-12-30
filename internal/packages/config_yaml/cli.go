// 校验单个 config.yaml 文件的小型 CLI 入口。
//
// 来源：packages/config-yaml/src/cli.ts
package config_yaml

import (
	"fmt"
	"os"
)

// parseConfigYAMLForCLI 由 load 包注入，避免 config_yaml（含 cli.go）→ load → config_yaml 的循环 import。
// 未注入时 CLI 退化为：读取 YAML 后直接调用 schemas 校验（跳过 providers 展开）。
var parseConfigYAMLForCLI func(content string) (map[string]any, error)

// RegisterConfigYAMLParser 供 load 包注册 parseConfigYaml 实现。
func RegisterConfigYAMLParser(parser func(content string) (map[string]any, error)) {
	parseConfigYAMLForCLI = parser
}

// RunCLI 解析命令行参数并校验指定 YAML 文件；返回进程退出码。
func RunCLI(args []string) int {
	filePath := ""
	if len(args) > 0 {
		filePath = args[0]
	}
	if filePath == "" {
		fmt.Fprintln(os.Stderr, "Please provide a YAML file path")
		return 1
	}

	fileContents, err := os.ReadFile(filePath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error processing file:", err.Error())
		return 1
	}

	if parseConfigYAMLForCLI == nil {
		fmt.Fprintln(os.Stderr, "Error processing file: config-yaml loader is not registered")
		return 1
	}
	parsedYAML, err := parseConfigYAMLForCLI(string(fileContents))
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error processing file:", err.Error())
		return 1
	}

	validationErrors := ValidateConfigYaml(parsedYAML)
	if len(validationErrors) == 0 {
		fmt.Println("✅ Config file is valid!")
		return 0
	}
	fmt.Fprintln(os.Stderr, "❌ Config file validation failed:")
	for _, validationError := range validationErrors {
		fmt.Fprintf(os.Stderr, "- %s\n", validationError.Message)
	}
	return 1
}
