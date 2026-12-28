package main

// Bridge email callback: when a task reaches a terminal state, email
// MuserQuest (the project-manager agent's mailbox) so it wakes up and
// reviews immediately instead of polling. The mail is sent from the
// user's own verified address via SMTP (e.g. Gmail app password) and
// carries a one-time token generated at dispatch time, so a forged
// mail cannot impersonate a bridge completion notice.
//
// The SMTP password lives only in ~/.muserquest/config.json (0600).
// It is never written to task logs, results, or the email itself.
// Sending failure is logged and never changes the task result.

import (
	"bufio"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"net"
	"net/mail"
	"net/smtp"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type callbackConfig struct {
	Enabled      bool
	To           string
	SMTPHost     string
	SMTPPort     int
	SMTPUser     string
	SMTPPassword string
}

func (c callbackConfig) configured() bool {
	return c.Enabled && c.To != "" && c.SMTPHost != "" && c.SMTPPort > 0 &&
		c.SMTPUser != "" && c.SMTPPassword != ""
}

func loadCallbackConfig() callbackConfig {
	cfg := loadGlobalConfig()
	raw, _ := cfg["callback"].(jsonMap)
	if raw == nil {
		return callbackConfig{}
	}
	port, _ := toInt(raw["smtp_port"])
	enabled, _ := raw["enabled"].(bool)
	return callbackConfig{
		Enabled:      enabled,
		To:           getString(raw, "to", ""),
		SMTPHost:     getString(raw, "smtp_host", ""),
		SMTPPort:     port,
		SMTPUser:     getString(raw, "smtp_user", ""),
		SMTPPassword: getString(raw, "smtp_password", ""),
	}
}

func newCallbackToken() string {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand failure is effectively impossible; fall back to a
		// time-based value rather than an empty/predictable token.
		return fmt.Sprintf("%d-%d", time.Now().UnixNano(), os.Getpid())
	}
	return hex.EncodeToString(b[:])
}

var terminalStatuses = map[string]bool{
	"needs_review": true, "failed": true, "cancelled": true,
	"acceptance_failed": true, "scope_violation": true,
}

// notifyCallback emails the completion notice when configured. It is a
// no-op when unconfigured and never fails the task: errors go to the
// task log (without any credential) and stderr.
func notifyCallback(project string, task jsonMap, result taskResult) {
	if !terminalStatuses[result.Status] {
		return
	}
	cfg := loadCallbackConfig()
	if !cfg.configured() {
		return
	}
	subject, body := buildCallbackEmail(project, task, result)
	if err := sendCallbackMail(cfg, subject, body); err != nil {
		line := fmt.Sprintf("callback email failed for task %s: %v", result.ID, err)
		fmt.Fprintln(os.Stderr, line)
		if result.Log != "" {
			if f, ferr := os.OpenFile(result.Log, os.O_APPEND|os.O_WRONLY, 0o644); ferr == nil {
				fmt.Fprintln(f, line)
				_ = f.Close()
			}
		}
		return
	}
	fmt.Printf("已发送任务完成邮件：%s（%s）-> %s\n", result.ID, result.Status, cfg.To)
}

// notifyEventCallback emails Coordinator events (review decision,
// rework queued/limit, dependency blocked) reusing the same channel.
// Unconfigured = no-op; failure never affects task state. The body
// carries no token or credential.
func notifyEventCallback(project, taskID, status string, lines []string) {
	cfg := loadCallbackConfig()
	if !cfg.configured() {
		return
	}
	subject := fmt.Sprintf("[MuserQuest] %s %s", taskID, status)
	var b strings.Builder
	fmt.Fprintf(&b, "MuserQuest Coordinator 事件：%s\n\n", status)
	fmt.Fprintf(&b, "任务 id：%s\n项目路径：%s\n", taskID, project)
	for _, line := range lines {
		b.WriteString(line + "\n")
	}
	b.WriteString("\n请核对任务 id 后读取结果 JSON 与事件日志处理。\n")
	if err := sendCallbackMail(cfg, subject, b.String()); err != nil {
		fmt.Fprintf(os.Stderr, "callback event email failed for task %s: %v\n", taskID, err)
		return
	}
	fmt.Printf("已发送事件邮件：%s（%s）-> %s\n", taskID, status, cfg.To)
}

