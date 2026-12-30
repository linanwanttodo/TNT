// TUI 聊天的仓库信息与选择器 hook：按可用宽度选择仓库/分支显示文本，
// 以及模型选择器的系统消息写入。
//
// 来源：extensions/cli/src/ui/hooks/useTUIChatHooks.ts
package hooks

import (
	"os"
	"regexp"
	"sync"

	"github.com/linanwanttodo/TNT/internal/cli/ui/types"
	"github.com/linanwanttodo/TNT/internal/core"
	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
)

// 测试可在包内替换（对应 TS 对 core/utils/git 的 vi.mock）。
var (
	repoInfoIsGitRepo    = coreutils.IsGitRepo
	repoInfoGetGitRemote = coreutils.GetGitRemoteURL
	repoInfoGetGitBranch = coreutils.GetGitBranch
	repoInfoGetwd        = os.Getwd
)

var (
	repoInfoHTTPSPrefix = regexp.MustCompile(`^(https|http)://.*?/`)
	repoInfoGitSuffix   = regexp.MustCompile(`\.git$`)
)

// RepoInfo 是仓库名、分支与完整路径。
type RepoInfo struct {
	RepoName   string
	BranchName string
	FullPath   string
	IsGitRepo  bool
}

// GetRepoInfo 解析 remoteUrl 或当前目录的 git 信息；与 TS 的 getRepoInfo 一致。
func GetRepoInfo(remoteURL ...string) RepoInfo {
	url := ""
	if len(remoteURL) > 0 {
		url = remoteURL[0]
	}
	isGit := repoInfoIsGitRepo()
	branchName := ""
	if url == "" && isGit {
		if gitURL := repoInfoGetGitRemote(); gitURL != nil && *gitURL != "" {
			url = *gitURL
		}
	}
	if url == "" {
		if cwd, err := repoInfoGetwd(); err == nil {
			url = cwd
		}
	}
	if isGit {
		if branch := repoInfoGetGitBranch(); branch != nil {
			branchName = *branch
		}
	}
	clean := repoInfoGitSuffix.ReplaceAllString(url, "")
	clean = repoInfoHTTPSPrefix.ReplaceAllString(clean, "")
	return RepoInfo{
		RepoName:   clean,
		BranchName: branchName,
		FullPath:   url,
		IsGitRepo:  isGit,
	}
}

// GetResponsiveRepoText 按可用宽度选择显示文本：完整 > 分支 > 仓库 > 空。
func GetResponsiveRepoText(remoteURL string, availableWidth ...int) string {
	width := 0
	if len(availableWidth) > 0 {
		width = availableWidth[0]
	}
	info := GetRepoInfo(remoteURL)
	if width <= 0 {
		return ""
	}
	const branchSeparator = " ⊦"
	branchText := info.BranchName
	repoText := info.RepoName
	if info.IsGitRepo && info.BranchName != "" {
		fullText := repoText + branchSeparator + branchText
		if len([]rune(fullText)) <= width {
			return fullText
		}
		if len([]rune(branchText)) <= width {
			return branchText
		}
		if len([]rune(repoText)) <= width {
			return repoText
		}
	}
	if len([]rune(repoText)) <= width {
		return repoText
	}
	return ""
}

// GetRepoUrlText 是遗留兼容入口：不传宽度时按 TS 行为返回空串。
func GetRepoUrlText(remoteURL ...string) string {
	if len(remoteURL) > 0 {
		return GetResponsiveRepoText(remoteURL[0])
	}
	return GetResponsiveRepoText("")
}

// IntroMessageState 对应 useIntroMessage 的显示状态与 setter。
type IntroMessageState struct {
	mu       sync.Mutex
	show     bool
	onChange func(bool)
}

// UseIntroMessage 创建欢迎语状态：初始值直接取 !isRemoteMode，
// 避免第一帧把 composer 画在底部、下一帧标题到达后整屏跳动。
func UseIntroMessage(isRemoteMode bool, _ any, _ bool) *IntroMessageState {
	return &IntroMessageState{show: !isRemoteMode}
}

// Show 返回当前是否显示欢迎语。
func (s *IntroMessageState) Show() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.show
}

// OnChange 注册显示状态变化回调。
func (s *IntroMessageState) OnChange(callback func(bool)) {
	s.mu.Lock()
	s.onChange = callback
	s.mu.Unlock()
}

// SetShow 更新显示状态，对应 TS 的 setShowIntroMessage。
func (s *IntroMessageState) SetShow(show bool) {
	s.mu.Lock()
	s.show = show
	cb := s.onChange
	s.mu.Unlock()
	if cb != nil {
		cb(show)
	}
}

// SetRemoteMode 对应 useEffect [isRemoteMode]：显示状态等于 !isRemoteMode。
func (s *IntroMessageState) SetRemoteMode(isRemoteMode bool) {
	s.SetShow(!isRemoteMode)
}

// SelectorsHook 是 useSelectors 的返回：模型选择与系统消息写入。
type SelectorsHook struct {
	setChatHistory func(updater func(prev []core.ChatHistoryItem) []core.ChatHistoryItem)
	handleClear    func()
	setRefresh     func(updater func(int) int)
	modelSelector  *ModelSelectorHook
}

// UseSelectors 创建选择器 hook；setStaticRefreshTrigger 省略时 UI 刷新为空操作。
func UseSelectors(
	setChatHistory func(updater func(prev []core.ChatHistoryItem) []core.ChatHistoryItem),
	handleClear func(),
	setStaticRefreshTrigger ...func(updater func(int) int),
) *SelectorsHook {
	hook := &SelectorsHook{setChatHistory: setChatHistory, handleClear: handleClear}
	if len(setStaticRefreshTrigger) > 0 {
		hook.setRefresh = setStaticRefreshTrigger[0]
	}
	hook.modelSelector = UseModelSelector(UseModelSelectorProps{
		OnMessage: func(message ModelSelectorMessage) {
			hook.ShowSystemMessage(message.Content)
		},
		OnRefreshUI: func() {
			if hook.setRefresh != nil {
				hook.setRefresh(func(prev int) int { return prev + 1 })
			}
		},
	})
	return hook
}

// ShowSystemMessage 往聊天历史追加一条系统消息。
func (s *SelectorsHook) ShowSystemMessage(content string) {
	if s.setChatHistory == nil {
		return
	}
	s.setChatHistory(func(prev []core.ChatHistoryItem) []core.ChatHistoryItem {
		return append(prev, core.ChatHistoryItem{
			Message:      core.ChatMessage{Role: "system", Content: content},
			ContextItems: []core.ContextItemWithID{},
		})
	})
}

// HandleModelSelect 切换模型（对应 hook 返回的 handleModelSelect）。
func (s *SelectorsHook) HandleModelSelect(model types.ModelOption) {
	s.modelSelector.HandleModelSelect(model)
}

// HandleClear 透传清除动作（对应 TS 参数中保留的 handleClear）。
func (s *SelectorsHook) HandleClear() {
	if s.handleClear != nil {
		s.handleClear()
	}
}
