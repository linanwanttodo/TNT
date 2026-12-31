// 指令源增量：每个指令源（规则文件、记忆层、项目文档等）先编码成 canonical JSON 再取
// SHA-256 哈希；首次渲染注入全部来源，之后只把哈希变化或已移除的来源交给模型，
// 未变化的来源不再重发，系统提示词前缀保持原字节以稳住上下文缓存。
package prompt

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"html"
	"sort"
	"strings"
)

// CanonicalInstructionJSON 把指令源编码成字段顺序固定的 canonical JSON。
// 同一个来源无论构造多少次都得到同一串字节，哈希才可比。
func CanonicalInstructionJSON(source RuleSource) string {
	payload, _ := json.Marshal(struct {
		ID   string `json:"id"`
		Text string `json:"text"`
	}{ID: source.ID, Text: source.Text})
	return string(payload)
}

// HashInstructionSource 返回指令源 canonical JSON 的 SHA-256 十六进制哈希。
func HashInstructionSource(source RuleSource) string {
	digest := sha256.Sum256([]byte(CanonicalInstructionJSON(source)))
	return hex.EncodeToString(digest[:])
}

// InstructionDelta 是本轮相对上次已注入内容的增量。
// 首次注入（Initial）包含全部来源；之后只出现变化的来源（Changed）与消失的来源 id（Removed）。
type InstructionDelta struct {
	Initial []RuleSource
	Changed []RuleSource
	Removed []string
}

// Empty 报告增量是否有内容需要发给模型。
func (d InstructionDelta) Empty() bool {
	return len(d.Initial) == 0 && len(d.Changed) == 0 && len(d.Removed) == 0
}

func writeInstructionItem(builder *strings.Builder, id, status, text string) {
	builder.WriteString(`<instruction id="`)
	builder.WriteString(html.EscapeString(id))
	builder.WriteString(`" status="`)
	builder.WriteString(status)
	builder.WriteString("\">\n")
	builder.WriteString(strings.TrimSpace(text))
	builder.WriteString("\n</instruction>\n")
}

// Text 把增量渲染成发给模型的文本；没有变化时返回空串，调用方不应追加任何内容。
func (d InstructionDelta) Text() string {
	if d.Empty() {
		return ""
	}
	var builder strings.Builder
	if len(d.Initial) > 0 {
		builder.WriteString("<instructions>\n")
		for _, source := range d.Initial {
			writeInstructionItem(&builder, source.ID, "initial", source.Text)
		}
		builder.WriteString("</instructions>\n")
	}
	if len(d.Changed) > 0 || len(d.Removed) > 0 {
		builder.WriteString("<instructionUpdates>\n")
		for _, source := range d.Changed {
			writeInstructionItem(&builder, source.ID, "changed", source.Text)
		}
		for _, id := range d.Removed {
			builder.WriteString(`<instruction id="` + html.EscapeString(id) + "\" status=\"removed\" />\n")
		}
		builder.WriteString("</instructionUpdates>\n")
	}
	return strings.TrimSuffix(builder.String(), "\n")
}

// InstructionSourceTracker 按来源 id 记住上次注入时的哈希，零值可直接使用。
type InstructionSourceTracker struct {
	Hashes  map[string]string `json:"hashes,omitempty"`
	Started bool              `json:"started,omitempty"`
}

// Render 根据本轮来源计算增量并推进到本轮状态。
// 第一次调用注入全部来源；此后只有新出现或哈希变化的来源进入 Changed，
// 上次有而本轮没有的来源按 id 排序进入 Removed。
func (t *InstructionSourceTracker) Render(sources []RuleSource) InstructionDelta {
	if !t.Started {
		t.Started = true
		t.Hashes = make(map[string]string, len(sources))
		delta := InstructionDelta{Initial: []RuleSource{}}
		seen := make(map[string]struct{}, len(sources))
		for _, source := range sources {
			if _, duplicate := seen[source.ID]; duplicate {
				continue
			}
			seen[source.ID] = struct{}{}
			t.Hashes[source.ID] = HashInstructionSource(source)
			delta.Initial = append(delta.Initial, source)
		}
		return delta
	}

	delta := InstructionDelta{}
	next := make(map[string]string, len(sources))
	seen := make(map[string]struct{}, len(sources))
	for _, source := range sources {
		if _, duplicate := seen[source.ID]; duplicate {
			continue
		}
		seen[source.ID] = struct{}{}
		hash := HashInstructionSource(source)
		next[source.ID] = hash
		if t.Hashes[source.ID] != hash {
			delta.Changed = append(delta.Changed, source)
		}
	}
	for id := range t.Hashes {
		if _, stillThere := next[id]; !stillThere {
			delta.Removed = append(delta.Removed, id)
		}
	}
	sort.Strings(delta.Removed)
	t.Hashes = next
	return delta
}