func buildCallbackEmail(project string, task jsonMap, result taskResult) (subject, body string) {
	subject = fmt.Sprintf("[MuserQuest] %s %s", result.ID, result.Status)
	var b strings.Builder
	fmt.Fprintf(&b, "MuserQuest 任务已进入终态，请立即审查。\n\n")
	fmt.Fprintf(&b, "任务 id：%s\n", result.ID)
	fmt.Fprintf(&b, "状态：%s\n", result.Status)
	fmt.Fprintf(&b, "标题：%s\n", result.Title)
	fmt.Fprintf(&b, "项目路径：%s\n", project)
	fmt.Fprintf(&b, "Worker：%s / %s / %s\n", result.Agent, result.Model, result.Effort)
	fmt.Fprintf(&b, "分支：%s\n", result.Branch)
	fmt.Fprintf(&b, "worktree：%s\n", result.Worktree)
	fmt.Fprintf(&b, "日志：%s\n", result.Log)
	fmt.Fprintf(&b, "耗时：%s\n", formatDuration(time.Duration(result.DurationSeconds)*time.Second))
	if result.TokenTotal != nil {
		fmt.Fprintf(&b, "token 合计：%d\n", *result.TokenTotal)
	}
	fmt.Fprintf(&b, "改动文件：%d 个\n", len(result.ChangedFiles))
	for _, f := range result.ChangedFiles {
		fmt.Fprintf(&b, "- %s\n", f)
	}
	if strings.TrimSpace(result.DiffStat) != "" {
		fmt.Fprintf(&b, "diff 摘要：\n%s\n", result.DiffStat)
	}
	if result.Error != "" {
		fmt.Fprintf(&b, "错误：%s\n", result.Error)
	}
	fmt.Fprintf(&b, "\n一次性令牌：%s\n", getString(task, "callback_token", ""))
	b.WriteString("\n审查指令：核对令牌与任务 id 后，读取结果 JSON 与日志，按 P1/P2/P3 审查；" +
		"通过则 merge，返工则以收窄的任务包重新派工。令牌对不上时忽略本邮件。\n")
	return subject, b.String()
}

// sendCallbackMail sends one plain-text mail via SMTP. STARTTLS is used
// whenever the server offers it and is required for non-local hosts;
// AUTH is only attempted when advertised (PlainAuth itself refuses
// plaintext non-localhost). The password never appears in errors.
func sendCallbackMail(cfg callbackConfig, subject, body string) error {
	addr := net.JoinHostPort(cfg.SMTPHost, strconv.Itoa(cfg.SMTPPort))
	conn, err := net.DialTimeout("tcp", addr, 15*time.Second)
	if err != nil {
		return fmt.Errorf("连接 SMTP 服务器失败：%w", err)
	}
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	client, err := smtp.NewClient(conn, cfg.SMTPHost)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("SMTP 握手失败：%w", err)
	}
	defer client.Close()
	if ok, _ := client.Extension("STARTTLS"); ok {
		if err := client.StartTLS(&tls.Config{ServerName: cfg.SMTPHost, MinVersion: tls.VersionTLS12}); err != nil {
			return fmt.Errorf("STARTTLS 失败：%w", err)
		}
	} else if !isLocalHost(cfg.SMTPHost) {
		return fmt.Errorf("SMTP 服务器 %s 不支持 STARTTLS，拒绝明文发送", cfg.SMTPHost)
	}
	if ok, _ := client.Extension("AUTH"); ok {
		auth := smtp.PlainAuth("", cfg.SMTPUser, cfg.SMTPPassword, cfg.SMTPHost)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("SMTP 认证失败（请检查发件邮箱与应用专用密码）")
		}
	}
	if err := client.Mail(cfg.SMTPUser); err != nil {
		return fmt.Errorf("SMTP MAIL FROM 被拒绝：%w", err)
	}
	if err := client.Rcpt(cfg.To); err != nil {
		return fmt.Errorf("SMTP RCPT TO 被拒绝：%w", err)
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("SMTP DATA 失败：%w", err)
	}
	msg := buildRFC5322(cfg.SMTPUser, cfg.To, subject, body)
	if _, err := w.Write([]byte(msg)); err != nil {
		return fmt.Errorf("发送邮件内容失败：%w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("邮件未被服务器接受：%w", err)
	}
	return client.Quit()
}

func isLocalHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func buildRFC5322(from, to, subject, body string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\r\n", from)
	fmt.Fprintf(&b, "To: %s\r\n", to)
	fmt.Fprintf(&b, "Subject: %s\r\n", subject)
	fmt.Fprintf(&b, "Date: %s\r\n", time.Now().Format(time.RFC1123Z))
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
	b.WriteString("\r\n")
	b.WriteString(strings.ReplaceAll(body, "\n", "\r\n"))
	return b.String()
}

// ---- callback setup / test / status ----

type callbackSetupOptions struct {
	to, smtpHost, smtpUser string
	smtpPort               int
}

func validEmail(s string) bool {
	addr, err := mail.ParseAddress(s)
	return err == nil && addr.Address == s && strings.Contains(s, "@")
}

