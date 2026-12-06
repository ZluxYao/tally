package config

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/ZluxYao/tally/internal/device"
)

// 编译期确认 *Vault 满足 device.Vault：接口一改签名，这里先报错，
// 而不是等到驱动拿它去接管设备时才发现。
var _ device.Vault = (*Vault)(nil)

// Vault 是设备原始配置的保险库，落盘在配置目录下的 vault.json。
//
// 文件内容是 map[设备 id]base64(原始字节)。显式做 base64 而不是直接存 []byte
// 让 encoding/json 代劳：结果其实一样，但 map[string]string 打开一看就知道
// 每个值是什么，不用去翻 json 包的文档才明白那串字符怎么来的。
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

	m, err := v.load()
	if err != nil {
		// 读不出来时不能当成空表继续写：那会把文件里其它设备的原始配置全部盖掉。
		return err
	}
	if _, ok := m[deviceID]; ok {
		return nil
	}
	m[deviceID] = base64.StdEncoding.EncodeToString(raw)

	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化保险库失败: %w", err)
	}
	// 必须原子写：写到一半断电留下半个 JSON，下次 load 失败，
	// 等于所有设备的原始配置一起丢了 —— 正是保险库要防的那件事。
	//
	// 这里持锁写文件是刻意的：读-改-写必须是一个整体，否则两台设备同时首次接管，
	// 后写的会用旧快照把先写的那条冲掉。
	if err := writeAtomic(v.path, append(data, '\n')); err != nil {
		return fmt.Errorf("保存设备 %s 的原始配置失败: %w", deviceID, err)
	}
	return nil
}

// Recall 取回某个设备的原始配置，第二个返回值表示有没有记录。
func (v *Vault) Recall(deviceID string) ([]byte, bool, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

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
