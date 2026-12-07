// Package via 通过 VIA v3 的标准 RGB 通道设置一整组灯的颜色。
package via

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/ZluxYao/tally/internal/core"
	"github.com/ZluxYao/tally/internal/device"
	"github.com/ZluxYao/tally/internal/device/hid"
)

const (
	getVersion   = 0x01
	setValue     = 0x07
	getValue     = 0x08
	brightnessID = 1
	effectID     = 2
	colorID      = 4
	solid        = 1
	reportSize   = 32
)

type transport interface {
	Write([]byte) error
	Read([]byte, time.Duration) (int, error)
	Close() error
}

type lighting struct{ mode, hue, sat, value byte }

type keyboard struct {
	info       hid.Info
	vault      device.TakeoverVault
	brightness uint8
	mu         sync.Mutex
	dev        transport
	channel    byte
	pristine   lighting
	// want 缓存渲染目标，actual 保存固件量化后读回的值。两者分开才能发现掉色。
	want, actual  lighting
	active, dirty bool
	color         core.RGB
}

// Open 在允许接管的设备中寻找能读出标准灯光参数的 VIA 固件。
func Open(ctx context.Context, vault device.Vault, brightness uint8, accept device.USBFilter) (device.Sink, error) {
	tracked, ok := vault.(device.TakeoverVault)
	if !ok {
		return nil, errors.New("VIA 需要能记录待还原状态的设备保险库")
	}
	infos, err := hid.Enumerate()
	if err != nil {
		return nil, err
	}
	var failures []error
	for _, i := range infos {
		if i.UsagePage != 0xff60 || i.Usage != 0x61 || (accept != nil && !accept(i.VendorID, i.ProductID)) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		k := &keyboard{info: i, vault: tracked, brightness: brightness}
		if err := k.Open(ctx); err != nil {
			failures = append(failures, fmt.Errorf("%04x:%04x: %w", i.VendorID, i.ProductID, err))
			continue
		}
		return k, nil
	}
	if len(failures) > 0 {
		return nil, errors.Join(failures...)
	}
	return nil, errors.New("没有找到 VIA RGB 灯光接口")
}

func (k *keyboard) ID() string {
	sum := sha256.Sum256([]byte(k.info.Serial))
	return fmt.Sprintf("via-%04x-%04x-%02x-%x", k.info.VendorID, k.info.ProductID, k.channel, sum[:8])
}

func (k *keyboard) USBID() (uint16, uint16) { return k.info.VendorID, k.info.ProductID }

func (k *keyboard) Surfaces() []device.Surface {
	return []device.Surface{{ID: "lighting", Kind: device.SurfaceLighting, Caps: device.Caps{Width: 1, Height: 1, Color: device.ColorRGB, MaxFPS: 8}}}
}

func (k *keyboard) Open(ctx context.Context) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.dev != nil {
		return nil
	}
	d, err := hid.Open(k.info.Path)
	if err != nil {
		return err
	}
	k.dev = d
	if err = k.detect(ctx); err != nil {
		_ = d.Close()
		k.dev = nil
	}
	return err
}

func (k *keyboard) detect(ctx context.Context) error {
	version, err := k.exchange(ctx, 1, getVersion)
	if err != nil {
		return err
	}
	if version[1] != 0 || (version[2] != 12 && version[2] != 13) {
		return fmt.Errorf("不支持的 VIA 协议版本 %02x%02x", version[1], version[2])
	}
	var reason error
	for _, channel := range []byte{3, 2} {
		k.channel = channel
		// 不支持的自定义通道有时原样回显整包。两组不同填充值都被覆盖才算读到真值。
		first, err := k.read(ctx, 0xa5)
		if err != nil {
			reason = err
			continue
		}
		state, err := k.read(ctx, 0x5a)
		if err != nil {
			reason = err
			continue
		}
		if state != first {
			reason = errors.New("灯光参数未得到一致的读回值")
			continue
		}
		if err = k.vault.Remember(k.ID(), []byte{state.mode, state.hue, state.sat, state.value}); err != nil {
			return err
		}
		raw, ok, err := k.vault.Recall(k.ID())
		if err != nil {
			return err
		}
		if !ok || len(raw) != 4 {
			return errors.New("VIA 原始灯光配置不完整")
		}
		k.pristine = lighting{raw[0], raw[1], raw[2], raw[3]}
		k.actual = state
		// 有的固件只实现读命令。用当前颜色确认 SET 得到应答，再把面交给界面。
		if _, err = k.exchange(ctx, 5, setValue, k.channel, colorID, state.hue, state.sat); err != nil {
			reason = err
			continue
		}
		k.dirty, err = k.vault.PendingRestore(k.ID())
		return err
	}
	return fmt.Errorf("没有可确认的 VIA RGB Matrix 或 RGBLight 通道: %w", reason)
}

