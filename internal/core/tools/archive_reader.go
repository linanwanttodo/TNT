// 文件用途：极简 zip / tar（含 gzip 压缩）归档读取器：解析中央目录/512 字节头，
// 支持 GNU/PAX 长文件名，自行解压单个条目，不依赖第三方库或子进程。
//
// 来源：core/tools/archiveReader.ts
package tools

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// ArchiveFormat 是支持的归档格式。
type ArchiveFormat string

const (
	ArchiveFormatZip   ArchiveFormat = "zip"
	ArchiveFormatTar   ArchiveFormat = "tar"
	ArchiveFormatTarGz ArchiveFormat = "tar.gz"
)

// ArchiveEntry 是归档内的一个条目。
type ArchiveEntry struct {
	Name           string
	Size           int
	CompressedSize int
	Directory      bool
	Modified       string
}

// ArchiveError 是归档解析/解压错误，附带可选修复提示。
type ArchiveError struct {
	Message string
	Hint    string
}

// Error 实现 error 接口。
func (e *ArchiveError) Error() string { return e.Message }

// Name 返回错误名，与 TS 的 error.name 一致。
func (e *ArchiveError) Name() string { return "ArchiveError" }

func archiveError(message string, hint ...string) *ArchiveError {
	e := &ArchiveError{Message: message}
	if len(hint) > 0 {
		e.Hint = hint[0]
	}
	return e
}

const (
	zipLocalSignature   = 0x04034b50
	zipCentralSignature = 0x02014b50
	zipEOCDSignature    = 0x06054b50
)

// MaxDecompressedBytes 是任何解压流的硬上限（不依赖声明大小）。
const MaxDecompressedBytes = 256 * 1024 * 1024

type zipRecord struct {
	ArchiveEntry
	method      uint16
	localOffset uint32
	flags       uint16
}

func decodeZipName(raw []byte, utf8Flag bool) string {
	if utf8Flag {
		return string(raw)
	}
	if utf8.Valid(raw) {
		return string(raw)
	}
	// latin1 回退：每个字节映射为同码位字符。
	var b strings.Builder
	b.Grow(len(raw))
	for _, c := range raw {
		b.WriteRune(rune(c))
	}
	return b.String()
}

func readZipDirectory(buffer []byte) ([]zipRecord, error) {
	minOffset := len(buffer) - 65_557
	if minOffset < 0 {
		minOffset = 0
	}
	eocd := -1
	for offset := len(buffer) - 22; offset >= minOffset; offset-- {
		if binary.LittleEndian.Uint32(buffer[offset:]) == zipEOCDSignature {
			eocd = offset
			break
		}
	}
	if eocd == -1 {
		return nil, archiveError("zip end-of-central-directory record was not found")
	}
	entryCount := uint32(binary.LittleEndian.Uint16(buffer[eocd+10:]))
	directorySize := binary.LittleEndian.Uint32(buffer[eocd+12:])
	directoryOffset := binary.LittleEndian.Uint32(buffer[eocd+16:])
	if entryCount == 0xffff || directoryOffset == 0xffffffff || directorySize == 0xffffffff {
		return nil, archiveError(
			"ZIP64 archives are not supported by this reader",
			"use `unzip -l` and `unzip -p` in Bash for this archive",
		)
	}
	if int64(directoryOffset)+int64(directorySize) > int64(len(buffer)) {
		return nil, archiveError("zip central directory points past the end of the file")
	}
	records := make([]zipRecord, 0, entryCount)
	offset := int(directoryOffset)
	for i := uint32(0); i < entryCount; i++ {
		if offset+46 > len(buffer) {
			break
		}
		if binary.LittleEndian.Uint32(buffer[offset:]) != zipCentralSignature {
			break
		}
		flags := binary.LittleEndian.Uint16(buffer[offset+8:])
		method := binary.LittleEndian.Uint16(buffer[offset+10:])
		dosTime := binary.LittleEndian.Uint16(buffer[offset+12:])
		dosDate := binary.LittleEndian.Uint16(buffer[offset+14:])
		compressedSize := binary.LittleEndian.Uint32(buffer[offset+20:])
		size := binary.LittleEndian.Uint32(buffer[offset+24:])
		nameLength := int(binary.LittleEndian.Uint16(buffer[offset+28:]))
		extraLength := int(binary.LittleEndian.Uint16(buffer[offset+30:]))
		commentLength := int(binary.LittleEndian.Uint16(buffer[offset+32:]))
		localOffset := binary.LittleEndian.Uint32(buffer[offset+42:])
		nameEnd := offset + 46 + nameLength
		if nameEnd > len(buffer) {
			nameEnd = len(buffer)
		}
		nameBytes := buffer[offset+46 : nameEnd]
		name := decodeZipName(nameBytes, flags&0x800 != 0)
		year := int((dosDate>>9)&0x7f) + 1980
		month := int((dosDate >> 5) & 0x0f)
		day := int(dosDate & 0x1f)
		hour := int((dosTime >> 11) & 0x1f)
		minute := int((dosTime >> 5) & 0x3f)
		modified := ""
		if month >= 1 && day >= 1 {
			modified = fmt.Sprintf("%04d-%02d-%02d %02d:%02d", year, month, day, hour, minute)
		}
		records = append(records, zipRecord{
			ArchiveEntry: ArchiveEntry{
				Name:           name,
				Size:           int(size),
				CompressedSize: int(compressedSize),
				Directory:      strings.HasSuffix(name, "/"),
				Modified:       modified,
			},
			method:      method,
			localOffset: localOffset,
			flags:       flags,
		})
		offset += 46 + nameLength + extraLength + commentLength
	}
	return records, nil
}

