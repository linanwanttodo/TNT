// 文件用途：把连续的小编辑按时间/行距/大小聚成编辑簇，在簇结束时产出格式无关的 before/after 对比。
// 来源：core/nextEdit/context/aggregateEdits.ts
package context

import (
	"regexp"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	nextedit "github.com/linanwanttodo/TNT/internal/core/nextedit"
)

// LineRange 是一个行号区间。
type LineRange struct {
	MinLine int `json:"minLine"`
	MaxLine int `json:"maxLine"`
}

// ClusterState 是一个编辑簇的进行中状态。
type ClusterState struct {
	BeforeState           string                             `json:"beforeState"`
	StartRange            LineRange                          `json:"startRange"`
	CurrentRange          LineRange                          `json:"currentRange"`
	Edits                 []core.RangeInFileWithNextEditInfo `json:"edits"`
	FirstTimestamp        int64                              `json:"firstTimestamp"`
	LastTimestamp         int64                              `json:"lastTimestamp"`
	LastLine              int                                `json:"lastLine"`
	FirstEditBeforeCursor core.Position                      `json:"firstEditBeforeCursor"`
	LastEditAfterCursor   core.Position                      `json:"lastEditAfterCursor"`
}

// FileState 是单个文件的聚合状态。
type FileState struct {
	ActiveClusters   []*ClusterState
	CurrentContent   string
	PriorComparisons []string
	ProcessingQueue  []func()
	IsProcessing     bool
}

// EditClusterConfig 是编辑簇划分阈值。
type EditClusterConfig struct {
	DeltaT       float64 // 时间阈值（秒），超过则新建簇
	DeltaL       int     // 行距阈值，用户跳转超过该行数则新建簇
	MaxEdits     int     // 单簇最大编辑数
	MaxDuration  float64 // 单簇最长持续时间（秒）
	ContextSize  int     // 保留的既往对比数
	ContextLines int     // 计算 deltaL 时上下各取的行数
}

// DefaultEditClusterConfig 返回 TS 构造函数里的默认配置。
func DefaultEditClusterConfig() EditClusterConfig {
	return EditClusterConfig{
		DeltaT:       1.0,
		DeltaL:       5,
		MaxEdits:     500,
		MaxDuration:  100.0,
		ContextSize:  5,
		ContextLines: 3,
	}
}

// EditAggregator 是全局单例的编辑聚合器。
type EditAggregator struct {
	fileStates                      map[string]*FileState
	Config                          EditClusterConfig
	previousEditFinalCursorPosition core.Position
	lastProcessedFilePath           *string
	// OnComparisonFinalized 在簇结束时回调（簇内首编辑前的光标、最后一次编辑后的光标）。
	OnComparisonFinalized func(diff BeforeAfterDiff, beforeCursorPos core.Position, afterPrevEditCursorPos core.Position)
	// LatestContextData 供 processSmallEdit 读取的最近上下文（TS 侧为 any 字段）。
	LatestContextData any
}

func init() {
	nextedit.CreateDiffHook = func(beforeContent, afterContent, filePath, workspaceDir string) string {
		return CreateDiff(CreateDiffArgs{
			BeforeContent: beforeContent,
			AfterContent:  afterContent,
			FilePath:      filePath,
			DiffType:      DiffFormatTypeUnified,
			ContextLines:  3,
			WorkspaceDir:  workspaceDir,
		})
	}
	nextedit.GetInProgressDiffHook = func(filePath string) *string {
		return GetEditAggregatorInstance(nil, nil).GetInProgressDiff(filePath)
	}
}

var editAggregatorInstance *EditAggregator

// GetEditAggregatorInstance 返回单例；已有实例且传入配置/回调时只更新对应部分。
func GetEditAggregatorInstance(
	config *EditClusterConfig,
	onComparisonFinalized func(diff BeforeAfterDiff, beforeCursorPos core.Position, afterPrevEditCursorPos core.Position),
) *EditAggregator {
	if editAggregatorInstance == nil {
		editAggregatorInstance = NewEditAggregator(config, onComparisonFinalized)
		return editAggregatorInstance
	}
	if config != nil {
		editAggregatorInstance.Config = *config
	}
	if onComparisonFinalized != nil {
		editAggregatorInstance.OnComparisonFinalized = onComparisonFinalized
	}
	return editAggregatorInstance
}