func (k *keyboard) exchange(ctx context.Context, match int, args ...byte) ([reportSize]byte, error) {
	reply, err := k.exchangeOnce(ctx, match, args)
	// 接收器唤醒后偶尔错过首个查询。只重发幂等的读命令，写命令交给读回核对。
	if errors.Is(err, hid.ErrTimeout) && args[0] != setValue && ctx.Err() == nil {
		return k.exchangeOnce(ctx, match, args)
	}
	return reply, err
}

func (k *keyboard) exchangeOnce(ctx context.Context, match int, args []byte) ([reportSize]byte, error) {
	var reply [reportSize]byte
	if err := ctx.Err(); err != nil {
		return reply, err
	}
	if k.dev == nil {
		return reply, errors.New("VIA 设备已关闭")
	}
	var out [reportSize + 1]byte
	copy(out[1:], args)
	if err := k.dev.Write(out[:]); err != nil {
		return reply, err
	}
	until := time.Now().Add(time.Second)
	if limit, ok := ctx.Deadline(); ok && limit.Before(until) {
		until = limit
	}
	for time.Now().Before(until) {
		var buf [reportSize + 1]byte
		n, err := k.dev.Read(buf[:], max(time.Millisecond, time.Until(until)))
		if err != nil {
			return reply, err
		}
		// hidapi 对不带 report ID 的输入返回 32 字节；拒绝截断包。
		if n != reportSize {
			continue
		}
		if buf[0] == 0xff && bytes.Equal(buf[1:match], args[1:match]) {
			return reply, errors.New("固件未实现此 VIA 命令")
		}
		if bytes.Equal(buf[:match], args[:match]) {
			copy(reply[:], buf[:])
			return reply, nil
		}
	}
	return reply, hid.ErrTimeout
}

func (k *keyboard) read(ctx context.Context, fill byte) (lighting, error) {
	var state lighting
	for _, id := range []byte{effectID, colorID, brightnessID} {
		r, err := k.exchange(ctx, 3, getValue, k.channel, id, fill, fill)
		if err != nil {
			return state, err
		}
		switch id {
		case effectID:
			state.mode = r[3]
		case colorID:
			state.hue, state.sat = r[3], r[4]
		case brightnessID:
			state.value = r[3]
		}
	}
	return state, nil
}

// apply 只发送变化的字段。每次写后读回，发现固件忽略命令时不能报告成功。
func (k *keyboard) apply(ctx context.Context, target lighting, exact bool) error {
	current := k.actual
	write := func(id byte, values ...byte) error {
		args := append([]byte{setValue, k.channel, id}, values...)
		_, err := k.exchange(ctx, len(args), args...)
		return err
	}
	if current.mode != target.mode {
		if err := write(effectID, target.mode); err != nil {
			return err
		}
	}
	if current.hue != target.hue || current.sat != target.sat {
		if err := write(colorID, target.hue, target.sat); err != nil {
			return err
		}
	}
	if current.value != target.value {
		if err := write(brightnessID, target.value); err != nil {
			return err
		}
	}
	got, err := k.read(ctx, 0)
	if err != nil {
		return err
	}
	k.actual = got
	if got.mode != target.mode || got.hue != target.hue || got.sat != target.sat {
		return fmt.Errorf("VIA 灯效或颜色读回不符，写入 %v，读到 %v", target, got)
	}
	// QMK 会按硬件亮度上限缩放，GET 返回向下取整的值。还原时反求能读回原值的输入。
	if exact && got.value != target.value {
		lo, hi := 0, 255
		v := min(255, max(0, 2*int(target.value)-int(got.value)))
		for lo <= hi {
			if err := write(brightnessID, byte(v)); err != nil {
				return err
			}
			r, err := k.exchange(ctx, 3, getValue, k.channel, brightnessID)
			if err != nil {
				return err
			}
			k.actual.value = r[3]
			if r[3] == target.value {
				return nil
			}
			if r[3] < target.value {
				lo = v + 1
			} else {
				hi = v - 1
			}
			v = (lo + hi) / 2
		}
		return errors.New("VIA 原始亮度未能精确还原")
	}
	return nil
}

