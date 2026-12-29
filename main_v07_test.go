package main

// v0.7 regression tests: monitor replaces status, project hard isolation,
// Codex app-server (with safe exec fallback), and the email callback with
// a persisted one-time verification token.

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestMonitorOnceAndStatusRemoved(t *testing.T) {
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "MyApp")
	if out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol"); code != 0 {
		t.Fatalf("init code=%d out=%s", code, out)
	}
	out, code := runCLI(t, env, "monitor", project, "--once")
	if code != 0 || !strings.Contains(out, "queue: 0") || !strings.Contains(out, "running: 0") {
		t.Fatalf("monitor --once code=%d out=%s", code, out)
	}
	// The old top-level status command is removed; "service status" stays.
	out, code = runCLI(t, env, "status", project)
	if code == 0 || !strings.Contains(out, "未知命令") {
		t.Fatalf("status must be removed: code=%d out=%s", code, out)
	}
	out, code = runCLI(t, env, "--help")
	if code != 0 || !strings.Contains(out, "monitor") || !strings.Contains(out, "callback") ||
		strings.Contains(out, "service,status") {
		t.Fatalf("help command list: %s", out)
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
		_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
		r := bufio.NewReader(conn)
		fmt.Fprintf(conn, "220 fake ESMTP\r\n")
		var data strings.Builder
		inData := false
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			trimmed := strings.TrimRight(line, "\r\n")
			if inData {
				if trimmed == "." {
					inData = false
					fmt.Fprintf(conn, "250 OK queued\r\n")
					select {
					case captured <- data.String():
					default:
					}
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

func decodedMailBody(t *testing.T, raw string) string {
	t.Helper()
	parts := strings.SplitN(strings.ReplaceAll(raw, "\r\n", "\n"), "\n\n", 2)
	if len(parts) != 2 {
		t.Fatalf("mail has no header/body separator:\n%s", raw)
	}
	body := strings.Join(strings.Fields(parts[1]), "")
	decoded, err := base64.StdEncoding.DecodeString(body)
	if err != nil {
		t.Fatalf("decode base64 body: %v\n%s", err, raw)
	}
	return string(decoded)
}

func routeSafeMailBlock(t *testing.T, body string) string {
	t.Helper()
	const begin = "----- BEGIN MUSERQUEST ROUTE-SAFE -----"
	start := strings.Index(body, begin)
	if start < 0 {
		t.Fatalf("route-safe block missing:\n%s", body)
	}
	const end = "----- END MUSERQUEST ROUTE-SAFE -----"
	stop := strings.Index(body[start:], end)
	if stop < 0 {
		t.Fatalf("route-safe block end marker missing:\n%s", body)
	}
	return body[start : start+stop+len(end)]
}

func TestCallbackEmailContainsTokenAndRecordNotPassword(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake worker uses sh")
	}
	host, port, captured := fakeSMTPServer(t)
	env := append(testEnv(t), "MUSERQUEST_SMTP_PASSWORD=app-secret-123")
	if out, code := runCLI(t, env, "callback", "setup",
		"--to", "muserquest@muse.example",
		"--smtp-user", "user@gmail.example",
		"--smtp-host", host,
		"--smtp-port", strconv.Itoa(port)); code != 0 {
		t.Fatalf("callback setup code=%d out=%s", code, out)
	}
	project := initFakeProject(t, env, "echo hello > HELLO.md")
	id := enqueueFake(t, env, project, "callback task")
	queued, ok := readJSON(filepath.Join(project, ".muserquest", "queue", id+".json"), nil).(jsonMap)
	if !ok {
		t.Fatal("queued task missing")
	}
	token := getString(queued, "callback_token", "")
	if len(token) != 64 {
		t.Fatalf("one-time token length=%d, want 64 hex chars", len(token))
	}
	out, code := runCLI(t, env, "run-once", project)
	if code != 0 {
		t.Fatalf("run-once code=%d out=%s", code, out)
	}
	raw := captured()
	body := decodedMailBody(t, raw)
	for _, want := range []string{id, token, project, "HELLO.md", "发件地址：user@gmail.example"} {
		if !strings.Contains(body, want) {
			t.Fatalf("email body missing %q:\n%s", want, body)
		}
	}
	for _, forbidden := range []string{"app-secret-123", "smtp_password"} {
		if strings.Contains(raw, forbidden) || strings.Contains(body, forbidden) {
			t.Fatalf("SMTP secret leaked into email: %q", forbidden)
		}
	}
	block := routeSafeMailBlock(t, body)
	if strings.Contains(block, token) || strings.Contains(block, "一次性令牌") {
		t.Fatalf("token leaked into route-safe block:\n%s", block)
	}
	for _, forbidden := range []string{"HELLO.md", "tokens used", "审查指令"} {
		if strings.Contains(block, forbidden) {
			t.Fatalf("review or diff material %q leaked into route-safe block:\n%s", forbidden, block)
		}
	}
	for _, want := range []string{id, project, "状态：needs_review", "状态文件：", "审查包："} {
		if !strings.Contains(block, want) {
			t.Fatalf("route-safe block missing %q:\n%s", want, block)
		}
	}
	recordPath := callbackRecordPath(project, id)
	record, ok := readJSON(recordPath, nil).(jsonMap)
	if !ok || getString(record, "token", "") != token || getString(record, "task_id", "") != id {
		t.Fatalf("callback record: %v at %s", record, recordPath)
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(recordPath); err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("callback record permissions: err=%v mode=%v", err, info)
		}
	}
	// The persisted record supports the second verification factor.
	if out, code := runCLI(t, env, "callback", "verify", project, id, "--token", token); code != 0 ||
		!strings.Contains(out, "核验通过") {
		t.Fatalf("verify valid token code=%d out=%s", code, out)
	}
	if out, code := runCLI(t, env, "callback", "verify", project, id, "--token", token); code == 0 ||
		!strings.Contains(out, "已经使用过") {
		t.Fatalf("one-time token must not verify twice: code=%d out=%s", code, out)
	}
	if out, code := runCLI(t, env, "callback", "verify", project, id, "--token", strings.Repeat("0", 64)); code == 0 {
		t.Fatalf("wrong token must fail: %s", out)
	}
}

func TestCallbackBlockedSendsRouteSafeEmailWithoutToken(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake worker uses sh")
	}
	host, port, captured := fakeSMTPServer(t)
	env := append(testEnv(t), "MUSERQUEST_SMTP_PASSWORD=app-secret-123")
	if out, code := runCLI(t, env, "callback", "setup",
		"--to", "muserquest@muse.example",
		"--smtp-user", "user@gmail.example",
		"--smtp-host", host,
		"--smtp-port", strconv.Itoa(port)); code != 0 {
		t.Fatalf("callback setup code=%d out=%s", code, out)
	}
	project := initFakeProject(t, env, "echo blocked > BLOCKED.md")
	id := enqueueFake(t, env, project, "blocked task", "--depends-on", "DEP-NOT-MERGED")
	queuePath := filepath.Join(project, ".muserquest", "queue", id+".json")
	task, ok := readJSON(queuePath, nil).(jsonMap)
	if !ok {
		t.Fatal("queued task missing")
	}
	token := getString(task, "callback_token", "")
	if token == "" {
		t.Fatal("queued task missing callback token")
	}
	markBlocked(project, queuePath, task, "DEP-NOT-MERGED")
	body := decodedMailBody(t, captured())
	if strings.Contains(body, token) || strings.Contains(body, "一次性令牌") ||
		strings.Contains(body, "审查指令") {
		t.Fatalf("blocked notification leaked token or review material:\n%s", body)
	}
	block := routeSafeMailBlock(t, body)
	for _, want := range []string{id, project, "状态：blocked", "blocked_reason", "状态文件："} {
		if !strings.Contains(block, want) {
			t.Fatalf("blocked route-safe block missing %q:\n%s", want, block)
		}
	}
	if fileExists(callbackRecordPath(project, id)) {
		t.Fatal("route-only blocked notification must not create a token verification record")
	}
}

