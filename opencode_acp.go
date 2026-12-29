package main

// OpenCode ACP enhanced mode.
//
// OpenCode exposes its own native Agent Client Protocol server through
// `opencode acp`. It speaks newline-delimited JSON-RPC 2.0 over stdio
// (protocol version 1) and starts a private OpenCode server for the
// process; no network port is opened. We use it for the OpenCode worker
// before falling back to the configured `opencode run` template.
//
// The protocol is OpenCode's interface, not a MuserQuest-wide standard:
// Codex uses `codex app-server`, OpenCode uses ACP, and Claude will use
// Claude Code's own stream-json interface when it is integrated. Only
// the resulting activity/usage log lines are shared with `monitor`.
//
// Fallback is safe only before the prompt has been written: once
// `session/prompt` is sent, re-running the same task through exec could
// duplicate file edits. Cancel first sends ACP `session/cancel`, then
// kills the process group if the agent does not finish promptly.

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

type opencodeACPResult struct {
	started        bool
	cancelled      bool
	code           int
	output         string
	tokenInput     *int
	tokenOutput    *int
	tokenTotal     *int
	err            error
	failure        string
	fallbackReason string
}

func opencodeACPEnabled(cfg jsonMap) bool {
	if v, ok := cfg["opencode_acp"].(bool); ok {
		return v
	}
	return true
}

type acpToolState struct {
	name, kind, title string
	command, path     string
	started           bool
}

type acpState struct {
	output   strings.Builder
	pending  map[int]chan rpcMessage
	tools    map[string]*acpToolState
	session  string
	canceled bool
	message  bool
}

