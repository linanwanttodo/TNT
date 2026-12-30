// git-ai 集成服务：在文件编辑前后调用 git-ai checkpoint 记录会话轨迹；
// git-ai 不可用或失败时静默降级，不阻断编辑。
//
// 来源：core/services/GitAiIntegrationService.ts
package services

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// GitAiHookInput 是传给 git-ai checkpoint 的 JSON。
type GitAiHookInput struct {
	SessionID      string         `json:"session_id"`
	TranscriptPath string         `json:"transcript_path"`
	Cwd            string         `json:"cwd"`
	Model          string         `json:"model,omitempty"`
	HookEventName  string         `json:"hook_event_name"`
	ToolInput      GitAiToolInput `json:"tool_input"`
}

// GitAiToolInput 是 hook_input.tool_input 字段。
type GitAiToolInput struct {
	FilePath string `json:"file_path"`
}

// GitAiIntegrationServiceState 是 git-ai 集成服务状态。
type GitAiIntegrationServiceState struct {
	IsEnabled        bool  `json:"isEnabled"`
	IsGitAiAvailable *bool `json:"isGitAiAvailable"`
}

// GitAiIntegrationService 管理 git-ai 可用性与 checkpoint 调用。
type GitAiIntegrationService struct {
	BaseService[GitAiIntegrationServiceState]
}

// NewGitAiIntegrationService 创建 git-ai 集成服务。
func NewGitAiIntegrationService() *GitAiIntegrationService {
	service := &GitAiIntegrationService{}
	service.InitBase("GitAiIntegrationService", GitAiIntegrationServiceState{IsEnabled: true, IsGitAiAvailable: nil})
	return service
}

// DoInitialize 检查 git-ai 是否可用。
func (s *GitAiIntegrationService) DoInitialize() GitAiIntegrationServiceState {
	available := s.checkGitAiAvailable()
	return GitAiIntegrationServiceState{IsEnabled: true, IsGitAiAvailable: &available}
}

// Initialize 包装初始化。
func (s *GitAiIntegrationService) Initialize() (GitAiIntegrationServiceState, error) {
	return s.RunInitialize(func() (GitAiIntegrationServiceState, error) {
		return s.DoInitialize(), nil
	})
}

func (s *GitAiIntegrationService) checkGitAiAvailable() bool {
	cmd := exec.Command("git-ai", "--version")
	if err := cmd.Run(); err != nil {
		return false
	}
	return true
}

func (s *GitAiIntegrationService) callGitAiCheckpoint(hookInput GitAiHookInput, workspaceDirectory string) error {
	payload, _ := json.Marshal(hookInput)
	util.GetLogger().Debug("Calling git-ai checkpoint", map[string]any{"hookInput": hookInput, "workspaceDirectory": workspaceDirectory})
	cmd := exec.Command("git-ai", "checkpoint", "continue-cli", "--hook-input", "stdin")
	cmd.Dir = workspaceDirectory
	cmd.Stdin = bytes.NewReader(payload)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		util.GetLogger().Debug("git-ai checkpoint completed", map[string]any{"stdout": stdout.String(), "stderr": stderr.String()})
		return nil
	}
	code := -1
	if exitErr, ok := err.(*exec.ExitError); ok {
		code = exitErr.ExitCode()
	} else if err != nil {
		// 启动失败（如二进制缺失）沿用非零结束语义。
		code = 1
	}
	return fmt.Errorf("git-ai checkpoint exited with code %d: %s", code, stderr.String())
}

// TrackToolUse 跟踪一次工具调用的文件编辑事件。
func (s *GitAiIntegrationService) TrackToolUse(toolCall tools.PreprocessedToolCall, hookEventName string) {
	if !s.CurrentState().IsEnabled {
		return
	}
	isFileEdit := toolCall.Name == "Edit" || toolCall.Name == "MultiEdit" || toolCall.Name == "Write"
	if !isFileEdit {
		return
	}
	filePath := s.ExtractFilePathFromToolCall(toolCall)
	if filePath == "" {
		return
	}
	var err error
	if hookEventName == "PreToolUse" {
		err = s.BeforeFileEdit(filePath)
	} else if hookEventName == "PostToolUse" {
		err = s.AfterFileEdit(filePath)
	}
	if err != nil {
		util.GetLogger().Warn("git-ai tool use tracking failed", map[string]any{"error": err.Error(), "hookEventName": hookEventName, "toolName": toolCall.Name})
	}
}

