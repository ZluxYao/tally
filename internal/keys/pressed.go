package keys

import (
	"fmt"
	"sync/atomic"
	"time"
)

// 「按下才亮」的背光效果要知道此刻哪些键按着。这里是它唯一的数据来源。
//
// 这等于在看用户敲的每一个键，所以故意做得很窄：
//   - 只在有人来问的时候才记（pressWindow 之内没人问就一个键都不记），
//     也就是只有「按下才亮」正在显示时才记；
//   - 只留「现在按着没有」和「上次松开的时刻」（余晖要用），没有顺序、没有历史；
//   - 只在内存里，不落盘、不进日志，也不单独开接口。
//
// 以后改这里，别把这三条改没了。

// pressWindow 是「有人在问」的有效期。渲染循环每一帧都问，远小于这个数。
const pressWindow = 2 * time.Second

// llkhfExtended 是低级键盘钩子里的「扩展键」标志：小键盘回车和主回车、
// 导航区的 Home 和小键盘 7（没开 NumLock 时）虚拟键码相同，只差这一位。
const llkhfExtended = 0x01

// presses 记着每个键按着没有。下标是虚拟键码，扩展键再加 0x100。
//
// 全是原子量：写的一方是键盘钩子回调，那里绝不能等锁（见 eventBuffer 的注释）。
type presses struct {
	wanted atomic.Int64
	down   [512]atomic.Bool
	up     [512]atomic.Int64
}

// note 记一次按下或松开。在钩子回调里调用，不阻塞。
func (p *presses) note(vk uint32, extended, down bool, now time.Time) {
	n := now.UnixNano()
	if vk > 0xff || n-p.wanted.Load() > int64(pressWindow) {
		return
	}
	i := vk
	if extended {
		i |= 0x100
	}
	if down {
		p.down[i].Store(true)
	} else if p.down[i].Swap(false) {
		// 没记到按下的松开不算：那是开始记之前就按着的键
		p.up[i].Store(n)
	}
}

// Pressed 返回此刻各个键该多亮：按着是 1，松开后在 fade 时间里从 1 降到 0，键是键盘文件里键的 id。
// 永远返回非 nil 的表；这个系统上监听不可用时是空表。
//
// 调用它本身就是「有人在问」：隔了 pressWindow 以上再来问，之前记的全部作废——
// 中间没在记，可能漏掉了松开，留着的话会有键一直亮着。
func (s *Service) Pressed(now time.Time, fade time.Duration) map[string]float64 {
	p := &s.presses
	n := now.UnixNano()
	if n-p.wanted.Swap(n) > int64(pressWindow) {
		for i := range p.down {
			p.down[i].Store(false)
			p.up[i].Store(0)
		}
	}
	out := map[string]float64{}
	for i := range p.down {
		id := keyIDs[i]
		if id == "" {
			continue
		}
		v := 0.0
		if p.down[i].Load() {
			v = 1
		} else if up := p.up[i].Load(); up != 0 && fade > 0 {
			if d := n - up; d >= 0 && d < int64(fade) {
				v = 1 - float64(d)/float64(fade)
			}
		}
		if v > out[id] {
			out[id] = v
		}
	}
	return out
}

// keyIDs 把（虚拟键码，是否扩展键）对到键盘文件里键的 id，对不上的是空串。
// 虚拟键码是 Windows 的；别的系统接进来时在各自的监听里换算成这一套再调 note。
var keyIDs = func() (t [512]string) {
	both := func(vk int, id string) { t[vk], t[vk|0x100] = id, id }
	for i := 0; i < 26; i++ {
		both(0x41+i, string(rune('a'+i)))
	}
	for i := 0; i < 10; i++ {
		both(0x30+i, fmt.Sprintf("n%d", i))
		both(0x60+i, fmt.Sprintf("kp%d", i))
	}
	for i := 1; i <= 12; i++ {
		both(0x70+i-1, fmt.Sprintf("f%d", i))
	}
	for vk, id := range map[int]string{
		0x1b: "esc", 0x08: "backspace", 0x09: "tab", 0x14: "capslock", 0x20: "space",
		0xc0: "grave", 0xbd: "minus", 0xbb: "equal", 0xdb: "lbracket", 0xdd: "rbracket", 0xdc: "backslash",
		0xba: "semicolon", 0xde: "quote", 0xbc: "comma", 0xbe: "period", 0xbf: "slash",
		0xa0: "lshift", 0xa1: "rshift", 0xa2: "lctrl", 0xa3: "rctrl", 0xa4: "lalt", 0xa5: "ralt",
		0x5b: "lwin", 0x5c: "rwin", 0x5d: "menu",
		0x2c: "printscreen", 0x91: "scrolllock", 0x13: "pause", 0x90: "numlock",
		0x6a: "kpasterisk", 0x6b: "kpplus", 0x6d: "kpminus", 0x6e: "kpdot", 0x6f: "kpslash",
		0xad: "mute", 0xae: "voldown", 0xaf: "volup",
	} {
		both(vk, id)
	}
	// 这几个键主键区和小键盘共用虚拟键码：带扩展位的是主键区 / 导航区，不带的是小键盘
	t[0x0d], t[0x0d|0x100] = "enter", "kpenter"
	for vk, ids := range map[int][2]string{
		0x2d: {"insert", "kp0"}, 0x2e: {"delete", "kpdot"},
		0x24: {"home", "kp7"}, 0x23: {"end", "kp1"}, 0x21: {"pageup", "kp9"}, 0x22: {"pagedown", "kp3"},
		0x26: {"up", "kp8"}, 0x28: {"down", "kp2"}, 0x25: {"left", "kp4"}, 0x27: {"right", "kp6"},
	} {
		t[vk|0x100], t[vk] = ids[0], ids[1]
	}
	t[0x0c] = "kp5"
	return t
}()
