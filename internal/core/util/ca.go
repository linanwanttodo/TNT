// 加载系统根证书，使 TLS 请求信任操作系统安装的 CA。
//
// Go 的 crypto/x509 默认读取系统根证书池（macOS/Windows 走平台接口，
// Linux 读取发行版证书目录），因此不需要 mac-ca / win-ca / system-ca 这类依赖；
// 这里只确认系统证书池可用，失败时与 TS 一样仅打印告警。
//
// 来源：core/util/ca.ts
package util

import (
	"crypto/x509"
	"fmt"
	"os"
)

// SetupCA 确认系统根证书池可用；失败只告警，不中断调用方。
func SetupCA() {
	if _, err := x509.SystemCertPool(); err != nil {
		fmt.Fprintln(os.Stderr, "Failed to setup CA: ", err)
	}
}
