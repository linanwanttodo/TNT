// Discord 上下文提供者：读取频道最新消息（已弃用）。
//
// 来源：core/context/providers/DiscordContextProvider.ts
package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	ctxpkg "github.com/linanwanttodo/TNT/internal/core/context"
)

// DiscordChannel 是 Discord 频道。
type DiscordChannel struct {
	ID      string `json:"id"`
	Name    string `json:"name,omitempty"`
	Icon    string `json:"icon,omitempty"`
	Topic   string `json:"topic,omitempty"`
	Type    int    `json:"type,omitempty"`
	GuildID string `json:"guild_id,omitempty"`
}

type discordMessage struct {
	ID      string `json:"id"`
	Content string `json:"content"`
	Author  struct {
		ID       string `json:"id"`
		Username string `json:"username"`
	} `json:"author"`
	Timestamp string `json:"timestamp"`
}

// DiscordContextProvider 提供 Discord 频道消息。
type DiscordContextProvider struct {
	*ctxpkg.BaseContextProvider
	baseURL string
}

var discordDescription = core.ContextProviderDescription{
	Title:        "discord",
	DisplayTitle: "Discord",
	Description:  "Select a channel",
	Type:         core.ContextProviderTypeSubmenu,
}

// NewDiscordContextProvider 创建 Discord 提供者。
func NewDiscordContextProvider(options map[string]any) *DiscordContextProvider {
	return &DiscordContextProvider{
		BaseContextProvider: ctxpkg.NewBaseContextProvider(options, discordDescription),
		baseURL:             "https://discord.com/api/v10",
	}
}

// DeprecationMessage 返回弃用提示。
func (p *DiscordContextProvider) DeprecationMessage() *string {
	message := "The Discord context provider is now deprecated and may be removed in a later version. Please consider using the Discord MCP (hub.docker.com/r/mcp/mcp-discord) instead."
	return &message
}

func (p *DiscordContextProvider) getURL(path string) string {
	return p.baseURL + path
}

func (p *DiscordContextProvider) headers() map[string]string {
	key, _ := p.Options["discordKey"].(string)
	return map[string]string{
		"Authorization": "Bot " + key,
		"Content-Type":  "application/json",
	}
}

// shortcut: Go 侧 core.FetchFunction 返回 any 而非 Response；这里兼容
// map{ok, statusText, json} 与直接返回已解码数据两种形态。
func discordFetchJSON(fetch core.FetchFunction, url string, headers map[string]string, failurePrefix string) (any, error) {
	if fetch == nil {
		return nil, errors.New("no fetch function available")
	}
	response, err := fetch(url, map[string]any{"headers": headers})
	if err != nil {
		return nil, err
	}
	if m, ok := response.(map[string]any); ok {
		if okFlag, hasOK := m["ok"].(bool); hasOK && !okFlag {
			statusText, _ := m["statusText"].(string)
			return nil, fmt.Errorf("%s: %s", failurePrefix, statusText)
		}
		if body, exists := m["json"]; exists {
			return body, nil
		}
		if body, exists := m["body"]; exists {
			if s, isString := body.(string); isString {
				var decoded any
				if err := json.Unmarshal([]byte(s), &decoded); err != nil {
					return nil, err
				}
				return decoded, nil
			}
			return body, nil
		}
	}
	return response, nil
}

// FetchMessages 读取频道的消息。
func (p *DiscordContextProvider) FetchMessages(ctx context.Context, channelID string, fetch core.FetchFunction) ([]discordMessage, error) {
	url := p.getURL("/channels/" + channelID + "/messages")
	data, err := discordFetchJSON(fetch, url, p.headers(), "Failed to fetch messages")
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	var messages []discordMessage
	if err := json.Unmarshal(encoded, &messages); err != nil {
		return nil, err
	}
	return messages, nil
}

// FetchChannels 读取 guild 下所有文字频道（type 0）。
func (p *DiscordContextProvider) FetchChannels(ctx context.Context, fetch core.FetchFunction) ([]DiscordChannel, error) {
	guildID, _ := p.Options["guildId"].(string)
	url := p.getURL("/guilds/" + guildID + "/channels")
	data, err := discordFetchJSON(fetch, url, p.headers(), "Failed to fetch channels")
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	var channels []DiscordChannel
	if err := json.Unmarshal(encoded, &channels); err != nil {
		return nil, err
	}
	textChannels := make([]DiscordChannel, 0, len(channels))
	for _, channel := range channels {
		if channel.Type == 0 {
			textChannels = append(textChannels, channel)
		}
	}
	return textChannels, nil
}

// GetContextItems 返回选中频道（按 id 或名字匹配，否则第一个）的消息。
func (p *DiscordContextProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	channels, err := p.FetchChannels(ctx, extras.Fetch)
	if err != nil {
		return nil, err
	}
	if len(channels) == 0 {
		return nil, errors.New("no Discord channels available")
	}
	channelID := channels[0].ID
	for _, channel := range channels {
		if channel.ID == query || channel.Name == query {
			channelID = channel.ID
			break
		}
	}
	parts := []string{"# Discord Channel Messages", "Channel ID: " + channelID}
	messages, err := p.FetchMessages(ctx, channelID, extras.Fetch)
	if err != nil {
		return nil, err
	}
	if len(messages) > 0 {
		parts = append(parts, "## Messages")
		for _, message := range messages {
			username := message.Author.Username
			if username == "" {
				username = "Unknown User"
			}
			parts = append(parts, fmt.Sprintf("### %s on %s\n\n%s", username, message.Timestamp, message.Content))
		}
	} else {
		parts = append(parts, "No messages found.")
	}
	return []core.ContextItem{{
		Name:        fmt.Sprintf("Messages from Channel %s", channelID),
		Content:     strings.Join(parts, "\n\n"),
		Description: "Latest messages from the channel",
	}}, nil
}

// LoadSubmenuItems 列出文字频道。
func (p *DiscordContextProvider) LoadSubmenuItems(ctx context.Context, args core.LoadSubmenuItemsArgs) ([]core.ContextSubmenuItem, error) {
	channels, err := p.FetchChannels(ctx, args.Fetch)
	if err != nil {
		return nil, err
	}
	items := make([]core.ContextSubmenuItem, 0, len(channels))
	for _, channel := range channels {
		title := channel.Name
		if title == "" {
			title = "Channel " + channel.ID
		}
		items = append(items, core.ContextSubmenuItem{
			ID:          channel.ID,
			Title:       title,
			Description: channel.Topic,
		})
	}
	return items, nil
}
