// 存储同步服务：按固定间隔把会话快照与 git diff 上传到预签名 URL，
// 预签名过期前主动刷新，403 时触发即时刷新。
//
// 来源：core/services/StorageSyncService.ts
package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

const defaultUploadIntervalMs = 30_000

type storagePresignedLocation struct {
	Key    string `json:"key"`
	PutURL string `json:"putUrl"`
}

type storagePresignResponse struct {
	Session *storagePresignedLocation `json:"session"`
	Diff    *storagePresignedLocation `json:"diff"`
}

type storageTargets struct {
	SessionURL string
	DiffURL    string
}

// StorageSyncStartOptions 是启动同步的参数。
type StorageSyncStartOptions struct {
	StorageID                string
	AccessToken              string
	IntervalMs               *int
	SyncSessionHistory       func()
	GetCompleteStateSnapshot func() any
	IsActive                 func() bool
}

// StorageSyncService 管理存储同步。
type StorageSyncService struct {
	mu                sync.Mutex
	state             StorageSyncServiceState
	intervalStop      chan struct{}
	intervalDone      chan struct{}
	stopped           bool
	uploadInFlight    bool
	missingRepoLogged bool
	targets           *storageTargets
	options           *StorageSyncStartOptions
	refreshTimer      *time.Timer
	isRefreshing      bool
	refreshWG         sync.WaitGroup
}

// NewStorageSyncService 创建存储同步服务。
func NewStorageSyncService() *StorageSyncService {
	return &StorageSyncService{state: StorageSyncServiceState{IsEnabled: false, LastError: nil}, stopped: true}
}

// Initialize 停止已有同步。
func (s *StorageSyncService) Initialize() StorageSyncServiceState {
	s.Stop()
	return s.GetState()
}

// GetState 返回状态副本。
func (s *StorageSyncService) GetState() StorageSyncServiceState {
	s.mu.Lock()
	defer s.mu.Unlock()
	state := s.state
	if state.LastUploadAt != nil {
		value := *state.LastUploadAt
		state.LastUploadAt = &value
	}
	if state.LastError != nil {
		value := *state.LastError
		state.LastError = &value
	}
	return state
}

// GetDefaultInterval 返回默认上传间隔。
func (s *StorageSyncService) GetDefaultInterval() int { return defaultUploadIntervalMs }

// StartFromOptions 从命令行选项读取 storageId 与 token 后启动。
func (s *StorageSyncService) StartFromOptions(storageOption string, accessToken string, options StorageSyncStartOptions) (bool, error) {
	if storageOption == "" {
		return false, nil
	}
	storageID := strings.TrimSpace(storageOption)
	if storageID == "" {
		util.GetLogger().Warn("Storage sync requested but the provided storage identifier was empty; skipping uploads.")
		return false, nil
	}
	if accessToken == "" {
		util.GetLogger().Warn("Storage sync requested but no API key is available; skipping uploads.")
		return false, nil
	}
	options.StorageID = storageID
	options.AccessToken = accessToken
	return s.Start(options)
}

// Start 请求预签名 URL 并开始周期上传。
func (s *StorageSyncService) Start(options StorageSyncStartOptions) (bool, error) {
	s.Stop()
	targets, err := s.requestStorageTargets(options.StorageID, options.AccessToken)
	if err != nil || targets == nil {
		message := "Failed to obtain presigned URLs"
		s.setState(StorageSyncServiceState{IsEnabled: false, StorageID: options.StorageID, LastError: &message})
		return false, nil
	}
	s.mu.Lock()
	s.targets = targets
	s.options = &options
	s.stopped = false
	s.uploadInFlight = false
	s.missingRepoLogged = false
	s.mu.Unlock()
	s.setState(StorageSyncServiceState{IsEnabled: true, StorageID: options.StorageID, LastError: nil, LastUploadAt: nil})
	intervalMs := defaultUploadIntervalMs
	if options.IntervalMs != nil {
		intervalMs = *options.IntervalMs
	}
	util.GetLogger().Info(fmt.Sprintf("Storage sync enabled (uploading every %ds)", int(float64(intervalMs)/1000+0.5)))
	s.scheduleProactiveRefresh()
	_ = s.performUpload()
	stop := make(chan struct{})
	done := make(chan struct{})
	s.mu.Lock()
	s.intervalStop = stop
	s.intervalDone = done
	s.mu.Unlock()
	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Duration(intervalMs) * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				if err := s.performUpload(); err != nil {
					util.GetLogger().Warn("Storage sync upload failed in interval: " + utils.FormatError(err))
				}
			}
		}
	}()
	return true, nil
}

