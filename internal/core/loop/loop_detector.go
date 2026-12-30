// 在线重复检测：把助手流式文本累计起来，发现逐字重复的行或行块就立刻报告，
// 不必等整轮结束。阈值刻意设得窄：只看连续重复的子串而不看语义相似，
// 代码围栏内外的阈值分开（围栏内重复 token 是常态）。
//
// 来源：core/loop/loopDetector.ts
package loop

import (
	"strconv"
	"strings"
	"unicode/utf16"
)

// LoopDetectorConfig 是重复检测阈值。
type LoopDetectorConfig struct {
	// SingleLineMinRepetitions 围栏外单行需要的重复次数。
	SingleLineMinRepetitions int
	// SingleLineMinRepetitionsInFence 围栏内单行需要的重复次数。
	SingleLineMinRepetitionsInFence int
	// MultiLineMinRepetitions 围栏外多行块需要的重复次数。
	MultiLineMinRepetitions int
	// MultiLineMinRepetitionsInFence 围栏内多行块需要的重复次数。
	MultiLineMinRepetitionsInFence int
	// MinLineLength 可计入的重复行最短长度，过滤闭合括号、"ok" 等偶然重复。
	MinLineLength int
	// MinTotalChars 重复长度 × 次数达到该值才算，避免琐碎字符串。
	MinTotalChars int
	// MinTotalCharsInFence 围栏内的总字符阈值。
	MinTotalCharsInFence int
	// MaxLineLength 超长行忽略（通常是转储数据，重复属正常）。
	MaxLineLength int
}

// DefaultLoopDetectorConfig 与 TS 默认阈值一致。
var DefaultLoopDetectorConfig = LoopDetectorConfig{
	SingleLineMinRepetitions:        3,
	SingleLineMinRepetitionsInFence: 4,
	MultiLineMinRepetitions:         2,
	MultiLineMinRepetitionsInFence:  3,
	MinLineLength:                   20,
	MinTotalChars:                   100,
	MinTotalCharsInFence:            200,
	MaxLineLength:                   10_000,
}

// LoopKind 是重复的种类。
type LoopKind string

const (
	LoopKindSingleMessageSingleLine LoopKind = "single_message_single_line"
	LoopKindSingleMessageMultiLine  LoopKind = "single_message_multi_line"
)

// LoopDetection 是一次重复检测结果。
type LoopDetection struct {
	Kind LoopKind
	// Pattern 是重复单元，已按日志长度截断。
	Pattern string
	// Repetitions 是连续重复次数。
	Repetitions int
	// Fingerprint 是同一次重复事件的稳定标识，便于把两次检测认作同一事件。
	Fingerprint string
}

var fenceMarkers = []string{"```", "~~~"}

const logPatternLimit = 200

// fingerprintLoop 是小的非加密哈希：指纹只要会话内稳定即可，必须便宜到每个 chunk 都能算。
func fingerprintLoop(kind LoopKind, pattern string) string {
	var hash int32 = 5381
	for _, r := range string(kind) + ":" + pattern {
		for _, cu := range utf16.Encode([]rune{r}) {
			hash = hash<<5 + hash + int32(cu)
		}
	}
	return strconv.FormatUint(uint64(uint32(hash)), 36)
}

func truncateForLog(pattern string) string {
	if len([]rune(pattern)) > logPatternLimit {
		return string([]rune(pattern)[:logPatternLimit]) + "..."
	}
	return pattern
}

// LoopDetector 跟踪一条助手消息内流式到达的文本。
// 每条消息一个实例，调用方每轮新建，避免把跨消息的重复误判成消息内循环。
type LoopDetector struct {
	config        LoopDetectorConfig
	text          string
	lastDetection *LoopDetection
}

// NewLoopDetector 创建检测器；config 为 nil 时使用默认阈值。
func NewLoopDetector(config *LoopDetectorConfig) *LoopDetector {
	cfg := DefaultLoopDetectorConfig
	if config != nil {
		merged := cfg
		c := *config
		if c.SingleLineMinRepetitions != 0 {
			merged.SingleLineMinRepetitions = c.SingleLineMinRepetitions
		}
		if c.SingleLineMinRepetitionsInFence != 0 {
			merged.SingleLineMinRepetitionsInFence = c.SingleLineMinRepetitionsInFence
		}
		if c.MultiLineMinRepetitions != 0 {
			merged.MultiLineMinRepetitions = c.MultiLineMinRepetitions
		}
		if c.MultiLineMinRepetitionsInFence != 0 {
			merged.MultiLineMinRepetitionsInFence = c.MultiLineMinRepetitionsInFence
		}
		if c.MinLineLength != 0 {
			merged.MinLineLength = c.MinLineLength
		}
		if c.MinTotalChars != 0 {
			merged.MinTotalChars = c.MinTotalChars
		}
		if c.MinTotalCharsInFence != 0 {
			merged.MinTotalCharsInFence = c.MinTotalCharsInFence
		}
		if c.MaxLineLength != 0 {
			merged.MaxLineLength = c.MaxLineLength
		}
		cfg = merged
	}
	return &LoopDetector{config: cfg}
}

