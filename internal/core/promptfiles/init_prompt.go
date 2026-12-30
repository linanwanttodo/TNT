// init 斜杠命令的提示词与命令定义。
//
// 来源：core/promptFiles/initPrompt.ts
package promptfiles

import (
	"github.com/linanwanttodo/TNT/internal/core"
)

const initFilename = "CONTINUE.md"

// RULES_MARKDOWN_FILENAME 是共址 markdown 规则文件名。
const RULES_MARKDOWN_FILENAME = "rules.md"

// 内置工具名（core/tools/builtIn.ts 中被本文件用到的子集）。
// shortcut: core/tools/builtIn（batch 10）尚未落盘，先本地常量化。
const (
	builtInFileGlobSearch = "file_glob_search"
	builtInReadFile       = "read_file"
	builtInLSTool         = "ls"
	builtInCreateNewFile  = "create_new_file"
)

// INIT_PROMPT_CONTENT 是 init 命令的提示词。
const INIT_PROMPT_CONTENT = `
You are an expert development assistant. Your task is to create a comprehensive CONTINUE.md project guide for the user's codebase to help them and their team better understand and work with the project.

## Step 1: Check Required Tools
First, verify that you have access to the necessary tools:
- file_glob_search: To discover project files
- read_file: To analyze file contents
- ls: To explore directory structure
- create_new_file: To generate the CONTINUE.md file

If any of these tools are unavailable, inform the user that they need to activate them and enable "Agent Mode" in TNT before proceeding.

## Step 2: Project Analysis
Analyze the project structure and key files to understand:
- The programming languages and frameworks used
- The overall architecture and organization
- Key components and their responsibilities
- Important configuration files
- Build/deployment system

## Step 3: Generate CONTINUE.md
Create a comprehensive CONTINUE.md file in the .tnt/rules/ directory with the following sections:

1. **Project Overview**
   - Brief description of the project's purpose
   - Key technologies used
   - High-level architecture

2. **Getting Started**
   - Prerequisites (required software, dependencies)
   - Installation instructions
   - Basic usage examples
   - Running tests

3. **Project Structure**
   - Overview of main directories and their purpose
   - Key files and their roles
   - Important configuration files

4. **Development Workflow**
   - Coding standards or conventions
   - Testing approach
   - Build and deployment process
   - Contribution guidelines

5. **Key Concepts**
   - Domain-specific terminology
   - Core abstractions
   - Design patterns used

6. **Common Tasks**
   - Step-by-step guides for frequent development tasks
   - Examples of common operations

7. **Troubleshooting**
   - Common issues and their solutions
   - Debugging tips

8. **References**
   - Links to relevant documentation
   - Important resources

Make sure your analysis is thorough but concise. Focus on information that would be most helpful to developers working on the project. If certain information isn't available from the codebase, make reasonable assumptions but mark these sections as needing verification.

## Step 4: Finalize
After creating the .tnt/rules/CONTINUE.md file, provide a summary of what you've created and remind the user to:
1. Review and edit the file as needed
2. Commit it to their repository to share with their team
3. Explain that TNT will automatically load this file into context when working with the project

Also inform the user that they can create additional rules.md files in subdirectories for more specific documentation related to those components.
`

// initSlashCommand 是内置 init 斜杠命令。
var initSlashCommand = core.SlashCommandWithSource{
	SlashCommandDescription: core.SlashCommandDescription{
		Name:        "Init",
		Description: "Initialize Codebase",
		Prompt:      INIT_PROMPT_CONTENT,
	},
	Source: "built-in",
}

// InitSlashCommand 暴露 init 斜杠命令定义。
func InitSlashCommand() core.SlashCommandWithSource {
	return initSlashCommand
}
