// 创建新的 .prompt 文件：按顺序寻找可用文件名，首次使用写入示例内容。
//
// 来源：core/promptFiles/createNewPromptFile.ts
package promptfiles

import (
	"context"
	"errors"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const firstTimeDefaultPromptFile = `# This is an example ".prompt" file
# It is used to define and reuse prompts within TNT
# Each .prompt file can be accessed by typing "@prompts" in the Chat input

# A prompt file consists of two parts:
# 1. Everything above the "---" is YAML. Here you can set "temperature", "description", and other options
# 2. Everything below the "---" is the prompt body

# If you do not want to set any options, you do not need to include the "---"

# In the body, you can reference:
# 1. Files, using either absolute or relative paths (based on the workspace root)
  # @README.md
  # @src/test/test.py
  # @/Users/me/Desktop/my-project/src/test/test.py
# 2. URLs, for example
  # @https://example.com
# 3. Context providers, for example
  # @currentFile
  # @os
  # @repo-map

name: Example
description: Example prompt file
---

Here is information about the current repo:

@README.md`

// CreateNewPromptFileV2 在首个工作区创建 new-prompt-file*.prompt。
func CreateNewPromptFileV2(ctx context.Context, ide core.IDE, promptPath string) error {
	workspaceDirs, err := ide.GetWorkspaceDirs(ctx)
	if err != nil {
		return err
	}
	if len(workspaceDirs) == 0 {
		return errors.New("No workspace directories found. Make sure you've opened a folder in your IDE.")
	}
	if promptPath == "" {
		promptPath = ".tnt/prompts"
	}
	baseDirURI := util.JoinPathsToURI(workspaceDirs[0], promptPath)

	counter := 0
	var promptFileURI string
	for {
		suffix := ""
		if counter != 0 {
			suffix = fmt.Sprintf("-%d", counter)
		}
		promptFileURI = util.JoinPathsToURI(baseDirURI, fmt.Sprintf("new-prompt-file%s.prompt", suffix))
		counter++
		exists, err := ide.FileExists(ctx, promptFileURI)
		if err != nil {
			return err
		}
		if !exists {
			break
		}
	}

	globalContext := &util.GlobalContext{}
	promptFile := firstTimeDefaultPromptFile
	if value, ok := globalContext.Get("hasAlreadyCreatedAPromptFile"); ok {
		if created, ok := value.(bool); ok && created {
			promptFile = ""
		}
	}
	_ = globalContext.Update("hasAlreadyCreatedAPromptFile", true)

	if err := ide.WriteFile(ctx, promptFileURI, promptFile); err != nil {
		return err
	}
	return ide.OpenFile(ctx, promptFileURI)
}
