// Package config 负责配置读写和设备原始配置保险库。
//
// 这个包是进程里唯一碰配置目录的地方。注意 AGENTS.md 第 4 条硬规矩：
// 配置文件只给**守护进程自己**读，跨进程传状态一律走环回 HTTP。
// hook 可能跑在带路径重定向的沙箱里，和守护进程对同一个路径看到的内容不一样，
// 所以 hook 需要的东西（端口、token）必须在安装时烘进它的命令行。
package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ZluxYao/tally/internal/keys"
	"github.com/ZluxYao/tally/internal/rules"
)

const (
	// DefaultPort 是本地 HTTP 入口的默认端口，界面也开在这个端口上。
	//
	// 这个端口会被烘进每一个已安装的 hook，改它就得重装所有 hook。
	// 撞上别的程序时在配置文件里改 port。
	DefaultPort = 3456

	// DefaultBrightness 是接管设备后使用的亮度（0..255 的百分比语义由驱动解释）。
	DefaultBrightness = 75
)

// 配置目录下的文件名。
const (
	configFile = "config.json"
	keysFile   = "keys.json"
	rulesFile  = "rules.json"
	vaultFile  = "vault.json"
)

// Config 是 tally 的配置，JSON 落盘在 Dir() 下的 config.json。
//
// 所有字段都必须是可比较的类型（别塞切片和 map）：Load 靠 `!=` 判断有没有
// 真的补过默认值，以此决定要不要回写文件。加个切片字段编译就会在那里炸。
type Config struct {
	// ChatGPT 表示用户已开启桌面聊天窗口联动。
	ChatGPT bool `json:"chatgpt,omitempty"`
	// Claude 表示用户已开启 Claude 桌面窗口联动。
	Claude bool `json:"claude,omitempty"`
	// Port 是本地 HTTP 入口监听的端口，同时充当单实例锁（见 singleton.go）。
	Port int `json:"port"`

	// Token 是本地 API 的访问凭证，见 newToken 对它为什么必须稳定的说明。
	Token string `json:"token"`

	// Brightness 是接管设备后设置的亮度。
	Brightness uint8 `json:"brightness"`

	// Restore 表示退出时是否把设备还原成保险库里的原始配置。
	//
	// 默认是 true，而 bool 的零值是 false —— 所以这个字段在老配置文件里缺失时
	// 只能靠 Load 里「先填默认值再 Unmarshal」保住。normalize 救不了它：
	// 解析完之后 false 到底是用户配的还是字段根本不存在，已经分不出来了。
	Restore bool `json:"restore"`

	// Keyboard 是用户手选的键盘文件 id，没有设备能自动匹配时用它决定界面画哪把键盘。
	// 空表示没选过：normalize 不给它补默认值，「用哪个模板兜底」由键盘文件库决定，
	// 写死在这里的话库里换了模板，老用户的配置文件里还留着一个不存在的 id。
	Keyboard string `json:"keyboard,omitempty"`
}

// Dir 返回配置目录：Windows 下是 %AppData%\tally，macOS 下是
// ~/Library/Application Support/tally。
//
// 只拼路径，不创建目录 —— 创建交给真正要写文件的 Save，免得一个单纯的
// 读操作在用户磁盘上留下空目录。
func Dir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("定位用户配置目录失败: %w", err)
	}
	return filepath.Join(base, "tally"), nil
}

