package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func initOpenCodeScriptProject(t *testing.T, env []string, script string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake worker uses sh")
	}
	project := filepath.Join(t.TempDir(), "OpenCodeApp")
	if out, code := runCLI(t, env, "init", project, "--agent", "opencode", "--model", "opencode/big-pickle"); code != 0 {
		t.Fatalf("init code=%d out=%s", code, out)
	}
	cfgPath := filepath.Join(project, ".muserquest", "config.json")
	cfg, _ := readJSON(cfgPath, jsonMap{}).(jsonMap)
	cfg["agent_commands"] = jsonMap{"opencode": []any{script, "run", "--model", "{model}", "{prompt}"}}
	cfg["worker_sandbox"] = "off"
	if err := writeJSON(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	return project
}

func enqueueOpenCodeTask(t *testing.T, env []string, project, title string) string {
	t.Helper()
	out, code := runCLI(t, env, "enqueue", project,
		"--title", title, "--prompt", "create HELLO.md",
		"--agent", "opencode", "--model", "opencode/big-pickle",
		"--accept", "test -f HELLO.md")
	if code != 0 {
		t.Fatalf("enqueue code=%d out=%s", code, out)
	}
	queued := listTaskFiles(filepath.Join(project, ".muserquest", "queue"))
	if len(queued) == 0 {
		t.Fatalf("no queued task after enqueue: %s", out)
	}
	return strings.TrimSuffix(filepath.Base(queued[len(queued)-1]), ".json")
}

