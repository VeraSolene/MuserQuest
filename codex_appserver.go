package main

// Codex app-server enhanced mode.
//
// `codex exec --json` only reports token usage when the turn is already
// finished. `codex app-server --listen stdio://` is an experimental
// JSON-RPC transport that streams command, file-change, diff and token
// updates while the worker is still running. MuserQuest therefore tries
// app-server first for the Codex worker and falls back to the configured
// `exec` template only when the enhanced transport fails before a turn
// has started.
//
// Once a turn has started we never fall back: re-running the same prompt
// through exec could repeat file modifications. The server process is
// always killed with the worker's process group, so timeout and cancel
// behave like the exec path.

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"
)

type appServerResult struct {
	started        bool
	cancelled      bool
	code           int
	output         string
	diff           string
	tokenInput     *int
	tokenOutput    *int
	tokenTotal     *int
	err            error
	fallbackReason string
}

func codexAppServerEnabled(cfg jsonMap) bool {
	if v, ok := cfg["codex_app_server"].(bool); ok {
		return v
	}
	return true
}

type rpcMessage struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func (m rpcMessage) hasID() bool {
	if len(m.ID) == 0 {
		return false
	}
	return strings.TrimSpace(string(m.ID)) != "null"
}

func (m rpcMessage) numericID() (int, bool) {
	var id int
	if err := json.Unmarshal(m.ID, &id); err != nil {
		return 0, false
	}
	return id, true
}

type appServerState struct {
	res         *appServerResult
	output      strings.Builder
	pending     map[int]chan rpcMessage
	turnStarted bool
	turnDone    bool
	turnFailed  bool
}