// NewEditAggregator 创建聚合器；未给出的配置项用默认值。
func NewEditAggregator(
	config *EditClusterConfig,
	onComparisonFinalized func(diff BeforeAfterDiff, beforeCursorPos core.Position, afterPrevEditCursorPos core.Position),
) *EditAggregator {
	effective := DefaultEditClusterConfig()
	if config != nil {
		effective = *config
	}
	if onComparisonFinalized == nil {
		onComparisonFinalized = func(BeforeAfterDiff, core.Position, core.Position) {}
	}
	return &EditAggregator{
		fileStates:            make(map[string]*FileState),
		Config:                effective,
		OnComparisonFinalized: onComparisonFinalized,
	}
}

// ProcessEdit 记录一次小编辑（timestamp 为毫秒，<=0 时取当前时间）。
func (a *EditAggregator) ProcessEdit(edit core.RangeInFileWithNextEditInfo, timestamp int64) {
	if timestamp <= 0 {
		timestamp = nowMillis()
	}
	filePath := edit.Filepath

	// 切换到另一个文件时先结算上一个文件的簇。
	if a.lastProcessedFilePath != nil && *a.lastProcessedFilePath != filePath {
		a.finalizeClustersForFile(*a.lastProcessedFilePath)
	}
	last := filePath
	a.lastProcessedFilePath = &last

	fileState, ok := a.fileStates[filePath]
	if !ok {
		fileState = &FileState{
			ActiveClusters:   make([]*ClusterState, 0),
			CurrentContent:   edit.FileContents,
			PriorComparisons: make([]string, 0),
			ProcessingQueue:  make([]func(), 0),
		}
		a.fileStates[filePath] = fileState
	}

	fileState.ProcessingQueue = append(fileState.ProcessingQueue, func() {
		a.processEditInternal(edit, timestamp, fileState)
	})
	if !fileState.IsProcessing {
		a.processQueue(filePath)
	}
}

// processQueue 同步排空文件的处理队列（TS 按 5 个一批并让出事件循环；Go 侧同步执行，顺序与结果一致）。
func (a *EditAggregator) processQueue(filePath string) {
	fileState, ok := a.fileStates[filePath]
	if !ok {
		return
	}
	fileState.IsProcessing = true
	for len(fileState.ProcessingQueue) > 0 {
		batch := 5
		if len(fileState.ProcessingQueue) < batch {
			batch = len(fileState.ProcessingQueue)
		}
		tasks := fileState.ProcessingQueue[:batch]
		fileState.ProcessingQueue = fileState.ProcessingQueue[batch:]
		for _, task := range tasks {
			task()
		}
	}
	fileState.IsProcessing = false
}

