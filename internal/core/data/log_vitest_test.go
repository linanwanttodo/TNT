// DataLogger 测试：单例、基础字段、本地 noCode 写入、遥测退出、
// 无 noCode schema 跳过与远端目的地分发。
//
// 来源：core/data/log.vitest.ts
package data

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const testSchema = "0.2.0"

var testEvent = DevDataLogEvent{
	Name: "tokensGenerated",
	Data: map[string]any{
		"generatedTokens": 100,
		"model":           "gpt-4",
		"promptTokens":    50,
		"provider":        "openai",
	},
}

var testAgentInteractionEvent = DevDataLogEvent{
	Name: "chatInteraction",
	Data: map[string]any{
		"prompt":        "Hello, world!",
		"completion":    "Hello, world!",
		"modelProvider": "openai",
		"modelName":     "gpt-4",
		"modelTitle":    "gpt-4",
		"sessionId":     "1234",
		"tools":         []any{"test-tool1"},
	},
}

type fakeConfigHandler struct {
	mu        sync.Mutex
	config    map[string]any
	err       error
	profileID string
}

func (f *fakeConfigHandler) LoadConfig() (map[string]any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	return f.config, nil
}

func (f *fakeConfigHandler) CurrentProfileID() string { return f.profileID }

func setupDataLogger(t *testing.T) (*DataLogger, string, *fakeConfigHandler) {
	t.Helper()
	globalDir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", globalDir)
	t.Setenv("TNT_DEV_DATA", "")
	logger := GetDataLoggerInstance()
	handler := &fakeConfigHandler{config: map[string]any{"data": []any{}}, profileID: "test-profile-id"}
	logger.Core = &DevDataCore{ConfigHandler: handler}
	logger.IdeSettings = func() *core.IdeSettings { return &core.IdeSettings{UserToken: "test-user-token"} }
	logger.IdeInfo = func() *core.IdeInfo {
		return &core.IdeInfo{Name: "VSCode", Version: "1.0.0", ExtensionVersion: "0.1.0"}
	}
	logger.localWriter = NewBatchedRotatingAppendWriter(DevDataWriterOptions{FlushIntervalMs: 60_000})
	logger.warnedMissingNoCode = map[string]struct{}{}
	return logger, globalDir, handler
}

func TestDataLoggerSingleton(t *testing.T) {
	first := GetDataLoggerInstance()
	second := GetDataLoggerInstance()
	if first != second {
		t.Fatal("getInstance must return the same instance")
	}
}

func TestDataLoggerAddBaseValues(t *testing.T) {
	logger, _, _ := setupDataLogger(t)

	t.Run("adds base values based on schema", func(t *testing.T) {
		shape := map[string]bool{
			"eventName": true, "timestamp": true, "schema": true,
			"userAgent": true, "selectedProfileId": true, "userId": true,
		}
		result := logger.AddBaseValues(map[string]any{"customField": "value"}, "testEvent", testSchema, shape)
		if result["customField"] != "value" || result["eventName"] != "testEvent" || result["schema"] != testSchema {
			t.Fatalf("result = %v", result)
		}
		if _, ok := result["timestamp"].(string); !ok {
			t.Fatalf("timestamp = %v", result["timestamp"])
		}
		if result["userAgent"] != "VSCode/1.0.0 (TNT/0.1.0)" {
			t.Fatalf("userAgent = %v", result["userAgent"])
		}
		if result["selectedProfileId"] != "test-profile-id" || result["userId"] != "test-user-token" {
			t.Fatalf("result = %v", result)
		}
	})

	t.Run("does not add fields absent from schema shape", func(t *testing.T) {
		result := logger.AddBaseValues(map[string]any{"customField": "value"}, "testEvent", testSchema, map[string]bool{"eventName": true})
		if len(result) != 2 || result["customField"] != "value" || result["eventName"] != "testEvent" {
			t.Fatalf("result = %v", result)
		}
	})
}

