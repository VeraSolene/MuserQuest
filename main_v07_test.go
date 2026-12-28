package main

// v0.7: monitor (status removed), email callback, Codex app-server
// enhanced mode with exec fallback, project hard isolation.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestMonitorOnceAndStatusRemoved(t *testing.T) {
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "MyApp")
	if out, code := runCLI(t, env, "init", project, "--agent", "codex"); code != 0 {
		t.Fatalf("init code=%d out=%s", code, out)
	}
	out, code := runCLI(t, env, "monitor", project, "--once")
	if code != 0 || !strings.Contains(out, "queue: 0") || !strings.Contains(out, "running: 0") {
		t.Fatalf("monitor --once code=%d out=%s", code, out)
	}
	// Old status entry is gone (service status remains a subcommand).
	out, code = runCLI(t, env, "status", project)
	if code == 0 || !strings.Contains(out, "未知命令") {
		t.Fatalf("status must be removed: code=%d out=%s", code, out)
	}
	out, code = runCLI(t, env, "--help")
	if code != 0 || !strings.Contains(out, "monitor") || !strings.Contains(out, "callback") {
		t.Fatalf("help must list monitor/callback: %s", out)
	}
}

// fakeSMTPServer captures one message; returns host/port and a getter.
func fakeSMTPServer(t *testing.T) (string, int, func() string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	captured := make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		fmt.Fprintf(conn, "220 fake ESMTP\r\n")
		var data strings.Builder
		inData := false
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				break
			}
			trimmed := strings.TrimRight(line, "\r\n")
			if inData {
				if trimmed == "." {
					inData = false
					fmt.Fprintf(conn, "250 OK queued\r\n")
					captured <- data.String()
					continue
				}
				data.WriteString(line)
				continue
			}
			switch {
			case strings.HasPrefix(trimmed, "EHLO"), strings.HasPrefix(trimmed, "HELO"):
				fmt.Fprintf(conn, "250-fake\r\n250 AUTH PLAIN\r\n")
			case strings.HasPrefix(trimmed, "AUTH"):
				fmt.Fprintf(conn, "235 OK\r\n")
			case strings.HasPrefix(trimmed, "MAIL"), strings.HasPrefix(trimmed, "RCPT"),
				strings.HasPrefix(trimmed, "RSET"):
				fmt.Fprintf(conn, "250 OK\r\n")
			case trimmed == "DATA":
				inData = true
				fmt.Fprintf(conn, "354 go ahead\r\n")
			case trimmed == "QUIT":
				fmt.Fprintf(conn, "221 bye\r\n")
				return
			default:
				fmt.Fprintf(conn, "250 OK\r\n")
			}
		}
	}()
	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portStr)
	return host, port, func() string {
		select {
		case msg := <-captured:
			return msg
		case <-time.After(10 * time.Second):
			t.Fatal("fake SMTP captured nothing")
			return ""
		}
	}
}

func TestCallbackEmailContainsTokenNotPassword(t *testing.T) {
	host, port, captured := fakeSMTPServer(t)
	cfg := callbackConfig{
		Enabled: true, To: "muserquest@muse.ai",
		SMTPHost: host, SMTPPort: port,
		SMTPUser: "user@gmail.com", SMTPPassword: "app-secret-123",
	}
	token := newCallbackToken()
	if len(token) != 64 {
		t.Fatalf("token length %d", len(token))
	}
	task := jsonMap{"id": "t1", "callback_token": token}
	result := taskResult{
		ID: "t1", Title: "demo", Agent: "codex", Model: "m", Effort: "low",
		Status: "needs_review", Branch: "muserquest/t1-demo",
		ChangedFiles: []string{"a.go"}, DiffStat: " a.go | 1 +",
	}
	subject, body := buildCallbackEmail("/tmp/proj", task, result)
	if subject != "[MuserQuest] t1 needs_review" {
		t.Fatalf("subject %q", subject)
	}
	if err := sendCallbackMail(cfg, subject, body); err != nil {
		t.Fatalf("send: %v", err)
	}
	msg := captured()
	for _, want := range []string{"[MuserQuest] t1 needs_review", token, "/tmp/proj", "a.go"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("email missing %q:\n%s", want, msg)
		}
	}
	if strings.Contains(msg, "app-secret-123") {
		t.Fatal("SMTP password leaked into email")
	}
}

func TestCallbackSetupConfigPermissionsAndMasking(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	env := append(testEnv(t), "MUSERQUEST_HOME="+home, "MUSERQUEST_SMTP_PASSWORD=app-secret-123")
	out, code := runCLI(t, env, "callback", "setup",
		"--to", "muserquest@muse.ai", "--smtp-user", "user@gmail.com")
	if code != 0 || !strings.Contains(out, "已保存") {
		t.Fatalf("callback setup code=%d out=%s", code, out)
	}
	if strings.Contains(out, "app-secret-123") {
		t.Fatal("password echoed by setup")
	}
	cfgPath := filepath.Join(home, "config.json")
	if runtime.GOOS != "windows" {
		info, err := os.Stat(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("config perm %o want 600", info.Mode().Perm())
		}
	}
	out, code = runCLI(t, env, "callback", "status")
	if code != 0 || !strings.Contains(out, "muserquest@muse.ai") ||
		!strings.Contains(out, "密码 已填写") || strings.Contains(out, "app-secret-123") {
		t.Fatalf("callback status code=%d out=%s", code, out)
	}
}