// Feed 追加流式文本，发现重复时立即返回。
func (d *LoopDetector) Feed(chunk string) *LoopDetection {
	if chunk == "" {
		return nil
	}
	d.text += chunk
	return d.detect()
}

// Finish 在消息结束时返回最终检测结果。
func (d *LoopDetector) Finish() *LoopDetection {
	return d.detect()
}

// Detected 返回消息期间任意时刻触发的检测结果。
func (d *LoopDetector) Detected() *LoopDetection {
	return d.lastDetection
}

func (d *LoopDetector) detect() *LoopDetection {
	if d.lastDetection != nil {
		return d.lastDetection
	}
	// 先看行块：块需要更多次数，两者都命中时块是更强的证据。
	if byBlock := d.detectRepeatingBlock(); byBlock != nil {
		d.lastDetection = byBlock
		return byBlock
	}
	if byLine := d.detectRepeatingLine(); byLine != nil {
		d.lastDetection = byLine
		return byLine
	}
	return nil
}

// detectRepeatingLine 找连续相同行的重复段：只有连续才算，散落的相同行是正常行文。
func (d *LoopDetector) detectRepeatingLine() *LoopDetection {
	lines := strings.Split(d.text, "\n")
	fence := false
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		fence = d.updateFence(fence, lines[i])
		if len([]rune(line)) == 0 || len([]rune(line)) > d.config.MaxLineLength {
			continue
		}
		repeatsNeeded := d.config.SingleLineMinRepetitions
		if fence {
			repeatsNeeded = d.config.SingleLineMinRepetitionsInFence
		}
		repetitions := 1
		for i+repetitions < len(lines) && strings.TrimSpace(lines[i+repetitions]) == line {
			repetitions++
		}
		if repetitions >= repeatsNeeded &&
			len([]rune(line)) >= d.config.MinLineLength &&
			repetitions*len([]rune(line)) >= d.totalCharsThreshold(fence) {
			return &LoopDetection{
				Kind:        LoopKindSingleMessageSingleLine,
				Pattern:     truncateForLog(line),
				Repetitions: repetitions,
				Fingerprint: fingerprintLoop(LoopKindSingleMessageSingleLine, line),
			}
		}
		// 跳过整段，避免同一重复从每一行重复检查。
		i += repetitions - 1
	}
	return nil
}

// detectRepeatingBlock 找连续相同行块的重复，比如反复输出同一段脚本或文件内容。
func (d *LoopDetector) detectRepeatingBlock() *LoopDetection {
	lines := strings.Split(d.text, "\n")
	if len(lines) < 4 {
		return nil
	}
	// 块重复对整条消息统一评分；逐块切换围栏状态会让整体位于围栏内的块按更松阈值判断。
	fence := strings.Contains(d.text, fenceMarkers[0])
	repeatsNeeded := d.config.MultiLineMinRepetitions
	if fence {
		repeatsNeeded = d.config.MultiLineMinRepetitionsInFence
	}
	totalThreshold := d.totalCharsThreshold(fence)
	for period := 2; period <= 8; period++ {
		if len(lines) < period*repeatsNeeded {
			continue
		}
		for cursor := 0; cursor+period*repeatsNeeded <= len(lines); cursor++ {
			unit := strings.Join(lines[cursor:cursor+period], "\n")
			if len(strings.TrimSpace(unit)) > 0 {
				identical := true
				for rep := 1; rep < repeatsNeeded; rep++ {
					candidate := strings.Join(lines[cursor+rep*period:cursor+(rep+1)*period], "\n")
					if candidate != unit {
						identical = false
						break
					}
				}
				if identical && len([]rune(unit))*repeatsNeeded >= totalThreshold {
					return &LoopDetection{
						Kind:        LoopKindSingleMessageMultiLine,
						Pattern:     truncateForLog(unit),
						Repetitions: repeatsNeeded,
						Fingerprint: fingerprintLoop(LoopKindSingleMessageMultiLine, unit),
					}
				}
			}
		}
	}
	return nil
}

func (d *LoopDetector) totalCharsThreshold(inFence bool) int {
	if inFence {
		return d.config.MinTotalCharsInFence
	}
	return d.config.MinTotalChars
}

func (d *LoopDetector) updateFence(open bool, line string) bool {
	for _, marker := range fenceMarkers {
		if strings.Contains(line, marker) {
			return !open
		}
	}
	return open
}