func TestCallbackSetupConfigPermissionsAndMasking(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	env := append(testEnv(t), "MUSERQUEST_HOME="+home, "MUSERQUEST_SMTP_PASSWORD=app-secret-123")
	out, code := runCLI(t, env, "callback", "setup",
		"--to", "muserquest@muse.example", "--smtp-user", "user@gmail.example")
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
	if code != 0 || !strings.Contains(out, "muserquest@muse.example") ||
		!strings.Contains(out, "密码 已填写") || strings.Contains(out, "app-secret-123") {
		t.Fatalf("callback status code=%d out=%s", code, out)
	}
}

func TestCallbackFailureDoesNotAffectResult(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake worker uses sh")
	}
	env := append(testEnv(t), "MUSERQUEST_SMTP_PASSWORD=app-secret-123")
	if out, code := runCLI(t, env, "callback", "setup",
		"--to", "muserquest@muse.example",
		"--smtp-user", "user@gmail.example",
		"--smtp-host", "127.0.0.1",
		"--smtp-port", "1"); code != 0 {
		t.Fatalf("callback setup code=%d out=%s", code, out)
	}
	project := initFakeProject(t, env, "echo hi > HELLO.md")
	id := enqueueFake(t, env, project, "callback fail task")
	out, code := runCLI(t, env, "run-once", project)
	if code != 0 {
		t.Fatalf("run-once must succeed despite callback failure: code=%d out=%s", code, out)
	}
	data, ok := loadResultMap(project, id)
	if !ok || getString(data, "status", "") != "needs_review" {
		t.Fatalf("result changed by callback failure: %v", data)
	}
	logData, _ := os.ReadFile(filepath.Join(project, ".muserquest", "logs", id+".log"))
	if !strings.Contains(string(logData), "callback email failed") {
		t.Fatalf("callback failure not logged:\n%s", logData)
	}
	if strings.Contains(string(logData), "app-secret-123") {
		t.Fatal("SMTP password leaked into task log")
	}
}

