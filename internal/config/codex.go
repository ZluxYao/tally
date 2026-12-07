package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// InstallCodexHooks 将 tally 命令合并进 Codex 的用户级配置。返回 false 表示这台机器还没有 Codex 配置目录。
func (c Config) InstallCodexHooks() (bool, error) {
	dir := os.Getenv("CODEX_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return false, err
		}
		dir = filepath.Join(home, ".codex")
	}
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	path := filepath.Join(dir, "hooks.json")
	// 用户可能用符号链接管理配置；原子替换应落在链接的目标上。
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		path, err = filepath.EvalSymlinks(path)
		if err != nil {
			return false, err
		}
	}
	return true, c.mergeCodexHooks(path)
}

var safeBearer = regexp.MustCompile(`^[A-Za-z0-9._~+/=-]+$`)

// 只认 tally 自己生成的整条命令，不能按 URL 子串匹配后覆盖用户的脚本。
var tallyCodexCommand = regexp.MustCompile(`^(curl -s -m 2 -o /dev/null|curl\.exe -s -m 2 -o NUL) -X POST -H "Authorization: Bearer [A-Za-z0-9._~+/=-]+" --data-binary @- http://127\.0\.0\.1:[0-9]+/v1/hook/codex/(busy|waiting|done|end)$`)

func (c Config) mergeCodexHooks(path string) error {
	if !safeBearer.MatchString(c.Token) {
		return errors.New("访问凭证含有 hook 命令不支持的字符")
	}
	raw, err := os.ReadFile(path)
	missing := errors.Is(err, os.ErrNotExist)
	if err != nil && !missing {
		return err
	}

	// 用 UseNumber 保住其它工具可能写入的大整数。
	doc := map[string]any{}
	if !missing {
		if !json.Valid(raw) {
			return errors.New("hooks.json 格式有误")
		}
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		if err := decoder.Decode(&doc); err != nil || doc == nil {
			return errors.New("hooks.json 顶层应为对象")
		}
	}
	if _, ok := doc["hooks"]; !ok {
		doc["hooks"] = map[string]any{}
	}
	hooks, ok := doc["hooks"].(map[string]any)
	if !ok {
		return errors.New("hooks 字段应为对象")
	}

	curl := "curl -s -m 2 -o /dev/null"
	if runtime.GOOS == "windows" {
		curl = "curl.exe -s -m 2 -o NUL"
	}
	changed := false
	for event, action := range map[string]string{
		"UserPromptSubmit": "busy", "PreToolUse": "busy", "PermissionRequest": "waiting",
		"Stop": "done", "SessionEnd": "end",
	} {
		command := fmt.Sprintf(`%s -X POST -H "Authorization: Bearer %s" --data-binary @- http://127.0.0.1:%d/v1/hook/codex/%s`, curl, c.Token, c.Port, action)
		groups, ok := hooks[event].([]any)
		if _, exists := hooks[event]; exists && !ok {
			return fmt.Errorf("%s 应为数组", event)
		}
		found := false
		for _, item := range groups {
			group, _ := item.(map[string]any)
			handlers, ok := group["hooks"].([]any)
			if !ok {
				return fmt.Errorf("%s 缺少 hooks 数组", event)
			}
			for _, entry := range handlers {
				h, _ := entry.(map[string]any)
				old, _ := h["command"].(string)
				if h["type"] != "command" || !strings.HasSuffix(old, "/"+action) || !tallyCodexCommand.MatchString(old) {
					continue
				}
				found = true
				if old != command {
					h["command"] = command
					changed = true
				}
			}
		}
		if !found {
			timeout := 5
			if event == "SessionEnd" {
				timeout = 3
			}
			handler := map[string]any{"type": "command", "command": command, "timeout": timeout}
			hooks[event] = append(groups, map[string]any{"hooks": []any{handler}})
			changed = true
		}
	}
	if !changed {
		return nil
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	current, err := os.ReadFile(path)
	if !(missing && errors.Is(err, os.ErrNotExist)) && (err != nil || missing || !bytes.Equal(raw, current)) {
		return errors.New("hooks.json 在接入期间发生变化，请重新打开 tally 后重试")
	}
	return writeAtomic(path, append(data, '\n'))
}
