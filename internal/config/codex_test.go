package config

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestInstallCodexHooks(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CODEX_HOME", dir)
	path := filepath.Join(dir, "hooks.json")
	cfg := Config{Token: "first-token", Port: 3456}
	install := func() {
		t.Helper()
		if ok, err := cfg.InstallCodexHooks(); !ok || err != nil {
			t.Fatalf("安装结果 %v，错误 %v", ok, err)
		}
	}
	read := func() []byte {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	install()
	first := read()
	if bytes.Count(first, []byte("first-token")) != 5 {
		t.Fatal("首次安装应生成五条上报命令")
	}

	// 模拟旧版手动安装，文件使用不同缩进。无变化必须连字节都保留。
	compact := &bytes.Buffer{}
	if err := json.Compact(compact, first); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, compact.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	install()
	if !bytes.Equal(read(), compact.Bytes()) {
		t.Fatal("重复启动改写了已有配置")
	}

	// 在旧命令前插入用户自己的 hook。该命令的位置决定 Codex 保存信任的 key。
	old := bytes.Replace(compact.Bytes(), []byte(`"Stop":[`), []byte(`"Stop":[{"hooks":[{"type":"command","command":"custom-hook"}]},`), 1)
	if err := os.WriteFile(path, old, 0600); err != nil {
		t.Fatal(err)
	}
	cfg.Token, cfg.Port = "next-token", 4100
	install()
	updated := read()
	if bytes.Contains(updated, []byte("first-token")) || bytes.Count(updated, []byte("next-token")) != 5 || bytes.Count(updated, []byte(":4100/")) != 5 {
		t.Fatal("旧配置迁移后命令数量或目标错误")
	}
	var doc struct {
		Hooks map[string][]struct {
			Hooks []struct{ Command string }
		}
	}
	if err := json.Unmarshal(updated, &doc); err != nil || len(doc.Hooks["Stop"]) != 2 || doc.Hooks["Stop"][0].Hooks[0].Command != "custom-hook" {
		t.Fatal("其它 hook 被移动或覆盖")
	}
}

func TestCodexInvalidConfigPreserved(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CODEX_HOME", dir)
	cfg := Config{Port: 3456, Token: "sample"}
	for _, invalid := range []string{`null`, `{"hooks":`, `{"hooks":{"Stop":{}}}`} {
		path := filepath.Join(dir, "hooks.json")
		if err := os.WriteFile(path, []byte(invalid), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := cfg.InstallCodexHooks(); err == nil {
			t.Fatal("损坏的配置应报告错误")
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != invalid {
			t.Fatal("损坏的配置被覆盖")
		}
	}
}
