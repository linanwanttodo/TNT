// 文件用途：archiveReader 的归档大小上限与损坏 tar 行为测试。
//
// 来源：core/tools/archiveReader.vitest.ts
package tools

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"errors"
	"testing"
)

func makeZipTest(t *testing.T, name string, compressed []byte, declaredSize uint32, method uint16) []byte {
	t.Helper()
	nameBytes := []byte(name)
	local := make([]byte, 30)
	binary.LittleEndian.PutUint32(local[0:], 0x04034b50)
	binary.LittleEndian.PutUint16(local[4:], 20)
	binary.LittleEndian.PutUint16(local[6:], 0)
	binary.LittleEndian.PutUint16(local[8:], method)
	binary.LittleEndian.PutUint32(local[14:], 0)
	binary.LittleEndian.PutUint32(local[18:], uint32(len(compressed)))
	binary.LittleEndian.PutUint32(local[22:], declaredSize)
	binary.LittleEndian.PutUint16(local[26:], uint16(len(nameBytes)))
	binary.LittleEndian.PutUint16(local[28:], 0)

	central := make([]byte, 46)
	binary.LittleEndian.PutUint32(central[0:], 0x02014b50)
	binary.LittleEndian.PutUint16(central[4:], 20)
	binary.LittleEndian.PutUint16(central[6:], 20)
	binary.LittleEndian.PutUint16(central[8:], 0)
	binary.LittleEndian.PutUint16(central[10:], method)
	binary.LittleEndian.PutUint32(central[16:], 0)
	binary.LittleEndian.PutUint32(central[20:], uint32(len(compressed)))
	binary.LittleEndian.PutUint32(central[24:], declaredSize)
	binary.LittleEndian.PutUint16(central[28:], uint16(len(nameBytes)))
	binary.LittleEndian.PutUint16(central[30:], 0)
	binary.LittleEndian.PutUint16(central[32:], 0)
	binary.LittleEndian.PutUint32(central[42:], 0)

	directoryOffset := len(local) + len(nameBytes) + len(compressed)
	directory := append(append([]byte{}, central...), nameBytes...)

	eocd := make([]byte, 22)
	binary.LittleEndian.PutUint32(eocd[0:], 0x06054b50)
	binary.LittleEndian.PutUint16(eocd[10:], 1)
	binary.LittleEndian.PutUint16(eocd[8:], 1)
	binary.LittleEndian.PutUint32(eocd[12:], uint32(len(directory)))
	binary.LittleEndian.PutUint32(eocd[16:], uint32(directoryOffset))

	var out []byte
	out = append(out, local...)
	out = append(out, nameBytes...)
	out = append(out, compressed...)
	out = append(out, directory...)
	out = append(out, eocd...)
	return out
}

func deflateRawTest(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w, err := flate.NewWriter(&buf, flate.DefaultCompression)
	if err != nil {
		t.Fatalf("flate.NewWriter: %v", err)
	}
	if _, err := w.Write(data); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	return buf.Bytes()
}

func TestArchiveReaderLimits(t *testing.T) {
	t.Run("refuses a zip entry whose inflated size exceeds the extraction cap", func(t *testing.T) {
		inflated := bytes.Repeat([]byte{'a'}, 1024*1024)
		compressed := deflateRawTest(t, inflated)
		zip := makeZipTest(t, "bomb.txt", compressed, 10, 8)
		_, err := ExtractArchiveEntry(zip, ArchiveFormatZip, "bomb.txt", true, 1024)
		var archiveErr *ArchiveError
		if !errors.As(err, &archiveErr) {
			t.Fatalf("expected ArchiveError, got %v", err)
		}
	})

	t.Run("extracts a normal deflated entry within the cap", func(t *testing.T) {
		content := []byte("hello archive\n")
		zip := makeZipTest(t, "note.txt", deflateRawTest(t, content), uint32(len(content)), 8)
		got, err := ExtractArchiveEntry(zip, ArchiveFormatZip, "note.txt", true, 1024)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if string(got) != "hello archive\n" {
			t.Fatalf("content = %q", got)
		}
	})

	t.Run("refuses a truncated tar entry instead of losing it", func(t *testing.T) {
		header := make([]byte, 512)
		copy(header[0:], []byte("truncated.txt"))
		copy(header[124:], []byte("00000004000\x00"))
		header[156] = '0'
		tarData := append(append([]byte{}, header...), make([]byte, 64)...)
		_, err := ListArchiveEntries(tarData, ArchiveFormatTar)
		var archiveErr *ArchiveError
		if !errors.As(err, &archiveErr) {
			t.Fatalf("expected ArchiveError, got %v", err)
		}
	})

	t.Run("lists a well-formed tar entry", func(t *testing.T) {
		content := []byte("data")
		header := make([]byte, 512)
		copy(header[0:], []byte("file.txt"))
		copy(header[124:], []byte("00000000004\x00"))
		header[156] = '0'
		var tarData []byte
		tarData = append(tarData, header...)
		tarData = append(tarData, content...)
		tarData = append(tarData, make([]byte, 512)...)
		entries, err := ListArchiveEntries(tarData, ArchiveFormatTar)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(entries) != 1 {
			t.Fatalf("entries = %d", len(entries))
		}
		if entries[0].Name != "file.txt" {
			t.Fatalf("name = %q", entries[0].Name)
		}
		if entries[0].Size != 4 {
			t.Fatalf("size = %d", entries[0].Size)
		}
	})
}
