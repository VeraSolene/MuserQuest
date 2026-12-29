package main

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func extractPMAuthToken(t *testing.T, out string) string {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if len(line) != 64 {
			continue
		}
		if _, err := hex.DecodeString(line); err == nil {
			return line
		}
	}
	t.Fatalf("no PM auth token in output:\n%s", out)
	return ""
}

func TestInitPrintsPMTokenAndReinitKeepsIt(t *testing.T) {
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "PMAuthInit")
	out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol")
	if code != 0 {
		t.Fatalf("init code=%d out=%s", code, out)
	}
	token := extractPMAuthToken(t, out)
	if err := verifyPMAuth(project, token); err != nil {
		t.Fatalf("token printed by init does not verify: %v", err)
	}
	out, code = runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol")
	if code != 0 {
		t.Fatalf("re-init code=%d out=%s", code, out)
	}
	if strings.Contains(out, "PM 请求认证令牌") {
		t.Fatalf("re-init rotated or reprinted PM token:\n%s", out)
	}
	if err := verifyPMAuth(project, token); err != nil {
		t.Fatalf("re-init invalidated PM token: %v", err)
	}
}

func TestPMRequestRequiresValidToken(t *testing.T) {
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "PMAuthRequests")
	if out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol"); code != 0 {
		t.Fatalf("init code=%d out=%s", code, out)
	}
	dispatch := func() jsonMap {
		return jsonMap{
			"action": "dispatch",
			"tasks": []any{jsonMap{
				"id": "auth-task", "title": "auth task", "prompt": "do nothing",
				"agent": "codex", "model": "gpt-6.2-sol",
			}},
		}
	}
	missing := dispatch()
	missing["request_id"] = "req-missing-auth"
	missing["api_version"] = 1
	if err := writeJSON(filepath.Join(pmRequestsDir(project), "req-missing-auth.json"), missing); err != nil {
		t.Fatal(err)
	}
	if n := processPMRequests(project); n != 1 {
		t.Fatalf("missing-auth processed=%d", n)
	}
	resp := readPMResponse(t, project, "req-missing-auth")
	if getString(resp, "status", "") != "error" || !strings.Contains(getString(resp, "message", ""), "auth") {
		t.Fatalf("missing-auth response: %v", resp)
	}
	if fileExists(filepath.Join(dirsFor(project).queue, "auth-task.json")) {
		t.Fatal("missing-auth dispatch queued a task")
	}

	wrong := dispatch()
	wrong["auth"] = "wrong-token"
	writePMRequest(t, project, "req-wrong-auth", wrong)
	if n := processPMRequests(project); n != 1 {
		t.Fatalf("wrong-auth processed=%d", n)
	}
	resp = readPMResponse(t, project, "req-wrong-auth")
	if getString(resp, "status", "") != "error" || !strings.Contains(getString(resp, "message", ""), "认证失败") {
		t.Fatalf("wrong-auth response: %v", resp)
	}
	if fileExists(filepath.Join(dirsFor(project).queue, "auth-task.json")) {
		t.Fatal("wrong-auth dispatch queued a task")
	}

	valid := dispatch()
	writePMRequest(t, project, "req-valid-auth", valid)
	if n := processPMRequests(project); n != 1 {
		t.Fatalf("valid-auth processed=%d", n)
	}
	if !fileExists(filepath.Join(dirsFor(project).queue, "auth-task.json")) {
		t.Fatal("valid-auth dispatch did not queue a task")
	}
}

func TestPMAuthTokenRedactedFromArchiveAndResponse(t *testing.T) {
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "PMAuthRedact")
	if out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol"); code != 0 {
		t.Fatalf("init code=%d out=%s", code, out)
	}
	token := ensureTestPMAuth(t, project)
	writePMRequest(t, project, "req-redact", jsonMap{"action": "dispatch", "tasks": []any{}})
	if n := processPMRequests(project); n != 1 {
		t.Fatalf("redaction request processed=%d", n)
	}
	processed := filepath.Join(pmProcessedDir(project), "req-redact.json")
	raw, err := os.ReadFile(processed)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), token) || strings.Contains(string(raw), `"auth"`) {
		t.Fatalf("processed request retained auth data: %s", raw)
	}
	responseRaw, err := os.ReadFile(filepath.Join(pmResponsesDir(project), "req-redact.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(responseRaw), token) {
		t.Fatalf("PM response leaked auth token: %s", responseRaw)
	}
}

func TestPMTokenRotatesAndStatus(t *testing.T) {
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "PMAuthRotate")
	if out, code := runCLI(t, env, "init", project, "--agent", "codex", "--model", "gpt-6.2-sol"); code != 0 {
		t.Fatalf("init code=%d out=%s", code, out)
	}
	oldToken := ensureTestPMAuth(t, project)
	out, code := runCLI(t, env, "pm", "token", project)
	if code != 0 {
		t.Fatalf("pm token code=%d out=%s", code, out)
	}
	newToken := extractPMAuthToken(t, out)
	if newToken == oldToken {
		t.Fatal("pm token did not rotate the token")
	}
	if err := verifyPMAuth(project, newToken); err != nil {
		t.Fatalf("new token does not verify: %v", err)
	}
	if err := verifyPMAuth(project, oldToken); err == nil {
		t.Fatal("old token still verifies after rotation")
	}
	out, code = runCLI(t, env, "pm", "status", project)
	if code != 0 || !strings.Contains(out, "PM 请求认证：已启用") {
		t.Fatalf("pm status code=%d out=%s", code, out)
	}
	if strings.Contains(out, newToken) {
		t.Fatal("pm status printed the token")
	}
}

func TestPMTokenRequiresRegisteredProject(t *testing.T) {
	env := testEnv(t)
	project := filepath.Join(t.TempDir(), "NotRegistered")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, code := runCLI(t, env, "pm", "token", project); code == 0 {
		t.Fatalf("pm token accepted an unregistered project: %s", out)
	}
}
