// 纯 Go 的 JPEG EXIF Orientation 标签（0x0112）读取器：只走 JPEG marker 段和第一个
// TIFF IFD，开销被文件头的几百字节限制，与图片尺寸无关。
//
// 来源：core/tools/exifOrientation.ts
package tools

import "strconv"

// ExifOrientation 是 1..8 的 EXIF 方向值。
type ExifOrientation int

// ExifOrientationInfo 是一种方向值的说明。
type ExifOrientationInfo struct {
	// Description 是规范 EXIF 描述。
	Description string
	// RotateClockwise 是让存储像素正立所需的顺时针旋转角度（0/90/180/270）。
	RotateClockwise int
	// Mirrored 表示旋转前需沿垂直轴镜像。
	Mirrored bool
	// SwapsDimensions 表示正立后宽高互换。
	SwapsDimensions bool
}

// ExifOrientationInfoTable 是 1..8 方向值到说明的映射。
var ExifOrientationInfoTable = map[ExifOrientation]ExifOrientationInfo{
	1: {Description: "upright (identity)", Mirrored: false, RotateClockwise: 0, SwapsDimensions: false},
	2: {Description: "mirror horizontal", Mirrored: true, RotateClockwise: 0, SwapsDimensions: false},
	3: {Description: "rotate 180 degrees", Mirrored: false, RotateClockwise: 180, SwapsDimensions: false},
	4: {Description: "mirror vertical", Mirrored: true, RotateClockwise: 180, SwapsDimensions: false},
	5: {Description: "mirror horizontal and rotate 270 degrees clockwise", Mirrored: true, RotateClockwise: 270, SwapsDimensions: true},
	6: {Description: "rotate 90 degrees clockwise", Mirrored: false, RotateClockwise: 90, SwapsDimensions: true},
	7: {Description: "mirror horizontal and rotate 90 degrees clockwise", Mirrored: true, RotateClockwise: 90, SwapsDimensions: true},
	8: {Description: "rotate 270 degrees clockwise", Mirrored: false, RotateClockwise: 270, SwapsDimensions: true},
}

// IsExifOrientation 判断值是否为 1..8 的合法方向值。
func IsExifOrientation(value int) bool {
	return value >= 1 && value <= 8
}

// DescribeExifOrientation 返回方向值对应的说明。
func DescribeExifOrientation(orientation ExifOrientation) ExifOrientationInfo {
	return ExifOrientationInfoTable[orientation]
}

// ExifOrientationNote 生成像素无法原地旋转时给模型的说明；方向 1 返回空串
// （对应 TS 返回 undefined）。
func ExifOrientationNote(orientation ExifOrientation) string {
	if orientation == 1 {
		return ""
	}
	info := ExifOrientationInfoTable[orientation]
	transform := info.Description
	sizeHint := ""
	if info.SwapsDimensions {
		sizeHint = " Width and height are swapped in the stored pixels."
	}
	return "EXIF orientation is " + strconv.Itoa(int(orientation)) + ": the stored pixels need \"" + transform + "\" to appear upright." + sizeHint +
		" The pixels were returned as stored, so apply that transform when interpreting the image."
}

func hasExifHeader(bytes []byte, offset, end int) bool {
	return offset+6 <= end &&
		bytes[offset] == 0x45 &&
		bytes[offset+1] == 0x78 &&
		bytes[offset+2] == 0x69 &&
		bytes[offset+3] == 0x66 &&
		bytes[offset+4] == 0x00 &&
		bytes[offset+5] == 0x00
}

func readTiffOrientation(bytes []byte, start, end int) ExifOrientation {
	if start < 0 || start+8 > end {
		return 1
	}
	var littleEndian bool
	switch {
	case bytes[start] == 0x49 && bytes[start+1] == 0x49:
		littleEndian = true
	case bytes[start] == 0x4d && bytes[start+1] == 0x4d:
		littleEndian = false
	default:
		return 1
	}

	read16 := func(pos int) int {
		if littleEndian {
			return int(bytes[pos]) | int(bytes[pos+1])<<8
		}
		return int(bytes[pos])<<8 | int(bytes[pos+1])
	}
	read32 := func(pos int) int64 {
		if littleEndian {
			return int64(bytes[pos]) | int64(bytes[pos+1])<<8 | int64(bytes[pos+2])<<16 | int64(bytes[pos+3])<<24
		}
		return int64(bytes[pos])<<24 | int64(bytes[pos+1])<<16 | int64(bytes[pos+2])<<8 | int64(bytes[pos+3])
	}

	if read16(start+2) != 42 {
		return 1
	}
	ifdOffset := read32(start + 4)
	// 偏移是相对 TIFF 头的无符号值；溢出或越界都按损坏处理。
	if ifdOffset < 0 || int64(start)+ifdOffset > int64(end) {
		return 1
	}
	ifdStart := start + int(ifdOffset)
	if ifdStart < start || ifdStart+2 > end {
		return 1
	}

	entryCount := read16(ifdStart)
	for index := 0; index < entryCount; index++ {
		entry := ifdStart + 2 + index*12
		if entry+12 > end {
			return 1
		}
		tag := read16(entry)
		if tag == 0x0112 {
			entryType := read16(entry + 2)
			count := read32(entry + 4)
			if entryType != 3 || count != 1 {
				return 1
			}
			value := read16(entry + 8)
			if IsExifOrientation(value) {
				return ExifOrientation(value)
			}
			return 1
		}
		// IFD 条目按 tag 升序，orientation 排在其余标签之前。
		if tag > 0x0112 {
			return 1
		}
	}
	return 1
}

// ReadExifOrientation 从 JPEG 字节读 EXIF Orientation；输入不是 JPEG、没有 EXIF APP1
// 段或标签损坏时返回 1（已正立）。
func ReadExifOrientation(bytes []byte) ExifOrientation {
	if len(bytes) < 4 || bytes[0] != 0xff || bytes[1] != 0xd8 {
		return 1
	}
	offset := 2
	for offset+1 < len(bytes) {
		if bytes[offset] != 0xff {
			return 1
		}
		for offset < len(bytes) && bytes[offset] == 0xff {
			offset++
		}
		if offset >= len(bytes) {
			return 1
		}
		marker := bytes[offset]
		offset++

		// 扫描开始或图像结束之后不再有有意义的元数据。
		if marker == 0xda || marker == 0xd9 {
			return 1
		}
		// 独立标记没有长度字段。
		if marker == 0x01 || (marker >= 0xd0 && marker <= 0xd7) {
			continue
		}

		if offset+2 > len(bytes) {
			return 1
		}
		length := int(bytes[offset])<<8 | int(bytes[offset+1])
		if length < 2 {
			return 1
		}
		dataStart := offset + 2
		segmentEnd := offset + length
		if segmentEnd > len(bytes) {
			return 1
		}

		if marker == 0xe1 && hasExifHeader(bytes, dataStart, segmentEnd) {
			if orientation := readTiffOrientation(bytes, dataStart+6, segmentEnd); orientation != 1 {
				return orientation
			}
		}
		offset = segmentEnd
	}
	return 1
}