func readZipEntry(buffer []byte, record zipRecord, hasMaxBytes bool, maxBytes int) ([]byte, error) {
	if record.flags&0x1 != 0 {
		return nil, archiveError(
			fmt.Sprintf("entry %q is encrypted", record.Name),
			"unlock the archive first, or extract it with `unzip` in Bash",
		)
	}
	local := int(record.localOffset)
	if local+30 > len(buffer) {
		return nil, archiveError(fmt.Sprintf("entry %q points past the end of the file", record.Name))
	}
	if binary.LittleEndian.Uint32(buffer[local:]) != zipLocalSignature {
		return nil, archiveError(fmt.Sprintf("entry %q has no valid local file header", record.Name))
	}
	nameLength := int(binary.LittleEndian.Uint16(buffer[local+26:]))
	extraLength := int(binary.LittleEndian.Uint16(buffer[local+28:]))
	dataStart := local + 30 + nameLength + extraLength
	if dataStart > len(buffer) {
		dataStart = len(buffer)
	}
	dataEnd := dataStart + record.CompressedSize
	if dataEnd > len(buffer) {
		dataEnd = len(buffer)
	}
	compressed := buffer[dataStart:dataEnd]
	limit := MaxDecompressedBytes
	if hasMaxBytes && maxBytes < limit {
		limit = maxBytes
	}
	if record.method == 0 {
		if len(compressed) > limit {
			return nil, archiveError(
				fmt.Sprintf("entry %q is too large to extract (%d bytes)", record.Name, len(compressed)),
				"extract it with `unzip -p` or `tar -xOf` in Bash and inspect only the part you need",
			)
		}
		return append([]byte(nil), compressed...), nil
	}
	if record.method == 8 {
		inflated, err := inflateRawLimited(compressed, limit)
		if err != nil {
			return nil, archiveError(
				fmt.Sprintf("entry %q could not be inflated: %s", record.Name, err.Error()),
				"the entry is corrupt or expands past the extraction limit; extract it with `unzip -p` in Bash",
			)
		}
		if len(inflated) > limit {
			return nil, archiveError(
				fmt.Sprintf("entry %q is too large to extract (%d bytes)", record.Name, len(inflated)),
				"extract it with `unzip -p` or `tar -xOf` in Bash and inspect only the part you need",
			)
		}
		return inflated, nil
	}
	return nil, archiveError(
		fmt.Sprintf("entry %q uses unsupported zip compression method %d", record.Name, record.method),
		"extract it with `unzip` in Bash",
	)
}

