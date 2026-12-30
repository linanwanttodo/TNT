// 本文件：AnthropicCachingStrategies 的 Go 端行为测试。
// 来源：packages/openai-adapters/src/apis/AnthropicCachingStrategies.test.ts
package apis

import (
	"reflect"
	"strings"
	"testing"
)

func ghMakeTool(name string) map[string]any {
	return map[string]any{
		"name":         name,
		"input_schema": map[string]any{"type": "object"},
	}
}

func ghBody(extra map[string]any) map[string]any {
	body := map[string]any{
		"model":      "claude",
		"stream":     true,
		"max_tokens": 8192,
	}
	for k, v := range extra {
		body[k] = v
	}
	return body
}

func ghEphemeral() map[string]any { return map[string]any{"type": "ephemeral"} }

func ghTextBlock(text string) map[string]any {
	return map[string]any{"type": "text", "text": text}
}

func ghTextBlockCached(text string) map[string]any {
	return map[string]any{"type": "text", "text": text, "cache_control": ghEphemeral()}
}

func ghUserTextBlock(text string) map[string]any {
	return map[string]any{"role": "user", "content": []any{ghTextBlock(text)}}
}

func ghAssertEqual(t *testing.T, got, want any, label string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s:\n got: %#v\nwant: %#v", label, got, want)
	}
}

func TestCachingStrategiesNone(t *testing.T) {
	body := ghBody(map[string]any{
		"system":   "test",
		"messages": []any{},
	})
	result := CachingStrategies[string(CachingStrategyNone)](body)
	ghAssertEqual(t, result, body, "none 应原样返回同一个 body")

	complexBody := ghBody(map[string]any{
		"system":   []any{ghTextBlock("test")},
		"tools":    []any{ghMakeTool("test")},
		"messages": []any{map[string]any{"role": "user", "content": "test"}},
	})
	result = CachingStrategies[string(CachingStrategyNone)](complexBody)
	ghAssertEqual(t, result, complexBody, "none 不应修改复杂对象")
}

func TestCachingStrategiesSystemOnly(t *testing.T) {
	t.Run("marks only the last system block", func(t *testing.T) {
		body := ghBody(map[string]any{
			"system": []any{
				ghTextBlock("system message 1"),
				ghTextBlock("system message 2"),
			},
			"messages": []any{map[string]any{"role": "user", "content": "user message"}},
		})
		result := CachingStrategies[string(CachingStrategySystemOnly)](body)
		ghAssertEqual(t, result["system"], []any{
			ghTextBlock("system message 1"),
			ghTextBlockCached("system message 2"),
		}, "system")
		ghAssertEqual(t, result["messages"], body["messages"], "messages")
	})

	t.Run("returns body unchanged if system is a string", func(t *testing.T) {
		body := ghBody(map[string]any{
			"system":   "string system message",
			"messages": []any{map[string]any{"role": "user", "content": "user message"}},
		})
		result := CachingStrategies[string(CachingStrategySystemOnly)](body)
		ghAssertEqual(t, result, body, "system 字符串时原样返回")
	})

	t.Run("returns body unchanged if system is undefined", func(t *testing.T) {
		body := ghBody(map[string]any{
			"messages": []any{map[string]any{"role": "user", "content": "user message"}},
		})
		result := CachingStrategies[string(CachingStrategySystemOnly)](body)
		ghAssertEqual(t, result, body, "无 system 时原样返回")
	})

	t.Run("spends one breakpoint however many system blocks there are", func(t *testing.T) {
		body := ghBody(map[string]any{
			"system": []any{
				ghTextBlock("system message 1"),
				ghTextBlock("system message 2"),
				ghTextBlock("system message 3"),
				ghTextBlock("system message 4"),
				ghTextBlockCached("system message 5"),
			},
			"messages": []any{map[string]any{"role": "user", "content": "user message"}},
		})
		result := CachingStrategies[string(CachingStrategySystemOnly)](body)
		ghAssertEqual(t, result["system"], []any{
			ghTextBlock("system message 1"),
			ghTextBlock("system message 2"),
			ghTextBlock("system message 3"),
			ghTextBlock("system message 4"),
			ghTextBlockCached("system message 5"),
		}, "system")
	})
}