func runOpenCodeTask(t *testing.T, env []string, project, title string) (taskResult, string) {
	t.Helper()
	id := enqueueOpenCodeTask(t, env, project, title)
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

func fakeOpenCodeScript(t *testing.T, mode string) string {
	t.Helper()
	var body string
	switch mode {
	case "ok":
		body = `#!/bin/sh
if [ "$1" = "acp" ]; then
  while IFS= read -r line; do
    case "$line" in
      *'"method":"initialize"'*) echo '{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":1,"agentCapabilities":{},"authMethods":[],"agentInfo":{"name":"OpenCode","version":"fake"}}}' ;;
      *'"method":"session/new"'*) echo '{"jsonrpc":"2.0","id":2,"result":{"sessionId":"ses_test","configOptions":[{"id":"model","type":"select","currentValue":"zhipu/glm-4.6","options":[]}]}}' ;;
      *'"method":"session/set_config_option"'*) echo '{"jsonrpc":"2.0","id":3,"result":{"configOptions":[]}}' ;;
      *'"method":"session/prompt"'*)
        echo '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"ses_test","update":{"sessionUpdate":"tool_call","toolCallId":"tc1","kind":"execute","name":"shell","title":"shell","status":"pending"}}}'
        echo '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"ses_test","update":{"sessionUpdate":"tool_call_update","toolCallId":"tc1","kind":"execute","title":"echo hello > HELLO.md","status":"in_progress","rawInput":{"command":"echo hello > HELLO.md"}}}}'
        echo '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"ses_test","update":{"sessionUpdate":"tool_call_update","toolCallId":"tc1","kind":"execute","title":"echo hello > HELLO.md","status":"in_progress","rawInput":{"command":"echo hello > HELLO.md"}}}}'
        echo 'hello from opencode acp' > HELLO.md
        echo '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"ses_test","update":{"sessionUpdate":"tool_call_update","toolCallId":"tc1","status":"completed","content":[{"type":"content","content":{"type":"text","text":"hello from opencode acp"}}],"rawOutput":{"metadata":{"status":"completed","truncated":false,"exit":0}}}}}'
        echo '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"ses_test","update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"secret thought should not be logged"}}}}'
        echo '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"ses_test","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"done via "}}}}'
        echo '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"ses_test","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"opencode acp"}}}}'
        echo '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"ses_test","update":{"sessionUpdate":"usage_update","used":1500,"size":200000,"cost":{"amount":0,"currency":"USD"}}}}'
        echo '{"jsonrpc":"2.0","id":4,"result":{"stopReason":"end_turn","usage":{"inputTokens":1000,"outputTokens":234,"totalTokens":1234,"thoughtTokens":10,"cachedReadTokens":200}}}'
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
if [ "$1" = "acp" ]; then
  echo "acp unsupported" >&2
  exit 1
fi
echo 'hello from exec' > HELLO.md
echo 'tokens used: 777'
exit 0
`
	case "midfail":
		body = `#!/bin/sh
if [ "$1" = "acp" ]; then
  while IFS= read -r line; do
    case "$line" in
      *'"method":"initialize"'*) echo '{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":1,"agentCapabilities":{},"authMethods":[],"agentInfo":{"name":"OpenCode","version":"fake"}}}' ;;
      *'"method":"session/new"'*) echo '{"jsonrpc":"2.0","id":2,"result":{"sessionId":"ses_test","configOptions":[]}}' ;;
      *'"method":"session/set_config_option"'*) echo '{"jsonrpc":"2.0","id":3,"result":{"configOptions":[]}}' ;;
      *'"method":"session/prompt"'*)
        echo '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"ses_test","update":{"sessionUpdate":"tool_call","toolCallId":"tc1","kind":"execute","name":"shell","title":"shell","status":"pending"}}}'
        exit 1
        ;;
    esac
  done
  exit 1
fi
echo ran > EXEC_RAN
exit 9
`
	case "cancel":
		body = `#!/bin/sh
if [ "$1" = "acp" ]; then
  while IFS= read -r line; do
    case "$line" in
      *'"method":"initialize"'*) echo '{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":1,"agentCapabilities":{},"authMethods":[],"agentInfo":{"name":"OpenCode","version":"fake"}}}' ;;
      *'"method":"session/new"'*) echo '{"jsonrpc":"2.0","id":2,"result":{"sessionId":"ses_test","configOptions":[]}}' ;;
      *'"method":"session/set_config_option"'*) echo '{"jsonrpc":"2.0","id":3,"result":{"configOptions":[]}}' ;;
      *'"method":"session/prompt"'*)
        echo '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"ses_test","update":{"sessionUpdate":"tool_call","toolCallId":"tc1","kind":"execute","name":"shell","title":"shell","status":"pending"}}}'
        echo '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"ses_test","update":{"sessionUpdate":"tool_call_update","toolCallId":"tc1","kind":"execute","title":"sleep","status":"in_progress","rawInput":{"command":"sleep 20"}}}}'
        IFS= read -r cancel_line
        case "$cancel_line" in
          *'"method":"session/cancel"'*)
            echo '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"ses_test","update":{"sessionUpdate":"tool_call_update","toolCallId":"tc1","status":"failed"}}}'
            echo '{"jsonrpc":"2.0","id":4,"result":{"stopReason":"cancelled","usage":{"inputTokens":10,"outputTokens":2,"totalTokens":12}}}'
            ;;
        esac
        ;;
    esac
  done
  exit 0
fi
echo ran > EXEC_RAN
exit 9
`
	default:
		t.Fatalf("unknown fake opencode mode %q", mode)
	}
	path := filepath.Join(t.TempDir(), "opencode")
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOpenCodeACPPreferredAndEvents(t *testing.T) {
	env := testEnv(t)
	project := initOpenCodeScriptProject(t, env, fakeOpenCodeScript(t, "ok"))
	result, logData := runOpenCodeTask(t, env, project, "opencode acp task")
	if result.Status != "needs_review" {
		t.Fatalf("status=%s error=%s log=%s", result.Status, result.Error, logData)
	}
	if result.AgentOutput == nil || *result.AgentOutput != "done via opencode acp" {
		t.Fatalf("agent output=%v", result.AgentOutput)
	}
	if result.TokenTotal == nil || *result.TokenTotal != 1234 ||
		result.TokenInput == nil || *result.TokenInput != 1000 ||
		result.TokenOutput == nil || *result.TokenOutput != 234 {
		t.Fatalf("ACP usage not recorded: in=%v out=%v total=%v",
			result.TokenInput, result.TokenOutput, result.TokenTotal)
	}
	for _, want := range []string{
		"command: opencode acp",
		"[activity] tool requested: shell",
		"[activity] command started: echo hello > HELLO.md",
		"[activity] command completed exit=0",
		"[activity] command output: hello from opencode acp",
		"[activity] assistant message streaming",
		"[usage] context used=1500 size=200000",
		"[usage] opencode prompt: input=1000 output=234 total=1234",
		"[acp] prompt completed (stopReason=end_turn)",
	} {
		if !strings.Contains(logData, want) {
			t.Fatalf("ACP log missing %q:\n%s", want, logData)
		}
	}
	if strings.Contains(logData, "secret thought") {
		t.Fatalf("internal thoughts must not be logged:\n%s", logData)
	}
	if strings.Count(logData, "[activity] command started:") != 1 {
		t.Fatalf("duplicate in-progress update was not deduplicated:\n%s", logData)
	}
	if strings.Contains(logData, "falling back to exec") {
		t.Fatalf("successful ACP must not fall back:\n%s", logData)
	}
}

func TestOpenCodeACPFallsBackToExecBeforePrompt(t *testing.T) {
	env := testEnv(t)
	project := initOpenCodeScriptProject(t, env, fakeOpenCodeScript(t, "fallback"))
	result, logData := runOpenCodeTask(t, env, project, "opencode fallback task")
	if result.Status != "needs_review" {
		t.Fatalf("status=%s error=%s log=%s", result.Status, result.Error, logData)
	}
	if result.TokenTotal == nil || *result.TokenTotal != 777 {
		t.Fatalf("exec token parse after fallback: %v", result.TokenTotal)
	}
	if !strings.Contains(logData, "opencode acp unavailable, falling back to exec") {
		t.Fatalf("fallback not logged:\n%s", logData)
	}
}

func TestOpenCodeACPDisabledUsesExec(t *testing.T) {
	env := testEnv(t)
	project := initOpenCodeScriptProject(t, env, fakeOpenCodeScript(t, "fallback"))
	cfgPath := filepath.Join(project, ".muserquest", "config.json")
	cfg, _ := readJSON(cfgPath, jsonMap{}).(jsonMap)
	cfg["opencode_acp"] = false
	if err := writeJSON(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	result, logData := runOpenCodeTask(t, env, project, "opencode acp disabled")
	if result.Status != "needs_review" || result.TokenTotal == nil || *result.TokenTotal != 777 {
		t.Fatalf("disabled ACP should use exec: status=%s result=%v log=%s", result.Status, result, logData)
	}
	if strings.Contains(logData, "command: opencode acp") {
		t.Fatalf("ACP must stay disabled:\n%s", logData)
	}
}

func TestOpenCodeACPNeverFallsBackAfterPrompt(t *testing.T) {
	env := testEnv(t)
	project := initOpenCodeScriptProject(t, env, fakeOpenCodeScript(t, "midfail"))
	result, logData := runOpenCodeTask(t, env, project, "opencode mid-turn failure")
	if result.Status != "failed" {
		t.Fatalf("status=%s, want failed; error=%s log=%s", result.Status, result.Error, logData)
	}
	if strings.Contains(logData, "falling back to exec") {
		t.Fatalf("must not fall back after prompt started:\n%s", logData)
	}
	if fileExists(filepath.Join(result.Worktree, "EXEC_RAN")) {
		t.Fatal("exec fallback ran after the ACP prompt had started")
	}
}

func TestOpenCodeACPCancelUsesNativeCancel(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake worker uses sh")
	}
	script := fakeOpenCodeScript(t, "cancel")
	started := make(chan struct{})
	writer := &activitySignalWriter{started: started}
	var cancelledFlag atomic.Bool
	stop := make(chan struct{})
	go func() {
		select {
		case <-started:
			cancelledFlag.Store(true)
		case <-stop:
		case <-time.After(10 * time.Second):
		}
	}()
	res := runOpenCodeACP(script, nil, t.TempDir(), "do work", "opencode/big-pickle",
		20*time.Second, writer, nil, func() bool { return cancelledFlag.Load() })
	close(stop)
	if !res.started || !res.cancelled {
		t.Fatalf("ACP cancel result: %+v", res)
	}
	if !strings.Contains(writer.String(), "[activity] command started: sleep 20") {
		t.Fatalf("expected in-progress event before cancel:\n%s", writer.String())
	}
}

// activitySignalWriter signals when the fake ACP worker reports its long
// command. Cancelling from that event is deterministic; a fixed sleep can
// fire before the ACP handshake finishes on a loaded machine.
type activitySignalWriter struct {
	mu      sync.Mutex
	b       strings.Builder
	started chan struct{}
	once    sync.Once
}

func (w *activitySignalWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	n, err := w.b.Write(p)
	text := w.b.String()
	w.mu.Unlock()
	if strings.Contains(text, "[activity] command started: sleep 20") {
		w.once.Do(func() { close(w.started) })
	}
	return n, err
}

func (w *activitySignalWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.String()
}
