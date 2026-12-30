// PDF 数据流解码：FlateDecode（zlib/raw/deflate 容错）、ASCIIHex、ASCII85 与 PNG 预测器。
// 来源：core/tools/pdfStream.ts
package tools

import (
	"bytes"
	"compress/flate"
	"compress/zlib"
	"encoding/hex"
	"io"
	"regexp"
	"strings"
)

func normalizeFilters(filter any) []string {
	if filter == nil {
		return nil
	}
	switch v := filter.(type) {
	case []any:
		names := make([]string, 0, len(v))
		for _, item := range v {
			if name, ok := IsNameLike(item); ok {
				names = append(names, name)
			}
		}
		return names
	default:
		if name, ok := IsNameLike(filter); ok {
			return []string{name}
		}
		return nil
	}
}

func inflate(data []byte) ([]byte, error) {
	if out, err := zlibInflate(data); err == nil {
		return out, nil
	}
	// inflateRaw：无 zlib 头的 deflate。
	if out, err := zlibInflateRaw(data); err == nil {
		return out, nil
	}
	// 截断的流按 Z_SYNC_FLUSH 尽量解出已有部分。
	return zlibInflateSyncFlush(data)
}

func zlibInflate(data []byte) ([]byte, error) {
	r, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}

func zlibInflateRaw(data []byte) ([]byte, error) {
	r := flate.NewReader(bytes.NewReader(data))
	defer r.Close()
	return io.ReadAll(r)
}

func zlibInflateSyncFlush(data []byte) ([]byte, error) {
	r, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var out bytes.Buffer
	buf := make([]byte, 8192)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			out.Write(buf[:n])
		}
		if err != nil {
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				break
			}
			if out.Len() > 0 {
				break
			}
			return nil, err
		}
	}
	if out.Len() == 0 {
		return nil, io.ErrUnexpectedEOF
	}
	return out.Bytes(), nil
}

var asciiHexStop = regexp.MustCompile(`(?s)>.*$`)
var nonHex = regexp.MustCompile(`[^0-9a-fA-F]`)

func decodeAsciiHex(data []byte) []byte {
	text := latin1String(data)
	text = asciiHexStop.ReplaceAllString(text, "")
	text = nonHex.ReplaceAllString(text, "")
	if len(text)%2 == 1 {
		text += "0"
	}
	out, err := hex.DecodeString(text)
	if err != nil {
		return []byte{}
	}
	return out
}

var whitespaceRe = regexp.MustCompile(`\s`)

func decodeAscii85(data []byte) []byte {
	text := whitespaceRe.ReplaceAllString(latin1String(data), "")
	end := strings.Index(text, "~>")
	body := text
	if end != -1 {
		body = text[:end]
	}
	body = strings.TrimPrefix(body, "<~")
	out := make([]byte, 0)
	tuple := make([]int, 0, 5)
	emit := func(value uint64, count int) {
		bytesOut := []byte{
			byte((value >> 24) & 0xff),
			byte((value >> 16) & 0xff),
			byte((value >> 8) & 0xff),
			byte(value & 0xff),
		}
		if count < 4 {
			bytesOut = bytesOut[:count]
		}
		out = append(out, bytesOut...)
	}
	for i := 0; i < len(body); i++ {
		ch := body[i]
		if ch == 'z' && len(tuple) == 0 {
			out = append(out, 0, 0, 0, 0)
			continue
		}
		code := int(ch) - 33
		if code < 0 || code > 84 {
			continue
		}
		tuple = append(tuple, code)
		if len(tuple) == 5 {
			var value uint64
			for _, digit := range tuple {
				value = value*85 + uint64(digit)
			}
			emit(value, 4)
			tuple = tuple[:0]
		}
	}
	if len(tuple) > 0 {
		count := len(tuple)
		for len(tuple) < 5 {
			tuple = append(tuple, 84)
		}
		var value uint64
		for _, digit := range tuple {
			value = value*85 + uint64(digit)
		}
		emit(value, count-1)
	}
	return out
}

func predictorByte(kind int, row, previous []byte, index, bytesPerPixel int) byte {
	var left byte
	if index >= bytesPerPixel {
		left = row[index-bytesPerPixel]
	}
	var up byte
	if index < len(previous) {
		up = previous[index]
	}
	var upLeft byte
	if index >= bytesPerPixel && index-bytesPerPixel < len(previous) {
		upLeft = previous[index-bytesPerPixel]
	}
	switch kind {
	case 1:
		return byte(int(row[index]) + int(left))
	case 2:
		return byte(int(row[index]) + int(up))
	case 3:
		return byte(int(row[index]) + (int(left)+int(up))/2)
	case 4:
		p := int(left) + int(up) - int(upLeft)
		pa := absInt(p - int(left))
		pb := absInt(p - int(up))
		pc := absInt(p - int(upLeft))
		var prediction int
		if pa <= pb && pa <= pc {
			prediction = int(left)
		} else if pb <= pc {
			prediction = int(up)
		} else {
			prediction = int(upLeft)
		}
		return byte(int(row[index]) + prediction)
	}
	return row[index]
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func dictInt(dict PdfDict, key string, fallback int) int {
	switch v := dict[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	}
	return fallback
}

func applyPredictor(data []byte, parms PdfDict) []byte {
	predictor := dictInt(parms, "Predictor", 1)
	if predictor < 10 {
		return data
	}
	columns := dictInt(parms, "Columns", 1)
	colors := dictInt(parms, "Colors", 1)
	bits := dictInt(parms, "BitsPerComponent", 8)
	bytesPerPixel := max(1, (colors*bits+7)/8)
	rowLength := (columns*colors*bits+7)/8 + 1
	var out bytes.Buffer
	previous := make([]byte, rowLength-1)
	for offset := 0; offset+1 <= len(data); offset += rowLength {
		kind := int(data[offset])
		end := min(offset+rowLength, len(data))
		source := data[offset+1 : end]
		row := make([]byte, rowLength-1)
		copy(row, source)
		for i := 0; i < len(row); i++ {
			row[i] = predictorByte(kind, row, previous, i, bytesPerPixel)
		}
		out.Write(row)
		previous = row
	}
	return out.Bytes()
}

// DecodeStream 解码 PDF 对象的数据流；未知过滤器或解码失败返回空。
func DecodeStream(obj PdfObject) []byte {
	if len(obj.Stream) == 0 {
		return []byte{}
	}
	dict, isDict := DictOf(obj.Value)
	if !isDict {
		return obj.Stream
	}
	filters := normalizeFilters(dict["Filter"])
	data := obj.Stream
	for _, filter := range filters {
		var err error
		switch filter {
		case "FlateDecode", "Fl":
			data, err = inflate(data)
		case "ASCIIHexDecode", "AHx":
			data = decodeAsciiHex(data)
		case "ASCII85Decode", "A85":
			data = decodeAscii85(data)
		default:
			return []byte{}
		}
		if err != nil {
			return []byte{}
		}
		if parms, ok := DictOf(dict["DecodeParms"]); ok {
			data = applyPredictor(data, parms)
		}
	}
	return data
}
