// 按修改时间只保留目录中最新的 keep 个匹配普通文件，其余删除。
// 尽力而为：无法查看或删除的条目跳过，不使触发剪枝的写入失败。
//
// 来源：core/utils/pruneOldest.ts
package utils

import (
	"os"
	"path/filepath"
	"sort"
)

type pruneCandidate struct {
	full  string
	mtime int64
}

// PruneOldest 保留 dir 中最新 keep 个（经 filter 过滤的）普通文件，其余删除。
// filter 为 nil 时匹配所有条目；拒绝的条目不占 keep 名额。
func PruneOldest(dir string, keep int, filter func(file string) bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	candidates := make([]pruneCandidate, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if filter != nil && !filter(name) {
			continue
		}
		full := filepath.Join(dir, name)
		info, err := os.Lstat(full)
		if err != nil {
			// readdir 与 lstat 之间消失；没有可剪的东西。
			continue
		}
		if info.Mode().IsRegular() {
			candidates = append(candidates, pruneCandidate{full: full, mtime: info.ModTime().UnixNano()})
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].mtime > candidates[j].mtime
	})
	if keep < 0 {
		keep = 0
	}
	for i := keep; i < len(candidates); i++ {
		_ = os.Remove(candidates[i].full)
	}
}