// MarkAgentStatusUnread 将会话在服务端标记为未读。
func (s *StorageSyncService) MarkAgentStatusUnread() {
	s.mu.Lock()
	options := s.options
	s.mu.Unlock()
	if options == nil || options.StorageID == "" || options.AccessToken == "" {
		return
	}
	endpoint := strings.TrimRight(util.Env.APIBase, "/") + "/agents/" + url.PathEscape(options.StorageID) + "/read-status"
	if _, err := util.AssertConfiguredHTTPURL(endpoint); err != nil {
		util.GetLogger().Debug("Failed to mark agent session unread: " + utils.FormatError(err))
		return
	}
	body := strings.NewReader(`{"unread":true}`)
	request, err := http.NewRequest(http.MethodPost, endpoint, body)
	if err != nil {
		return
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+options.AccessToken)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		util.GetLogger().Debug("Failed to mark agent session unread: " + utils.FormatError(err))
		return
	}
	response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		status := strings.TrimSpace(fmt.Sprintf("%d %s", response.StatusCode, http.StatusText(response.StatusCode)))
		if status == "" {
			status = "unknown error"
		}
		util.GetLogger().Debug(fmt.Sprintf("Failed to mark agent session unread (%s).", status))
	}
}

// Stop 停止同步与定时器。
func (s *StorageSyncService) Stop() {
	s.mu.Lock()
	s.stopped = true
	s.targets = nil
	s.options = nil
	s.uploadInFlight = false
	stop := s.intervalStop
	s.intervalStop = nil
	done := s.intervalDone
	s.intervalDone = nil
	if s.refreshTimer != nil {
		s.refreshTimer.Stop()
		s.refreshTimer = nil
	}
	wasEnabled := s.state.IsEnabled
	storageID := s.state.StorageID
	lastUpload := s.state.LastUploadAt
	s.mu.Unlock()
	if stop != nil {
		close(stop)
	}
	if done != nil {
		<-done
	}
	// 等待 403 触发的后台刷新收尾，避免 Stop 返回后仍有请求打到下一次测试的客户端。
	s.refreshWG.Wait()
	if wasEnabled {
		s.setState(StorageSyncServiceState{IsEnabled: false, StorageID: storageID, LastError: nil, LastUploadAt: lastUpload})
	}
}

func (s *StorageSyncService) setState(next StorageSyncServiceState) {
	s.mu.Lock()
	s.state = next
	s.mu.Unlock()
}

func (s *StorageSyncService) requestStorageTargets(storageID, accessToken string) (*storageTargets, error) {
	endpoint := strings.TrimRight(util.Env.APIBase, "/") + "/agents/storage/presigned-url"
	if _, err := util.AssertConfiguredHTTPURL(endpoint); err != nil {
		util.GetLogger().Warn("Storage sync presign request failed: " + utils.FormatError(err) + ". Storage uploads disabled for this session.")
		return nil, nil
	}
	payload, _ := json.Marshal(map[string]string{"storageId": storageID})
	request, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+accessToken)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		util.GetLogger().Warn("Storage sync presign request failed: " + utils.FormatError(err) + ". Storage uploads disabled for this session.")
		return nil, nil
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		status := strings.TrimSpace(fmt.Sprintf("%d %s", response.StatusCode, http.StatusText(response.StatusCode)))
		util.GetLogger().Warn(fmt.Sprintf("Storage sync presign request failed (%s). Storage uploads disabled for this session.", status))
		return nil, nil
	}
	var body storagePresignResponse
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		return nil, nil
	}
	if body.Session == nil || body.Session.PutURL == "" || body.Diff == nil || body.Diff.PutURL == "" {
		util.GetLogger().Warn("Storage sync presign response missing required URLs. Storage uploads disabled for this session.")
		return nil, nil
	}
	return &storageTargets{SessionURL: body.Session.PutURL, DiffURL: body.Diff.PutURL}, nil
}

