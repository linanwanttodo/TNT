package main

// 语音转写接口：接收手机端录音的 WAV，调用常驻 Vosk 进程离线转写为文本。

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
)

const (
	// voiceTranscribeScript 服务器上的离线转写脚本路径。
	voiceTranscribeScript = "/opt/tnt/voice/transcribe.py"
	// voicePython 安装 Vosk 的虚拟环境解释器。
	voicePython = "/opt/tnt/voice/venv/bin/python"
)

// voiceWorker 常驻转写进程：避免每次请求重复加载模型。
type voiceWorker struct {
	mu     sync.Mutex
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Reader
}

var voice = &voiceWorker{}

// ensure 启动常驻转写进程；失败时返回错误。
func (v *voiceWorker) ensure() error {
	if v.cmd != nil {
		return nil
	}
	if _, err := os.Stat(voiceTranscribeScript); err != nil {
		return fmt.Errorf("voice transcription unavailable")
	}
	cmd := exec.Command(voicePython, voiceTranscribeScript)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	v.cmd = cmd
	v.stdin = stdin
	v.stdout = bufio.NewReaderSize(stdout, 64*1024)
	return nil
}

// reset 关闭并清理当前进程状态。
func (v *voiceWorker) reset() {
	if v.cmd != nil {
		_ = v.cmd.Process.Kill()
		_ = v.cmd.Wait()
	}
	v.cmd = nil
	v.stdin = nil
	v.stdout = nil
}

// transcribe 把 wav 路径交给常驻进程并返回转写文本。
func (v *voiceWorker) transcribe(path string) (string, error) {
	if err := v.ensure(); err != nil {
		return "", err
	}
	if _, err := fmt.Fprintln(v.stdin, path); err != nil {
		v.reset()
		return "", err
	}
	line, err := v.stdout.ReadString('\n')
	if err != nil {
		v.reset()
		return "", err
	}
	var parsed struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(line), &parsed); err != nil {
		return "", err
	}
	return strings.TrimSpace(parsed.Text), nil
}

// registerVoiceRoutes 注册语音转写路由，并后台预热 Vosk 模型。
func registerVoiceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/link-pair/v0/voice/transcribe", protectPublic(handleVoiceTranscribe))
	go func() {
		voice.mu.Lock()
		defer voice.mu.Unlock()
		if err := voice.ensure(); err != nil {
			log.Printf("voice worker warmup failed: %v", err)
		}
	}()
}

// handleVoiceTranscribe 接收 audio/wav 请求体并返回 {"text": "..."}。
func handleVoiceTranscribe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil || len(body) < 44 {
		writeErr(w, http.StatusBadRequest, "audio is required")
		return
	}
	tmp, err := os.CreateTemp("", "tnt-voice-*.wav")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "could not save audio")
		return
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(body); err != nil {
		tmp.Close()
		writeErr(w, http.StatusInternalServerError, "could not save audio")
		return
	}
	tmp.Close()
	voice.mu.Lock()
	text, err := voice.transcribe(tmpPath)
	voice.mu.Unlock()
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, "voice transcription unavailable")
		return
	}
	writeJSON(w, map[string]any{"text": text})
}