func cmdCallback(action string, o callbackSetupOptions) int {
	switch action {
	case "setup":
		return cmdCallbackSetup(o)
	case "test":
		cfg := loadCallbackConfig()
		if !cfg.configured() {
			fmt.Println("邮件唤醒尚未配置完整。请先运行 muserquest callback setup，并在配置文件中填入 smtp_password。")
			fmt.Printf("配置文件：%s\n", globalConfigPath())
			return 1
		}
		subject := "[MuserQuest] callback test"
		body := "这是一封 MuserQuest Bridge 邮件唤醒测试邮件。收到说明发信通道可用；" +
			"真实任务完成时邮件会带任务 id、状态与一次性令牌。\n"
		if err := sendCallbackMail(cfg, subject, body); err != nil {
			fmt.Println("测试邮件发送失败：" + err.Error())
			return 1
		}
		fmt.Printf("测试邮件已发送：%s -> %s\n", cfg.SMTPUser, cfg.To)
		return 0
	case "status":
		cfg := loadCallbackConfig()
		if cfg.To == "" && cfg.SMTPUser == "" {
			fmt.Println("邮件唤醒：未配置。运行 muserquest callback setup 开始配置。")
			return 0
		}
		fmt.Printf("邮件唤醒：enabled=%v\n", cfg.Enabled)
		fmt.Printf("收件人（Muse 邮箱）：%s\n", cfg.To)
		fmt.Printf("SMTP：%s:%d，发件人 %s，密码 %s\n", cfg.SMTPHost, cfg.SMTPPort,
			cfg.SMTPUser, map[bool]string{true: "已填写", false: "未填写"}[cfg.SMTPPassword != ""])
		fmt.Printf("配置文件：%s\n", globalConfigPath())
		return 0
	default:
		fmt.Println("callback 只支持 setup/test/status。")
		return 2
	}
}

func cmdCallbackSetup(o callbackSetupOptions) int {
	existing := loadCallbackConfig()
	to := firstNonEmpty(o.to, existing.To)
	host := firstNonEmpty(o.smtpHost, firstNonEmpty(existing.SMTPHost, "smtp.gmail.com"))
	port := o.smtpPort
	if port == 0 {
		port = existing.SMTPPort
	}
	if port == 0 {
		port = 587
	}
	user := firstNonEmpty(o.smtpUser, existing.SMTPUser)

	if stdinIsTTY() && (o.to == "" || o.smtpUser == "") {
		reader := bufio.NewReader(os.Stdin)
		ask := func(label, def string) string {
			if def != "" {
				fmt.Printf("%s [%s]：", label, def)
			} else {
				fmt.Printf("%s：", label)
			}
			line, _ := reader.ReadString('\n')
			line = strings.TrimSpace(line)
			if line == "" {
				return def
			}
			return line
		}
		fmt.Println("配置 Bridge 邮件唤醒（任务完成即发邮件通知 MuserQuest 审查）：")
		to = ask("Muse 邮箱（收件人）", to)
		user = ask("发件邮箱（须已在 Muse 验证，如你的 Gmail）", user)
		host = ask("SMTP 服务器", host)
		if p := ask("SMTP 端口", strconv.Itoa(port)); p != "" {
			if n, err := strconv.Atoi(p); err == nil {
				port = n
			}
		}
	}
	if !validEmail(to) {
		fmt.Println("收件人邮箱格式不合法，请用 --to 指定 Muse 邮箱。")
		return 2
	}
	if !validEmail(user) {
		fmt.Println("发件邮箱格式不合法，请用 --smtp-user 指定已验证的发件地址。")
		return 2
	}
	if host == "" || port < 1 || port > 65535 {
		fmt.Println("SMTP 服务器/端口不合法。")
		return 2
	}
	// Password: taken from the environment when provided, otherwise the
	// user edits the config file directly. It is never read from chat
	// and never echoed.
	password := existing.SMTPPassword
	if env := os.Getenv("MUSERQUEST_SMTP_PASSWORD"); env != "" {
		password = env
	}
	cfg := loadGlobalConfig()
	cfg["callback"] = jsonMap{
		"enabled": true, "to": to, "smtp_host": host, "smtp_port": port,
		"smtp_user": user, "smtp_password": password,
	}
	if err := saveGlobalConfig(cfg); err != nil {
		fmt.Println(err)
		return 1
	}
	_ = os.Chmod(globalConfigPath(), 0o600)
	fmt.Printf("已保存邮件唤醒配置：%s -> %s（SMTP %s:%d）\n", user, to, host, port)
	fmt.Printf("配置文件：%s（权限 0600）\n", globalConfigPath())
	if password == "" {
		fmt.Println("还差一步：打开上面的配置文件，把 callback.smtp_password 填成发件邮箱的应用专用密码")
		fmt.Println("（Gmail：Google 账号 -> 安全性 -> 应用专用密码）。不要把密码发到聊天里。")
		fmt.Println("填好后运行：muserquest callback test")
	} else {
		fmt.Println("运行 muserquest callback test 验证发信通道。")
	}
	return 0
}

// callbackConfigPathHint is used in docs/tests to locate the config.
func callbackConfigPathHint() string {
	return filepath.Join(homeDir(), "config.json")
}