func initCodexScriptProject(t *testing.T, env []string, script string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake worker uses sh")
	}
	project := filepath.Join(t.TempDir(), "CodexApp")
	if out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol"); code != 0 {
		t.Fatalf("init code=%d out=%s", code, out)
	}
	cfgPath := filepath.Join(project, ".muserquest", "config.json")
	cfg, _ := readJSON(cfgPath, jsonMap{}).(jsonMap)
	cfg["agent_commands"] = jsonMap{"codex": []any{script, "exec", "-m", "{model}", "-"}}
	cfg["worker_sandbox"] = "off"
	if err := writeJSON(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	return project
}

func enqueueCodexTask(t *testing.T, env []string, project, title string) string {
	t.Helper()
	out, code := runCLI(t, env, "enqueue", project,
		"--title", title, "--prompt", "create HELLO.md",
		"--agent", "codex", "--accept", "test -f HELLO.md")
	if code != 0 {
		t.Fatalf("enqueue code=%d out=%s", code, out)
	}
	queued := listTaskFiles(filepath.Join(project, ".muserquest", "queue"))
	if len(queued) == 0 {
		t.Fatalf("no queued task after enqueue: %s", out)
	}
	return strings.TrimSuffix(filepath.Base(queued[len(queued)-1]), ".json")
}

func runCodexTask(t *testing.T, env []string, project, title string) (taskResult, string) {
	t.Helper()
	id := enqueueCodexTask(t, env, project, title)
	out, _ := runCLI(t, env, "run-once", project)
	idx := strings.Index(out, "{")
	if idx < 0 {
		t.Fatalf("no result JSON in run-once output:\n%s", out)
	}
	var result taskResult
	if err := json.Unmarshal([]byte(out[idx:]), &result); err != nil {
		t.Fatalf("result JSON: %v\n%s", err, out)
	}
	logData, _ := os.ReadFile(filepath.Join(project, ".muserquest", "logs", id+".log"))
	return result, string(logData)
}