func TestCachingStrategiesSystemAndTools(t *testing.T) {
	t.Run("should add cache_control to both system and tools", func(t *testing.T) {
		body := ghBody(map[string]any{
			"system":   []any{ghTextBlock("system message")},
			"tools":    []any{ghMakeTool("tool1"), ghMakeTool("tool2")},
			"messages": []any{map[string]any{"role": "user", "content": "user message"}},
		})
		result := CachingStrategies[string(CachingStrategySystemAndTools)](body)
		ghAssertEqual(t, result["system"], []any{ghTextBlockCached("system message")}, "system")
		ghAssertEqual(t, result["tools"], []any{
			ghMakeTool("tool1"),
			map[string]any{"name": "tool2", "input_schema": map[string]any{"type": "object"}, "cache_control": ghEphemeral()},
		}, "tools")
		ghAssertEqual(t, result["messages"], body["messages"], "messages")
	})

	t.Run("should handle missing system messages", func(t *testing.T) {
		body := ghBody(map[string]any{
			"tools":    []any{ghMakeTool("tool1")},
			"messages": []any{map[string]any{"role": "user", "content": "user message"}},
		})
		result := CachingStrategies[string(CachingStrategySystemAndTools)](body)
		ghAssertEqual(t, result["tools"], []any{
			map[string]any{"name": "tool1", "input_schema": map[string]any{"type": "object"}, "cache_control": ghEphemeral()},
		}, "tools")
		ghAssertEqual(t, result["messages"], body["messages"], "messages")
	})

	t.Run("should handle missing tools", func(t *testing.T) {
		body := ghBody(map[string]any{
			"system":   []any{ghTextBlock("system message")},
			"messages": []any{map[string]any{"role": "user", "content": "user message"}},
		})
		result := CachingStrategies[string(CachingStrategySystemAndTools)](body)
		ghAssertEqual(t, result["system"], []any{ghTextBlockCached("system message")}, "system")
		ghAssertEqual(t, result["messages"], body["messages"], "messages")
	})

	t.Run("adds cache_control to last two user messages", func(t *testing.T) {
		body := ghBody(map[string]any{
			"system": []any{ghTextBlock("system message")},
			"tools":  []any{ghMakeTool("tool1")},
			"messages": []any{
				ghUserTextBlock("first user message"),
				map[string]any{"role": "assistant", "content": []any{ghTextBlock("assistant reply")}},
				ghUserTextBlock("second user message"),
				map[string]any{"role": "assistant", "content": []any{ghTextBlock("another assistant reply")}},
				ghUserTextBlock("third user message"),
			},
		})
		result := CachingStrategies[string(CachingStrategySystemAndTools)](body)
		messages := result["messages"].([]any)
		ghAssertEqual(t, messages[0], ghUserTextBlock("first user message"), "messages[0]")
		ghAssertEqual(t, messages[2], map[string]any{
			"role":    "user",
			"content": []any{ghTextBlockCached("second user message")},
		}, "messages[2]")
		ghAssertEqual(t, messages[4], map[string]any{
			"role":    "user",
			"content": []any{ghTextBlockCached("third user message")},
		}, "messages[4]")
	})

	t.Run("should not add cache_control to string content user messages", func(t *testing.T) {
		body := ghBody(map[string]any{
			"system": []any{ghTextBlock("system message")},
			"messages": []any{
				map[string]any{"role": "user", "content": "string content message"},
				map[string]any{"role": "assistant", "content": []any{ghTextBlock("reply")}},
				ghUserTextBlock("array content message"),
			},
		})
		result := CachingStrategies[string(CachingStrategySystemAndTools)](body)
		messages := result["messages"].([]any)
		ghAssertEqual(t, messages[0], map[string]any{"role": "user", "content": "string content message"}, "messages[0]")
		ghAssertEqual(t, messages[2], map[string]any{
			"role":    "user",
			"content": []any{ghTextBlockCached("array content message")},
		}, "messages[2]")
	})

	t.Run("should not mutate the original input body", func(t *testing.T) {
		originalBlock := ghTextBlock("user message")
		body := ghBody(map[string]any{
			"system":   []any{ghTextBlock("system message")},
			"tools":    []any{ghMakeTool("tool1")},
			"messages": []any{map[string]any{"role": "user", "content": []any{originalBlock}}},
		})
		CachingStrategies[string(CachingStrategySystemAndTools)](body)
		if _, exists := originalBlock["cache_control"]; exists {
			t.Fatal("原始内容块不应被加上 cache_control")
		}
	})

	t.Run("marks last system block and last tool, freeing breakpoints", func(t *testing.T) {
		body := ghBody(map[string]any{
			"system": []any{
				ghTextBlock("system message 1"),
				ghTextBlock("system message 2"),
				ghTextBlock("system message 3"),
				ghTextBlock("system message 4"),
			},
			"tools":    []any{ghMakeTool("tool1"), ghMakeTool("tool2")},
			"messages": []any{map[string]any{"role": "user", "content": "user message"}},
		})
		result := CachingStrategies[string(CachingStrategySystemAndTools)](body)
		ghAssertEqual(t, result["system"], []any{
			ghTextBlock("system message 1"),
			ghTextBlock("system message 2"),
			ghTextBlock("system message 3"),
			ghTextBlockCached("system message 4"),
		}, "system")
		ghAssertEqual(t, result["tools"], []any{
			ghMakeTool("tool1"),
			map[string]any{"name": "tool2", "input_schema": map[string]any{"type": "object"}, "cache_control": ghEphemeral()},
		}, "tools")
		ghAssertEqual(t, result["messages"], body["messages"], "messages")
	})
}

