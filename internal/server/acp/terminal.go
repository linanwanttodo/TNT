// 文件说明：实现 ACP 协议的终端管理能力，包括创建、读取输出、等待退出、终止与释放终端进程。
package acp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"time"
)

// terminal 表示一个由 ACP 启动的子进程终端，记录命令、输出缓冲与退出状态。
type terminal struct {
	id   string
	cmd  *exec.Cmd
	done chan struct{}

	mu       sync.Mutex
	output   bytes.Buffer
	consumed int
	exitCode *int
	signal   string
}

// Write 追加子进程输出到缓冲，供后续按增量读取。
func (t *terminal) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.output.Write(p)
}

// newOutput 返回自上次读取后新产生的输出内容。
func (t *terminal) newOutput() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	data := t.output.Bytes()
	if t.consumed >= len(data) {
		return ""
	}
	out := string(data[t.consumed:])
	t.consumed = len(data)
	return out
}

// envVar 表示终端进程的单个环境变量。
type envVar struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// terminalCreateRequest 描述创建终端请求的参数。
type terminalCreateRequest struct {
	SessionID string   `json:"sessionId"`
	Command   string   `json:"command"`
	Args      []string `json:"args"`
	Cwd       string   `json:"cwd"`
	Env       []envVar `json:"env"`
}

// requireTerminal 从参数中解析终端 ID 并查找对应终端，无效或不存在时返回 RPC 错误。
func (c *Client) requireTerminal(params json.RawMessage) (*terminal, *RPCError) {
	var p struct {
		TerminalID string `json:"terminalId"`
	}
	if err := json.Unmarshal(params, &p); err != nil || p.TerminalID == "" {
		return nil, &RPCError{Code: -32602, Message: "invalid terminal request"}
	}
	c.mu.Lock()
	t := c.terminals[p.TerminalID]
	c.mu.Unlock()
	if t == nil {
		return nil, &RPCError{Code: -32002, Message: "unknown terminal: " + p.TerminalID}
	}
	return t, nil
}

// handleTerminalCreate 启动命令并创建终端记录，输出统一写入终端缓冲。
func (c *Client) handleTerminalCreate(params json.RawMessage) (any, *RPCError) {
	var req terminalCreateRequest
	if err := json.Unmarshal(params, &req); err != nil || req.Command == "" {
		return nil, &RPCError{Code: -32602, Message: "invalid terminal/create request"}
	}
	// 配置工作目录与环境变量，并将子进程放入独立进程组。
	cmd := exec.Command(req.Command, req.Args...)
	if req.Cwd != "" {
		cmd.Dir = req.Cwd
	} else if c.opts.Dir != "" {
		cmd.Dir = c.opts.Dir
	}
	if len(req.Env) > 0 {
		env := os.Environ()
		for _, e := range req.Env {
			env = append(env, e.Name+"="+e.Value)
		}
		cmd.Env = env
	}
	setProcessGroup(cmd)

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, &RPCError{Code: -32000, Message: "client closed"}
	}
	c.nextTerm++
	id := fmt.Sprintf("term-%d", c.nextTerm)
	t := &terminal{id: id, cmd: cmd, done: make(chan struct{})}
	cmd.Stdout = t
	cmd.Stderr = t
	if err := cmd.Start(); err != nil {
		c.mu.Unlock()
		return nil, &RPCError{Code: -32001, Message: "terminal start failed: " + err.Error()}
	}
	c.terminals[id] = t
	c.mu.Unlock()

	// 后台等待进程退出，记录退出码或信号并关闭 done 通道。
	go func() {
		err := cmd.Wait()
		t.mu.Lock()
		if err == nil {
			zero := 0
			t.exitCode = &zero
		} else {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				if ws, ok := exitErr.Sys().(interface{ Signaled() bool }); ok && ws.Signaled() {
					t.signal = "SIGKILL"
				}
				code := exitErr.ExitCode()
				t.exitCode = &code
			} else {
				code := -1
				t.exitCode = &code
			}
		}
		t.mu.Unlock()
		close(t.done)
	}()
	return map[string]any{"terminalId": id}, nil
}

// handleTerminalOutput 返回终端自上次读取以来的新增输出。
func (c *Client) handleTerminalOutput(params json.RawMessage) (any, *RPCError) {
	t, rpcErr := c.requireTerminal(params)
	if rpcErr != nil {
		return nil, rpcErr
	}
	return map[string]any{"output": t.newOutput(), "truncated": false}, nil
}

// handleTerminalWait 等待终端退出，超时返回 RPC 错误，退出后返回退出码或信号。
func (c *Client) handleTerminalWait(params json.RawMessage) (any, *RPCError) {
	t, rpcErr := c.requireTerminal(params)
	if rpcErr != nil {
		return nil, rpcErr
	}
	select {
	case <-t.done:
	case <-time.After(5 * time.Minute):
		return nil, &RPCError{Code: -32003, Message: "timed out waiting for terminal"}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	res := map[string]any{}
	if t.exitCode != nil {
		res["exitCode"] = *t.exitCode
	}
	if t.signal != "" {
		res["signal"] = t.signal
	}
	return res, nil
}

// handleTerminalKill 终止终端所在的整个进程组。
func (c *Client) handleTerminalKill(params json.RawMessage) (any, *RPCError) {
	t, rpcErr := c.requireTerminal(params)
	if rpcErr != nil {
		return nil, rpcErr
	}
	killProcessGroup(t.cmd)
	return map[string]any{}, nil
}

// handleTerminalRelease 终止终端并将其从客户端终端表中移除。
func (c *Client) handleTerminalRelease(params json.RawMessage) (any, *RPCError) {
	t, rpcErr := c.requireTerminal(params)
	if rpcErr != nil {
		return nil, rpcErr
	}
	killProcessGroup(t.cmd)
	c.mu.Lock()
	delete(c.terminals, t.id)
	c.mu.Unlock()
	return map[string]any{}, nil
}

// terminateTerminals 终止并清理客户端持有的全部终端。
func (c *Client) terminateTerminals() {
	c.mu.Lock()
	terms := make([]*terminal, 0, len(c.terminals))
	for _, t := range c.terminals {
		terms = append(terms, t)
	}
	c.terminals = map[string]*terminal{}
	c.mu.Unlock()
	for _, t := range terms {
		killProcessGroup(t.cmd)
	}
}
