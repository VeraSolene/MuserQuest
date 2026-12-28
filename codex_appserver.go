package main

// Codex app-server enhanced mode: drives `codex app-server --listen
// stdio://` over JSON-RPC so the bridge receives incremental token
// usage and diff events while the worker runs, instead of only parsing
// final exec output. The protocol surface is experimental, so every
// step is defensive: any startup/protocol failure before the turn has
// started reports started=false and the caller falls back to the plain
// `codex exec` template. Once a turn is running we never fall back
// (re-running would duplicate work); timeout/cancel kill the process
// group exactly like the exec path.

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
	started        bool // turn/start was accepted; no fallback after this
	code           int
	output         string
	diff           string
	tokenInput     *int
	tokenOutput    *int
	tokenTotal     *int
	err            error // timeout
	fallbackReason string
}

func codexAppServerEnabled(cfg jsonMap) bool {
	if v, ok := cfg["codex_app_server"].(bool); ok {
		return v
	}
	return true
}

type rpcMessage struct {
	ID     *int            `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func runCodexAppServer(exe, worktree, prompt, model, effort string,
	timeout time.Duration, logW io.Writer, onStart func(pid int),
	cancelled func() bool) appServerResult {

	res := appServerResult{code: -1}
	fail := func(reason string) appServerResult {
		res.fallbackReason = reason
		return res
	}
	cmd := exec.Command(exe, "app-server", "--listen", "stdio://")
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
	kill := func() { _ = killProcessGroup(cmd.Process.Pid, true) }
	defer func() { _ = cmd.Wait() }()

	lines := make(chan string, 64)
	go func() {
		reader := bufio.NewReader(stdout)
		for {
			line, err := reader.ReadString('\n')
			if line != "" {
				lines <- line
			}
			if err != nil {
				close(lines)
				return
			}
		}
	}()

	logLine := func(s string) {
		if logW != nil {
			fmt.Fprintln(logW, s)
		}
	}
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

	deadline := time.Now().Add(timeout)
	// Handshake phase gets a short leash so a binary that does not speak
	// app-server falls back to exec quickly instead of eating the task
	// timeout.
	handshakeDeadline := time.Now().Add(minDuration(timeout, 60*time.Second))

	var output strings.Builder
	pending := map[int]chan rpcMessage{}
	turnDone := false
	turnFailed := false

	// pump reads messages until cond() is true, the process exits, the
	// deadline passes, or cancel is requested. It returns a reason
	// string when it stops for anything other than cond().
	pump := func(until time.Time, cond func() bool) string {
		ticker := time.NewTicker(200 * time.Millisecond)
		defer ticker.Stop()
		for !cond() {
			select {
			case line, ok := <-lines:
				if !ok {
					return "app-server exited"
				}
				handleAppServerLine(line, &res, &output, pending, &turnDone, &turnFailed, logLine, stdin)
			case <-ticker.C:
				if cancelled != nil && cancelled() {
					kill()
					return "cancelled"
				}
				if time.Now().After(until) {
					kill()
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
		pending[id] = ch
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
		delete(pending, id)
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
	}, handshakeDeadline); reason != "" {
		kill()
		return fail("initialize: " + reason)
	}
	_, _ = send("initialized", map[string]any{}, false)

	threadReply, reason := request("thread/start", map[string]any{
		"model":          model,
		"cwd":            worktree,
		"approvalPolicy": "never",
		"sandbox":        "workspace-write",
	}, handshakeDeadline)
	if reason != "" {
		kill()
		return fail("thread/start: " + reason)
	}
	threadID := extractThreadID(threadReply.Result)
	if threadID == "" {
		kill()
		return fail("thread/start: no thread id in reply")
	}

	turnParams := map[string]any{
		"threadId": threadID,
		"input":    []any{map[string]any{"type": "text", "text": prompt}},
		"model":    model,
		"effort":   effort,
		"cwd":      worktree,
	}
	if _, reason := request("turn/start", turnParams, handshakeDeadline); reason != "" {
		kill()
		return fail("turn/start: " + reason)
	}
	// Turn accepted: from here on there is no exec fallback.
	res.started = true
	logLine("[app-server] turn started, streaming events")
	reason = pump(deadline, func() bool { return turnDone })
	res.output = output.String()
	switch {
	case reason == "cancelled":
		res.code = -1
	case reason == "timeout":
		res.code = -1
		res.err = context.DeadlineExceeded
	case turnFailed:
		res.code = 1
	case turnDone:
		res.code = 0
	default:
		// Process exited mid-turn without turn/completed.
		res.code = 1
		if res.output == "" {
			errMu.Lock()
			res.output = errBuf.String()
			errMu.Unlock()
		}
	}
	_ = stdin.Close()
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

// handleAppServerLine routes one JSON-RPC line: replies to pending
// requests, notifications update token/diff/output state, and server
// requests (approvals) are answered conservatively. Unknown shapes are
// ignored — protocol drift must not break the task.
func handleAppServerLine(line string, res *appServerResult, output *strings.Builder,
	pending map[int]chan rpcMessage, turnDone, turnFailed *bool,
	logLine func(string), stdin io.Writer) {

	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	var msg rpcMessage
	if err := json.Unmarshal([]byte(line), &msg); err != nil {
		return
	}
	// Reply to one of our requests.
	if msg.ID != nil && msg.Method == "" {
		if ch, ok := pending[*msg.ID]; ok {
			ch <- msg
		}
		return
	}
	// Server-initiated request (approval prompts). We run with
	// approvalPolicy=never, but if asked, decline rather than hang:
	// workspace-write sandbox already bounds what the worker can do.
	if msg.ID != nil && msg.Method != "" {
		reply := map[string]any{"id": *msg.ID, "result": map[string]any{"decision": "decline"}}
		data, _ := json.Marshal(reply)
		_, _ = stdin.Write(append(data, '\n'))
		logLine("[app-server] declined server request: " + msg.Method)
		return
	}
	switch msg.Method {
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
				res.tokenInput = t.InputTokens
			}
			if t.OutputTokens != nil {
				res.tokenOutput = t.OutputTokens
			}
			if t.TotalTokens != nil {
				res.tokenTotal = t.TotalTokens
				logLine(fmt.Sprintf("[app-server] tokens used so far: %d", *t.TotalTokens))
			}
		}
	case "turn/diff/updated":
		var p struct {
			Diff string `json:"diff"`
		}
		if err := json.Unmarshal(msg.Params, &p); err == nil && p.Diff != "" {
			res.diff = p.Diff
			logLine(fmt.Sprintf("[app-server] diff updated (%d bytes)", len(p.Diff)))
		}
	case "item/agentMessage/delta":
		var p struct {
			Delta string `json:"delta"`
		}
		if err := json.Unmarshal(msg.Params, &p); err == nil {
			output.WriteString(p.Delta)
		}
	case "item/completed":
		var p struct {
			Item struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"item"`
		}
		if err := json.Unmarshal(msg.Params, &p); err == nil &&
			p.Item.Type == "agentMessage" && p.Item.Text != "" && output.Len() == 0 {
			output.WriteString(p.Item.Text)
		}
	case "turn/completed":
		var p struct {
			Turn struct {
				Status string `json:"status"`
			} `json:"turn"`
		}
		_ = json.Unmarshal(msg.Params, &p)
		*turnDone = true
		if p.Turn.Status != "" && p.Turn.Status != "completed" {
			*turnFailed = true
		}
	case "error":
		logLine("[app-server] error event: " + truncateRunes(string(msg.Params), 300))
	}
}