func TestCallbackFailureDoesNotAffectResult(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake worker uses sh")
	}
	home := filepath.Join(t.TempDir(), "home")
	env := append(testEnv(t), "MUSERQUEST_HOME="+home)
	// Point callback at a closed port: sending must fail quietly.
	_ = os.MkdirAll(home, 0o755)
	cfg := jsonMap{"callback": jsonMap{
		"enabled": true, "to": "muserquest@muse.ai",
		"smtp_host": "127.0.0.1", "smtp_port": 1,
		"smtp_user": "user@gmail.com", "smtp_password": "app-secret-123",
	}}
	if err := writeJSON(filepath.Join(home, "config.json"), cfg); err != nil {
		t.Fatal(err)
	}
	project := initFakeProject(t, env, "echo hi > HELLO.md")
	id := enqueueFake(t, env, project, "callback fail task")
	// Enqueue must have stored a one-time token in the task record.
	queued, _ := readJSON(filepath.Join(project, ".muserquest", "queue", id+".json"), nil).(jsonMap)
	if getString(queued, "callback_token", "") == "" {
		t.Fatal("callback token not stored at enqueue")
	}
	out, code := runCLI(t, env, "run-once", project)
	if code != 0 {
		t.Fatalf("run-once must succeed despite callback failure: code=%d out=%s", code, out)
	}
	var result taskResult
	if err := json.Unmarshal([]byte(out[strings.Index(out, "{"):]), &result); err != nil {
		t.Fatalf("result JSON: %v\n%s", err, out)
	}
	if result.Status != "needs_review" {
		t.Fatalf("status=%s", result.Status)
	}
	logData, _ := os.ReadFile(result.Log)
	if !strings.Contains(string(logData), "callback email failed") {
		t.Fatalf("callback failure not logged:\n%s", logData)
	}
	if strings.Contains(string(logData), "app-secret-123") {
		t.Fatal("SMTP password leaked into task log")
	}
}

func TestCallbackUnconfiguredSkips(t *testing.T) {
	t.Setenv("MUSERQUEST_HOME", filepath.Join(t.TempDir(), "home"))
	// Must be a silent no-op (no panic, no error path).
	notifyCallback(t.TempDir(), jsonMap{"id": "x"},
		taskResult{ID: "x", Status: "needs_review"})
	if loadCallbackConfig().configured() {
		t.Fatal("empty config must not be configured")
	}
}

// fakeCodexScript speaks just enough app-server JSON-RPC, or fails it.
func fakeCodexScript(t *testing.T, appServerOK bool) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake codex uses sh")
	}
	var body string
	if appServerOK {
		body = `#!/bin/sh
if [ "$1" = "app-server" ]; then
  while IFS= read -r line; do
    case "$line" in
      *'"method":"initialize"'*) echo '{"id":1,"result":{}}' ;;
      *'"method":"thread/start"'*) echo '{"id":2,"result":{"thread":{"id":"th1"}}}' ;;
      *'"method":"turn/start"'*)
        echo '{"id":3,"result":{"turn":{"id":"tu1","status":"inProgress"}}}'
        echo '{"method":"thread/tokenUsage/updated","params":{"threadId":"th1","tokenUsage":{"total":{"totalTokens":1234,"inputTokens":1000,"outputTokens":234}}}}'
        echo '{"method":"turn/diff/updated","params":{"diff":"diff --git a/HELLO.md b/HELLO.md"}}'
        echo 'hello from app-server' > HELLO.md
        echo '{"method":"item/agentMessage/delta","params":{"delta":"done via app-server"}}'
        echo '{"method":"turn/completed","params":{"turn":{"id":"tu1","status":"completed"}}}'
        ;;
    esac
  done
  exit 0
fi
echo "exec path should not run" >&2
exit 9
`
	} else {
		body = `#!/bin/sh
if [ "$1" = "app-server" ]; then
  echo "app-server unsupported" >&2
  exit 1
fi
# exec fallback: prompt on stdin, create the file
cat > /dev/null
echo 'hello from exec' > HELLO.md
echo 'tokens used: 777'
exit 0
`
	}
	path := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCodexAppServerFakeProtocol(t *testing.T) {
	script := fakeCodexScript(t, true)
	worktree := t.TempDir()
	var logBuf strings.Builder
	res := runCodexAppServer(script, worktree, "do it", "gpt-6.2-sol", "low",
		30*time.Second, &logBuf, nil, func() bool { return false })
	if !res.started || res.code != 0 {
		t.Fatalf("app-server result: %+v log=%s", res, logBuf.String())
	}
	if res.tokenTotal == nil || *res.tokenTotal != 1234 ||
		res.tokenInput == nil || *res.tokenInput != 1000 ||
		res.tokenOutput == nil || *res.tokenOutput != 234 {
		t.Fatalf("tokens: in=%v out=%v total=%v", res.tokenInput, res.tokenOutput, res.tokenTotal)
	}
	if !strings.Contains(res.diff, "HELLO.md") {
		t.Fatalf("diff not captured: %q", res.diff)
	}
	if !strings.Contains(res.output, "done via app-server") {
		t.Fatalf("output: %q", res.output)
	}
	if !fileExists(filepath.Join(worktree, "HELLO.md")) {
		t.Fatal("worker file not created")
	}
}