func (s *StorageSyncService) refreshStorageTargets() (bool, error) {
	s.mu.Lock()
	if s.isRefreshing || s.options == nil {
		s.mu.Unlock()
		return false, nil
	}
	s.isRefreshing = true
	options := *s.options
	s.mu.Unlock()
	util.GetLogger().Info("Refreshing storage pre-signed URLs...")
	defer func() {
		s.mu.Lock()
		s.isRefreshing = false
		s.mu.Unlock()
	}()
	newTargets, err := s.requestStorageTargets(options.StorageID, options.AccessToken)
	if err != nil || newTargets == nil {
		util.GetLogger().Warn("Failed to refresh storage URLs - continuing with existing URLs")
		return false, err
	}
	s.mu.Lock()
	s.targets = newTargets
	s.mu.Unlock()
	util.GetLogger().Info("Storage URLs refreshed successfully")
	s.scheduleProactiveRefresh()
	return true, nil
}

func (s *StorageSyncService) scheduleProactiveRefresh() {
	s.mu.Lock()
	if s.refreshTimer != nil {
		s.refreshTimer.Stop()
		s.refreshTimer = nil
	}
	timer := time.AfterFunc(50*time.Minute, func() {
		if _, err := s.refreshStorageTargets(); err != nil {
			util.GetLogger().Warn("Proactive URL refresh failed: " + utils.FormatError(err))
		}
	})
	s.refreshTimer = timer
	s.mu.Unlock()
}

func (s *StorageSyncService) uploadToPresignedURL(rawURL, body, contentType string) error {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return err
	}
	headers := map[string]string{"Content-Type": contentType}
	if strings.Contains(parsed.Query().Get("X-Amz-SignedHeaders"), "x-amz-server-side-encryption") {
		headers["x-amz-server-side-encryption"] = "AES256"
	}
	if _, err := util.AssertConfiguredHTTPURL(rawURL); err != nil {
		return err
	}
	request, err := http.NewRequest(http.MethodPut, rawURL, strings.NewReader(body))
	if err != nil {
		return err
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		status := strings.TrimSpace(fmt.Sprintf("%d %s", response.StatusCode, http.StatusText(response.StatusCode)))
		responseBody, _ := io.ReadAll(response.Body)
		if response.StatusCode == 403 {
			util.GetLogger().Warn("Storage URL expired (403), triggering refresh...")
			s.refreshWG.Add(1)
			go func() {
				defer s.refreshWG.Done()
				if _, err := s.refreshStorageTargets(); err != nil {
					util.GetLogger().Debug("Background URL refresh failed: " + utils.FormatError(err))
				}
			}()
		}
		return fmt.Errorf("Storage upload failed (%s): %s", status, string(responseBody))
	}
	return nil
}

func (s *StorageSyncService) performUpload() error {
	s.mu.Lock()
	if s.stopped || s.uploadInFlight || s.targets == nil || s.options == nil {
		s.mu.Unlock()
		return nil
	}
	options := s.options
	if options.IsActive != nil && !options.IsActive() {
		s.mu.Unlock()
		return nil
	}
	targets := s.targets
	s.uploadInFlight = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.uploadInFlight = false
		s.mu.Unlock()
	}()
	state := s.GetState()
	options.SyncSessionHistory()
	snapshot := options.GetCompleteStateSnapshot()
	payload, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return err
	}
	if err := s.uploadToPresignedURL(targets.SessionURL, string(payload), "application/json"); err != nil {
		s.recordUploadError(err)
		return err
	}
	diffResult, err := utils.GetGitDiffSnapshot(context.Background())
	if err != nil {
		s.recordUploadError(err)
		return err
	}
	s.mu.Lock()
	if !diffResult.RepoFound && !s.missingRepoLogged {
		util.GetLogger().Debug("Storage sync diff upload skipped: not in a git repository or main branch missing.")
		s.missingRepoLogged = true
	}
	s.mu.Unlock()
	if err := s.uploadToPresignedURL(targets.DiffURL, diffResult.Diff, "text/plain"); err != nil {
		s.recordUploadError(err)
		return err
	}
	now := time.Now().UnixMilli()
	s.setState(StorageSyncServiceState{IsEnabled: true, StorageID: state.StorageID, LastUploadAt: &now, LastError: nil})
	return nil
}

func (s *StorageSyncService) recordUploadError(err error) {
	state := s.GetState()
	message := utils.FormatError(err)
	s.setState(StorageSyncServiceState{IsEnabled: true, StorageID: state.StorageID, LastUploadAt: state.LastUploadAt, LastError: &message})
	util.GetLogger().Warn("Storage sync upload failed: " + message)
}
