// 聊天历史初始化、斜杠命令结果处理、带附件/图片的消息格式化、
// 遥测以及远程模式 /diff、/apply 特殊命令。
//
// 来源：extensions/cli/src/ui/hooks/useChat.helpers.ts
package hooks

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/google/uuid"

	"github.com/linanwanttodo/TNT/internal/cli/agent"
	"github.com/linanwanttodo/TNT/internal/cli/ui"
	"github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/attachments"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/telemetry"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
)

// InitChatHistory 初始化聊天历史：resume 且存在已保存会话时载入其历史，
// 否则从空历史开始（系统消息按需注入）。
func InitChatHistory(resume bool, _ ...[]string) []core.ChatHistoryItem {
	if resume {
		if savedSession := session.LoadSession(); savedSession != nil {
			return savedSession.History
		}
	}
	return []core.ChatHistoryItem{}
}

// ProcessSlashCommandResultOptions 是斜杠命令结果处理的参数与界面回调。
type ProcessSlashCommandResultOptions struct {
	Result         SlashCommandResult
	ChatHistory    []core.ChatHistoryItem
	SetChatHistory SetChatHistory

	OnShowModelSelector     func()
	OnShowThinkingSelector  func()
	OnShowUpdateSelector    func()
	OnShowThemeSelector     func()
	OnShowLanguageSelector  func()
	OnShowConfigSelector    func()
	OnShowMCPSelector       func()
	OnShowMcpMarketplace    func()
	OnShowPluginsBrowser    func()
	OnShowUsageScreen       func()
	OnShowSkillsBrowser     func()
	OnShowSessionSelector   func()
	OnShowSubagentsSelector func()
	OnShowTreeSelector      func()
	OnShowTeamTasksSelector func()
	OnLoadSession           func(sessionID string)
	OnShowJobsSelector      func()
	OnShowTaskBoard         func()
	OnShowExportSelector    func()
	OnShowReport            func(title, body string)
	OnClear                 func()
}

// hiddenOrEmptySystemItem 判断转录是否隐藏该行：隐藏的或内容为空的系统行。
func hiddenOrEmptySystemItem(item core.ChatHistoryItem) bool {
	if item.Hidden {
		return true
	}
	if item.Message.Role == "system" {
		return messageContentEmpty(item.Message.Content)
	}
	return false
}

