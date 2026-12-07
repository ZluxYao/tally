package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

const keyboardsFile = "keyboards.json"

// Keyboards 是用户对「已连接的键盘」做过的选择，落盘在 keyboards.json。
//
// 单独一个文件而不是塞进 Config：Config 的字段必须可比较（见它的注释），
// 而这里天然是 map 和切片。键一律是 "vid:pid" 四位十六进制，不用序列号和设备路径：
// 序列号是可识别信息，路径重新插拔就变。
type Keyboards struct {
	// Current 是界面上正在看的那一把，空表示跟着 tally 接管的那把走。
	Current string `json:"current,omitempty"`
	// Profiles 记每把没适配的键盘用户选了哪个配列。
	Profiles map[string]string `json:"profiles,omitempty"`
	// Hidden 是用户从列表里隐藏掉的设备：很多鼠标接收器也报一个键盘接口。
	Hidden []string `json:"hidden,omitempty"`
}

// LoadKeyboards 读取键盘选择。文件不存在时返回空值，不落盘。
func LoadKeyboards() (Keyboards, error) {
	var k Keyboards
	path, err := filePath(keyboardsFile)
	if err != nil {
		return k, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return k, nil
	}
	if err != nil {
		return k, fmt.Errorf("读取键盘选择 %s 失败: %w", path, err)
	}
	if err := json.Unmarshal(data, &k); err != nil {
		return Keyboards{}, fmt.Errorf("键盘选择文件 %s 有问题（改正它，或者删掉重新选）: %w", path, err)
	}
	return k, nil
}

// SaveKeyboards 把键盘选择原子地写回磁盘。
func SaveKeyboards(k Keyboards) error {
	path, err := filePath(keyboardsFile)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(k, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化键盘选择失败: %w", err)
	}
	if err := writeAtomic(path, append(data, '\n')); err != nil {
		return fmt.Errorf("保存键盘选择失败: %w", err)
	}
	return nil
}
