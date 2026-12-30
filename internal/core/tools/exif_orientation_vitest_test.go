// EXIF Orientation 读取与方向定义测试。
//
// 来源：core/tools/exifOrientation.vitest.ts
package tools

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
	"time"
)

func tiffBytes(orientation uint16, littleEndian bool) []byte {
	buffer := make([]byte, 26)
	var order binary.ByteOrder = binary.BigEndian
	header := "MM"
	if littleEndian {
		order = binary.LittleEndian
		header = "II"
	}
	copy(buffer[0:2], header)
	order.PutUint16(buffer[2:4], 42)
	order.PutUint32(buffer[4:8], 8)
	order.PutUint16(buffer[8:10], 1)
	order.PutUint16(buffer[10:12], 0x0112)
	order.PutUint16(buffer[12:14], 3)
	order.PutUint32(buffer[14:18], 1)
	order.PutUint16(buffer[18:20], orientation)
	order.PutUint32(buffer[22:26], 0)
	return buffer
}

func app1Segment(payload []byte) []byte {
	header := make([]byte, 4)
	header[0] = 0xff
	header[1] = 0xe1
	binary.BigEndian.PutUint16(header[2:4], uint16(len(payload)+2))
	return append(header, payload...)
}

func exifApp1(orientation uint16, littleEndian bool) []byte {
	payload := append([]byte("Exif\x00\x00"), tiffBytes(orientation, littleEndian)...)
	return app1Segment(payload)
}

func jpegBytes(segments ...[]byte) []byte {
	out := []byte{0xff, 0xd8}
	for _, segment := range segments {
		out = append(out, segment...)
	}
	return append(out, 0xff, 0xd9)
}

