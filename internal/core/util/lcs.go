// 最长公共子序列（LCS）：按字符比较两个字符串。
//
// 来源：core/util/lcs.ts
package util

// LongestCommonSubsequence 返回 a 与 b 的最长公共子序列。
func LongestCommonSubsequence(a, b string) string {
	ar := []rune(a)
	br := []rune(b)
	n, m := len(ar), len(br)

	// 一维滚动表记录上一行即可算长度，但回溯需要完整表；
	// 用 int32 扁平数组把 2000x2000 的占用从 32MB 降到 16MB。
	width := m + 1
	lengths := make([]int32, (n+1)*width)
	for i := 1; i <= n; i++ {
		row := i * width
		prev := (i - 1) * width
		for j := 1; j <= m; j++ {
			if ar[i-1] == br[j-1] {
				lengths[row+j] = lengths[prev+j-1] + 1
			} else {
				up, left := lengths[prev+j], lengths[row+j-1]
				if up > left {
					lengths[row+j] = up
				} else {
					lengths[row+j] = left
				}
			}
		}
	}

	result := make([]rune, 0, lengths[n*width+m])
	x, y := n, m
	for x != 0 && y != 0 {
		current := lengths[x*width+y]
		if current == lengths[(x-1)*width+y] {
			x--
		} else if current == lengths[x*width+y-1] {
			y--
		} else {
			result = append(result, ar[x-1])
			x--
			y--
		}
	}
	// 回溯是倒序收集的。
	for left, right := 0, len(result)-1; left < right; left, right = left+1, right-1 {
		result[left], result[right] = result[right], result[left]
	}
	return string(result)
}
