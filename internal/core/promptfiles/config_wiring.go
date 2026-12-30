// 把提示词文件加载接入 config 包的传统 JSON 配置加载路径。
package promptfiles

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/config"
)

func init() {
	config.SetGetAllPromptFilesHook(func(ctx context.Context, ide core.IDE, promptPath string, checkV1 bool) ([]config.DefinitionFile, error) {
		files := GetAllPromptFiles(ctx, ide, promptPath, checkV1)
		out := make([]config.DefinitionFile, 0, len(files))
		for _, file := range files {
			out = append(out, config.DefinitionFile{Path: file.Path, Content: file.Content})
		}
		return out, nil
	})
}