func (a *EditAggregator) processEditInternal(
	edit core.RangeInFileWithNextEditInfo,
	timestamp int64,
	fileState *FileState,
) {
	filePath := edit.Filepath
	editLine := edit.Range.Start.Line
	currentFileLines := strings.Split(fileState.CurrentContent, "\n")

	for _, cluster := range a.identifyClustersToFinalize(fileState, edit, timestamp, false) {
		a.finalizeCluster(filePath, cluster, fileState)
	}

	suitableCluster := a.findSuitableCluster(fileState, editLine, timestamp)

	if suitableCluster != nil {
		potentialMinLine := minInt(suitableCluster.CurrentRange.MinLine, maxInt(0, editLine-a.Config.ContextLines))
		potentialMaxLine := maxInt(suitableCluster.CurrentRange.MaxLine, minInt(len(currentFileLines)-1, editLine+a.Config.ContextLines))
		potentialLineSpan := potentialMaxLine - potentialMinLine + 1
		if potentialLineSpan > a.Config.DeltaL*2 {
			a.finalizeCluster(filePath, suitableCluster, fileState)
			suitableCluster = nil
		}
	}

	if suitableCluster == nil {
		beforeState := fileState.CurrentContent
		if edit.FileContentsBefore != "" {
			beforeState = edit.FileContentsBefore
		}
		startMin := maxInt(0, editLine-a.Config.ContextLines)
		startMax := minInt(len(currentFileLines)-1, editLine+a.Config.ContextLines)
		suitableCluster = &ClusterState{
			BeforeState:           beforeState,
			StartRange:            LineRange{MinLine: startMin, MaxLine: startMax},
			CurrentRange:          LineRange{MinLine: startMin, MaxLine: startMax},
			Edits:                 make([]core.RangeInFileWithNextEditInfo, 0),
			FirstTimestamp:        timestamp,
			LastTimestamp:         timestamp,
			LastLine:              editLine,
			FirstEditBeforeCursor: edit.BeforeCursorPos,
			LastEditAfterCursor:   edit.AfterCursorPos,
		}
		fileState.ActiveClusters = append(fileState.ActiveClusters, suitableCluster)
	}

	suitableCluster.Edits = append(suitableCluster.Edits, edit)
	suitableCluster.LastTimestamp = timestamp
	suitableCluster.LastLine = editLine
	suitableCluster.LastEditAfterCursor = edit.AfterCursorPos

	if !a.isWhitespaceOnlyEdit(edit, fileState.CurrentContent) {
		suitableCluster.CurrentRange.MinLine = minInt(suitableCluster.CurrentRange.MinLine, maxInt(0, editLine-a.Config.ContextLines))
		suitableCluster.CurrentRange.MaxLine = maxInt(suitableCluster.CurrentRange.MaxLine, minInt(len(currentFileLines)-1, editLine+a.Config.ContextLines))
	}

	fileState.CurrentContent = edit.FileContents

	isStructuralEdit := strings.Contains(edit.EditText, "\n") || edit.Range.Start.Line != edit.Range.End.Line
	if isStructuralEdit {
		additional := make([]*ClusterState, 0)
		for _, c := range fileState.ActiveClusters {
			if c != suitableCluster && a.clustersOverlap(c, suitableCluster) {
				additional = append(additional, c)
			}
		}
		for _, cluster := range additional {
			a.finalizeCluster(filePath, cluster, fileState)
		}
	}
}

// isWhitespaceOnlyEdit 判断单行编辑是否只改了空白（前后 trim 相同）。
func (a *EditAggregator) isWhitespaceOnlyEdit(edit core.RangeInFileWithNextEditInfo, currentContent string) bool {
	lines := strings.Split(currentContent, "\n")
	line := edit.Range.Start.Line
	if line >= len(lines) || line < 0 {
		return false
	}
	if edit.Range.Start.Line != edit.Range.End.Line {
		return false
	}
	beforeEdit := lines[line]
	runes := []rune(beforeEdit)
	start := clampRune(edit.Range.Start.Character, len(runes))
	end := clampRune(edit.Range.End.Character, len(runes))
	afterEdit := string(runes[:start]) + edit.EditText + string(runes[end:])
	return strings.TrimSpace(beforeEdit) == strings.TrimSpace(afterEdit)
}

// clustersOverlap 判断两个簇的当前范围（各向两侧扩 deltaL 行）是否相交。
func (a *EditAggregator) clustersOverlap(cluster1, cluster2 *ClusterState) bool {
	return cluster1.CurrentRange.MinLine <= cluster2.CurrentRange.MaxLine+a.Config.DeltaL &&
		cluster1.CurrentRange.MaxLine >= cluster2.CurrentRange.MinLine-a.Config.DeltaL
}

// ProcessEdits 批量处理编辑；积压超过 50 时只处理最后一个（快速打字场景）。
func (a *EditAggregator) ProcessEdits(edits []core.RangeInFileWithNextEditInfo) {
	timestamp := nowMillis()
	if a.GetProcessingQueueSize() > 50 {
		if len(edits) > 0 {
			a.ProcessEdit(edits[len(edits)-1], timestamp)
		}
		return
	}
	for _, edit := range edits {
		a.ProcessEdit(edit, timestamp)
	}
}

// finalizeClustersForFile 结算某个文件的全部活动簇。
func (a *EditAggregator) finalizeClustersForFile(filePath string) {
	fileState, ok := a.fileStates[filePath]
	if !ok {
		return
	}
	clusters := append([]*ClusterState{}, fileState.ActiveClusters...)
	for _, cluster := range clusters {
		a.finalizeCluster(filePath, cluster, fileState)
	}
}

// FinalizeAllClusters 结算所有文件的全部活动簇。
func (a *EditAggregator) FinalizeAllClusters() {
	for filePath := range a.fileStates {
		a.finalizeClustersForFile(filePath)
	}
}