// BeforeFileEdit 在文件编辑前记录 PreToolUse checkpoint。
func (s *GitAiIntegrationService) BeforeFileEdit(filePath string) error {
	return s.recordCheckpoint(filePath, "PreToolUse")
}

// AfterFileEdit 在文件编辑后记录 PostToolUse checkpoint。
func (s *GitAiIntegrationService) AfterFileEdit(filePath string) error {
	return s.recordCheckpoint(filePath, "PostToolUse")
}

func (s *GitAiIntegrationService) recordCheckpoint(filePath, eventName string) error {
	state := s.CurrentState()
	if !state.IsEnabled {
		return nil
	}
	if state.IsGitAiAvailable != nil && !*state.IsGitAiAvailable {
		return nil
	}
	current := session.GetCurrentSession()
	sessionFilePath := session.GetSessionFilePath()
	modelName := ""
	result := ServiceContainerInstance.GetSync("model")
	if modelState, ok := result.Value.(ModelServiceState); ok && modelState.Model != nil {
		modelName = modelState.Model.Model
	} else if result.Value != nil {
		if m, ok := mapFromAny(result.Value); ok {
			modelName = stringFromMap(m, "model")
		}
	}
	hookInput := GitAiHookInput{
		SessionID:      current.SessionID,
		TranscriptPath: sessionFilePath,
		Cwd:            current.WorkspaceDirectory,
		Model:          modelName,
		HookEventName:  eventName,
		ToolInput:      GitAiToolInput{FilePath: filePath},
	}
	if err := s.callGitAiCheckpoint(hookInput, current.WorkspaceDirectory); err != nil {
		if eventName == "PreToolUse" {
			util.GetLogger().Warn("git-ai checkpoint (pre-edit) failed", map[string]any{"error": err.Error(), "filePath": filePath})
		} else {
			util.GetLogger().Warn("git-ai checkpoint (post-edit) failed", map[string]any{"error": err.Error(), "filePath": filePath})
		}
		available := false
		next := state
		next.IsGitAiAvailable = &available
		s.SetCurrentState(next)
		return err
	}
	return nil
}

// SetEnabled 启用/禁用 git-ai 跟踪。
func (s *GitAiIntegrationService) SetEnabled(enabled bool) {
	state := s.CurrentState()
	state.IsEnabled = enabled
	s.SetCurrentState(state)
}

// ExtractFilePathFromToolCall 从预处理参数取文件路径。
func (s *GitAiIntegrationService) ExtractFilePathFromToolCall(toolCall tools.PreprocessedToolCall) string {
	preprocessed := toolCall.PreprocessResult
	if preprocessed == nil || preprocessed.Args == nil {
		return ""
	}
	args := preprocessed.Args
	getString := func(key string) string {
		if value, ok := args[key].(string); ok {
			return value
		}
		return ""
	}
	switch toolCall.Name {
	case "Edit":
		return getString("resolvedPath")
	case "MultiEdit":
		return getString("file_path")
	case "Write":
		return getString("filepath")
	}
	return ""
}

// GetState 返回当前状态。
func (s *GitAiIntegrationService) GetState() GitAiIntegrationServiceState {
	return s.CurrentState()
}

func mapFromAny(value any) (map[string]any, bool) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, false
	}
	var parsed map[string]any
	if err := json.Unmarshal(encoded, &parsed); err != nil {
		return nil, false
	}
	return parsed, true
}

func stringFromMap(m map[string]any, key string) string {
	if value, ok := m[key].(string); ok {
		return value
	}
	return ""
}

var _ = strings.TrimSpace
