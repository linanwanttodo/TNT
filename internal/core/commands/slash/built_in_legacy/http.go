// 旧版内置斜杠命令：调用 HTTP 端点并流式返回响应。
//
// 来源：core/commands/slash/built-in-legacy/http.ts
package built_in_legacy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/fetch"
)

// HttpSlashCommand 调用 HTTP 端点并把流式响应作为命令输出。
var HttpSlashCommand = core.SlashCommand{
	SlashCommandDescription: core.SlashCommandDescription{
		Name:        "http",
		Description: "Call an HTTP endpoint to serve response",
	},
	Run: func(ctx context.Context, sdk core.TntSDK) (<-chan *string, error) {
		url := ""
		if sdk.Params != nil {
			if value, ok := sdk.Params["url"].(string); ok {
				url = value
			}
		}
		if url == "" {
			return nil, errors.New("URL is not defined in params")
		}
		body, err := json.Marshal(map[string]any{
			"input": util.RemoveQuotesAndEscapes(sdk.Input),
		})
		if err != nil {
			return nil, err
		}
		response, err := sdk.Fetch(url, map[string]any{
			"method":  "POST",
			"headers": map[string]string{"Content-Type": "application/json"},
			"body":    string(body),
		})
		if err != nil {
			return nil, err
		}

		out := make(chan *string, 32)
		go func() {
			defer close(out)
			yield := func(text string) {
				value := text
				select {
				case out <- &value:
				case <-ctx.Done():
				}
			}
			var fetchResponse *fetch.Response
			switch typed := response.(type) {
			case *fetch.Response:
				fetchResponse = typed
			case *http.Response:
				if typed != nil {
					fetchResponse = &fetch.Response{Response: typed}
				}
			}
			if fetchResponse != nil {
				if fetchResponse.Body == nil {
					yield("Response body is null")
					return
				}
				fetch.StreamResponse(fetchResponse, func() {})(func(text string, streamErr error) bool {
					if streamErr != nil {
						yield(streamErr.Error())
						return false
					}
					yield(text)
					return true
				})
				return
			}
			switch typed := response.(type) {
			case string:
				yield(typed)
			case []byte:
				yield(string(typed))
			default:
				if typed == nil {
					yield("Response body is null")
					return
				}
				yield(fmt.Sprintf("%v", typed))
			}
		}()
		return out, nil
	},
}
