// 从后向前查找：返回最后一个满足条件的元素或其下标。
//
// 来源：core/util/findLast.ts
package util

// FindLastIndex 返回最后一个满足 criterion 的元素下标；没有则返回 -1。
func FindLastIndex[T any](arr []T, criterion func(item T) bool) int {
	for i := len(arr) - 1; i >= 0; i-- {
		if criterion(arr[i]) {
			return i
		}
	}
	return -1
}

// FindLast 返回最后一个满足 criterion 的元素；没有则返回零值与 false。
func FindLast[T any](arr []T, criterion func(item T) bool) (T, bool) {
	for i := len(arr) - 1; i >= 0; i-- {
		if criterion(arr[i]) {
			return arr[i], true
		}
	}
	var zero T
	return zero, false
}
