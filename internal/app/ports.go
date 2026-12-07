package app

import (
	"fmt"
	"log"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ZluxYao/tally/internal/api"
	"github.com/ZluxYao/tally/internal/config"
	"github.com/ZluxYao/tally/internal/device"
	"github.com/ZluxYao/tally/internal/device/hid"
)

// scanEvery 是键盘列表的保鲜期。界面每秒十几次来问「现在看的是哪把」，
// 而枚举 HID 在 Windows 上要几十毫秒，不能每次都真去扫。
const scanEvery = 3 * time.Second

// HID 的「通用桌面 / 键盘」用途。很多鼠标接收器也报这个接口，
// 所以它只说明「像键盘」，认错的交给用户在界面上隐藏。
const (
	usagePageDesktop = 0x0001
	usageKeyboard    = 0x06
)

// plugged 是扫到的一把像键盘的设备。故意不带序列号和设备路径：
// 序列号是可识别信息，路径重新插拔就变，都不该流到界面和配置里。
type plugged struct {
	vid, pid uint16
	name     string
}

// scanner 缓存「插着哪些键盘」。过期后在后台重扫、先把旧结果交出去，
// 这样镜像的帧轮询不会每隔几秒卡一下。
type scanner struct {
	mu   sync.Mutex
	at   time.Time
	list []plugged
	busy bool
}

func (c *scanner) get() []plugged {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.at.IsZero() {
		c.list, c.at = scanKeyboards(), time.Now()
		return c.list
	}
	if time.Since(c.at) > scanEvery && !c.busy {
		c.busy = true
		go func() {
			list := scanKeyboards()
			c.mu.Lock()
			c.list, c.at, c.busy = list, time.Now(), false
			c.mu.Unlock()
		}()
	}
	return c.list
}

func scanKeyboards() []plugged {
	all, err := hid.Enumerate()
	if err != nil {
		log.Printf("列出已连接的键盘失败: %v", err)
		return nil
	}
	var out []plugged
	seen := map[string]int{}
	for _, i := range all {
		// 报不出总线的是系统里的虚拟键盘（远程桌面、驱动自己造的），不是用户桌上的东西
		if i.UsagePage != usagePageDesktop || i.Usage != usageKeyboard || i.Bus == "" {
			continue
		}
		id := portID(i.VendorID, i.ProductID)
		name := strings.TrimSpace(i.Product)
		// 一把键盘会报好几个接口，按 VID / PID 合成一条，名字取第一个非空的
		if at, ok := seen[id]; ok {
			if out[at].name == "" {
				out[at].name = name
			}
			continue
		}
		seen[id] = len(out)
		out = append(out, plugged{vid: i.VendorID, pid: i.ProductID, name: name})
	}
	return out
}

func portID(vid, pid uint16) string { return fmt.Sprintf("%04x:%04x", vid, pid) }

// Ports 实现 api.Keyboard。接管着的排最前，其余按名字排，顺序稳定界面才不会跳。
func (s *screen) Ports() []api.KeyboardPort {
	found := s.scan.get()

	s.mu.Lock()
	defer s.mu.Unlock()
	held := ""
	if u, ok := s.kb.(device.USBDevice); ok {
		vid, pid := u.USBID()
		held = portID(vid, pid)
		// 刚接管、列表还没来得及重扫时也要有它
		if !slices.ContainsFunc(found, func(p plugged) bool { return p.vid == vid && p.pid == pid }) {
			found = append(slices.Clone(found), plugged{vid: vid, pid: pid})
		}
	}
	out := make([]api.KeyboardPort, 0, len(found))
	for _, p := range found {
		id := portID(p.vid, p.pid)
		out = append(out, api.KeyboardPort{
			ID: id, VID: p.vid, PID: p.pid, Name: p.name,
			Held:    id == held,
			Profile: s.kbs.Profiles[id],
			Hidden:  slices.Contains(s.kbs.Hidden, id),
		})
	}
	sort.SliceStable(out, func(a, b int) bool {
		if out[a].Held != out[b].Held {
			return out[a].Held
		}
		if out[a].Name != out[b].Name {
			return out[a].Name < out[b].Name
		}
		return out[a].ID < out[b].ID
	})
	return out
}

// Viewing 实现 api.Keyboard。
func (s *screen) Viewing() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.kbs.Current
}

// saveKeyboards 在持锁的情况下改一份副本、落盘成功后才换上，
// 存盘失败时内存里的状态不会和磁盘上的分叉。
func (s *screen) saveKeyboards(change func(k *config.Keyboards)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := config.Keyboards{Current: s.kbs.Current, Hidden: slices.Clone(s.kbs.Hidden), Profiles: map[string]string{}}
	for k, v := range s.kbs.Profiles {
		next.Profiles[k] = v
	}
	change(&next)
	if err := config.SaveKeyboards(next); err != nil {
		return err
	}
	s.kbs = next
	return nil
}

// View 实现 api.Keyboard。
func (s *screen) View(id string) error {
	if err := s.saveKeyboards(func(k *config.Keyboards) { k.Current = id }); err != nil {
		return err
	}
	select {
	case s.selection <- struct{}{}:
	default:
	}
	return nil
}

// SelectFor 实现 api.Keyboard。
func (s *screen) SelectFor(id, profile string) error {
	return s.saveKeyboards(func(k *config.Keyboards) {
		if profile == "" {
			delete(k.Profiles, id)
		} else {
			k.Profiles[id] = profile
		}
	})
}

// Hide 实现 api.Keyboard。
func (s *screen) Hide(id string, hidden bool) error {
	return s.saveKeyboards(func(k *config.Keyboards) {
		k.Hidden = slices.DeleteFunc(k.Hidden, func(h string) bool { return h == id })
		if hidden {
			k.Hidden = append(k.Hidden, id)
			// 藏掉正在看的那把，就回到「跟着接管的那把走」
			if k.Current == id {
				k.Current = ""
			}
		}
	})
}