func runCodexAppServer(exe string, prefixArgs []string, worktree, prompt, model, effort string,
	timeout time.Duration, logW io.Writer, onStart func(pid int),
	cancelled func() bool) appServerResult {

	res := appServerResult{code: -1}
	startedAt := time.Now()
	if timeout <= 0 {
		timeout = time.Second
	}
	overallDeadline := startedAt.Add(timeout)
	fail := func(reason string) appServerResult {
		res.fallbackReason = reason
		return res
	}

	args := append(append([]string{}, prefixArgs...), "app-server", "--listen", "stdio://")
	cmd := exec.Command(exe, args...)
	cmd.Dir = worktree
	setProcessGroup(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fail("stdin pipe: " + err.Error())
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fail("stdout pipe: " + err.Error())
	}
	var errBuf strings.Builder
	var errMu sync.Mutex
	cmd.Stderr = &lockedWriter{w: writerFunc(func(p []byte) (int, error) {
		errMu.Lock()
		errBuf.Write(p)
		errMu.Unlock()
		if logW != nil {
			_, _ = logW.Write(p)
		}
		return len(p), nil
	})}
	if err := cmd.Start(); err != nil {
		return fail("start: " + err.Error())
	}
	if onStart != nil {
		onStart(cmd.Process.Pid)
	}
	pid := cmd.Process.Pid
	readStop := make(chan struct{})
	readDone := make(chan struct{})
	lines := make(chan string, 64)
	go func() {
		defer close(readDone)
		defer close(lines)
		reader := bufio.NewReader(stdout)
		for {
			line, readErr := reader.ReadString('\n')
			if line != "" {
				select {
				case lines <- line:
				case <-readStop:
					return
				}
			}
			if readErr != nil {
				return
			}
		}
	}()
	defer func() {
		close(readStop)
		_ = killProcessGroup(pid, true)
		_ = stdin.Close()
		// The reader closes on process exit. Wait only after stdout is
		// drained; otherwise Wait may race with the pipe reader.
		deadline := time.After(3 * time.Second)
		for {
			select {
			case <-readDone:
				_ = cmd.Wait()
				return
			case <-deadline:
				// The process group is already gone; do not hang the
				// task on a broken pipe implementation.
				_ = cmd.Wait()
				return
			}
		}
	}()

	logLine := func(s string) {
		if logW != nil {
			fmt.Fprintln(logW, s)
		}
	}
	state := &appServerState{res: &res, pending: map[int]chan rpcMessage{}}
	nextID := 0
	send := func(method string, params any, wantReply bool) (int, error) {
		msg := map[string]any{"method": method}
		if params != nil {
			msg["params"] = params
		}
		id := 0
		if wantReply {
			nextID++
			id = nextID
			msg["id"] = id
		}
		data, _ := json.Marshal(msg)
		if _, err := stdin.Write(append(data, '\n')); err != nil {
			return 0, err
		}
		return id, nil
	}

	// A broken app-server must not consume the whole task timeout. After
	// the handshake deadline we fall back to exec, which then gets the
	// remaining task budget (see executeTask).
	handshakeDeadline := startedAt.Add(minDuration(timeout, 60*time.Second))

	// pump reads messages until cond() is true, the process exits, the
	// deadline passes, or cancellation is requested.
	pump := func(until time.Time, cond func() bool) string {
		ticker := time.NewTicker(150 * time.Millisecond)
		defer ticker.Stop()
		for !cond() {
			select {
			case line, ok := <-lines:
				if !ok {
					return "app-server exited"
				}
				handleAppServerLine(line, state, logLine, stdin)
			case <-ticker.C:
				if cancelled != nil && cancelled() {
					res.cancelled = true
					_ = killProcessGroup(pid, true)
					return "cancelled"
				}
				if !time.Now().Before(until) {
					_ = killProcessGroup(pid, true)
					return "timeout"
				}
			}
		}
		return ""
	}
	request := func(method string, params any, until time.Time) (rpcMessage, string) {
		id, err := send(method, params, true)
		if err != nil {
			return rpcMessage{}, "write: " + err.Error()
		}
		ch := make(chan rpcMessage, 1)
		state.pending[id] = ch
		var reply rpcMessage
		got := false
		reason := pump(until, func() bool {
			select {
			case reply = <-ch:
				got = true
				return true
			default:
				return false
			}
		})
		delete(state.pending, id)
		if !got {
			if reason == "" {
				reason = "no reply to " + method
			}
			return rpcMessage{}, reason
		}
		if reply.Error != nil {
			return rpcMessage{}, fmt.Sprintf("%s error %d: %s", method, reply.Error.Code, reply.Error.Message)
		}
		return reply, ""
	}

	if _, reason := request("initialize", map[string]any{
		"clientInfo": map[string]any{"name": "muserquest", "title": "MuserQuest", "version": version},
		"capabilities": map[string]any{
			"experimentalApi": true,
		},
	}, handshakeDeadline); reason != "" {
		if res.cancelled {
			return fail("cancelled")
		}
		if !time.Now().Before(overallDeadline) {
			res.err = context.DeadlineExceeded
			return fail("initialize: timeout")
		}
		return fail("initialize: " + reason)
	}
	if _, err := send("initialized", map[string]any{}, false); err != nil {
		return fail("initialized notification: " + err.Error())
	}

	sandboxMode := "workspace-write"
	if len(prefixArgs) > 0 {
		// The MuserQuest wrapper already provides external write
		// containment; nested seatbelt sandboxes cannot start.
		sandboxMode = "danger-full-access"
	}
	threadReply, reason := request("thread/start", map[string]any{
		"model":          model,
		"cwd":            worktree,
		"approvalPolicy": "never",
		"sandbox":        sandboxMode,
		"ephemeral":      true,
	}, handshakeDeadline)
	if reason != "" {
		if res.cancelled {
			return fail("cancelled")
		}
		if !time.Now().Before(overallDeadline) {
			res.err = context.DeadlineExceeded
			return fail("thread/start: timeout")
		}
		return fail("thread/start: " + reason)
	}
	threadID := extractThreadID(threadReply.Result)
	if threadID == "" {
		return fail("thread/start: no thread id in reply")
	}

	turnReply, reason := request("turn/start", map[string]any{
		"threadId": threadID,
		"input":    []any{map[string]any{"type": "text", "text": prompt}},
		"model":    model,
		"effort":   effort,
		"cwd":      worktree,
	}, handshakeDeadline)
	if reason != "" {
		if res.cancelled {
			return fail("cancelled")
		}
		// A turn/started notification proves the server already began
		// work even if the reply was lost; never fall back in that case.
		if state.turnStarted {
			res.started = true
			res.code = 1
			res.err = nil
			res.output = state.output.String()
			return res
		}
		if !time.Now().Before(overallDeadline) {
			res.err = context.DeadlineExceeded
			return fail("turn/start: timeout")
		}
		return fail("turn/start: " + reason)
	}
	_ = turnReply
	// The turn is accepted. From here on an error is a worker failure,
	// never a reason to run the same prompt again through exec.
	res.started = true
	state.turnStarted = true
	logLine("[app-server] turn started, streaming events")

	reason = pump(overallDeadline, func() bool { return state.turnDone })
	state.res.output = state.output.String()
	switch {
	case reason == "cancelled":
		res.code = 1
	case reason == "timeout" || !time.Now().Before(overallDeadline):
		res.code = 1
		res.err = context.DeadlineExceeded
	case state.turnFailed:
		res.code = 1
	case state.turnDone:
		res.code = 0
	default:
		// Process exited mid-turn without turn/completed.
		res.code = 1
		if state.output.Len() == 0 {
			errMu.Lock()
			res.output = errBuf.String()
			errMu.Unlock()
		}
	}
	return res
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func minDuration(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}

func extractThreadID(raw json.RawMessage) string {
	var v struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
		ThreadID string `json:"threadId"`
		ID       string `json:"id"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return ""
	}
	if v.Thread.ID != "" {
		return v.Thread.ID
	}
	if v.ThreadID != "" {
		return v.ThreadID
	}
	return v.ID
}

func itemPaths(item map[string]any) string {
	raw, _ := item["changes"].([]any)
	var paths []string
	for _, entry := range raw {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		path := getString(m, "path", "")
		kind := ""
		if k, ok := m["kind"].(map[string]any); ok {
			kind = getString(k, "type", "")
		}
		if path == "" {
			continue
		}
		if kind != "" {
			paths = append(paths, kind+":"+path)
		} else {
			paths = append(paths, path)
		}
	}
	return strings.Join(paths, ", ")
}

// logAppServerItem turns the stable subset of Codex thread items into a
// compact activity line. This is what makes tool calls, file changes and
// commands visible in the task log (and therefore in `monitor`) while
// the worker is still running.
func logAppServerItem(phase string, item map[string]any, logLine func(string)) {
	kind := getString(item, "type", "")
	switch kind {
	case "commandExecution":
		status := getString(item, "status", "")
		command := truncateRunes(strings.Join(strings.Fields(getString(item, "command", "")), " "), 240)
		if phase == "started" {
			logLine("[activity] command started: " + command)
			return
		}
		if status == "inProgress" {
			return
		}
		extra := "status=" + status
		if code, ok := toInt(item["exitCode"]); ok {
			extra += fmt.Sprintf(" exit=%d", code)
		}
		if ms, ok := toInt(item["durationMs"]); ok {
			extra += fmt.Sprintf(" duration=%dms", ms)
		}
		logLine(fmt.Sprintf("[activity] command %s (%s): %s", phase, extra, command))
	case "fileChange":
		status := getString(item, "status", "")
		paths := truncateRunes(itemPaths(item), 300)
		if phase == "started" {
			logLine("[activity] file change started: " + paths)
			return
		}
		extra := ""
		if status != "" {
			extra = " status=" + status
		}
		logLine("[activity] file change " + phase + extra + ": " + paths)
	case "mcpToolCall":
		server := getString(item, "server", "")
		tool := getString(item, "tool", "")
		status := getString(item, "status", "")
		if phase == "started" {
			logLine(fmt.Sprintf("[activity] tool started: %s/%s", server, tool))
			return
		}
		if status == "inProgress" {
			return
		}
		logLine(fmt.Sprintf("[activity] tool %s (%s): %s/%s", phase, status, server, tool))
	case "agentMessage":
		if phase == "completed" {
			if text := getString(item, "text", ""); text != "" {
				logLine("[activity] agent message completed")
			}
		}
	}
}

// handleAppServerLine routes one JSON-RPC line: replies to pending
// requests, notifications update activity/token/diff/output state, and
// server-initiated requests are rejected with a JSON-RPC error so the
// worker never hangs waiting for an answer. Unknown shapes are ignored:
// experimental protocol drift must not break the task.
func handleAppServerLine(line string, state *appServerState, logLine func(string), stdin io.Writer) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	var msg rpcMessage
	if err := json.Unmarshal([]byte(line), &msg); err != nil {
		return
	}
	if msg.hasID() && msg.Method == "" {
		if id, ok := msg.numericID(); ok {
			if ch, found := state.pending[id]; found {
				ch <- msg
			}
		}
		return
	}
	if msg.hasID() && msg.Method != "" {
		// Approval or user-input request. Tasks run with
		// approvalPolicy=never and non-interactive input; declining is
		// safer than pretending to allow a write or hanging forever.
		reply := map[string]any{
			"id": msg.ID,
			"error": map[string]any{
				"code":    -32001,
				"message": "MuserQuest runs non-interactively and cannot approve this request",
			},
		}
		if data, err := json.Marshal(reply); err == nil {
			_, _ = stdin.Write(append(data, '\n'))
		}
		logLine("[app-server] declined server request: " + msg.Method)
		return
	}
	switch msg.Method {
	case "turn/started":
		state.turnStarted = true
	case "thread/tokenUsage/updated":
		var p struct {
			TokenUsage struct {
				Total struct {
					TotalTokens  *int `json:"totalTokens"`
					InputTokens  *int `json:"inputTokens"`
					OutputTokens *int `json:"outputTokens"`
				} `json:"total"`
			} `json:"tokenUsage"`
		}
		if err := json.Unmarshal(msg.Params, &p); err == nil {
			t := p.TokenUsage.Total
			if t.InputTokens != nil {
				state.res.tokenInput = t.InputTokens
			}
			if t.OutputTokens != nil {
				state.res.tokenOutput = t.OutputTokens
			}
			if t.TotalTokens != nil {
				state.res.tokenTotal = t.TotalTokens
				logLine(fmt.Sprintf("[usage] tokens so far: total=%d input=%d output=%d",
					*t.TotalTokens, valueOrZero(t.InputTokens), valueOrZero(t.OutputTokens)))
			}
		}
	case "turn/diff/updated":
		var p struct {
			Diff string `json:"diff"`
		}
		if err := json.Unmarshal(msg.Params, &p); err == nil && p.Diff != "" {
			state.res.diff = p.Diff
			logLine(fmt.Sprintf("[activity] diff updated (%d bytes)", len(p.Diff)))
		}
	case "item/started":
		var p struct {
			Item map[string]any `json:"item"`
		}
		if err := json.Unmarshal(msg.Params, &p); err == nil && p.Item != nil {
			logAppServerItem("started", p.Item, logLine)
		}
	case "item/completed":
		var p struct {
			Item map[string]any `json:"item"`
		}
		if err := json.Unmarshal(msg.Params, &p); err == nil && p.Item != nil {
			logAppServerItem("completed", p.Item, logLine)
			if getString(p.Item, "type", "") == "agentMessage" {
				if state.output.Len() == 0 {
					if text := getString(p.Item, "text", ""); text != "" {
						state.output.WriteString(text)
					}
				}
			}
		}
	case "item/agentMessage/delta":
		var p struct {
			Delta string `json:"delta"`
		}
		if err := json.Unmarshal(msg.Params, &p); err == nil {
			state.output.WriteString(p.Delta)
		}
	case "turn/completed":
		var p struct {
			Turn struct {
				Status string `json:"status"`
			} `json:"turn"`
		}
		_ = json.Unmarshal(msg.Params, &p)
		state.turnDone = true
		if p.Turn.Status != "" && p.Turn.Status != "completed" {
			state.turnFailed = true
		}
		logLine("[app-server] turn completed (status=" + p.Turn.Status + ")")
	case "error":
		logLine("[app-server] error event: " + truncateRunes(string(msg.Params), 300))
	}
}

func valueOrZero(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}