// Load 读取配置。文件不存在时生成一份默认配置（含随机 token）并落盘后返回。
//
// 老配置文件缺字段时补默认值。这不是锦上添花：项目会一直加字段，而 Go 的零值
// 和「用户明确配成 0」长得一模一样，不补的话老用户升级后行为直接突变 ——
// Port 变 0 谁也连不上，Restore 变 false 退出时就不还原设备了。
func Load() (Config, error) {
	path, err := filePath(configFile)
	if err != nil {
		return Config{}, err
	}

	// 从默认值开始反序列化，而不是从零值：json.Unmarshal 只覆盖 JSON 里真实
	// 出现过的字段，缺失的字段会保留这里填好的默认值。这是 Restore 这种
	// 「默认 true」的 bool 唯一救得回来的办法。
	cfg := defaults()

	data, readErr := os.ReadFile(path)
	switch {
	case readErr == nil:
		if err := json.Unmarshal(data, &cfg); err != nil {
			// 不要把坏文件当空文件处理：直接报错让用户看见，
			// 否则下面一落盘，他原来的 token 和设置就被默认值盖掉了。
			return Config{}, fmt.Errorf("解析配置文件 %s 失败（文件可能被手工改坏了，"+
				"确认内容是合法 JSON，或者删掉它让 tally 重新生成）: %w", path, err)
		}
	case errors.Is(readErr, os.ErrNotExist):
		// 首次启动，下面 normalize 会补出 token。
	default:
		return Config{}, fmt.Errorf("读取配置文件 %s 失败: %w", path, readErr)
	}

	normalized := cfg.normalize()

	// 补出来的东西必须立刻落盘，尤其是 token：它要烘进 hook 的命令行，
	// 每次启动都重新生成一个的话，已经装好的 hook 会集体鉴权失败。
	// 首次启动时 token 必定是补出来的，所以这个判断顺带覆盖了「文件不存在」。
	if normalized != cfg {
		if err := Save(normalized); err != nil {
			return Config{}, err
		}
	}
	return normalized, nil
}

// Save 把配置原子地写回磁盘。
func Save(c Config) error {
	path, err := filePath(configFile)
	if err != nil {
		return err
	}
	// 带缩进：用户会手工改这个文件（改端口、改亮度），一行流的 JSON 不好改。
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化配置失败: %w", err)
	}
	if err := writeAtomic(path, append(data, '\n')); err != nil {
		return fmt.Errorf("保存配置失败: %w", err)
	}
	return nil
}

// LoadRules 读取显示规则。文件不存在时返回开箱预设，不落盘 ——
// 没改过规则的用户，以后预设调整了能自动跟上。
//
// 规则单独一个文件而不是塞进 Config：Config 的字段必须可比较（见它的注释），
// 而规则是一张表。
func LoadRules() (rules.Set, error) {
	path, err := filePath(rulesFile)
	if err != nil {
		return rules.Set{}, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return rules.Default(), nil
	}
	if err != nil {
		return rules.Set{}, fmt.Errorf("读取规则文件 %s 失败: %w", path, err)
	}
	var set rules.Set
	if err := json.Unmarshal(data, &set); err != nil {
		return rules.Set{}, fmt.Errorf("规则文件 %s 有问题（改正它，或者删掉让 tally 用回预设）: %w", path, err)
	}
	// 文件是旧版本存的话，把后来新增的内置预设补进去。只在内存里补，下次保存才落盘
	set.Seed()
	return set, nil
}

// SaveRules 把显示规则原子地写回磁盘。
func SaveRules(set rules.Set) error {
	path, err := filePath(rulesFile)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(set, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化规则失败: %w", err)
	}
	if err := writeAtomic(path, append(data, '\n')); err != nil {
		return fmt.Errorf("保存规则失败: %w", err)
	}
	return nil
}

// LoadKeys 读取实体按键的绑定。文件不存在时返回开箱绑定，不落盘，道理同 LoadRules。
func LoadKeys() ([]keys.Binding, error) {
	path, err := filePath(keysFile)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return keys.Default(), nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取按键文件 %s 失败: %w", path, err)
	}
	var b []keys.Binding
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, fmt.Errorf("按键文件 %s 有问题（改正它，或者删掉让 tally 用回默认）: %w", path, err)
	}
	if b, err = keys.Validate(b); err != nil {
		return nil, fmt.Errorf("按键文件 %s 有问题（改正它，或者删掉让 tally 用回默认）: %w", path, err)
	}
	return b, nil
}

// SaveKeys 把实体按键的绑定原子地写回磁盘。
func SaveKeys(b []keys.Binding) error {
	path, err := filePath(keysFile)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化按键绑定失败: %w", err)
	}
	if err := writeAtomic(path, append(data, '\n')); err != nil {
		return fmt.Errorf("保存按键绑定失败: %w", err)
	}
	return nil
}

// defaults 返回默认配置，但**不含** token。
//
// token 刻意留空交给 normalize 去补：Load 要靠「补之前 vs 补之后」的比较
// 决定要不要回写文件，如果这里就随机生成一个，那么一个缺 token 的老配置文件
// 读进来会显得「什么都没补」，于是不回写，于是下次启动又是一个新 token。
func defaults() Config {
	return Config{
		Port:       DefaultPort,
		Brightness: DefaultBrightness,
		Restore:    true,
	}
}