func hsv(c core.RGB, brightness uint8) lighting {
	v := max(c.R, c.G, c.B)
	d := float64(v - min(c.R, c.G, c.B))
	s := lighting{mode: solid, value: byte((int(v)*int(brightness) + 50) / 100)}
	if d == 0 {
		return s
	}
	s.sat = byte(math.Round(d * 255 / float64(v)))
	var h float64
	switch v {
	case c.R:
		h = (float64(c.G) - float64(c.B)) / d
	case c.G:
		h = 2 + (float64(c.B)-float64(c.R))/d
	default:
		h = 4 + (float64(c.R)-float64(c.G))/d
	}
	if h < 0 {
		h += 6
	}
	s.hue = byte(int(math.Round(h*256/6)) % 256)
	return s
}

func (k *keyboard) Show(ctx context.Context, id string, f device.Frame) error {
	if id != "lighting" || f.W != 1 || f.H != 1 || len(f.Pix) != 1 {
		return errors.New("VIA 整组灯光需要一个 RGB 像素")
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.showColor(ctx, f.Pix[0])
}

func (k *keyboard) showColor(ctx context.Context, c core.RGB) error {
	target := hsv(c, k.brightness)
	if k.active && target == k.want {
		k.color = c
		return nil
	}
	// 上次交还后用户可能在键盘上调了灯；写失败一半也必须能还原。
	if !k.active {
		var err error
		k.actual, err = k.read(ctx, 0)
		if err != nil {
			return err
		}
	}
	if !k.dirty {
		if err := k.vault.SetPendingRestore(k.ID(), true); err != nil {
			return err
		}
		k.dirty = true
	}
	k.active = false
	if err := k.apply(ctx, target, false); err != nil {
		return err
	}
	k.want, k.color, k.active = target, c, true
	return nil
}

func (k *keyboard) SetBrightness(b uint8) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.brightness = b
	if !k.active {
		return nil
	}
	return k.showColor(context.Background(), k.color)
}

func (k *keyboard) Verify(ctx context.Context) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.active {
		// 空闲时原厂灯效归用户自己管。只确认接口在线，避免反复读取无线键盘配置。
		_, err := k.exchange(ctx, 1, getVersion)
		return err
	}
	got, err := k.read(ctx, 0)
	if err != nil {
		return err
	}
	old := k.actual
	k.actual = got
	if got != old {
		k.active = false
		return k.showColor(ctx, k.color)
	}
	return nil
}

func (k *keyboard) restore(ctx context.Context) error {
	if !k.dirty {
		return nil
	}
	got, err := k.read(ctx, 0)
	if err != nil {
		return err
	}
	k.actual, k.active = got, false
	if err := k.apply(ctx, k.pristine, true); err != nil {
		return err
	}
	if err := k.vault.SetPendingRestore(k.ID(), false); err != nil {
		return err
	}
	k.dirty = false
	return nil
}

func (k *keyboard) Release(ctx context.Context, id string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if id != "lighting" {
		return errors.New("没有这个灯光面")
	}
	return k.restore(ctx)
}

func (k *keyboard) Close(ctx context.Context, restore bool) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.dev == nil {
		return nil
	}
	var err error
	if restore {
		err = k.restore(ctx)
		if errors.Is(err, hid.ErrTimeout) && ctx.Err() == nil {
			err = k.restore(ctx)
		}
	} else if k.dirty {
		err = k.vault.SetPendingRestore(k.ID(), false)
	}
	err = errors.Join(err, k.dev.Close())
	k.dev = nil
	k.active = false
	return err
}
