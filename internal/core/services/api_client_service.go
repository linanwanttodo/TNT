// API 客户端服务：持有平台 SDK API 客户端并支持重建。
//
// 来源：core/services/ApiClientService.ts
package services

import (
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ApiClientService 管理平台 API 客户端状态。
type ApiClientService struct {
	BaseService[ApiClientServiceState]
}

// NewApiClientService 创建 API 客户端服务。
func NewApiClientService() *ApiClientService {
	service := &ApiClientService{}
	service.InitBase("ApiClientService", ApiClientServiceState{APIClient: nil})
	return service
}

// GetDependencies 返回空依赖。
func (s *ApiClientService) GetDependencies() []string { return []string{} }

// DoInitialize 获取 API 客户端。
func (s *ApiClientService) DoInitialize() ApiClientServiceState {
	return ApiClientServiceState{APIClient: config.GetAPIClient("")}
}

// Initialize 包装初始化。
func (s *ApiClientService) Initialize() (ApiClientServiceState, error) {
	return s.RunInitialize(func() (ApiClientServiceState, error) {
		return s.DoInitialize(), nil
	})
}

// Update 重建 API 客户端。
func (s *ApiClientService) Update() (ApiClientServiceState, error) {
	util.GetLogger().Debug("Updating ApiClientService")
	apiClient := config.GetAPIClient("")
	next := ApiClientServiceState{APIClient: apiClient}
	s.SetCurrentState(next)
	util.GetLogger().Debug("ApiClientService updated successfully")
	return s.GetState(), nil
}

// IsReady 要求已初始化且 API 客户端非空。
func (s *ApiClientService) IsReady() bool {
	return s.IsInitialized() && s.CurrentState().APIClient != nil
}

// GetState 返回状态副本。
func (s *ApiClientService) GetState() ApiClientServiceState {
	return s.CurrentState()
}
