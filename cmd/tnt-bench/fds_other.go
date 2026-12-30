//go:build !unix

// 文件说明：非类 Unix 系统上的文件描述符上限占位实现。
package main

// fdCapacity 在不支持的系统上返回 0，表示无法检测上限。
func fdCapacity() (capacity uint64, raised bool, err error) {
	return 0, false, nil
}