// ProcessSlashCommandResult 处理斜杠命令结果：返回值是继续作为输入的文本（nil 表示已处理）。
func ProcessSlashCommandResult(options ProcessSlashCommandResultOptions) *string {
	result := options.Result

	if result.Exit {
		go coreutils.GracefulExit(0)
	}

	// 文本报告（/status、/doctor、/cost、/agents）在共享屏幕外壳里展示，不进对话历史。
	if result.OpenReport && options.OnShowReport != nil {
		options.OnShowReport(result.ReportTitle, result.Output)
		return nil
	}

	// 仅屏幕输出：写进聊天历史会把带 token 的 URL 持久化进会话文件，
	// 并在每个共享网页视图里重放。它成为锚定在命令执行时消息数量的转录行。
	if result.LocalOnly {
		if result.Output != "" {
			visibleLength := 0
			for _, item := range options.ChatHistory {
				if !hiddenOrEmptySystemItem(item) {
					visibleLength++
				}
			}
			ui.AppendSessionNotice(utils.SanitizeTerminalText(result.Output), visibleLength)
		}
		return nil
	}

	// 选择器打开请求是一张表：结果设置的第一个标志（且有处理函数）打开对应屏幕。
	type selectorOpener struct {
		requested bool
		open      func()
	}
	openers := []selectorOpener{
		{result.OpenMcpSelector, options.OnShowMCPSelector},
		{result.OpenMcpMarketplace, options.OnShowMcpMarketplace},
		{result.OpenPluginsBrowser, options.OnShowPluginsBrowser},
		{result.OpenUsageScreen, options.OnShowUsageScreen},
		{result.OpenSkillsBrowser, options.OnShowSkillsBrowser},
		{result.OpenUpdateSelector, options.OnShowUpdateSelector},
		{result.OpenThemeSelector, options.OnShowThemeSelector},
		{result.OpenLanguageSelector, options.OnShowLanguageSelector},
		{result.OpenConfigSelector, options.OnShowConfigSelector},
		{result.OpenModelSelector, options.OnShowModelSelector},
		{result.OpenThinkingSelector, options.OnShowThinkingSelector},
		{result.OpenSessionSelector, options.OnShowSessionSelector},
		{result.OpenSubagentsSelector, options.OnShowSubagentsSelector},
		{result.OpenTreeSelector, options.OnShowTreeSelector},
		{result.OpenTeamTasksSelector, options.OnShowTeamTasksSelector},
		{result.OpenJobsSelector, options.OnShowJobsSelector},
		{result.OpenTaskBoard, options.OnShowTaskBoard},
		{result.OpenExportSelector, options.OnShowExportSelector},
	}
	for _, opener := range openers {
		if opener.requested && opener.open != nil {
			opener.open()
			return nil
		}
	}

	if result.LoadSessionID != "" && options.OnLoadSession != nil {
		ui.ClearSessionNotices()
		options.OnLoadSession(result.LoadSessionID)
		return nil
	}

	if result.Clear {
		// 新会话不能继承上一屏的 token URL。
		ui.ClearSessionNotices()
		var systemMessage *core.ChatHistoryItem
		for index := range options.ChatHistory {
			if options.ChatHistory[index].Message.Role == "system" {
				copied := options.ChatHistory[index]
				systemMessage = &copied
				break
			}
		}
		newHistory := []core.ChatHistoryItem{}
		if systemMessage != nil {
			newHistory = []core.ChatHistoryItem{*systemMessage}
		}

		// 以新 sessionId 开启新会话。
		session.StartNewSession(newHistory)

		if options.SetChatHistory != nil {
			options.SetChatHistory.Value(newHistory)
		}

		if options.OnClear != nil {
			options.OnClear()
		}

		if result.Output != "" {
			if options.SetChatHistory != nil {
				options.SetChatHistory.Value([]core.ChatHistoryItem{{
					Message:      core.ChatMessage{Role: "system", Content: result.Output},
					ContextItems: []core.ContextItemWithID{},
				}})
			}
		}
		return nil
	}

	if result.DiffContent != "" {
		if options.SetChatHistory != nil {
			options.SetChatHistory(appendSystemItem("Diff:\n" + result.DiffContent))
		}
		return nil
	} else if result.Output != "" {
		if options.SetChatHistory != nil {
			options.SetChatHistory(appendSystemItem(result.Output))
		}
		return nil
	}

	if result.NewInput != "" {
		newInput := result.NewInput
		return &newInput
	}
	return nil
}

// FormatMessageWithFilesOptions 是带附件与图片消息的格式化参数。
type FormatMessageWithFilesOptions struct {
	Message       string
	AttachedFiles []AttachedFile
	ImageMap      map[string][]byte
	UserText      *string
	Cwd           string
}

