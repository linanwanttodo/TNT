// DAP 帧编码/解析测试（翻译自 core/dap/framing.vitest.ts）。
//
// 来源：core/dap/framing.vitest.ts
package dap

import (
	"bytes"
	"encoding/json"
	"testing"
)

func drainFramer(framer *DapFramer) []string {
	bodies := []string{}
	for {
		body, ok := framer.Next()
		if !ok {
			break
		}
		bodies = append(bodies, body)
	}
	return bodies
}

func mustEncode(t *testing.T, message any) []byte {
	t.Helper()
	encoded, err := EncodeDapMessage(message)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func TestEncodeDapMessageLengthInBytes(t *testing.T) {
	encoded := mustEncode(t, map[string]any{"type": "event", "event": "éé"})
	sep := bytes.Index(encoded, []byte("\r\n\r\n"))
	if sep < 0 {
		t.Fatal("missing header terminator")
	}
	header := string(encoded[:sep])
	body := encoded[sep+4:]
	if header != "Content-Length: "+itoa(len(body)) {
		t.Fatalf("header = %q, body len = %d", header, len(body))
	}
	var parsed map[string]any
	if err := json.Unmarshal(body, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed["event"] != "éé" {
		t.Fatalf("event = %v", parsed["event"])
	}
}

func itoa(value int) string {
	// 测试里无需 strconv 依赖的轻量替代
	if value == 0 {
		return "0"
	}
	digits := []byte{}
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}

func TestDapFramer(t *testing.T) {
	t.Run("parses two messages that arrive in one chunk", func(t *testing.T) {
		framer := NewDapFramer()
		first := mustEncode(t, map[string]any{"seq": 1, "type": "event", "event": "a"})
		second := mustEncode(t, map[string]any{"seq": 2, "type": "event", "event": "b"})
		framer.Push(append(first, second...))
		bodies := drainFramer(framer)
		events := make([]string, 0, len(bodies))
		for _, body := range bodies {
			var parsed map[string]any
			if err := json.Unmarshal([]byte(body), &parsed); err != nil {
				t.Fatal(err)
			}
			events = append(events, parsed["event"].(string))
		}
		if len(events) != 2 || events[0] != "a" || events[1] != "b" {
			t.Fatalf("events = %v", events)
		}
	})

	t.Run("parses a message split at every possible point", func(t *testing.T) {
		message := mustEncode(t, map[string]any{"seq": 1, "type": "response", "body": map[string]any{}})
		for cut := 1; cut < len(message); cut++ {
			framer := NewDapFramer()
			framer.Push(message[:cut])
			if _, ok := framer.Next(); ok {
				t.Fatalf("cut %d: expected no complete message", cut)
			}
			framer.Push(message[cut:])
			body, ok := framer.Next()
			if !ok {
				t.Fatalf("cut %d: expected message", cut)
			}
			var parsed map[string]any
			if err := json.Unmarshal([]byte(body), &parsed); err != nil {
				t.Fatal(err)
			}
			if parsed["seq"].(float64) != 1 || parsed["type"] != "response" {
				t.Fatalf("cut %d: parsed = %v", cut, parsed)
			}
		}
	})

	t.Run("skips a junk line printed before a real frame", func(t *testing.T) {
		framer := NewDapFramer()
		junk := []byte("adapter banner: listening\n\n")
		frame := mustEncode(t, map[string]any{"seq": 3, "type": "event", "event": "ok"})
		framer.Push(append(junk, frame...))
		bodies := drainFramer(framer)
		if len(bodies) != 1 {
			t.Fatalf("bodies = %v", bodies)
		}
		var parsed map[string]any
		if err := json.Unmarshal([]byte(bodies[0]), &parsed); err != nil {
			t.Fatal(err)
		}
		if parsed["event"] != "ok" {
			t.Fatalf("event = %v", parsed["event"])
		}
		if len(framer.Skipped()) == 0 {
			t.Fatal("expected skipped junk to be recorded")
		}
	})

	t.Run("skips a header block without Content-Length and keeps going", func(t *testing.T) {
		framer := NewDapFramer()
		part := []byte("Content-Type: text/plain\r\n\r\n{}")
		frame := mustEncode(t, map[string]any{"seq": 4, "type": "event", "event": "after"})
		framer.Push(append(part, frame...))
		bodies := drainFramer(framer)
		found := false
		for _, body := range bodies {
			var parsed map[string]any
			if err := json.Unmarshal([]byte(body), &parsed); err == nil && parsed["event"] == "after" {
				found = true
			}
		}
		if !found {
			t.Fatalf("bodies = %v", bodies)
		}
		joined := ""
		for _, skipped := range framer.Skipped() {
			joined += skipped
		}
		if !bytes.Contains([]byte(joined), []byte("Content-Type")) {
			t.Fatalf("skipped = %q", joined)
		}
	})

	t.Run("waits for the whole body when the header claims more bytes", func(t *testing.T) {
		full := mustEncode(t, map[string]any{"seq": 5, "type": "event", "event": "big"})
		framer := NewDapFramer()
		framer.Push(full[:len(full)-2])
		if _, ok := framer.Next(); ok {
			t.Fatal("expected incomplete body")
		}
		framer.Push(full[len(full)-2:])
		body, ok := framer.Next()
		if !ok {
			t.Fatal("expected complete body")
		}
		var parsed map[string]any
		if err := json.Unmarshal([]byte(body), &parsed); err != nil {
			t.Fatal(err)
		}
		if parsed["event"] != "big" {
			t.Fatalf("event = %v", parsed["event"])
		}
	})
}
