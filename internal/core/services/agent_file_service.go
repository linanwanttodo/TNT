// agent 文件服务：从磁盘读取 markdown agent 文件，记录其中声明的模型、
// 规则与工具，供其他服务解析到 assistant 配置。
//
// 来源：core/services/AgentFileService.ts
package services

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/markdown"
)

// EmptyAgentFileState 是空 agent 文件状态。
func EmptyAgentFileState() AgentFileServiceState {
	return AgentFileServiceState{AgentFile: nil, Slug: nil, ParsedRules: nil, ParsedTools: nil, AgentFileModel: nil}
}

// AgentFileService 管理一个 agent 文件的状态。
type AgentFileService struct {
	BaseService[AgentFileServiceState]
}

// NewAgentFileService 创建 agent 文件服务。
func NewAgentFileService() *AgentFileService {
	service := &AgentFileService{}
	service.InitBase("AgentFileService", EmptyAgentFileState())
	return service
}

// GetDependencies 返回空依赖：agent 文件不等待 API 客户端。
func (s *AgentFileService) GetDependencies() []string { return []string{} }

// agentLoadError 保留底层错误链（errors.As/Is 可识别 os.PathError），对外展示本地化文案。
type agentLoadError struct {
	message string
	cause   error
}

func (e *agentLoadError) Error() string { return e.message }
func (e *agentLoadError) Unwrap() error { return e.cause }

// GetAgentFile 读取并解析 agent 文件（markdown 路径或 hub slug）。
func (s *AgentFileService) GetAgentFile(agentPath string) (*markdown.AgentFile, error) {
	fail := func(err error) error {
		message := i18n.T("services.agentLoadFailed", map[string]any{"path": agentPath, "message": err.Error()})
		return &agentLoadError{message: message, cause: err}
	}
	isMarkdownPath := strings.HasSuffix(agentPath, ".md") || strings.HasSuffix(agentPath, ".markdown")
	parts := strings.Split(agentPath, "/")
	looksLikeHubSlug := len(parts) == 2 && parts[0] != "" && parts[1] != "" && !strings.Contains(agentPath, ".")
	if looksLikeHubSlug {
		loaded, hubErr := config.LoadPackageFromHub(agentPath, config.AgentFileProcessor)
		if hubErr == nil {
			converted := markdown.AgentFile{Name: loaded.Name, Prompt: loaded.Prompt}
			if loaded.Description != "" {
				value := loaded.Description
				converted.Description = &value
			}
			if loaded.Model != "" {
				value := loaded.Model
				converted.Model = &value
			}
			if loaded.Tools != "" {
				value := loaded.Tools
				converted.Tools = &value
			}
			if loaded.Rules != "" {
				value := loaded.Rules
				converted.Rules = &value
			}
			return &converted, nil
		}
		if !isMarkdownPath {
			return nil, fail(hubErr)
		}
	}
	if !isMarkdownPath {
		return nil, fail(fmt.Errorf("%s", i18n.T("services.agentNotMarkdown", map[string]any{"path": agentPath})))
	}
	resolvedPath := agentPath
	if strings.HasPrefix(agentPath, "file:") {
		resolvedPath = util.LocalPathOrUriToPath(agentPath)
	} else {
		abs, err := filepath.Abs(agentPath)
		if err != nil {
			return nil, fail(err)
		}
		resolvedPath = abs
	}
	content, err := os.ReadFile(resolvedPath)
	if err != nil {
		return nil, fail(err)
	}
	parsed, err := markdown.ParseAgentFile(string(content))
	if err != nil {
		return nil, fail(err)
	}
	return &parsed, nil
}

// DoInitialize 用 agent 文件路径（可选）初始化服务。
func (s *AgentFileService) DoInitialize(agentFilePath *string) (AgentFileServiceState, error) {
	if agentFilePath == nil || *agentFilePath == "" {
		return EmptyAgentFileState(), nil
	}
	agentFile, err := s.GetAgentFile(*agentFilePath)
	if err != nil {
		util.GetLogger().Error("Failed to initialize AgentFileService:", err)
		return AgentFileServiceState{}, err
	}
	state := s.CurrentState()
	state.AgentFile = agentFile
	slug := *agentFilePath
	state.Slug = &slug
	if agentFile.Model != nil && *agentFile.Model != "" {
		state.AgentFileModel = &AgentFileModel{Name: *agentFile.Model}
	}
	if agentFile.Rules != nil && *agentFile.Rules != "" {
		state.ParsedRules = markdown.ParseAgentFileRules(*agentFile.Rules)
	}
	if agentFile.Tools != nil && *agentFile.Tools != "" {
		parsedTools, parseErr := markdown.ParseAgentFileTools(agentFile.Tools)
		if parseErr != nil {
			return AgentFileServiceState{}, parseErr
		}
		state.ParsedTools = parsedTools
	}
	s.updateState(state)
	return s.GetState(), nil
}

// Initialize 包装初始化。
func (s *AgentFileService) Initialize(agentFilePath *string) (AgentFileServiceState, error) {
	return s.RunInitialize(func() (AgentFileServiceState, error) {
		return s.DoInitialize(agentFilePath)
	})
}

func (s *AgentFileService) updateState(next AgentFileServiceState) {
	s.SetCurrentState(next)
	ServiceContainerInstance.Set(ServiceNameAgentFile, s.CurrentState())
}

// GetState 返回当前状态。
func (s *AgentFileService) GetState() AgentFileServiceState {
	return s.CurrentState()
}