func fakeCodexScript(t *testing.T, mode string) string {
	t.Helper()
	var body string
	switch mode {
	case "ok":
		body = `#!/bin/sh
if [ "$1" = "app-server" ]; then
  while IFS= read -r line; do
    case "$line" in
      *'"method":"initialize"'*) echo '{"id":1,"result":{}}' ;;
      *'"method":"thread/start"'*) echo '{"id":2,"result":{"thread":{"id":"th1"}}}' ;;
      *'"method":"turn/start"'*)
        echo '{"id":3,"result":{"turn":{"id":"tu1","status":"inProgress"}}}'
        echo '{"method":"turn/started","params":{"threadId":"th1","turnId":"tu1"}}'
        echo '{"method":"item/started","params":{"threadId":"th1","turnId":"tu1","item":{"id":"i1","type":"commandExecution","command":"echo hello","status":"inProgress"}}}'
        echo '{"method":"item/completed","params":{"threadId":"th1","turnId":"tu1","item":{"id":"i1","type":"commandExecution","command":"echo hello","status":"completed","exitCode":0,"durationMs":12}}}'
        echo '{"method":"item/started","params":{"threadId":"th1","turnId":"tu1","item":{"id":"i2","type":"fileChange","changes":[{"path":"HELLO.md","kind":{"type":"add"}}],"status":"inProgress"}}}'
        echo 'hello from app-server' > HELLO.md
        echo '{"method":"item/completed","params":{"threadId":"th1","turnId":"tu1","item":{"id":"i2","type":"fileChange","changes":[{"path":"HELLO.md","kind":{"type":"add"}}],"status":"completed"}}}'
        echo '{"method":"thread/tokenUsage/updated","params":{"threadId":"th1","turnId":"tu1","tokenUsage":{"total":{"totalTokens":500,"inputTokens":400,"outputTokens":100}}}}'
        echo '{"method":"thread/tokenUsage/updated","params":{"threadId":"th1","turnId":"tu1","tokenUsage":{"total":{"totalTokens":1234,"inputTokens":1000,"outputTokens":234}}}}'
        echo '{"method":"turn/diff/updated","params":{"threadId":"th1","turnId":"tu1","diff":"diff --git a/HELLO.md b/HELLO.md"}}'
        echo '{"method":"item/agentMessage/delta","params":{"threadId":"th1","turnId":"tu1","itemId":"i3","delta":"done via app-server"}}'
        echo '{"method":"turn/completed","params":{"threadId":"th1","turn":{"id":"tu1","status":"completed"}}}'
        ;;
    esac
  done
  exit 0
fi
echo "exec path should not run" >&2
echo ran > EXEC_RAN
exit 9
`
	case "fallback":
		body = `#!/bin/sh
if [ "$1" = "app-server" ]; then
  echo "app-server unsupported" >&2
  exit 1
fi
cat > /dev/null
echo 'hello from exec' > HELLO.md
echo 'tokens used: 777'
exit 0
`
	case "midfail":
		body = `#!/bin/sh
if [ "$1" = "app-server" ]; then
  while IFS= read -r line; do
    case "$line" in
      *'"method":"initialize"'*) echo '{"id":1,"result":{}}' ;;
      *'"method":"thread/start"'*) echo '{"id":2,"result":{"thread":{"id":"th1"}}}' ;;
      *'"method":"turn/start"'*)
        echo '{"id":3,"result":{"turn":{"id":"tu1","status":"inProgress"}}}'
        echo '{"method":"turn/started","params":{"threadId":"th1","turnId":"tu1"}}'
        exit 1
        ;;
    esac
  done
  exit 1
fi
echo ran > EXEC_RAN
exit 9
`
	default:
		t.Fatalf("unknown fake codex mode %q", mode)
	}
	path := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCodexAppServerPreferredAndEvents(t *testing.T) {
	env := testEnv(t)
	project := initCodexScriptProject(t, env, fakeCodexScript(t, "ok"))
	result, logData := runCodexTask(t, env, project, "app-server task")
	if result.Status != "needs_review" {
		t.Fatalf("status=%s error=%s log=%s", result.Status, result.Error, logData)
	}
	if result.TokenTotal == nil || *result.TokenTotal != 1234 ||
		result.TokenInput == nil || *result.TokenInput != 1000 ||
		result.TokenOutput == nil || *result.TokenOutput != 234 {
		t.Fatalf("latest app-server usage not recorded: in=%v out=%v total=%v",
			result.TokenInput, result.TokenOutput, result.TokenTotal)
	}
	if !strings.Contains(logData, "[activity] command started: echo hello") ||
		!strings.Contains(logData, "[activity] file change completed") ||
		!strings.Contains(logData, "[usage] tokens so far: total=1234") {
		t.Fatalf("app-server events missing from log:\n%s", logData)
	}
	if strings.Contains(logData, "falling back to exec") {
		t.Fatalf("successful app-server must not fall back:\n%s", logData)
	}
}

func TestCodexAppServerFallsBackToExecBeforeTurn(t *testing.T) {
	env := testEnv(t)
	project := initCodexScriptProject(t, env, fakeCodexScript(t, "fallback"))
	result, logData := runCodexTask(t, env, project, "fallback task")
	if result.Status != "needs_review" {
		t.Fatalf("status=%s error=%s log=%s", result.Status, result.Error, logData)
	}
	if result.TokenTotal == nil || *result.TokenTotal != 777 {
		t.Fatalf("exec token parse after fallback: %v", result.TokenTotal)
	}
	if !strings.Contains(logData, "falling back to exec") {
		t.Fatalf("fallback not logged:\n%s", logData)
	}
}

func TestCodexAppServerNeverFallsBackAfterTurnStarted(t *testing.T) {
	env := testEnv(t)
	project := initCodexScriptProject(t, env, fakeCodexScript(t, "midfail"))
	result, logData := runCodexTask(t, env, project, "mid-turn failure")
	if result.Status != "failed" {
		t.Fatalf("status=%s, want failed; error=%s log=%s", result.Status, result.Error, logData)
	}
	if strings.Contains(logData, "falling back to exec") {
		t.Fatalf("must not fall back after turn started:\n%s", logData)
	}
	if fileExists(filepath.Join(result.Worktree, "EXEC_RAN")) {
		t.Fatal("exec fallback ran after the app-server turn had started")
	}
}

func TestProjectHardIsolation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake worker uses sh")
	}
	env := testEnv(t)
	projA := initFakeProject(t, env, "echo A > A.txt")
	projB := initFakeProject(t, env, "echo B > B.txt")
	// Same task id in both projects must not collide, including callback
	// records and logs.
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
	if !fileExists(filepath.Join(projB, ".muserquest", "queue", "same-id.json")) {
		t.Fatal("project B queue was touched by project A run")
	}
	if fileExists(filepath.Join(projB, ".muserquest", "results", "same-id.json")) {
		t.Fatal("project B got a result from project A")
	}
	if fileExists(filepath.Join(projB, ".muserquest", "logs", "same-id.log")) {
		t.Fatal("project B got a log from project A")
	}
	dataA, ok := loadResultMap(projA, "same-id")
	if !ok || getString(dataA, "status", "") != "needs_review" {
		t.Fatalf("project A result: %v", dataA)
	}
	changed, _ := toStringSlice(dataA["changed_files"])
	if len(changed) != 1 || changed[0] != "A.txt" {
		t.Fatalf("project A changed files: %v", changed)
	}
}