// FormatMessageWithFiles 格式化带附件与图片的消息，返回完整的 ChatHistoryItem。
func FormatMessageWithFiles(options FormatMessageWithFilesOptions) core.ChatHistoryItem {
	attachmentParts := []core.MessagePart{}
	textFiles := make([]AttachedFile, 0, len(options.AttachedFiles))
	for _, file := range options.AttachedFiles {
		if !agent.IsImageFilePath(file.Path) {
			textFiles = append(textFiles, file)
			continue
		}
		ref, err := attachments.AttachmentRefForPath(file.Path)
		if err != nil {
			attachmentParts = append(attachmentParts, core.MessagePart{
				Type: "text",
				Text: i18n.T("uiHooks.imageNotAttached", map[string]any{"name": filepath.Base(file.Path), "error": coreutils.FormatError(err)}),
			})
			continue
		}
		attachment := ref
		attachmentParts = append(attachmentParts, core.MessagePart{Type: "attachment", Attachment: &attachment})
	}

	contextItems := make([]core.ContextItemWithID, 0, len(textFiles))
	for _, file := range textFiles {
		contextItems = append(contextItems, core.ContextItemWithID{
			ContextItem: core.ContextItem{
				Content:     file.Content,
				Name:        filepath.Base(file.Path),
				Description: coreutil.GetLastNPathParts(file.Path, 2),
				URI:         &core.ContextItemUri{Type: "file", Value: coreutil.LocalPathToUri(file.Path)},
			},
			ID: core.ContextItemID{ProviderTitle: "file", ItemID: uuid.NewString()},
		})
	}

	// 输入提示里的 `@path` 是用户指向代码：在这里展开成上下文，
	// 而不是让模型花一轮 Read。自动补全选中的文件已经附带，不再重复附加。
	alreadyAttached := make([]core.ContextItemWithID, 0, len(contextItems)+len(options.AttachedFiles))
	alreadyAttached = append(alreadyAttached, contextItems...)
	for _, file := range options.AttachedFiles {
		if !agent.IsImageFilePath(file.Path) {
			continue
		}
		alreadyAttached = append(alreadyAttached, core.ContextItemWithID{
			ContextItem: core.ContextItem{
				Content: "",
				Name:    filepath.Base(file.Path),
				URI:     &core.ContextItemUri{Type: "file", Value: coreutil.LocalPathToUri(file.Path)},
			},
			ID: core.ContextItemID{ProviderTitle: "file", ItemID: file.Path},
		})
	}
	cwd := options.Cwd
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	mentions := agent.ExpandMentions(context.Background(), options.Message, cwd, alreadyAttached)
	allContextItems := append(append([]core.ContextItemWithID{}, contextItems...), mentions.ContextItems...)
	for _, ref := range mentions.Attachments {
		attachment := ref
		attachmentParts = append(attachmentParts, core.MessagePart{Type: "attachment", Attachment: &attachment})
	}

	var messageContent core.MessageContent = options.Message

	if len(options.ImageMap) > 0 || len(attachmentParts) > 0 {
		messageParts := []core.MessagePart{}
		textContent := options.Message
		placeholders := make([]string, 0, len(options.ImageMap))
		for placeholder := range options.ImageMap {
			placeholders = append(placeholders, placeholder)
		}
		sort.Strings(placeholders)
		for _, placeholder := range placeholders {
			textContent = ProcessImagePlaceholder(placeholder, options.ImageMap[placeholder], textContent, &messageParts)
		}
		if textContent != "" {
			messageParts = append(messageParts, core.MessagePart{Type: "text", Text: textContent})
		}
		messageParts = append(messageParts, attachmentParts...)
		if len(messageParts) > 0 {
			messageContent = messageParts
		}
	}

	userText := ""
	if options.UserText != nil {
		userText = *options.UserText
	}
	return core.ChatHistoryItem{
		Message: core.ChatMessage{
			Role:    "user",
			Content: messageContent,
		},
		UserText:     userText,
		ContextItems: allContextItems,
	}
}

// TrackUserMessage 记录用户消息遥测。
func TrackUserMessage(message string, _ any) {
	telemetry.TelemetryServiceInstance.StartActiveTime()
	telemetry.TelemetryServiceInstance.LogUserPrompt(len(message), message)
}

// HandleSpecialCommandsOptions 是特殊 TUI 命令的参数。
type HandleSpecialCommandsOptions struct {
	Message             string
	IsRemoteMode        bool
	RemoteURL           string
	RemoteToken         string
	Exit                func()
	OnShowDiff          func(diffContent string)
	OnShowStatusMessage func(message string)
}

// httpStatusText 从 Go 响应状态行还原 TS 的 response.statusText。
func httpStatusText(response *http.Response) string {
	status := strings.TrimSpace(response.Status)
	prefix := fmt.Sprintf("%d ", response.StatusCode)
	if strings.HasPrefix(status, prefix) {
		return strings.TrimSpace(status[len(prefix):])
	}
	return status
}

// remoteDiffHeaders 返回带可选 Bearer token 的请求头。
func remoteDiffHeaders(token string) map[string]string {
	headers := map[string]string{}
	if strings.TrimSpace(token) != "" {
		headers["Authorization"] = "Bearer " + strings.TrimSpace(token)
	}
	return headers
}