func TestCodexAppServerFallbackToExec(t *testing.T) {
	script := fakeCodexScript(t, false)
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "MyApp")
	if out, code := runCLI(t, env, "init", project, "--agent", "codex"); code != 0 {
		t.Fatalf("init code=%d out=%s", code, out)
	}
	cfgPath := filepath.Join(project, ".muserquest", "config.json")
	cfg, _ := readJSON(cfgPath, jsonMap{}).(jsonMap)
	cfg["agent_commands"] = jsonMap{"codex": []any{script, "exec", "-m", "{model}", "-"}}
	if err := writeJSON(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	out, code := runCLI(t, env, "enqueue", project, "--title", "fallback task",
		"--prompt", "create HELLO.md", "--agent", "codex",
		"--accept", "test -f HELLO.md")
	if code != 0 {
		t.Fatalf("enqueue code=%d out=%s", code, out)
	}
	out, code = runCLI(t, env, "run-once", project)
	if code != 0 {
		t.Fatalf("run-once code=%d out=%s", code, out)
	}
	var result taskResult
	if err := json.Unmarshal([]byte(out[strings.Index(out, "{"):]), &result); err != nil {
		t.Fatalf("result JSON: %v\n%s", err, out)
	}
	if result.Status != "needs_review" {
		t.Fatalf("status=%s err=%s", result.Status, result.Error)
	}
	if result.TokenTotal == nil || *result.TokenTotal != 777 {
		t.Fatalf("exec token parse after fallback: %v", result.TokenTotal)
	}
	logData, _ := os.ReadFile(result.Log)
	if !strings.Contains(string(logData), "falling back to exec") {
		t.Fatalf("fallback not logged:\n%s", logData)
	}
}

func TestProjectHardIsolation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake worker uses sh")
	}
	env := testEnv(t)
	projA := initFakeProject(t, env, "echo A > A.txt")
	projB := initFakeProject(t, env, "echo B > B.txt")
	// Same task id in both projects must not collide.
	for _, proj := range []string{projA, projB} {
		taskFile := filepath.Join(t.TempDir(), "task.json")
		task := jsonMap{
			"id": "same-id", "title": "iso", "prompt": "do it",
			"agent": "fake", "model": "fake-1",
		}
		if err := writeJSON(taskFile, task); err != nil {
			t.Fatal(err)
		}
		if out, code := runCLI(t, env, "enqueue", proj, "--task-file", taskFile); code != 0 {
			t.Fatalf("enqueue %s code=%d out=%s", proj, code, out)
		}
	}
	if out, code := runCLI(t, env, "run-once", projA); code != 0 {
		t.Fatalf("run-once A code=%d out=%s", code, out)
	}
	// B untouched: still queued, no result, no worktree.
	if !fileExists(filepath.Join(projB, ".muserquest", "queue", "same-id.json")) {
		t.Fatal("project B queue was touched by project A run")
	}
	if fileExists(filepath.Join(projB, ".muserquest", "results", "same-id.json")) {
		t.Fatal("project B got a result from project A")
	}
	dataA, ok := loadResultMap(projA, "same-id")
	if !ok || getString(dataA, "status", "") != "needs_review" {
		t.Fatalf("project A result: %v", dataA)
	}
	changed, _ := toStringSlice(dataA["changed_files"])
	if len(changed) != 1 || changed[0] != "A.txt" {
		t.Fatalf("project A changed files leaked: %v", changed)
	}
}

func TestInitIgnoresCwdTemplates(t *testing.T) {
	env := testEnv(t)
	cwd := t.TempDir()
	_ = os.MkdirAll(filepath.Join(cwd, "templates"), 0o755)
	_ = os.WriteFile(filepath.Join(cwd, "templates", "AGENTS.md"),
		[]byte("POISONED TEMPLATE FROM CWD"), 0o644)
	project := filepath.Join(t.TempDir(), "MyApp")
	cmd := exec.Command(testBinary, "init", project, "--agent", "codex")
	cmd.Env = env
	cmd.Dir = cwd
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("init: %v %s", err, out)
	}
	agents, _ := os.ReadFile(filepath.Join(project, "AGENTS.md"))
	if strings.Contains(string(agents), "POISONED") {
		t.Fatal("init used templates from cwd (cross-project contamination)")
	}
}
