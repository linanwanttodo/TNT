// 初始化命令的提示词：让模型分析仓库并生成 AGENTS.md、/review 斜杠命令与记忆文件。
//
// 来源：extensions/cli/src/commands/init.ts
package commands

import (
	configmarkdown "github.com/linanwanttodo/TNT/internal/core/config/markdown"
	"github.com/linanwanttodo/TNT/internal/packages/sdk"
)

// CreateInitPrompt 构造 `/init` 的提示词。
func CreateInitPrompt() string {
	relativeRuleFilepath := configmarkdown.CreateRelativeRuleFilePath("review")
	return `Please analyze this repository and create a comprehensive AGENTS.md file, along with a custom slash command. Use your available tools to understand the project structure, read important files like README.md, package.json, requirements.txt, and other configuration files to understand the technology stack and setup.

Create an AGENTS.md file with the following structure:

# Repository Overview

## Project Description
- What this project does
- Main purpose and goals  
- Key technologies used

## Architecture Overview
- High-level architecture
- Main components and their relationships
- Data flow and system interactions

## Directory Structure
- Important directories and their purposes
- Key files and configuration
- Entry points and main modules

## Development Workflow
- How to build/run the project
- Testing approach
- Development environment setup
- Lint and format commands

Additionally, create a slash command file at ` + relativeRuleFilepath + ` with the following structure:

` + "```md" + `
---
invokable: true
---

Review this code for potential issues, including:

<insert custom things to look for based on the repository details you find>

Provide specific, actionable feedback for improvements.
` + "```" + `

This slash command will be invokable using /review and will provide instructions for code review tasks common to this repository.

Finally, create the memory file .tnt/TNT.md with exactly this content:

` + "```md" + `
# TNT Memory

Notes TNT accumulates across sessions: build or test commands that fail in
non-obvious ways, user preferences, conventions the code does not make obvious.
One short line per note.
` + "```" + `

Create the .tnt directory if it does not exist. The .tnt/ directory is kept out
of version control through .gitignore; the repository already carries that
ignore rule, so only create the directory and the file.

Please create all three files using the Write tool after analyzing the repository. Focus on providing actionable information that would help both AI agents and human developers understand and work effectively with this codebase. Keep the files concise but informational.`
}

// InitSlashResult 对应斜杠命令结果里 `/init` 用到的那部分（newInput）。
// shortcut: internal/cli/ui/commands（batch 20）落盘后改为直接返回其 SlashCommandResult。
type InitSlashResult struct {
	NewInput string `json:"newInput,omitempty"`
}

// HandleInit 把 `/init` 变成一条新的用户输入，交给模型执行。
func HandleInit(_ []string, _ sdk.AssistantConfig) InitSlashResult {
	return InitSlashResult{NewInput: CreateInitPrompt()}
}