func ghLarge(prefix byte, n int) string {
	return strings.Repeat(string(prefix), n)
}

func TestCachingStrategiesOptimized(t *testing.T) {
	t.Run("should cache system messages and tools", func(t *testing.T) {
		body := ghBody(map[string]any{
			"system":   []any{ghTextBlock("system message")},
			"tools":    []any{ghMakeTool("tool1")},
			"messages": []any{map[string]any{"role": "user", "content": "short message"}},
		})
		result := CachingStrategies[string(CachingStrategyOptimized)](body)
		ghAssertEqual(t, result["system"], []any{ghTextBlockCached("system message")}, "system")
		ghAssertEqual(t, result["tools"], []any{
			map[string]any{"name": "tool1", "input_schema": map[string]any{"type": "object"}, "cache_control": ghEphemeral()},
		}, "tools")
	})

	t.Run("should cache large string messages (>500 tokens)", func(t *testing.T) {
		large := ghLarge('a', 2100)
		body := ghBody(map[string]any{
			"messages": []any{map[string]any{"role": "user", "content": large}},
		})
		result := CachingStrategies[string(CachingStrategyOptimized)](body)
		ghAssertEqual(t, result["messages"], []any{
			map[string]any{"role": "user", "content": []any{ghTextBlockCached(large)}},
		}, "messages")
	})

	t.Run("should not cache small string messages (<500 tokens)", func(t *testing.T) {
		small := ghLarge('a', 100)
		body := ghBody(map[string]any{
			"messages": []any{map[string]any{"role": "user", "content": small}},
		})
		result := CachingStrategies[string(CachingStrategyOptimized)](body)
		ghAssertEqual(t, result["messages"], []any{
			map[string]any{"role": "user", "content": small},
		}, "messages")
	})

	t.Run("caches large text items in array content once per message", func(t *testing.T) {
		largeText := ghLarge('a', 2100)
		anotherLargeText := ghLarge('b', 2100)
		smallText := ghLarge('a', 100)
		body := ghBody(map[string]any{
			"messages": []any{
				map[string]any{
					"role": "user",
					"content": []any{
						ghTextBlock(largeText),
						ghTextBlock(anotherLargeText),
						ghTextBlock(smallText),
						map[string]any{
							"type":   "image",
							"source": map[string]any{"data": "image_data", "media_type": "image/jpeg", "type": "base64"},
						},
					},
				},
			},
		})
		result := CachingStrategies[string(CachingStrategyOptimized)](body)
		ghAssertEqual(t, result["messages"], []any{
			map[string]any{
				"role": "user",
				"content": []any{
					ghTextBlock(largeText),
					ghTextBlockCached(anotherLargeText),
					ghTextBlock(smallText),
					map[string]any{
						"type":   "image",
						"source": map[string]any{"data": "image_data", "media_type": "image/jpeg", "type": "base64"},
					},
				},
			},
		}, "messages")
	})

	t.Run("should add maximum 4 cache control blocks", func(t *testing.T) {
		body := ghBody(map[string]any{
			"system": []any{
				ghTextBlock("system message 1"),
				ghTextBlock("system message 2"),
			},
			"tools": []any{ghMakeTool("tool")},
			"messages": []any{
				map[string]any{"role": "user", "content": "small content"},
				map[string]any{"role": "user", "content": ghLarge('a', 2100)},
				map[string]any{"role": "user", "content": ghLarge('b', 2100)},
				map[string]any{
					"role": "user",
					"content": []any{
						ghTextBlock(ghLarge('c', 2100)),
						map[string]any{
							"type":   "image",
							"source": map[string]any{"data": "image_data", "media_type": "image/jpeg", "type": "base64"},
						},
					},
				},
			},
		})
		result := CachingStrategies[string(CachingStrategyOptimized)](body)
		ghAssertEqual(t, result["system"], []any{
			ghTextBlock("system message 1"),
			ghTextBlockCached("system message 2"),
		}, "system")
		ghAssertEqual(t, result["tools"], []any{
			map[string]any{"name": "tool", "input_schema": map[string]any{"type": "object"}, "cache_control": ghEphemeral()},
		}, "tools")
		messages := result["messages"].([]any)
		ghAssertEqual(t, messages[0], map[string]any{"role": "user", "content": "small content"}, "messages[0]")
		ghAssertEqual(t, messages[1].(map[string]any)["content"], ghLarge('a', 2100), "messages[1] 应保持字符串")
		ghAssertEqual(t, messages[2].(map[string]any)["content"], []any{
			ghTextBlockCached(ghLarge('b', 2100)),
		}, "messages[2]")
		firstBlock := messages[3].(map[string]any)["content"].([]any)[0].(map[string]any)
		ghAssertEqual(t, firstBlock["cache_control"], ghEphemeral(), "messages[3] 首块")
	})

	t.Run("should handle complex message structure", func(t *testing.T) {
		body := ghBody(map[string]any{
			"system": []any{ghTextBlock("system")},
			"tools":  []any{ghMakeTool("tool")},
			"messages": []any{
				map[string]any{"role": "user", "content": "small content"},
				map[string]any{"role": "user", "content": ghLarge('a', 2100)},
				map[string]any{
					"role": "user",
					"content": []any{
						ghTextBlock(ghLarge('a', 2100)),
						map[string]any{
							"type":   "image",
							"source": map[string]any{"data": "image_data", "media_type": "image/jpeg", "type": "base64"},
						},
					},
				},
			},
		})
		result := CachingStrategies[string(CachingStrategyOptimized)](body)
		ghAssertEqual(t, result["system"], []any{ghTextBlockCached("system")}, "system")
		messages := result["messages"].([]any)
		ghAssertEqual(t, messages[0], map[string]any{"role": "user", "content": "small content"}, "messages[0]")
		ghAssertEqual(t, messages[1], map[string]any{
			"role":    "user",
			"content": []any{ghTextBlockCached(ghLarge('a', 2100))},
		}, "messages[1]")
		ghAssertEqual(t, messages[2].(map[string]any)["content"].([]any)[0], ghTextBlockCached(ghLarge('a', 2100)), "messages[2] 首块")
	})

	t.Run("should handle empty or missing messages", func(t *testing.T) {
		body := ghBody(map[string]any{
			"system":   []any{ghTextBlock("system")},
			"messages": []any{},
		})
		result := CachingStrategies[string(CachingStrategyOptimized)](body)
		ghAssertEqual(t, result["system"], []any{ghTextBlockCached("system")}, "system")
	})
}

