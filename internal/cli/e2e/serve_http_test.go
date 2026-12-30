// E2E：`tnt serve` 的 HTTP 表面。
//
// 路由表、POST 消息触发的一轮、以及 /exit 关停以前只在各自的 helper 里零碎断言过。这里启动真实
// CLI、发真实请求、用 /exit 停掉它——包括那个曾经只是断言 true 的 stub 的端点。
//
// 来源：extensions/cli/e2e/serve-http.test.ts
package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type serveChild struct {
	cmd    *exec.Cmd
	mu     sync.Mutex
	buffer strings.Builder
	done   chan struct{}
	code   int
}

func (c *serveChild) appendOutput(text string) {
	c.mu.Lock()
	c.buffer.WriteString(text)
	c.mu.Unlock()
}

func (c *serveChild) output() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buffer.String()
}

func (c *serveChild) exited() (bool, int) {
	select {
	case <-c.done:
		return true, c.code
	default:
		return false, 0
	}
}

func (c *serveChild) kill() {
	if c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
	}
}

type serveHTTPTest struct {
	t       *testing.T
	context *hostTestContext
	mock    *hostMockLLM
	child   *serveChild
	baseURL string
}

func freePort() int {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	return port
}

func (s *serveHTTPTest) get(path string) (int, any) {
	res, err := http.Get(s.baseURL + path)
	if err != nil {
		return 0, err.Error()
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	var parsed any
	if json.Unmarshal(data, &parsed) == nil {
		return res.StatusCode, parsed
	}
	return res.StatusCode, string(data)
}

func (s *serveHTTPTest) getWithHeader(path string, header map[string]string) (int, any) {
	req, _ := http.NewRequest(http.MethodGet, s.baseURL+path, nil)
	for key, value := range header {
		req.Header.Set(key, value)
	}
	client := &http.Client{Timeout: 5 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return 0, err.Error()
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	var parsed any
	if json.Unmarshal(data, &parsed) == nil {
		return res.StatusCode, parsed
	}
	return res.StatusCode, string(data)
}

func (s *serveHTTPTest) post(path string, payload any) (int, any) {
	if payload == nil {
		payload = map[string]any{}
	}
	encoded, _ := json.Marshal(payload)
	res, err := http.Post(s.baseURL+path, "application/json", bytes.NewReader(encoded))
	if err != nil {
		return 0, err.Error()
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	var parsed any
	if json.Unmarshal(data, &parsed) == nil {
		return res.StatusCode, parsed
	}
	return res.StatusCode, string(data)
}

func (s *serveHTTPTest) waitFor(describe string, probe func() (any, bool), timeout time.Duration) any {
	deadline := time.Now().Add(timeout)
	for {
		if exited, code := s.child.exited(); exited {
			s.t.Fatalf("%s: the server exited early (%d)\n%s", describe, code, s.child.output())
		}
		if value, ok := probe(); ok {
			return value
		}
		if time.Now().After(deadline) {
			s.t.Fatalf("%s: timed out", describe)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// startServe 为每个用例启动一个服务：用例需要的参数（例如 --token 门）都从这里进。
func (s *serveHTTPTest) startServe(extraArgs ...string) {
	port := freePort()
	s.startServeOnPort(port, extraArgs...)
}

func (s *serveHTTPTest) startServeOnPort(port int, extraArgs ...string) {
	s.baseURL = fmt.Sprintf("http://127.0.0.1:%d", port)
	args := []string{"serve", "--config", s.context.configPath, "--port", fmt.Sprintf("%d", port)}
	args = append(args, extraArgs...)
	cmd := exec.Command(s.context.cliPath, args...)
	cmd.Dir = s.context.testDir
	cmd.Env = append(os.Environ(),
		"TNT_TEST=true",
		"HOME="+s.context.testDir,
		"TNT_GLOBAL_DIR="+s.context.globalDir(),
	)
	reader, writer, err := os.Pipe()
	if err != nil {
		panic(err)
	}
	cmd.Stdout = writer
	cmd.Stderr = writer
	child := &serveChild{cmd: cmd, done: make(chan struct{})}
	if err := cmd.Start(); err != nil {
		panic(err)
	}
	writer.Close()
	go func() {
		buf := make([]byte, 4096)
		for {
			n, readErr := reader.Read(buf)
			if n > 0 {
				child.appendOutput(string(buf[:n]))
			}
			if readErr != nil {
				break
			}
		}
		_ = cmd.Wait()
		if cmd.ProcessState != nil {
			child.code = cmd.ProcessState.ExitCode()
		}
		close(child.done)
	}()
	s.child = child
}

func (s *serveHTTPTest) setup(t *testing.T, response string) {
	s.t = t
	s.context = hostCreateContext(t)
	s.mock = hostSetupMockLLM(t, s.context, func(string) string { return response })
	t.Cleanup(func() {
		if s.child != nil {
			s.child.kill()
		}
		s.mock.close()
		s.context.cleanup()
	})
}

func bodyString(body any) string {
	encoded, err := json.Marshal(body)
	if err != nil {
		return fmt.Sprint(body)
	}
	return string(encoded)
}

func bodyField(body any, key string) any {
	if object, ok := body.(map[string]any); ok {
		return object[key]
	}
	return nil
}

func TestE2EServeHTTP(t *testing.T) {
	t.Run("accepts a message, runs the turn, and stops on /exit", func(t *testing.T) {
		suite := &serveHTTPTest{}
		suite.setup(t, "served hello")
		suite.startServe()
		suite.waitFor("GET /state to answer", func() (any, bool) {
			status, body := suite.get("/state")
			return body, status == 200
		}, 20*time.Second)

		status, _ := suite.post("/message", map[string]any{"message": "Say hello"})
		if status != 200 {
			t.Errorf("POST /message status = %d, want 200", status)
		}
		suite.waitFor("the assistant answer to appear in /state", func() (any, bool) {
			_, body := suite.get("/state")
			return body, strings.Contains(bodyString(body), "served hello")
		}, 20*time.Second)
		if len(suite.mock.requestsSnapshot()) == 0 {
			t.Error("mock provider saw no requests")
		}

		// 不在仓库里时路由要说明这点，而不是匿名失败。
		diffStatus, diffBody := suite.get("/diff")
		if diffStatus != 404 {
			t.Errorf("GET /diff status = %d, want 404", diffStatus)
		}
		diffText := fmt.Sprint(bodyField(diffBody, "error"))
		if diffText == "nil" {
			diffText = fmt.Sprint(diffBody)
		}
		if !strings.Contains(diffText, "git") {
			t.Errorf("/diff body = %v, want it to mention git", diffBody)
		}

		exitStatus, _ := suite.post("/exit", nil)
		if exitStatus != 200 {
			t.Errorf("POST /exit status = %d, want 200", exitStatus)
		}
		deadline := time.Now().Add(10 * time.Second)
		for {
			if exited, code := suite.child.exited(); exited {
				if code != 0 {
					t.Errorf("exit code = %d, want 0\n%s", code, suite.child.output())
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("the server did not stop after /exit")
			}
			time.Sleep(50 * time.Millisecond)
		}
	})

	t.Run("answers the two control endpoints it documents", func(t *testing.T) {
		suite := &serveHTTPTest{}
		suite.setup(t, "served hello")
		suite.startServe()
		suite.waitFor("GET /state to answer", func() (any, bool) {
			status, body := suite.get("/state")
			return body, status == 200
		}, 20*time.Second)

		// 空闲时这两个端点宁可拒绝也不假装：没有可暂停的处理，没有可回答的请求。
		pausedStatus, pausedBody := suite.post("/pause", nil)
		if pausedStatus != 200 {
			t.Errorf("POST /pause status = %d, want 200", pausedStatus)
		}
		if success, _ := bodyField(pausedBody, "success").(bool); success {
			t.Error("/pause success = true, want false")
		}
		if !strings.Contains(fmt.Sprint(bodyField(pausedBody, "message")), "No active processing to pause") {
			t.Errorf("/pause body = %v", pausedBody)
		}

		permissionStatus, permissionBody := suite.post("/permission", map[string]any{
			"requestId": "req-none",
			"approved":  true,
		})
		if permissionStatus != 400 {
			t.Errorf("POST /permission status = %d, want 400", permissionStatus)
		}
		if !strings.Contains(fmt.Sprint(bodyField(permissionBody, "error")), "No pending permission request") {
			t.Errorf("/permission body = %v", permissionBody)
		}

		if status, _ := suite.post("/exit", nil); status != 200 {
			t.Errorf("POST /exit status = %d, want 200", status)
		}
	})

	t.Run("reopens the persisted session with --id", func(t *testing.T) {
		suite := &serveHTTPTest{}
		suite.setup(t, "served hello")
		sessionID := "resume-session-46"
		suite.startServe("--id", sessionID)
		suite.waitFor("GET /state to answer", func() (any, bool) {
			status, body := suite.get("/state")
			return body, status == 200
		}, 20*time.Second)

		if status, _ := suite.post("/message", map[string]any{"message": "Remember this turn"}); status != 200 {
			t.Errorf("POST /message status = %d, want 200", status)
		}
		suite.waitFor("the answer to be stored", func() (any, bool) {
			_, body := suite.get("/state")
			return body, strings.Contains(bodyString(body), "served hello")
		}, 20*time.Second)
		if status, _ := suite.post("/exit", nil); status != 200 {
			t.Errorf("POST /exit status = %d, want 200", status)
		}
		<-suite.child.done

		// 同一个 id 的第二次 serve 带着之前的历史回来，而不是空会话。
		suite.startServe("--id", sessionID, "--timeout", "0")
		resumed := suite.waitFor("the resumed state", func() (any, bool) {
			status, body := suite.get("/state")
			if status != 200 {
				return nil, false
			}
			return body, strings.Contains(bodyString(body), "Remember this turn")
		}, 20*time.Second)
		session := bodyField(resumed, "session")
		if sessionIDFromState := bodyField(session, "sessionId"); sessionIDFromState != sessionID {
			t.Errorf("sessionId = %v, want %s", sessionIDFromState, sessionID)
		}
		if !strings.Contains(bodyString(resumed), "served hello") {
			t.Errorf("resumed state = %v, want it to contain served hello", resumed)
		}
		if status, _ := suite.post("/exit", nil); status != 200 {
			t.Errorf("POST /exit status = %d, want 200", status)
		}
	})

	t.Run("offers the remote client command with url and token", func(t *testing.T) {
		context := hostCreateContext(t)
		defer context.cleanup()
		result := context.run([]string{"remote", "--help"}, nil, 60*time.Second)
		output := result.Stdout + "\n" + result.Stderr
		if result.ExitCode != 0 {
			t.Errorf("exit code = %d, want 0", result.ExitCode)
		}
		if !strings.Contains(output, "remote") || !strings.Contains(output, "--token") {
			t.Errorf("output = %q, want remote and --token", output)
		}
	})

	t.Run("prints the session id and keeps serving with --timeout 0", func(t *testing.T) {
		suite := &serveHTTPTest{}
		suite.setup(t, "served hello")
		suite.startServeOnPort(freePort(), "--timeout", "0")

		state := suite.waitFor("GET /state to answer", func() (any, bool) {
			status, body := suite.get("/state")
			return body, status == 200
		}, 20*time.Second)
		sessionID, _ := bodyField(bodyField(state, "session"), "sessionId").(string)
		if sessionID == "" {
			t.Errorf("sessionId = %v, want a string", bodyField(bodyField(state, "session"), "sessionId"))
		}
		suite.waitFor("the banner to print the session id", func() (any, bool) {
			output := suite.child.output()
			return output, strings.Contains(output, sessionID) && strings.Contains(output, "no idle timeout")
		}, 20*time.Second)

		time.Sleep(1500 * time.Millisecond)
		if status, _ := suite.get("/state"); status != 200 {
			t.Errorf("GET /state status = %d, want 200", status)
		}
		if status, _ := suite.post("/exit", nil); status != 200 {
			t.Errorf("POST /exit status = %d, want 200", status)
		}
	})

	t.Run("binds loopback only by default", func(t *testing.T) {
		suite := &serveHTTPTest{}
		suite.setup(t, "served hello")
		suite.startServe()
		suite.waitFor("GET /state to answer", func() (any, bool) {
			status, body := suite.get("/state")
			return body, status == 200
		}, 20*time.Second)

		addresses := nonLoopbackAddresses()
		if len(addresses) == 0 {
			return
		}
		port := strings.TrimPrefix(suite.baseURL, "http://127.0.0.1:")
		reachable := []string{}
		for _, address := range addresses {
			url := fmt.Sprintf("http://%s:%s/state", address, port)
			client := &http.Client{Timeout: 1500 * time.Millisecond}
			res, err := client.Get(url)
			if err == nil {
				res.Body.Close()
				if res.StatusCode == 200 {
					reachable = append(reachable, address)
				}
			}
		}
		if len(reachable) != 0 {
			t.Errorf("reachable non-loopback addresses = %v, want none", reachable)
		}
	})

	t.Run("says nothing is configured instead of exiting on a drained loop", func(t *testing.T) {
		context := hostCreateContext(t)
		defer context.cleanup()
		globalDir := filepath.Join(context.testDir, ".tnt-unconfigured")
		if err := os.MkdirAll(globalDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(globalDir, "settings.json"), []byte(`{"locale":"en"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		port := freePort()
		result := context.run([]string{"serve", "--port", fmt.Sprintf("%d", port)}, map[string]string{
			"TNT_GLOBAL_DIR": globalDir,
			"TNT_API_BASE":   "",
		}, 30*time.Second)
		if result.ExitCode != 1 {
			t.Errorf("exit code = %d, want 1", result.ExitCode)
		}
		output := strings.TrimSpace(result.Stdout + "\n" + result.Stderr)
		if len(output) == 0 {
			t.Error("output is empty, want a message naming what is missing")
		}
	})

	t.Run("reports a bind it cannot make instead of exiting silently", func(t *testing.T) {
		context := hostCreateContext(t)
		defer context.cleanup()
		globalDir := context.globalDir()
		if err := os.MkdirAll(globalDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(globalDir, "settings.json"), []byte(`{"locale":"en"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		mock := hostSetupMockLLM(t, context, func(string) string { return "served hello" })
		defer mock.close()
		port := freePort()
		result := context.run([]string{
			"serve",
			"--config", context.configPath,
			"--port", fmt.Sprintf("%d", port),
			// token 检查在 bind 之前，带上 token 才能走到这里要钉的 bind 失败。
			"--token", "s3cret",
			"--host", "203.0.113.7",
		}, nil, 30*time.Second)
		if result.ExitCode != 1 {
			t.Errorf("exit code = %d, want 1", result.ExitCode)
		}
		output := result.Stdout + "\n" + result.Stderr
		want := fmt.Sprintf("could not bind to 203.0.113.7:%d", port)
		if !strings.Contains(output, want) {
			t.Errorf("output = %q, want it to contain %q", output, want)
		}
	})

	t.Run("refuses a non-loopback bind that carries no token", func(t *testing.T) {
		context := hostCreateContext(t)
		defer context.cleanup()
		mock := hostSetupMockLLM(t, context, func(string) string { return "served hello" })
		defer mock.close()
		port := freePort()
		result := context.run([]string{
			"serve",
			"--config", context.configPath,
			"--port", fmt.Sprintf("%d", port),
			"--host", "0.0.0.0",
		}, nil, 30*time.Second)
		if result.ExitCode != 1 {
			t.Errorf("exit code = %d, want 1", result.ExitCode)
		}
		output := result.Stdout + "\n" + result.Stderr
		if !strings.Contains(output, "TNT_SERVE_TOKEN") {
			t.Errorf("output = %q, want it to mention TNT_SERVE_TOKEN", output)
		}
	})

	t.Run("gates every request once a token is set, on loopback and beyond", func(t *testing.T) {
		addresses := nonLoopbackAddresses()
		if len(addresses) == 0 {
			return
		}
		suite := &serveHTTPTest{}
		suite.setup(t, "served hello")
		suite.startServe("--host", "0.0.0.0", "--token", "s3cret")

		suite.waitFor("GET /state to answer with the gate's 401", func() (any, bool) {
			status, body := suite.get("/state")
			return body, status == 401
		}, 20*time.Second)
		if status, _ := suite.get("/state"); status != 401 {
			t.Errorf("GET /state status = %d, want 401", status)
		}

		port := strings.TrimPrefix(suite.baseURL, "http://127.0.0.1:")
		exposed := []int{}
		for _, address := range addresses {
			url := fmt.Sprintf("http://%s:%s/state", address, port)
			client := &http.Client{Timeout: 1500 * time.Millisecond}
			res, err := client.Get(url)
			if err != nil {
				exposed = append(exposed, 0)
				continue
			}
			res.Body.Close()
			exposed = append(exposed, res.StatusCode)
		}
		has401 := false
		for _, status := range exposed {
			if status == 401 {
				has401 = true
			}
		}
		if !has401 {
			t.Errorf("exposed statuses = %v, want one 401", exposed)
		}

		if status, _ := suite.getWithHeader("/state", map[string]string{"Authorization": "Bearer s3cret"}); status != 200 {
			t.Errorf("bearer GET /state status = %d, want 200", status)
		}
		if status, _ := suite.get("/state?token=s3cret"); status != 200 {
			t.Errorf("query token GET /state status = %d, want 200", status)
		}
	})
}

func nonLoopbackAddresses() []string {
	addresses := []string{}
	interfaces, err := net.Interfaces()
	if err != nil {
		return addresses
	}
	for _, iface := range interfaces {
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch value := addr.(type) {
			case *net.IPNet:
				ip = value.IP
			case *net.IPAddr:
				ip = value.IP
			}
			if ip == nil || ip.To4() == nil || ip.IsLoopback() {
				continue
			}
			addresses = append(addresses, ip.String())
		}
	}
	return addresses
}
