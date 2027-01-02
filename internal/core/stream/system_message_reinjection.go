// 系统消息按 section 重新注入：每个 section 分别记录请求前缀仍携带的字节（prefix）
// 与模型最后一次获知的内容及通道（told），据此决定本轮是完整发送、保持不变还是
// 以历史内追加的增量方式重述。
//
// 来源：core/stream/systemMessageReinjection.ts
package stream

import (
	"fmt"
	"strings"
	"unicode/utf16"
)

// SectionSnapshot 是一个 section 的快照；Hash 是文本的 FNV-1a 值，与文本等价。
type SectionSnapshot struct {
	ID   string `json:"id"`
	Hash string `json:"hash"`
	Text string `json:"text"`
}

// HashSectionText 对文本做 FNV-1a 哈希并返回 8 位十六进制字符串。
// 按 UTF-16 code unit 计算，保证与 TS 的 charCodeAt 结果一致。
func HashSectionText(text string) string {
	hash := uint32(0x811c9dc5)
	for _, unit := range utf16.Encode([]rune(text)) {
		hash ^= uint32(unit)
		hash *= 0x01000193
	}
	return fmt.Sprintf("%08x", hash)
}

// CaptureSectionSnapshots 为每个 section 建立快照。
func CaptureSectionSnapshots(sections []SectionInput) []SectionSnapshot {
	out := make([]SectionSnapshot, len(sections))
	for i, section := range sections {
		out[i] = SectionSnapshot{
			ID:   section.ID,
			Hash: HashSectionText(section.Text),
			Text: section.Text,
		}
	}
	return out
}

// SectionInput 是注册表产生的一个 section。
type SectionInput struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// SectionPrefixBaseline 是请求前缀仍持续发送的 section，永不中途重写。
type SectionPrefixBaseline struct {
	Snapshot SectionSnapshot `json:"snapshot"`
}

// SectionToldBaseline 是模型最后收到该 section 的内容与通道。
// "prefix" 的事实与前缀字节同寿；"append" 的事实只在承载它的消息仍处于保留窗口时有效。
type SectionToldBaseline struct {
	Snapshot     SectionSnapshot `json:"snapshot"`
	Via          string          `json:"via"`
	AppendedText string          `json:"appendedText,omitempty"`
}

// SectionBaseline 汇总 prefix 与 told 两份基线。
type SectionBaseline struct {
	Prefix SectionPrefixBaseline `json:"prefix"`
	Told   SectionToldBaseline   `json:"told"`
}

// SectionBaselineState 是各 section 基线的状态。
type SectionBaselineState struct {
	ByID map[string]SectionBaseline `json:"byId"`
}

// CreateSectionBaselines 创建空的基线状态。
func CreateSectionBaselines() *SectionBaselineState {
	return &SectionBaselineState{ByID: map[string]SectionBaseline{}}
}

// ClearSectionBaselines 清空基线，压缩和历史重写后幂等调用。
func ClearSectionBaselines(state *SectionBaselineState) {
	if state == nil {
		return
	}
	for key := range state.ByID {
		delete(state.ByID, key)
	}
}

// RETAINED_PROBE_LENGTH 是探测追加更新是否仍在保留窗口内的前缀长度。
const RETAINED_PROBE_LENGTH = 200

func appendStillRetained(told SectionToldBaseline, retained string) bool {
	if told.Via == "prefix" {
		return true
	}
	probe := truncateUTF16(strings.TrimSpace(told.AppendedText), RETAINED_PROBE_LENGTH)
	return probe != "" && strings.Contains(retained, probe)
}

// truncateUTF16 按 UTF-16 code unit 截断，与 JS String.prototype.slice 对齐。
func truncateUTF16(value string, limit int) string {
	units := utf16.Encode([]rune(value))
	if len(units) <= limit {
		return value
	}
	return string(utf16.Decode(units[:limit]))
}

// RenderSectionLineDiff 为行形状的环境 section 生成差异文本：
// 删除行显式标注 unavailable，新增行标注 added。
func RenderSectionLineDiff(previous string, current string) string {
	previousLines := nonEmptyTrimmedLines(previous)
	currentLines := nonEmptyTrimmedLines(current)
	currentSet := make(map[string]bool, len(currentLines))
	previousSet := make(map[string]bool, len(previousLines))
	for _, line := range currentLines {
		currentSet[line] = true
	}
	for _, line := range previousLines {
		previousSet[line] = true
	}

	var removed []string
	for _, line := range previousLines {
		if !currentSet[line] {
			removed = append(removed, line)
		}
	}
	var added []string
	for _, line := range currentLines {
		if !previousSet[line] {
			added = append(added, line)
		}
	}
	if len(removed) == 0 && len(added) == 0 {
		return ""
	}

	parts := make([]string, 0, len(removed)+len(added))
	for _, line := range removed {
		parts = append(parts, `<removed status="unavailable">`+line+`</removed>`)
	}
	for _, line := range added {
		parts = append(parts, `<added>`+line+`</added>`)
	}
	return strings.Join(parts, "\n")
}

func nonEmptyTrimmedLines(text string) []string {
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if strings.TrimSpace(line) != "" {
			out = append(out, line)
		}
	}
	return out
}

const ENVIRONMENT_SECTION_ID = "environment"

func renderSectionDelta(id string, previous string, current string) string {
	if id != ENVIRONMENT_SECTION_ID {
		return current
	}
	lines := RenderSectionLineDiff(previous, current)
	return "\n\nThe environment changed since the snapshot above; removed entries are marked unavailable:\n" + lines
}