func TestReadExifOrientation(t *testing.T) {
	orientations := []ExifOrientation{1, 2, 3, 4, 5, 6, 7, 8}

	for _, littleEndian := range []bool{false, true} {
		name := "big"
		if littleEndian {
			name = "little"
		}
		t.Run("reads every orientation from a "+name+"-endian TIFF", func(t *testing.T) {
			for _, orientation := range orientations {
				got := ReadExifOrientation(jpegBytes(exifApp1(uint16(orientation), littleEndian)))
				if got != orientation {
					t.Errorf("expected %d, got %d", orientation, got)
				}
			}
		})
	}

	t.Run("skips JFIF and non-EXIF APP1 segments before the EXIF APP1", func(t *testing.T) {
		jfif := app1Segment([]byte("JFIF"))
		xmp := app1Segment([]byte("http://ns.adobe.com/xap/1.0/\x00"))
		if got := ReadExifOrientation(jpegBytes(jfif, xmp, exifApp1(6, false))); got != 6 {
			t.Fatalf("expected 6, got %d", got)
		}
	})

	t.Run("skips fill bytes between markers", func(t *testing.T) {
		raw := append([]byte{0xff, 0xd8, 0xff, 0xff}, exifApp1(8, false)...)
		raw = append(raw, 0xff, 0xd9)
		if got := ReadExifOrientation(raw); got != 8 {
			t.Fatalf("expected 8, got %d", got)
		}
	})

	t.Run("returns 1 for a JPEG without EXIF", func(t *testing.T) {
		if got := ReadExifOrientation(jpegBytes(app1Segment([]byte("JFIF")))); got != 1 {
			t.Fatalf("expected 1, got %d", got)
		}
	})

	t.Run("returns 1 for non-JPEG input", func(t *testing.T) {
		cases := [][]byte{
			{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a},
			{},
			{0xff, 0xd8},
			[]byte("not a jpeg at all"),
		}
		for index, input := range cases {
			if got := ReadExifOrientation(input); got != 1 {
				t.Errorf("case %d: expected 1, got %d", index, got)
			}
		}
	})

	t.Run("returns 1 for out-of-range or wrong-type orientation values", func(t *testing.T) {
		if got := ReadExifOrientation(jpegBytes(exifApp1(0, false))); got != 1 {
			t.Errorf("0: expected 1, got %d", got)
		}
		if got := ReadExifOrientation(jpegBytes(exifApp1(9, false))); got != 1 {
			t.Errorf("9: expected 1, got %d", got)
		}
		wrongType := tiffBytes(6, false)
		binary.BigEndian.PutUint16(wrongType[12:14], 4)
		payload := append([]byte("Exif\x00\x00"), wrongType...)
		if got := ReadExifOrientation(jpegBytes(app1Segment(payload))); got != 1 {
			t.Errorf("wrong type: expected 1, got %d", got)
		}
	})

	t.Run("returns 1 instead of throwing on corrupt EXIF", func(t *testing.T) {
		truncated := app1Segment([]byte("Exif\x00\x00MM\x00*\x00\x00"))
		if got := ReadExifOrientation(jpegBytes(truncated)); got != 1 {
			t.Errorf("truncated: expected 1, got %d", got)
		}

		badMagic := tiffBytes(6, false)
		binary.BigEndian.PutUint16(badMagic[2:4], 41)
		if got := ReadExifOrientation(jpegBytes(app1Segment(append([]byte("Exif\x00\x00"), badMagic...)))); got != 1 {
			t.Errorf("bad magic: expected 1, got %d", got)
		}

		badOrder := tiffBytes(6, false)
		copy(badOrder[0:2], "ZZ")
		if got := ReadExifOrientation(jpegBytes(app1Segment(append([]byte("Exif\x00\x00"), badOrder...)))); got != 1 {
			t.Errorf("bad order: expected 1, got %d", got)
		}

		hugeIfd := tiffBytes(6, false)
		binary.BigEndian.PutUint32(hugeIfd[4:8], 0xfffffff0)
		if got := ReadExifOrientation(jpegBytes(app1Segment(append([]byte("Exif\x00\x00"), hugeIfd...)))); got != 1 {
			t.Errorf("huge IFD: expected 1, got %d", got)
		}

		badLength := []byte{0xff, 0xd8, 0xff, 0xe1, 0x00, 0x01}
		if got := ReadExifOrientation(badLength); got != 1 {
			t.Errorf("bad length: expected 1, got %d", got)
		}
	})

	t.Run("stops scanning at the start of scan marker", func(t *testing.T) {
		sos := []byte{0xff, 0xda, 0x00, 0x02}
		if got := ReadExifOrientation(jpegBytes(sos, exifApp1(6, false))); got != 1 {
			t.Fatalf("expected 1, got %d", got)
		}
	})

	t.Run("reads a large image header in constant time", func(t *testing.T) {
		large := jpegBytes(exifApp1(6, false))
		large = append(large, bytes.Repeat([]byte{0xaa}, 32*1024*1024)...)
		started := time.Now()
		for i := 0; i < 1000; i++ {
			if got := ReadExifOrientation(large); got != 6 {
				t.Fatalf("expected 6, got %d", got)
			}
		}
		if elapsed := time.Since(started); elapsed > 200*time.Millisecond {
			t.Fatalf("expected constant-time read, took %v", elapsed)
		}
	})
}

func TestOrientationDefinitions(t *testing.T) {
	t.Run("describes which orientations swap dimensions", func(t *testing.T) {
		swapped := []ExifOrientation{}
		for _, orientation := range []ExifOrientation{1, 2, 3, 4, 5, 6, 7, 8} {
			if DescribeExifOrientation(orientation).SwapsDimensions {
				swapped = append(swapped, orientation)
			}
		}
		expected := []ExifOrientation{5, 6, 7, 8}
		if len(swapped) != len(expected) {
			t.Fatalf("expected %v, got %v", expected, swapped)
		}
		for index := range expected {
			if swapped[index] != expected[index] {
				t.Fatalf("expected %v, got %v", expected, swapped)
			}
		}
	})

	t.Run("produces no note for upright images and names the transform otherwise", func(t *testing.T) {
		if note := ExifOrientationNote(1); note != "" {
			t.Errorf("orientation 1: expected no note, got %q", note)
		}
		note6 := ExifOrientationNote(6)
		if !strings.Contains(note6, "rotate 90 degrees clockwise") {
			t.Errorf("orientation 6: expected rotate description, got %q", note6)
		}
		if !strings.Contains(note6, "swapped") {
			t.Errorf("orientation 6: expected swapped hint, got %q", note6)
		}
		note2 := ExifOrientationNote(2)
		if !strings.Contains(note2, "mirror horizontal") {
			t.Errorf("orientation 2: expected mirror description, got %q", note2)
		}
		if strings.Contains(note2, "swapped") {
			t.Errorf("orientation 2: expected no swapped hint, got %q", note2)
		}
	})
}
