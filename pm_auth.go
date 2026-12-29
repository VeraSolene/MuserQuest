package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func pmAuthDir() string {
	return filepath.Join(homeDir(), "pm-auth")
}

func pmAuthPath(project string) string {
	sum := sha256.Sum256([]byte(absPath(project)))
	return filepath.Join(pmAuthDir(), hex.EncodeToString(sum[:])+".json")
}

func newPMAuthToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func hashPMAuthToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func loadPMAuthRecord(project string) (jsonMap, bool) {
	data, ok := readJSON(pmAuthPath(project), nil).(jsonMap)
	return data, ok
}

func savePMAuthHash(project, token string) error {
	if token == "" {
		return errors.New(tr("PM 认证令牌不能为空"))
	}
	if err := os.MkdirAll(pmAuthDir(), 0o700); err != nil {
		return err
	}
	path := pmAuthPath(project)
	if err := writeJSON(path, jsonMap{
		"project": absPath(project), "hash": hashPMAuthToken(token), "created_at": now(),
	}); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}

func rotatePMAuthToken(project string) (string, error) {
	token, err := newPMAuthToken()
	if err != nil {
		return "", err
	}
	if err := savePMAuthHash(project, token); err != nil {
		return "", err
	}
	return token, nil
}

// ensurePMAuthOnInit creates a token for a new project, or for a
// registered project whose auth record is missing. A re-init of an
// existing registered project keeps the previous token unless the caller
// explicitly rotates it (for example after quarantining imported state).
func ensurePMAuthOnInit(project string, rotate bool) (token string, generated bool, err error) {
	if !rotate {
		if _, ok := loadPMAuthRecord(project); ok {
			return "", false, nil
		}
	}
	token, err = rotatePMAuthToken(project)
	if err != nil {
		return "", false, err
	}
	return token, true, nil
}

func verifyPMAuth(project, token string) error {
	record, ok := loadPMAuthRecord(project)
	if !ok {
		return fmt.Errorf(tr("项目尚未配置 PM 认证令牌；请先运行 muserquest pm token %s"), absPath(project))
	}
	expected := getString(record, "hash", "")
	if expected == "" {
		return errors.New(tr("PM 认证记录损坏；请运行 muserquest pm token <project> 重新生成"))
	}
	if token == "" {
		return errors.New(tr("PM 请求缺少 auth 令牌"))
	}
	if len(token) > 512 {
		return errors.New(tr("PM 请求认证失败"))
	}
	actual := hashPMAuthToken(token)
	if subtle.ConstantTimeCompare([]byte(expected), []byte(actual)) != 1 {
		return errors.New(tr("PM 请求认证失败"))
	}
	return nil
}

func printPMAuthToken(project, token string) {
	fmt.Println(tr("PM 请求认证令牌（只显示这一次；再次生成会立即轮换旧令牌）："))
	fmt.Println(token)
	fmt.Println(tr("请把令牌交给项目侧聊；每个 PM 请求顶层需要包含 \"auth\": \"<token>\"。"))
	fmt.Println(tr("不要写入仓库、任务、审查 note、日志或聊天记录；丢失后运行："))
	fmt.Printf("  muserquest pm token %s\n", project)
}

func cmdPMToken(project string) int {
	project = absPath(project)
	if info, err := os.Stat(project); err != nil || !info.IsDir() {
		fmt.Println(tr("项目目录不存在："), project)
		return 1
	}
	if !isRegisteredProject(project) {
		fmt.Println(tr("项目尚未注册；请先运行 muserquest init，再生成 PM 认证令牌。"))
		return 1
	}
	token, err := rotatePMAuthToken(project)
	if err != nil {
		fmt.Println(tr("生成 PM 认证令牌失败："), err)
		return 1
	}
	printPMAuthToken(project, token)
	return 0
}

func cmdPMStatus(project string) int {
	project = absPath(project)
	record, ok := loadPMAuthRecord(project)
	if !ok {
		fmt.Println(tr("PM 请求认证：未配置。运行 muserquest pm token <project> 生成令牌。"))
		return 1
	}
	fmt.Println(tr("PM 请求认证：已启用"))
	if createdAt := getString(record, "created_at", ""); createdAt != "" {
		fmt.Println(tr("创建时间："), createdAt)
	}
	fmt.Println(tr("认证记录只保存令牌哈希；原始令牌不会从本地记录中恢复。"))
	return 0
}
