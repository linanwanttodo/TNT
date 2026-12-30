// 文件说明：提供服务端通用辅助函数。
package main

import "os"

// osHostname 获取当前主机名，失败或为空时回退为 localhost。
func osHostname() (string, error) {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "localhost", nil
	}
	return h, nil
}