// findSuitableCluster 找出可承载本次编辑的簇；顺带把“快速跳到远处”的旧簇结算掉。
func (a *EditAggregator) findSuitableCluster(fileState *FileState, editLine int, timestamp int64) *ClusterState {
	for _, cluster := range append([]*ClusterState{}, fileState.ActiveClusters...) {
		isOutsideLineRange := editLine < cluster.CurrentRange.MinLine-a.Config.DeltaL ||
			editLine > cluster.CurrentRange.MaxLine+a.Config.DeltaL
		isWithinTimeWindow := float64(timestamp-cluster.LastTimestamp)/1000 <= a.Config.DeltaT
		if isOutsideLineRange && isWithinTimeWindow {
			filePath := ""
			if len(cluster.Edits) > 0 {
				filePath = cluster.Edits[0].Filepath
			}
			a.finalizeCluster(filePath, cluster, fileState)
		}
	}

	for _, cluster := range fileState.ActiveClusters {
		isOnSameLine := editLine == cluster.LastLine
		isWithinTimeWindow := float64(timestamp-cluster.LastTimestamp)/1000 <= a.Config.DeltaT
		isWithinLineRange := editLine >= cluster.CurrentRange.MinLine-a.Config.DeltaL &&
			editLine <= cluster.CurrentRange.MaxLine+a.Config.DeltaL
		isWithinEditLimit := len(cluster.Edits) < a.Config.MaxEdits
		isWithinDurationLimit := float64(timestamp-cluster.FirstTimestamp)/1000 <= a.Config.MaxDuration
		if (isOnSameLine || (isWithinTimeWindow && isWithinLineRange)) && isWithinEditLimit && isWithinDurationLimit {
			return cluster
		}
	}
	return nil
}

// identifyClustersToFinalize 按时间/计数/时长/结构编辑规则找出应当结束的簇。
func (a *EditAggregator) identifyClustersToFinalize(
	fileState *FileState,
	edit core.RangeInFileWithNextEditInfo,
	timestamp int64,
	isStructuralEdit bool,
) []*ClusterState {
	clustersToFinalize := make([]*ClusterState, 0)
	editLine := edit.Range.Start.Line

	for _, cluster := range fileState.ActiveClusters {
		timeSinceLastEdit := float64(timestamp-cluster.LastTimestamp) / 1000

		isOnDifferentLineByNumber := cluster.LastLine != editLine
		isOnDifferentLineByNewline := strings.Contains(edit.EditText, "\n")

		shouldFinalizeByLineNumber := isOnDifferentLineByNumber && timeSinceLastEdit > a.Config.DeltaT
		shouldFinalizeByNewline := isOnDifferentLineByNewline && timeSinceLastEdit > a.Config.DeltaT*1.5

		shouldFinalizeByTime := shouldFinalizeByLineNumber || shouldFinalizeByNewline
		shouldFinalizeByCount := len(cluster.Edits) >= a.Config.MaxEdits
		shouldFinalizeByDuration := float64(timestamp-cluster.FirstTimestamp)/1000 > a.Config.MaxDuration

		isOnDifferentLine := isOnDifferentLineByNumber || isOnDifferentLineByNewline
		shouldFinalizeByStructuralEdit := isStructuralEdit && isOnDifferentLine

		if shouldFinalizeByTime || shouldFinalizeByCount || shouldFinalizeByDuration || shouldFinalizeByStructuralEdit {
			clustersToFinalize = append(clustersToFinalize, cluster)
		}
	}
	return clustersToFinalize
}

var whitespaceRe = regexp.MustCompile(`\s+`)