func TestDataLoggerLogLocalData(t *testing.T) {
	t.Run("writes data to local file", func(t *testing.T) {
		logger, _, _ := setupDataLogger(t)
		logger.LogLocalData(testEvent)
		if err := logger.FlushLocalWrites(); err != nil {
			t.Fatal(err)
		}
		filepathLocal := util.GetDevDataFilePath(testEvent.Name, testSchema)
		content, err := os.ReadFile(filepathLocal)
		if err != nil {
			t.Fatal(err)
		}
		text := string(content)
		for _, want := range []string{`"generatedTokens":100`, `"model":"gpt-4"`, `"eventName":"tokensGenerated"`} {
			if !strings.Contains(text, want) {
				t.Fatalf("content missing %s: %s", want, text)
			}
		}
	})

	t.Run("writes agent interaction without code text", func(t *testing.T) {
		logger, _, _ := setupDataLogger(t)
		logger.LogLocalData(testAgentInteractionEvent)
		if err := logger.FlushLocalWrites(); err != nil {
			t.Fatal(err)
		}
		filepathLocal := util.GetDevDataFilePath(testAgentInteractionEvent.Name, testSchema)
		content, err := os.ReadFile(filepathLocal)
		if err != nil {
			t.Fatal(err)
		}
		text := string(content)
		if !strings.Contains(text, `"eventName":"chatInteraction"`) || !strings.Contains(text, `"tools":["test-tool1"]`) {
			t.Fatalf("content = %s", text)
		}
		if strings.Contains(text, `"prompt"`) || strings.Contains(text, `"completion"`) {
			t.Fatalf("noCode schema leaked code text: %s", text)
		}
	})

	t.Run("does not write when telemetry opted out", func(t *testing.T) {
		logger, _, handler := setupDataLogger(t)
		handler.config = map[string]any{"allowAnonymousTelemetry": false}
		logger.LogLocalData(testEvent)
		if err := logger.FlushLocalWrites(); err != nil {
			t.Fatal(err)
		}
		filepathLocal := util.GetDevDataFilePath(testEvent.Name, testSchema)
		if _, err := os.Stat(filepathLocal); err == nil {
			t.Fatal("file should not be written when opted out")
		}
	})

	t.Run("skips with warning when no noCode schema exists", func(t *testing.T) {
		logger, _, _ := setupDataLogger(t)
		oldStderr := os.Stderr
		readEnd, writeEnd, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		os.Stderr = writeEnd
		logger.LogLocalData(DevDataLogEvent{Name: "quickEdit", Data: map[string]any{}})
		_ = logger.FlushLocalWrites()
		_ = writeEnd.Close()
		os.Stderr = oldStderr
		captured, _ := io.ReadAll(readEnd)
		_ = readEnd.Close()
		if !strings.Contains(string(captured), `no "noCode" schema`) {
			t.Fatalf("warning = %q", string(captured))
		}
		if _, err := os.Stat(util.GetDevDataFilePath("quickEdit", testSchema)); err == nil {
			t.Fatal("quickEdit file should not exist")
		}
	})
}

func TestDataLoggerLogDevData(t *testing.T) {
	t.Run("logs locally and to configured destinations", func(t *testing.T) {
		logger, globalDir, handler := setupDataLogger(t)
		var mu sync.Mutex
		postCount := 0
		var receivedBody map[string]any
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			postCount++
			raw, _ := io.ReadAll(r.Body)
			mu.Unlock()
			_ = json.Unmarshal(raw, &receivedBody)
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()
		fileDest := "file://" + filepath.Join(t.TempDir(), "logs")
		handler.config = map[string]any{"data": []any{
			map[string]any{"destination": server.URL, "schema": testSchema},
			map[string]any{"destination": fileDest, "schema": testSchema},
		}}
		logger.LogDevData(testEvent)
		_ = logger.FlushLocalWrites()
		if _, err := os.Stat(util.GetDevDataFilePath(testEvent.Name, testSchema)); err != nil {
			t.Fatal("local file should exist")
		}
		if postCount != 1 {
			t.Fatalf("post count = %d, want 1", postCount)
		}
		if receivedBody["name"] != "tokensGenerated" || receivedBody["schema"] != testSchema {
			t.Fatalf("received body = %v", receivedBody)
		}
		filePath := filepath.Join(strings.TrimPrefix(fileDest, "file://"), testSchema, testEvent.Name+".jsonl")
		content, err := os.ReadFile(filePath)
		if err != nil {
			t.Fatalf("file destination missing: %v", err)
		}
		if !strings.Contains(string(content), `"model":"gpt-4"`) {
			t.Fatalf("file destination content = %s", content)
		}
		_ = globalDir
	})
}

var _ = fmt.Sprintf