// inflateRawLimited 解压 raw deflate 流；超过 limit 时返回错误（对应 maxOutputLength）。
func inflateRawLimited(data []byte, limit int) ([]byte, error) {
	reader := flate.NewReader(bytes.NewReader(data))
	defer reader.Close()
	// 多读 1 字节用于判断是否超限。
	out := make([]byte, 0, 4096)
	buf := make([]byte, 32*1024)
	for {
		n, err := reader.Read(buf)
		if n > 0 {
			if len(out)+n > limit {
				return nil, fmt.Errorf("output length exceeds %d bytes", limit)
			}
			out = append(out, buf[:n]...)
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func isTarHeaderBlock(block []byte) bool {
	if len(block) < 512 {
		return false
	}
	for i := 0; i < 512; i++ {
		if block[i] != 0 {
			return true
		}
	}
	return false
}

func readTarNumber(field []byte) int64 {
	if len(field) == 0 {
		return 0
	}
	if field[0]&0x80 != 0 {
		var value int64
		for i := 1; i < len(field); i++ {
			if value > math.MaxInt64/256 {
				return math.MaxInt64
			}
			value = value*256 + int64(field[i])
		}
		return value
	}
	text := fieldText(field)
	text = strings.TrimRight(text, "\x00")
	text = strings.TrimSpace(text)
	if text == "" {
		return 0
	}
	parsed, err := strconv.ParseInt(text, 8, 64)
	if err != nil {
		return 0
	}
	return parsed
}

// fieldText 按 latin1 语义把字节转为字符串。
func fieldText(field []byte) string {
	var b strings.Builder
	b.Grow(len(field))
	for _, c := range field {
		b.WriteRune(rune(c))
	}
	return b.String()
}

func parsePaxRecords(data []byte) map[string]string {
	fields := make(map[string]string)
	offset := 0
	for offset < len(data) {
		spaceRel := bytes.IndexByte(data[offset:], 0x20)
		if spaceRel == -1 {
			break
		}
		space := offset + spaceRel
		length, err := strconv.Atoi(fieldText(data[offset:space]))
		if err != nil || length <= 0 {
			break
		}
		end := offset + length
		if end > len(data) || space+1 > end {
			break
		}
		text := strings.TrimSuffix(string(data[space+1:end]), "\n")
		if equals := strings.IndexByte(text, '='); equals != -1 {
			fields[text[:equals]] = text[equals+1:]
		}
		offset += length
	}
	return fields
}

type tarRecord struct {
	ArchiveEntry
	localOffset int
	dataOffset  int
}

func gunzipTarInput(compressed []byte, hasMaxBytes bool, maxBytes int) ([]byte, error) {
	if len(compressed) < 2 || compressed[0] != 0x1f || compressed[1] != 0x8b {
		return compressed, nil
	}
	limit := MaxDecompressedBytes
	if hasMaxBytes && maxBytes < limit {
		limit = maxBytes
	}
	reader, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, archiveError(
			fmt.Sprintf("gzip stream could not be decompressed: %s", err.Error()),
			"the stream is corrupt or expands past the archive limit; extract it with `tar -xOf` in Bash",
		)
	}
	defer reader.Close()
	out := make([]byte, 0, 64*1024)
	buf := make([]byte, 32*1024)
	for {
		n, err := reader.Read(buf)
		if n > 0 {
			if len(out)+n > limit {
				return nil, archiveError(
					fmt.Sprintf("gzip stream could not be decompressed: output length exceeds %d bytes", limit),
					"the stream is corrupt or expands past the archive limit; extract it with `tar -xOf` in Bash",
				)
			}
			out = append(out, buf[:n]...)
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, archiveError(
				fmt.Sprintf("gzip stream could not be decompressed: %s", err.Error()),
				"the stream is corrupt or expands past the archive limit; extract it with `tar -xOf` in Bash",
			)
		}
	}
	return out, nil
}

func readTarDirectory(compressed []byte, hasMaxBytes bool, maxBytes int) ([]tarRecord, error) {
	buffer, err := gunzipTarInput(compressed, hasMaxBytes, maxBytes)
	if err != nil {
		return nil, err
	}
	records := make([]tarRecord, 0)
	offset := 0
	pendingLongName := ""
	hasPendingLongName := false
	pendingPaxPath := ""
	hasPendingPaxPath := false
	for offset+512 <= len(buffer) {
		header := buffer[offset : offset+512]
		if !isTarHeaderBlock(header) {
			end := offset + 1024
			if end > len(buffer) {
				end = len(buffer)
			}
			if !isTarHeaderBlock(buffer[offset:end]) {
				break
			}
			offset += 512
			continue
		}
		nameField := strings.TrimRight(fieldText(header[0:100]), "\x00")
		nameField = truncateAtNul(nameField)
		prefix := truncateAtNul(fieldText(header[345:500]))
		size := readTarNumber(header[124:136])
		mtime := readTarNumber(header[136:148])
		typeflag := byte('0')
		if header[156] != 0 {
			typeflag = header[156]
		}
		dataOffset := offset + 512
		padded := 0
		if size > 0 {
			padded = int((size + 511) / 512 * 512)
		}
		if int64(dataOffset)+int64(padded) > int64(len(buffer)) {
			return nil, archiveError(
				fmt.Sprintf("tar entry %q is truncated", nameField),
				"the archive ends before the entry does; re-download or re-create it",
			)
		}
		dataLength := 0
		if size > 0 {
			dataLength = int(size)
			if remaining := len(buffer) - dataOffset; dataLength > remaining {
				dataLength = remaining
			}
		}
		switch typeflag {
		case 'L', 'K':
			if typeflag == 'L' {
				pendingLongName = truncateAtNul(string(buffer[dataOffset : dataOffset+dataLength]))
				hasPendingLongName = true
			}
			offset = dataOffset + padded
			continue
		case 'x':
			pax := parsePaxRecords(buffer[dataOffset : dataOffset+dataLength])
			if value, ok := pax["path"]; ok {
				pendingPaxPath = value
				hasPendingPaxPath = true
			}
			offset = dataOffset + padded
			continue
		case 'g':
			offset = dataOffset + padded
			continue
		}
		name := nameField
		if hasPendingPaxPath {
			name = pendingPaxPath
		} else if hasPendingLongName {
			name = pendingLongName
		} else if prefix != "" {
			name = prefix + "/" + nameField
		}
		pendingLongName = ""
		hasPendingLongName = false
		pendingPaxPath = ""
		hasPendingPaxPath = false
		directory := typeflag == '5'
		modified := ""
		if mtime > 0 {
			modified = time.Unix(mtime, 0).UTC().Format("2006-01-02T15:04:05.000Z")
		}
		records = append(records, tarRecord{
			ArchiveEntry: ArchiveEntry{
				Name:           name,
				Size:           dataLength,
				CompressedSize: 0,
				Directory:      directory,
				Modified:       modified,
			},
			localOffset: dataOffset,
			dataOffset:  dataOffset,
		})
		offset = dataOffset + padded
	}
	return records, nil
}

// truncateAtNul 截断到第一个 NUL 之前。
func truncateAtNul(text string) string {
	if index := strings.IndexByte(text, 0); index != -1 {
		return text[:index]
	}
	return text
}

// DetectArchiveFormat 根据文件头与扩展名判断归档格式。
func DetectArchiveFormat(filepath string, buffer []byte) ArchiveFormat {
	lower := strings.ToLower(filepath)
	if len(buffer) >= 4 && binary.LittleEndian.Uint32(buffer) == zipLocalSignature {
		return ArchiveFormatZip
	}
	if len(buffer) >= 2 && buffer[0] == 0x1f && buffer[1] == 0x8b {
		return ArchiveFormatTarGz
	}
	if strings.HasSuffix(lower, ".zip") {
		return ArchiveFormatZip
	}
	if strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") {
		return ArchiveFormatTarGz
	}
	if strings.HasSuffix(lower, ".tar") {
		return ArchiveFormatTar
	}
	if len(buffer) >= 263 && fieldText(buffer[257:262]) == "ustar" {
		return ArchiveFormatTar
	}
	return ""
}

// ListArchiveEntries 列出归档条目。
func ListArchiveEntries(buffer []byte, format ArchiveFormat) ([]ArchiveEntry, error) {
	if format == ArchiveFormatZip {
		records, err := readZipDirectory(buffer)
		if err != nil {
			return nil, err
		}
		entries := make([]ArchiveEntry, 0, len(records))
		for _, record := range records {
			entries = append(entries, record.ArchiveEntry)
		}
		return entries, nil
	}
	records, err := readTarDirectory(buffer, true, MaxDecompressedBytes)
	if err != nil {
		return nil, err
	}
	entries := make([]ArchiveEntry, 0, len(records))
	for _, record := range records {
		entries = append(entries, record.ArchiveEntry)
	}
	return entries, nil
}

// ExtractArchiveEntry 从归档中提取一个条目的内容。
func ExtractArchiveEntry(buffer []byte, format ArchiveFormat, entryName string, hasMaxBytes bool, maxBytes int) ([]byte, error) {
	wanted := strings.TrimPrefix(entryName, "./")
	if format == ArchiveFormatZip {
		records, err := readZipDirectory(buffer)
		if err != nil {
			return nil, err
		}
		var record *zipRecord
		for i := range records {
			candidate := &records[i]
			if candidate.Name == entryName || candidate.Name == wanted {
				record = candidate
				break
			}
		}
		if record == nil {
			return nil, archiveError(fmt.Sprintf("entry %q is not in the archive", entryName))
		}
		if record.Directory {
			return nil, archiveError(fmt.Sprintf("%q is a directory, not a file", entryName))
		}
		if hasMaxBytes && record.Size > maxBytes {
			return nil, archiveError(
				fmt.Sprintf("entry %q is too large to extract (%d bytes)", entryName, record.Size),
				"extract it with `unzip -p` or `tar -xOf` in Bash and inspect only the part you need",
			)
		}
		return readZipEntry(buffer, *record, hasMaxBytes, maxBytes)
	}
	raw, err := gunzipTarInput(buffer, true, MaxDecompressedBytes)
	if err != nil {
		return nil, err
	}
	records, err := readTarDirectory(raw, false, 0)
	if err != nil {
		return nil, err
	}
	var record *tarRecord
	for i := range records {
		candidate := &records[i]
		if !candidate.Directory && (candidate.Name == entryName || candidate.Name == wanted) {
			record = candidate
			break
		}
	}
	if record == nil {
		return nil, archiveError(fmt.Sprintf("entry %q is not in the archive", entryName))
	}
	if hasMaxBytes && record.Size > maxBytes {
		return nil, archiveError(
			fmt.Sprintf("entry %q is too large to extract (%d bytes)", entryName, record.Size),
			"extract it with `unzip -p` or `tar -xOf` in Bash and inspect only the part you need",
		)
	}
	end := record.dataOffset + record.Size
	if end > len(raw) {
		end = len(raw)
	}
	return append([]byte(nil), raw[record.dataOffset:end]...), nil
}

// SafeTempEntryName 为二进制条目生成安全的临时文件名。
func SafeTempEntryName(entryName string) string {
	base := path.Base(strings.ReplaceAll(entryName, "\\", "/"))
	var b strings.Builder
	for _, r := range base {
		if r == '_' || r == '.' || r == '-' ||
			(r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	cleaned := strings.TrimLeft(b.String(), ".")
	if cleaned == "" {
		return "entry"
	}
	return cleaned
}