func runOpenCodeACP(exe string, prefixArgs []string, worktree, prompt, model string,
	timeout time.Duration, logW io.Writer, onStart func(pid int),
	cancelled func() bool) opencodeACPResult {

	res := opencodeACPResult{code: -1}
	startedAt := time.Now()
	if timeout <= 0 {
		timeout = time.Second
	}
	overallDeadline := startedAt.Add(timeout)
	fail := func(reason string) opencodeACPResult {
		res.fallbackReason = reason
		return res
	}

	args := append(append([]string{}, prefixArgs...), "acp")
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
	lines := make(chan string, 128)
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
		deadline := time.After(3 * time.Second)
		for {
			select {
			case <-readDone:
				_ = cmd.Wait()
				return
			case <-deadline:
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
	state := &acpState{pending: map[int]chan rpcMessage{}, tools: map[string]*acpToolState{}}
	nextID := 0
	send := func(method string, params any, wantReply bool) (int, error) {
		msg := map[string]any{"jsonrpc": "2.0", "method": method}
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

	handshakeDeadline := startedAt.Add(minDuration(timeout, 60*time.Second))
	var cancelDeadline time.Time
	pump := func(until time.Time, cond func() bool) string {
		ticker := time.NewTicker(150 * time.Millisecond)
		defer ticker.Stop()
		for !cond() {
			select {
			case line, ok := <-lines:
				if !ok {
					return "opencode acp exited"
				}
				handleOpenCodeLine(line, state, logLine, stdin)
			case <-ticker.C:
				if cancelled != nil && cancelled() && !state.canceled {
					state.canceled = true
					res.cancelled = true
					if res.started && state.session != "" {
						// ACP's native cancellation: let the agent finish
						// the current prompt with stopReason=cancelled.
						if _, err := send("session/cancel", map[string]any{"sessionId": state.session}, false); err == nil {
							cancelDeadline = time.Now().Add(3 * time.Second)
						}
					}
				}
				if state.canceled {
					if !res.started || cancelDeadline.IsZero() || !time.Now().Before(cancelDeadline) {
						_ = killProcessGroup(pid, true)
						return "cancelled"
					}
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
		"protocolVersion":    1,
		"clientCapabilities": map[string]any{},
		"clientInfo": map[string]any{
			"name": "muserquest", "version": version,
		},
	}, handshakeDeadline); reason != "" {
		if state.canceled {
			return fail("cancelled")
		}
		if !time.Now().Before(overallDeadline) {
			res.err = context.DeadlineExceeded
			return fail("initialize: timeout")
		}
		return fail("initialize: " + reason)
	}

	sessionReply, reason := request("session/new", map[string]any{
		"cwd": worktree, "mcpServers": []any{},
	}, handshakeDeadline)
	if reason != "" {
		if state.canceled {
			return fail("cancelled")
		}
		if !time.Now().Before(overallDeadline) {
			res.err = context.DeadlineExceeded
			return fail("session/new: timeout")
		}
		return fail("session/new: " + reason)
	}
	var session struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(sessionReply.Result, &session); err != nil || session.SessionID == "" {
		return fail("session/new: no sessionId in reply")
	}
	state.session = session.SessionID
	// The task's model must win over the directory's default. ACP uses
	// session/set_config_option for that; the option is stable in v1.
	if model != "" {
		_, reason := request("session/set_config_option", map[string]any{
			"sessionId": state.session, "configId": "model", "value": model,
		}, handshakeDeadline)
		if reason != "" {
			if state.canceled {
				return fail("cancelled")
			}
			if !time.Now().Before(overallDeadline) {
				res.err = context.DeadlineExceeded
				return fail("session/set_config_option: timeout")
			}
			return fail("session/set_config_option: " + reason)
		}
	}

	// From the moment session/prompt is written there is no exec fallback.
	promptID, err := send("session/prompt", map[string]any{
		"sessionId": state.session,
		"prompt":    []any{map[string]any{"type": "text", "text": prompt}},
	}, true)
	if err != nil {
		return fail("session/prompt: " + err.Error())
	}
	promptCh := make(chan rpcMessage, 1)
	state.pending[promptID] = promptCh
	res.started = true
	logLine("[acp] prompt started, streaming events")

	var promptReply rpcMessage
	promptGot := false
	reason = pump(overallDeadline, func() bool {
		select {
		case promptReply = <-promptCh:
			promptGot = true
			return true
		default:
			return false
		}
	})
	delete(state.pending, promptID)
	res.output = state.output.String()

	switch {
	case reason == "cancelled" || state.canceled:
		res.cancelled = true
		res.code = 1
	case reason == "timeout" || !time.Now().Before(overallDeadline):
		res.code = 1
		res.err = context.DeadlineExceeded
	case promptGot:
		if promptReply.Error != nil {
			res.code = 1
			res.failure = fmt.Sprintf("session/prompt error %d: %s", promptReply.Error.Code, promptReply.Error.Message)
		} else {
			var pr struct {
				StopReason string `json:"stopReason"`
				Usage      *struct {
					InputTokens  *int `json:"inputTokens"`
					OutputTokens *int `json:"outputTokens"`
					TotalTokens  *int `json:"totalTokens"`
				} `json:"usage"`
			}
			if err := json.Unmarshal(promptReply.Result, &pr); err != nil {
				res.code = 1
				res.failure = "session/prompt: invalid reply"
			} else {
				logLine("[acp] prompt completed (stopReason=" + pr.StopReason + ")")
				if pr.Usage != nil {
					res.tokenInput, res.tokenOutput, res.tokenTotal = pr.Usage.InputTokens, pr.Usage.OutputTokens, pr.Usage.TotalTokens
					if res.tokenTotal == nil && res.tokenInput != nil && res.tokenOutput != nil {
						sum := *res.tokenInput + *res.tokenOutput
						res.tokenTotal = &sum
					}
					logLine(fmt.Sprintf("[usage] opencode prompt: input=%s output=%s total=%s",
						ptrValue(res.tokenInput), ptrValue(res.tokenOutput), ptrValue(res.tokenTotal)))
				}
				switch pr.StopReason {
				case "", "end_turn":
					res.code = 0
				case "cancelled":
					res.cancelled = true
					res.code = 1
				default:
					res.code = 1
					res.failure = "stopReason=" + pr.StopReason
				}
			}
		}
	default:
		res.code = 1
		res.failure = "opencode acp exited before prompt completed"
		if state.output.Len() == 0 {
			errMu.Lock()
			if errBuf.Len() > 0 {
				res.output = tail(errBuf.String(), 4000)
			}
			errMu.Unlock()
		}
	}
	return res
}

func ptrValue(p *int) string {
	if p == nil {
		return "?"
	}
	return fmt.Sprintf("%d", *p)
}

func acpRawInput(update map[string]any) (command, path string) {
	raw, _ := update["rawInput"].(map[string]any)
	if raw == nil {
		return "", ""
	}
	command = strings.TrimSpace(getString(raw, "command", ""))
	path = strings.TrimSpace(getString(raw, "path", ""))
	return command, path
}

func acpToolLabel(t *acpToolState, fallback string) string {
	if t != nil {
		if t.command != "" {
			return truncateRunes(strings.Join(strings.Fields(t.command), " "), 240)
		}
		if t.path != "" {
			name := t.name
			if name == "" {
				name = t.title
			}
			if name == "" {
				name = "tool"
			}
			return name + " " + t.path
		}
		if t.title != "" {
			return truncateRunes(t.title, 200)
		}
	}
	return truncateRunes(fallback, 200)
}

func acpContentText(v any) string {
	items, ok := v.([]any)
	if !ok {
		return ""
	}
	var b strings.Builder
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		inner, _ := m["content"].(map[string]any)
		if inner == nil {
			continue
		}
		if getString(inner, "type", "") == "text" {
			b.WriteString(getString(inner, "text", ""))
		}
	}
	return b.String()
}

func handleACPToolUpdate(u map[string]any, state *acpState, logLine func(string)) {
	id := getString(u, "toolCallId", "")
	t := state.tools[id]
	if t == nil {
		t = &acpToolState{}
		state.tools[id] = t
	}
	if name := getString(u, "name", ""); name != "" {
		t.name = name
	}
	if kind := getString(u, "kind", ""); kind != "" {
		t.kind = kind
	}
	if title := getString(u, "title", ""); title != "" {
		t.title = title
	}
	if command, path := acpRawInput(u); command != "" || path != "" {
		if command != "" {
			t.command = command
		}
		if path != "" {
			t.path = path
		}
	}
	status := getString(u, "status", "")
	label := acpToolLabel(t, t.title)
	if label == "" {
		label = "tool"
	}
	switch getString(u, "sessionUpdate", "") {
	case "tool_call":
		logLine("[activity] tool requested: " + label)
		return
	case "tool_call_update":
		switch status {
		case "in_progress":
			if t.started {
				return
			}
			t.started = true
			if t.command != "" {
				logLine("[activity] command started: " + truncateRunes(strings.Join(strings.Fields(t.command), " "), 240))
			} else if t.path != "" {
				logLine("[activity] file operation started: " + label)
			} else {
				logLine("[activity] tool started: " + label)
			}
		case "completed":
			detail := ""
			if raw, ok := u["rawOutput"].(map[string]any); ok {
				if meta, ok := raw["metadata"].(map[string]any); ok {
					if code, ok := toInt(meta["exit"]); ok {
						detail = fmt.Sprintf(" exit=%d", code)
					}
				}
			}
			if t.command != "" {
				logLine(fmt.Sprintf("[activity] command completed%s: %s", detail, truncateRunes(strings.Join(strings.Fields(t.command), " "), 240)))
				if out := strings.TrimSpace(acpContentText(u["content"])); out != "" {
					logLine("[activity] command output: " + truncateRunes(strings.Join(strings.Fields(out), " "), 400))
				}
			} else if t.path != "" {
				logLine("[activity] file operation completed: " + label)
			} else {
				logLine("[activity] tool completed: " + label)
			}
		case "failed":
			logLine("[activity] tool failed: " + label)
		}
	}
}

func handleOpenCodeLine(line string, state *acpState, logLine func(string), stdin io.Writer) {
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
		// Client capabilities are intentionally minimal, so a permission
		// request should not occur. If OpenCode asks anyway, choose its
		// explicit reject option (or cancel) rather than approving an
		// action blindly or hanging the worker.
		writeRPC := func(v any) {
			data, err := json.Marshal(v)
			if err == nil {
				_, _ = stdin.Write(append(data, '\n'))
			}
		}
		if msg.Method == "session/request_permission" {
			var p struct {
				Options []struct {
					OptionID string `json:"optionId"`
					Kind     string `json:"kind"`
				} `json:"options"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			pick := ""
			for _, option := range p.Options {
				if option.Kind == "reject_once" || option.Kind == "reject_always" {
					pick = option.OptionID
					break
				}
			}
			result := map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}
			if pick != "" {
				result = map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": pick}}
			}
			writeRPC(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": result})
			logLine("[acp] declined permission request")
			return
		}
		writeRPC(map[string]any{
			"jsonrpc": "2.0", "id": msg.ID,
			"error": map[string]any{"code": -32601, "message": "MuserQuest does not implement this ACP client request"},
		})
		logLine("[acp] declined server request: " + msg.Method)
		return
	}
	if msg.Method != "session/update" {
		return
	}
	var p struct {
		SessionID string         `json:"sessionId"`
		Update    map[string]any `json:"update"`
	}
	if err := json.Unmarshal(msg.Params, &p); err != nil || p.Update == nil {
		return
	}
	u := p.Update
	switch getString(u, "sessionUpdate", "") {
	case "tool_call", "tool_call_update":
		handleACPToolUpdate(u, state, logLine)
	case "agent_message_chunk":
		if content, ok := u["content"].(map[string]any); ok {
			state.output.WriteString(getString(content, "text", ""))
			if !state.message {
				state.message = true
				logLine("[activity] assistant message streaming")
			}
		}
	case "agent_thought_chunk":
		// Deliberately ignored: internal reasoning is not part of the
		// user-visible activity feed.
	case "usage_update":
		used, _ := toInt(u["used"])
		size, _ := toInt(u["size"])
		cost := ""
		if c, ok := u["cost"].(map[string]any); ok {
			if amount, ok := c["amount"].(float64); ok {
				cost = fmt.Sprintf(" cost=%.4f", amount)
				if cur := getString(c, "currency", ""); cur != "" {
					cost += " " + cur
				}
			}
		}
		logLine(fmt.Sprintf("[usage] context used=%d size=%d%s", used, size, cost))
	}
}
