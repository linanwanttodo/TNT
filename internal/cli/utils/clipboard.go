// 剪贴板图片读取的兼容包装：一个函数做状态探测，另一个解出图片字节。
//
// 来源：extensions/cli/src/utils/clipboard.ts
package utils

// 包装层直接转发到读取器，测试可替换这两个钩子以隔离真实后端选择。
var (
	readClipboardImageFn = ReadClipboardImage
	clipboardHasImageFn  = ClipboardHasImage
)

// CheckClipboardForImage 检查剪贴板当前是否支持图片；这是输入框的廉价状态探测。
func CheckClipboardForImage() bool {
	return clipboardHasImageFn(ClipboardReadOptions{})
}

// GetClipboardImage 返回剪贴板图片的原始字节；没有可读图片时返回 nil。
func GetClipboardImage() []byte {
	image := readClipboardImageFn(ClipboardReadOptions{})
	if image == nil {
		return nil
	}
	return image.Bytes
}