func TestEstimateTokenCount(t *testing.T) {
	if got := estimateTokenCount(""); got != 0 {
		t.Fatalf("空串估算应为 0，得到 %d", got)
	}
	if got := estimateTokenCount(ghLarge('a', 100)); got != 25 {
		t.Fatalf("100 字符应估算为 25，得到 %d", got)
	}
	if got := estimateTokenCount(ghLarge('a', 2100)); got != 525 {
		t.Fatalf("2100 字符应估算为 525，得到 %d", got)
	}
	if got := estimateTokenCount("😀"); got != 1 {
		t.Fatalf("UTF-16 码元计数：单个 emoji 长度 2 → ceil(2/4)=1，得到 %d", got)
	}
}

func TestGetAvailableStrategies(t *testing.T) {
	ghAssertEqual(t, GetAvailableStrategies(), []CachingStrategyName{
		"none", "systemOnly", "systemAndTools", "optimized",
	}, "strategy 顺序")
}

func TestGetStrategyDescription(t *testing.T) {
	cases := []struct {
		name CachingStrategyName
		want string
	}{
		{"none", "No caching - baseline for comparison"},
		{"systemOnly", "Cache only system messages (current implementation)"},
		{"systemAndTools", "Cache system messages and tool definitions (high impact)"},
		{"optimized", "Intelligent caching - system, tools, and large content (best performance)"},
	}
	for _, tc := range cases {
		if got := GetStrategyDescription(tc.name); got != tc.want {
			t.Errorf("%s 描述不匹配：got %q want %q", tc.name, got, tc.want)
		}
	}
}

func TestCachingStrategiesMap(t *testing.T) {
	ghAssertEqual(t, len(CachingStrategies), 4, "策略数量")
	for _, name := range GetAvailableStrategies() {
		if CachingStrategies[string(name)] == nil {
			t.Errorf("策略 %s 缺失", name)
		}
	}
}