func TestInitIgnoresCwdTemplates(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("executable bit / sh based helper")
	}
	env := testEnv(t)
	cwd := t.TempDir()
	_ = os.MkdirAll(filepath.Join(cwd, "templates"), 0o755)
	_ = os.WriteFile(filepath.Join(cwd, "templates", "AGENTS.md"),
		[]byte("POISONED TEMPLATE FROM CWD"), 0o644)
	project := filepath.Join(t.TempDir(), "MyApp")
	cmd := exec.Command(testBinary, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol")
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

func TestRunCodexAppServerCancelDuringHandshake(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake worker uses sh")
	}
	script := filepath.Join(t.TempDir(), "slow-codex")
	body := "#!/bin/sh\nif [ \"$1\" = app-server ]; then\n  sleep 5\nfi\nexit 0\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	logW := &lockedWriter{w: &buf}
	var cancelledFlag atomic.Bool
	go func() {
		time.Sleep(250 * time.Millisecond)
		cancelledFlag.Store(true)
	}()
	res := runCodexAppServer(script, nil, t.TempDir(), "prompt", "model", "low",
		20*time.Second, logW, nil, func() bool { return cancelledFlag.Load() })
	if !res.cancelled || res.started {
		t.Fatalf("cancel during handshake: %+v", res)
	}
}
