// 复用上一轮补全流：用户继续输入且与已产出内容匹配时，从旧流续读而不是重新请求模型。
// 来源：core/autocomplete/generation/GeneratorReuseManager.ts
package generation

import (
	"context"
	"iter"
	"strings"
)

// GeneratorReuseManager 保存当前流及其已产出前缀，决定能否复用。
type GeneratorReuseManager struct {
	CurrentGenerator       *ListenableGenerator[string]
	PendingGeneratorPrefix string
	PendingCompletion      string
	onError                func(error)
}

// NewGeneratorReuseManager 创建复用管理器。
func NewGeneratorReuseManager(onError func(error)) *GeneratorReuseManager {
	return &GeneratorReuseManager{onError: onError}
}

func (m *GeneratorReuseManager) createListenableGenerator(ctx context.Context, cancel context.CancelFunc, gen iter.Seq[string], prefix string) {
	if m.CurrentGenerator != nil {
		m.CurrentGenerator.Cancel()
	}
	m.PendingGeneratorPrefix = prefix
	m.PendingCompletion = ""

	listenable := NewListenableGenerator(gen, m.onError, cancel)
	listenable.Listen(func(chunk *string) {
		if chunk != nil {
			m.PendingCompletion += *chunk
		}
	})
	m.CurrentGenerator = listenable
}

func (m *GeneratorReuseManager) shouldReuseExistingGenerator(prefix string) bool {
	if m.CurrentGenerator == nil || m.PendingGeneratorPrefix == "" ||
		// 例如退格：旧前缀比当前输入更长
		len(m.PendingGeneratorPrefix) > len(prefix) {
		return false
	}
	// pendingCompletion 只随模型流式输出向前推进，组合流可能短于已输入前缀；
	// 不做前缀校验会把过期生成器复用到无关输入上。
	if len(m.PendingCompletion) == 0 {
		return false
	}
	combined := m.PendingGeneratorPrefix + m.PendingCompletion
	return strings.HasPrefix(combined, prefix) && len(combined) >= len(prefix)
}

// GetGenerator 返回一个迭代器：前缀不匹配时创建新流，匹配时复用旧流并跳过已输入字符。
func (m *GeneratorReuseManager) GetGenerator(prefix string, newGenerator func(ctx context.Context) iter.Seq[string], multiline bool) iter.Seq[string] {
	return func(yield func(string) bool) {
		if !m.shouldReuseExistingGenerator(prefix) {
			ctx, cancel := context.WithCancel(context.Background())
			m.createListenableGenerator(ctx, cancel, newGenerator(ctx), prefix)
		}
		if m.CurrentGenerator == nil {
			return
		}

		// 已输入但旧生成器尚未产出的字符
		typedSinceLastGenerator := ""
		if len(m.PendingGeneratorPrefix) < len(prefix) {
			typedSinceLastGenerator = prefix[len(m.PendingGeneratorPrefix):]
		}

		for chunk := range m.CurrentGenerator.Tee() {
			if chunk == "" {
				continue
			}
			// 跳过补全里与已输入字符重合的开头
			for len(chunk) > 0 && len(typedSinceLastGenerator) > 0 {
				if chunk[0] == typedSinceLastGenerator[0] {
					typedSinceLastGenerator = typedSinceLastGenerator[1:]
					chunk = chunk[1:]
				} else {
					break
				}
			}

			// 非多行模式遇到换行即停止
			newLineIndex := strings.IndexByte(chunk, '\n')
			if newLineIndex >= 0 && !multiline {
				yield(chunk[:newLineIndex])
				break
			} else if chunk != "" {
				if !yield(chunk) {
					return
				}
			}
		}
	}
}