func fetchRemoteDiff(remoteURL, token string) (string, error) {
	if _, err := coreutil.AssertConfiguredHTTPURL(remoteURL + "/diff"); err != nil {
		return "", err
	}
	request, err := http.NewRequest(http.MethodGet, remoteURL+"/diff", nil)
	if err != nil {
		return "", err
	}
	for key, value := range remoteDiffHeaders(token) {
		request.Header.Set(key, value)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", fmt.Errorf("%s", i18n.T("uiHooks.fetchDiffFailed", map[string]any{"message": httpStatusText(response)}))
	}
	var payload map[string]any
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		return "", err
	}
	diff, _ := payload["diff"].(string)
	return diff, nil
}

// handleRemoteDiffCommand 处理远程模式的 /diff 命令。
func handleRemoteDiffCommand(remoteURL string, onShowDiff func(string), token string) {
	diffContent, err := fetchRemoteDiff(remoteURL, token)
	if err != nil {
		coreutil.Logger.Error("Failed to fetch diff from remote server:", err)
		if onShowDiff != nil {
			onShowDiff(i18n.T("uiHooks.fetchDiffRemoteFailed", map[string]any{"message": coreutils.FormatError(err)}))
		}
		return
	}
	if onShowDiff != nil {
		onShowDiff(diffContent)
	}
}

// handleRemoteApplyCommand 处理远程模式的 /apply 命令。
func handleRemoteApplyCommand(remoteURL string, onShowStatusMessage func(string), token string) {
	diffContent, err := fetchRemoteDiff(remoteURL, token)
	if err != nil {
		coreutil.Logger.Error("Failed to fetch diff from remote server:", err)
		if onShowStatusMessage != nil {
			onShowStatusMessage(i18n.T("uiHooks.fetchDiffFailedCross", map[string]any{"message": coreutils.FormatError(err)}))
		}
		return
	}
	if strings.TrimSpace(diffContent) == "" {
		if onShowStatusMessage != nil {
			onShowStatusMessage(i18n.T("uiHooks.applyNoChanges", nil))
		}
		return
	}

	// 使用 git apply 应用 diff。
	command := exec.Command("git", "apply")
	command.Stdin = bytes.NewBufferString(diffContent)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		message := coreutils.FormatError(err)
		if trimmed := strings.TrimSpace(stderr.String()); trimmed != "" {
			message = trimmed
		}
		if onShowStatusMessage != nil {
			onShowStatusMessage(i18n.T("uiHooks.applyFailed", map[string]any{"message": message}))
		}
		return
	}
	if onShowStatusMessage != nil {
		onShowStatusMessage(i18n.T("uiHooks.applySucceeded", map[string]any{"check": ui.CurrentSymbols().Check}))
	}
}

// HandleSpecialCommands 处理特殊 TUI 命令（远程 /exit、/diff、/apply）。
// 返回 true 表示已处理，不再进行后续消息处理。
func HandleSpecialCommands(options HandleSpecialCommandsOptions) bool {
	trimmedMessage := strings.TrimSpace(options.Message)

	if options.IsRemoteMode && options.RemoteURL != "" && trimmedMessage == "/exit" {
		HandleRemoteExit(options.RemoteURL, options.Exit, options.RemoteToken)
		return true
	}

	if options.IsRemoteMode && options.RemoteURL != "" &&
		(trimmedMessage == "/diff" || strings.HasPrefix(trimmedMessage, "/diff ")) {
		handleRemoteDiffCommand(options.RemoteURL, options.OnShowDiff, options.RemoteToken)
		return true
	}

	if options.IsRemoteMode && options.RemoteURL != "" &&
		(trimmedMessage == "/apply" || strings.HasPrefix(trimmedMessage, "/apply ")) {
		handleRemoteApplyCommand(options.RemoteURL, options.OnShowStatusMessage, options.RemoteToken)
		return true
	}

	// 非远程模式没有服务器可问：明确说明，而不是把 "/diff" 当普通提示发给模型。
	if !options.IsRemoteMode &&
		(trimmedMessage == "/diff" || strings.HasPrefix(trimmedMessage, "/diff ") ||
			trimmedMessage == "/apply" || strings.HasPrefix(trimmedMessage, "/apply ")) {
		command := "/apply"
		if strings.HasPrefix(trimmedMessage, "/diff") {
			command = "/diff"
		}
		if options.OnShowStatusMessage != nil {
			options.OnShowStatusMessage(i18n.T("uiHooks.worksWithRemote", map[string]any{"name": command}))
		}
		return true
	}

	return false
}