// normalize 把零值字段补成默认值，返回补好的副本。
//
// 返回副本而不就地改，是为了让调用方能和原值比一下，知道有没有真的补过东西 ——
// 否则就只能每次启动都重写一遍配置文件。
func (c Config) normalize() Config {
	if c.Port == 0 {
		c.Port = DefaultPort
	}
	if c.Brightness == 0 {
		// 亮度 0 就是灭屏，没人会刻意这么配，把它当成「没设置过」是安全的：
		// 想让键盘别亮的用户关的是整个 tally，不是把亮度调到 0。
		c.Brightness = DefaultBrightness
	}
	if c.Token == "" {
		c.Token = newToken()
	}
	return c
}

// newToken 生成本地 API 的 token：32 个十六进制字符，即 16 字节熵。
//
// 这个 token 在安装 hook 时必须**烘进 hook 的命令行**（写成 curl 的请求头），
// 绝不能让 hook 自己去读这个共享文件 —— AGENTS.md 第 4 条硬规矩：
// hook 由 agent 拉起，可能落在带路径重定向的沙箱里，守护进程是沙箱外的进程。
// 两侧对同一个路径，解析出的字符串一模一样、readdir 也不报错，但一边有文件、
// 另一边是空的，而且两边都不会报错。前身项目就是这么黑屏的，查了很久。
//
// 推论：换 token 等于让所有已装的 hook 失效，必须连带重装。别随手重新生成。
func newToken() string {
	var b [16]byte
	// Go 1.24 起 crypto/rand.Read 不再返回错误（底层熵源失败时直接 panic 掉进程），
	// 所以这里不需要 error 返回值。在一台取不到随机数的机器上继续跑、
	// 用一个可猜的 token 守着用户的键盘，才是更坏的结局。
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// filePath 拼出配置目录下某个文件的完整路径。
func filePath(name string) (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, name), nil
}

// writeAtomic 把 data 原子地写进 path，目录不存在时自动创建。
//
// 不能直接 os.WriteFile：它先把文件截断再写，这中间断电或被强杀，留在盘上的
// 就是半个 JSON，下次启动解析失败 —— 对保险库来说，那等于用户的原始设置没了。
// 先写同目录的临时文件再 rename：同一个文件系统上的 rename 是原子的，
// 任何时刻读到的都是完整的旧版本或完整的新版本。
func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	// 0o700 而不是 0o755：这个目录里有 API token，没有理由让同机其它用户看见。
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("创建配置目录 %s 失败: %w", dir, err)
	}

	// 临时文件必须和目标**同目录**：跨文件系统的 rename 会直接失败，
	// 而 os.TempDir() 完全可能在另一个卷上。CreateTemp 建出来的权限是 0600，
	// 正好是 token 该有的权限。
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp")
	if err != nil {
		return fmt.Errorf("创建临时文件失败: %w", err)
	}
	tmp := f.Name()
	// 失败路径上要清掉临时文件，不然配置目录里会慢慢堆满 .config.json.tmp123456。
	// rename 成功之后这个 Remove 作用在已经不存在的路径上，忽略返回值即可。
	defer os.Remove(tmp)

	if _, err := f.Write(data); err != nil {
		f.Close()
		return fmt.Errorf("写入临时文件失败: %w", err)
	}
	// Sync 不能省。rename 只保证目录项要么指向旧文件要么指向新文件，
	// 不保证新文件的内容已经真的落到盘上 —— 断电后可能 rename 生效了而内容是空的，
	// 这正是我们想避免的那种损坏。
	if err := f.Sync(); err != nil {
		f.Close()
		return fmt.Errorf("刷盘失败: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("关闭临时文件失败: %w", err)
	}

	// Windows 上 os.Rename 会替换已存在的目标（走 MoveFileEx + REPLACE_EXISTING），
	// 但目标正被别的进程以独占方式打开时会失败，所以调用方要能容忍这里偶发报错。
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("替换文件 %s 失败: %w", path, err)
	}
	return nil
}
