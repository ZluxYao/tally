package config

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/ZluxYao/tally/internal/device"
)

// 编译期确认 *Vault 满足 device.Vault：接口一改签名，这里先报错，
// 而不是等到驱动拿它去接管设备时才发现。
var _ device.Vault = (*Vault)(nil)

// Vault 把原始配置分设备保存在 devices 目录，兼容旧版的 vault.json。
//
// 新记录是单份 JSON 编码的原始字节，旧记录按设备 ID 从原表迁入。
//
// 同一个实例可以被多个 goroutine 并发使用（多台设备各自在接管）。
// 不在内存里缓存：每次都从盘上读，盘就是唯一的真相。Remember 一辈子只在
// 首次接管时调用几次，没有性能可省，缓存只会多一个和文件对不上的机会。
type Vault struct {
	mu   sync.Mutex
	path string
}

// OpenVault 返回指向配置目录下 vault.json 的保险库。
//
// 只定位文件，不读也不建：文件不存在就是「什么都没记过」，
// 第一次 Remember 时才会创建。
func OpenVault() (*Vault, error) {
	path, err := filePath(vaultFile)
	if err != nil {
		return nil, err
	}
	return &Vault{path: path}, nil
}

// Remember 记住某个设备的原始配置。已经有记录的设备**绝不覆盖**，直接返回 nil。
//
// 这是这个类型存在的全部理由：进程被强杀（点窗口的 ✕、崩溃、断电）不会走
// 还原流程，设备上留着的是我们写进去的值。下次启动时驱动照常读设备当前配置
// 来 Remember —— 如果这里覆盖了，就会把**我们自己写的**亮度记成用户的，
// 而用户真正的设置从此永久丢失。前身项目就是这么把用户原本的亮度 14 弄丢的。
//
// 「已存在就跳过」不算错误：驱动不该、也没法知道自己是不是第一次接管这台设备。
func (v *Vault) Remember(deviceID string, raw []byte) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	path := v.pristinePath(deviceID)
	if data, err := os.ReadFile(path); err == nil {
		var saved []byte
		return json.Unmarshal(data, &saved)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	m, err := v.load()
	if err != nil {
		// 读不出来时不能当成空表继续写：那会把文件里其它设备的原始配置全部盖掉。
		return err
	}
	if old, ok := m[deviceID]; ok {
		// 旧保险库是首次接管前的原值。升级时设备可能还留着 tally 写的值。
		raw, err = base64.StdEncoding.DecodeString(old)
		if err != nil {
			return fmt.Errorf("解析旧保险库记录失败: %w", err)
		}
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return fmt.Errorf("序列化保险库失败: %w", err)
	}
	// 首次备份落盘成功后才允许改设备。
	if err := writeAtomic(path, append(data, '\n')); err != nil {
		return fmt.Errorf("保存设备 %s 的原始配置失败: %w", deviceID, err)
	}
	return nil
}

// Recall 取回某个设备的原始配置，第二个返回值表示有没有记录。
func (v *Vault) Recall(deviceID string) ([]byte, bool, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	data, err := os.ReadFile(v.pristinePath(deviceID))
	if err == nil {
		var raw []byte
		if err := json.Unmarshal(data, &raw); err != nil {
			return nil, false, err
		}
		return raw, true, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, false, err
	}
	m, err := v.load()
	if err != nil {
		return nil, false, err
	}
	s, ok := m[deviceID]
	if !ok {
		return nil, false, nil
	}
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, false, fmt.Errorf("保险库 %s 里设备 %s 的记录不是合法的 base64"+
			"（文件可能被手工改过）: %w", v.path, deviceID, err)
	}
	return raw, true, nil
}

func (v *Vault) pristinePath(id string) string {
	// 老驱动可能把任意 USB 序列号拼进 ID；只用可移植的文件名。
	if !filepath.IsLocal(id) || strings.ContainsAny(id, `/\:<>"|?*`) || len(id) > 120 {
		id = fmt.Sprintf("%x", sha256.Sum256([]byte(id)))
	}
	return filepath.Join(filepath.Dir(v.path), "devices", id+".pristine.json")
}

// PendingRestore 表示上一次临时写灯之后，进程是否还欠这把键盘一次还原。
func (v *Vault) PendingRestore(id string) (bool, error) {
	_, err := os.Stat(v.pristinePath(id) + ".active")
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// SetPendingRestore 在第一条写灯命令前标记，核实原值恢复后清除。
func (v *Vault) SetPendingRestore(id string, pending bool) error {
	path := v.pristinePath(id) + ".active"
	if pending {
		return writeAtomic(path, []byte("1\n"))
	}
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// load 读出整张表。文件不存在返回空表；调用方必须持有 v.mu。
func (v *Vault) load() (map[string]string, error) {
	m := map[string]string{}
	data, err := os.ReadFile(v.path)
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取保险库 %s 失败: %w", v.path, err)
	}
	if err := json.Unmarshal(data, &m); err != nil {
		// 不要自作主张地重建：这个文件坏了意味着用户的原始设置可能就在里面，
		// 覆盖掉就再也找不回来。让用户看见，手工修或者确认后删掉。
		return nil, fmt.Errorf("解析保险库 %s 失败（里面存着设备的原始设置，"+
			"请先备份再检查内容是否为合法 JSON）: %w", v.path, err)
	}
	return m, nil
}
