package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func readRelayFrame(t *testing.T, conn *websocket.Conn) map[string]any {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, raw, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read relay frame: %v", err)
	}
	var frame map[string]any
	if err := json.Unmarshal(raw, &frame); err != nil {
		t.Fatalf("decode relay frame: %v", err)
	}
	return frame
}

func waitRelayType(t *testing.T, conn *websocket.Conn, wantType string, payloadKey string, payloadValue bool) map[string]any {
	t.Helper()
	for i := 0; i < 5; i++ {
		frame := readRelayFrame(t, conn)
		if frame["type"] != wantType {
			continue
		}
		payload, _ := frame["payload"].(map[string]any)
		if payloadKey == "" || payload[payloadKey] == payloadValue {
			return frame
		}
	}
	t.Fatalf("did not receive %s with %s=%v", wantType, payloadKey, payloadValue)
	return nil
}

func TestRelayBrokerForwardsFrames(t *testing.T) {
	sid := "sid-test-broker"
	token := "tok-test-broker"
	registerRelaySession(&relaySessionGrant{
		SID: sid, Token: token, RelayURL: "ws://example/ws",
		ExpiresAt: time.Now().Add(time.Hour).UnixMilli(),
	}, "session-1")

	server := httptest.NewServer(http.HandlerFunc(handleRelayWS))
	defer server.Close()
	base := "ws" + strings.TrimPrefix(server.URL, "http")

	if _, resp, err := websocket.DefaultDialer.Dial(base+"?sid="+sid+"&token=bad&role=host", nil); err == nil {
		t.Fatal("bad relay token should be rejected")
	} else if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("bad token status = %v, want 403", resp)
	}

	host, _, err := websocket.DefaultDialer.Dial(base+"?sid="+sid+"&token="+token+"&role=host", nil)
	if err != nil {
		t.Fatalf("dial host: %v", err)
	}
	defer host.Close()

	phone, _, err := websocket.DefaultDialer.Dial(base+"?sid="+sid+"&token="+token+"&role=phone", nil)
	if err != nil {
		t.Fatalf("dial phone: %v", err)
	}

	waitRelayType(t, phone, "presence", "hostConnected", true)
	waitRelayType(t, host, "presence", "phoneConnected", true)

	if err := phone.WriteJSON(map[string]any{
		"type": "message", "payload": map[string]any{"text": "hello"},
	}); err != nil {
		t.Fatalf("phone send: %v", err)
	}
	frame := waitRelayType(t, host, "message", "", false)
	if payload, _ := frame["payload"].(map[string]any); payload["text"] != "hello" {
		t.Fatalf("host got payload %v", frame["payload"])
	}

	if err := host.WriteJSON(map[string]any{
		"type": "event", "payload": map[string]any{"type": "content.delta", "delta": "done"},
	}); err != nil {
		t.Fatalf("host send: %v", err)
	}
	frame = waitRelayType(t, phone, "event", "", false)
	if payload, _ := frame["payload"].(map[string]any); payload["delta"] != "done" {
		t.Fatalf("phone got payload %v", frame["payload"])
	}

	_ = phone.Close()
	waitRelayType(t, host, "presence", "phoneConnected", false)
}
