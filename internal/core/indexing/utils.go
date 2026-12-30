// 索引标签与 LanceDB 表名工具。
// 来源：core/indexing/utils.ts
package indexing

import (
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"regexp"

	"github.com/linanwanttodo/TNT/internal/core"
)

// MAX_TABLE_NAME_LENGTH 是表名长度上限，避免超过操作系统文件名限制。
const maxTableNameLength = 240

var nonTableNameCharRe = regexp.MustCompile(`[^\w\-_.]`)

// TagToString 把 IndexTag 转成表名/标识字符串，超长时截断目录并加哈希前缀。
func TagToString(tag core.IndexTag) string {
	result := fmt.Sprintf("%s::%s::%s", tag.Directory, tag.Branch, tag.ArtifactID)
	if len(result) <= maxTableNameLength {
		return result
	}

	sum := md5.Sum([]byte(tag.Directory))
	dirHash := hex.EncodeToString(sum[:])[:8]

	nonDirLength := len(fmt.Sprintf("%s_::%s::%s", dirHash, tag.Branch, tag.ArtifactID))
	maxDirForTruncated := maxTableNameLength - nonDirLength

	truncatedDir := tag.Directory
	if len(tag.Directory) > maxDirForTruncated {
		if maxDirForTruncated < 0 {
			maxDirForTruncated = 0
		}
		truncatedDir = tag.Directory[len(tag.Directory)-maxDirForTruncated:]
	}

	return fmt.Sprintf("%s_%s::%s::%s", dirHash, truncatedDir, tag.Branch, tag.ArtifactID)
}

// LanceTableNameForTag 返回标签对应的磁盘 LanceDB 表名。
func LanceTableNameForTag(tag core.IndexTag) string {
	return nonTableNameCharRe.ReplaceAllString(TagToString(tag), "")
}