// finalizeCluster 结算一个簇：空白/过大改动直接丢弃，否则产出 before/after 并回调。
func (a *EditAggregator) finalizeCluster(filePath string, cluster *ClusterState, fileState *FileState) {
	beforeContent := cluster.BeforeState
	afterContent := fileState.CurrentContent

	if whitespaceRe.ReplaceAllString(beforeContent, "") == whitespaceRe.ReplaceAllString(afterContent, "") {
		a.removeCluster(fileState, cluster)
		return
	}

	diff := CreateDiff(CreateDiffArgs{
		BeforeContent: beforeContent,
		AfterContent:  afterContent,
		FilePath:      filePath,
		DiffType:      DiffFormatTypeUnified,
		ContextLines:  3,
	})

	if a.countChangedLines(diff) > a.Config.DeltaL*2 {
		a.removeCluster(fileState, cluster)
		return
	}

	fileState.PriorComparisons = append(fileState.PriorComparisons, diff)
	if len(fileState.PriorComparisons) > a.Config.ContextSize {
		fileState.PriorComparisons = fileState.PriorComparisons[1:]
	}

	a.removeCluster(fileState, cluster)

	fullFileVersionsDiff := CreateBeforeAfterDiff(beforeContent, afterContent, filePath)
	a.previousEditFinalCursorPosition = cluster.LastEditAfterCursor
	a.OnComparisonFinalized(fullFileVersionsDiff, cluster.FirstEditBeforeCursor, a.previousEditFinalCursorPosition)
}

func (a *EditAggregator) removeCluster(fileState *FileState, cluster *ClusterState) {
	kept := fileState.ActiveClusters[:0]
	for _, c := range fileState.ActiveClusters {
		if c != cluster {
			kept = append(kept, c)
		}
	}
	fileState.ActiveClusters = kept
}

// countChangedLines 统计 unified diff 中增/删行数的较大者（跳过文件头与 hunk 头）。
func (a *EditAggregator) countChangedLines(diff string) int {
	count := 0
	addedLines := make(map[int]struct{})
	removedLines := make(map[int]struct{})

	for _, line := range strings.Split(diff, "\n") {
		if strings.HasPrefix(line, "+++ ") || strings.HasPrefix(line, "--- ") || strings.HasPrefix(line, "@@") {
			continue
		}
		if strings.HasPrefix(line, "+") {
			addedLines[count] = struct{}{}
			count++
		} else if strings.HasPrefix(line, "-") {
			removedLines[count] = struct{}{}
			count++
		}
	}

	return maxInt(len(addedLines), len(removedLines))
}

// GetActiveClusterCount 返回所有文件的活动簇总数。
func (a *EditAggregator) GetActiveClusterCount() int {
	count := 0
	for _, fileState := range a.fileStates {
		count += len(fileState.ActiveClusters)
	}
	return count
}

// GetProcessingQueueSize 返回所有文件待处理任务总数。
func (a *EditAggregator) GetProcessingQueueSize() int {
	count := 0
	for _, fileState := range a.fileStates {
		count += len(fileState.ProcessingQueue)
	}
	return count
}

// ResetState 清空文件状态与上一个处理文件。
func (a *EditAggregator) ResetState() {
	a.fileStates = make(map[string]*FileState)
	a.lastProcessedFilePath = nil
}

// GetInProgressDiff 把最早活动簇的 beforeState 与当前内容对比，返回尚未结算的 unified diff。
func (a *EditAggregator) GetInProgressDiff(filePath string) *string {
	fileState, ok := a.fileStates[filePath]
	if !ok || len(fileState.ActiveClusters) == 0 {
		return nil
	}

	earliest := fileState.ActiveClusters[0]
	for _, cluster := range fileState.ActiveClusters[1:] {
		if cluster.FirstTimestamp < earliest.FirstTimestamp {
			earliest = cluster
		}
	}

	beforeContent := earliest.BeforeState
	afterContent := fileState.CurrentContent
	if beforeContent == afterContent {
		return nil
	}
	if whitespaceRe.ReplaceAllString(beforeContent, "") == whitespaceRe.ReplaceAllString(afterContent, "") {
		return nil
	}

	workspaceDir := ""
	if len(earliest.Edits) > 0 {
		workspaceDir = earliest.Edits[0].WorkspaceDir
	}
	diff := CreateDiff(CreateDiffArgs{
		BeforeContent: beforeContent,
		AfterContent:  afterContent,
		FilePath:      filePath,
		DiffType:      DiffFormatTypeUnified,
		ContextLines:  3,
		WorkspaceDir:  workspaceDir,
	})
	return &diff
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func clampRune(index, length int) int {
	if index < 0 {
		return 0
	}
	if index > length {
		return length
	}
	return index
}

// nowMillis 返回当前毫秒时间戳（对应 Date.now()）。
func nowMillis() int64 {
	return time.Now().UnixMilli()
}