// PlanSectionReinjectionInput 是规划一次重新注入的输入。
type PlanSectionReinjectionInput struct {
	// Sections 是本轮构建产出的 sections，按注册表顺序。
	Sections []SectionInput
	// Baselines 是按 section 记录的基线状态。
	Baselines *SectionBaselineState
	// RetainedHistory 是本轮仍会展示给模型的历史文本。
	RetainedHistory string
	// ExistingUpdates 是此前轮次追加且仍在窗口内的更新。
	ExistingUpdates []string
	// CarriesInHistory 表示该方言是否支持第二条系统消息。
	CarriesInHistory bool
}

// SectionReinjectionVerdict 是单个 section 的处置结果。
type SectionReinjectionVerdict struct {
	ID     string `json:"id"`
	Action string `json:"action"`
}

// ReinjectionPlan 是本轮系统消息的发送方案。
type ReinjectionPlan struct {
	// PrefixText 是本轮作为 system 字段发送的前缀。
	PrefixText string
	// Appends 是按 section 顺序追加到历史里的重述。
	Appends []string
	// PerSection 是每个 section 的处置。
	PerSection []SectionReinjectionVerdict
	// PrefixRewritten 表示整段前缀被重写，调用方需丢弃旧前缀状态。
	PrefixRewritten bool
}

// PlanSectionReinjection 逐 section 决定本轮发送内容：模型已知的 section 沿用基线字节，
// 变更的 section 改为历史内重述；方言无法承载历史内系统消息时整段重写。
func PlanSectionReinjection(input PlanSectionReinjectionInput) ReinjectionPlan {
	sections := input.Sections
	baselines := input.Baselines
	if baselines == nil {
		baselines = CreateSectionBaselines()
	}
	alreadySent := strings.Join(input.ExistingUpdates, "\n")
	retained := alreadySent + "\n" + input.RetainedHistory

	perSection := make([]SectionReinjectionVerdict, 0, len(sections))
	appends := []string{}
	requestTexts := make([]string, 0, len(sections))
	forcedRewrite := false

	for _, section := range sections {
		current := SectionSnapshot{
			ID:   section.ID,
			Hash: HashSectionText(section.Text),
			Text: section.Text,
		}
		baseline, hasBaseline := baselines.ByID[section.ID]

		// 无基线，或历史内更新已跌出保留窗口：模型其实不知道，需要完整发送。
		absent := !hasBaseline || !appendStillRetained(baseline.Told, retained)

		if absent {
			baselines.ByID[section.ID] = SectionBaseline{
				Prefix: SectionPrefixBaseline{Snapshot: current},
				Told:   SectionToldBaseline{Snapshot: current, Via: "prefix"},
			}
			perSection = append(perSection, SectionReinjectionVerdict{ID: section.ID, Action: "full"})
			requestTexts = append(requestTexts, current.Text)
			continue
		}

		if baseline.Told.Snapshot.Hash == current.Hash {
			perSection = append(perSection, SectionReinjectionVerdict{ID: section.ID, Action: "unchanged"})
			requestTexts = append(requestTexts, baseline.Prefix.Snapshot.Text)
			continue
		}

		// 基础提示词切换（例如 Full 与精简模式互换）整体重写前缀，避免旧提示词继续留在 system。
		if section.ID == "base" {
			forcedRewrite = true
			perSection = append(perSection, SectionReinjectionVerdict{ID: section.ID, Action: "full"})
			requestTexts = append(requestTexts, current.Text)
			continue
		}

		// 已知但已变化：前缀保留原字节，能走历史就发增量。
		if !input.CarriesInHistory {
			forcedRewrite = true
			perSection = append(perSection, SectionReinjectionVerdict{ID: section.ID, Action: "full"})
			requestTexts = append(requestTexts, current.Text)
			continue
		}

		delta := renderSectionDelta(section.ID, baseline.Told.Snapshot.Text, current.Text)
		appends = append(appends, delta)
		baselines.ByID[section.ID] = SectionBaseline{
			Prefix: baseline.Prefix,
			Told: SectionToldBaseline{
				Snapshot:     current,
				Via:          "append",
				AppendedText: delta,
			},
		}
		perSection = append(perSection, SectionReinjectionVerdict{ID: section.ID, Action: "diff"})
		requestTexts = append(requestTexts, baseline.Prefix.Snapshot.Text)
	}

	// 方言无法承载重述时整段前缀重写：半旧的前缀会声称包含历史增量已经重述的 section。
	if forcedRewrite {
		ClearSectionBaselines(baselines)
		prefixParts := make([]string, 0, len(sections))
		for _, section := range sections {
			snapshot := SectionSnapshot{
				ID:   section.ID,
				Hash: HashSectionText(section.Text),
				Text: section.Text,
			}
			baselines.ByID[section.ID] = SectionBaseline{
				Prefix: SectionPrefixBaseline{Snapshot: snapshot},
				Told:   SectionToldBaseline{Snapshot: snapshot, Via: "prefix"},
			}
			prefixParts = append(prefixParts, section.Text)
		}
		for i := range perSection {
			perSection[i].Action = "full"
		}
		return ReinjectionPlan{
			PrefixText:      strings.Join(prefixParts, ""),
			Appends:         []string{},
			PerSection:      perSection,
			PrefixRewritten: true,
		}
	}

	return ReinjectionPlan{
		PrefixText: strings.Join(requestTexts, ""),
		Appends:    appends,
		PerSection: perSection,
	}
}
