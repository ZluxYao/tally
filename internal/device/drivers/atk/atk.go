// Package atk 是 ATK GEAR 系列键盘的驱动：点阵屏和逐键背光。
//
// 走的是厂商私有命令集（Tier 2），不是 QMK 通用 raw HID：虽然挂在同一个
// usage page 0xFF60 / usage 0x61 上，报文格式却是 ATK 自己的一套。
// 完整的线上格式、已知命令号和踩过的坑都在同目录的 PROTOCOL.md。
package atk

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/ZluxYao/tally/internal/core"
	"github.com/ZluxYao/tally/internal/device"
	"github.com/ZluxYao/tally/internal/device/hid"
)

// 设备识别。一把键盘会暴露好几个 HID 接口，必须同时按 usage page 和 usage 过滤，
// 系统键盘那个接口（usage page 0x01）用户态读写会被拒。
const (
	vendorID  = 0x373b
	usagePage = 0xff60
	usage     = 0x61

	pidWired    = 0x119b // 有线
	pidWireless = 0x11ff // 2.4G 接收器
)

var productIDs = []uint16{pidWired, pidWireless}

// 线上格式。
const (
	reportBytes  = 32   // 一条报文固定 32 字节，不足补零
	headerBytes  = 8    // 头 8 字节，数据从第 8 字节开始
	frameMagic   = 0xaa // 报文起始标记
	statusOffset = 7    // 应答里的状态位
	statusOK     = 0x55
	statusReject = 0x0f // 没握手就发命令会收到这个

	replyTimeout = 1200 * time.Millisecond
)

// errRejected 表示键盘用状态 0x0F 拒绝了命令，也就是握手已经失效。
var errRejected = errors.New("键盘拒绝了命令，通常是没先握手")

// 命令号。只列用得到的，完整清单见 PROTOCOL.md。
const (
	cmdHandshake   = 16 // 全局开关，必须先发
	cmdReadConfig  = 20
	cmdWriteConfig = 21
	cmdWriteFrame  = 59
	cmdEndSync     = 61

	cmdWriteBacklight = 46 // 推一帧逐键背光
	cmdEndBacklight   = 47 // 结束背光同步，键盘自己的灯效回来
)

// 配置区共 64 字节，一条报文塞不下，要分三段读写。段的切分沿用前身项目的做法，
// 换别的切法设备认不认没试过，也没必要试。
const configSize = 64

var configChunks = [][2]int{{0, 24}, {24, 24}, {48, 16}}

// 配置区里点阵屏相关的几个字节。
const (
	offsetEffect     = 29 // 内置灯效编号
	offsetMode       = 30 // 显示模式，6 = 收外部帧
	offsetBrightness = 31 // 亮度 0-100
	dotSectionEnd    = 38 // 点阵屏这一段的结束（不含）

	modeExternal = 6
	// modeFallback 是还原时的兜底模式。保险库里存的原始值本身可能就是 6
	// （上一代实现被强杀后留在设备里的脏值），那时候只能退到一个普通内置模式，
	// 总之不能把设备留在「等外部帧」的状态上——那就是一块黑屏。
	modeFallback = 1

	// defaultBrightness 是接管期间的默认亮度。
	// 机器出厂值可能低到 14，那个亮度下点阵屏几乎看不见，所以接管时必须显式写一个。
	defaultBrightness = 75
)

// 一帧 6x6，每格 RGB 三字节，共 108 字节，分 5 条报文发。
const (
	width      = 6
	height     = 6
	frameBytes = width * height * 3
	frameChunk = 24
)

// 背光一帧：每颗灯 RGB565 小端两字节，84 颗灯后面还跟一个不用的槽位，共 170 字节。
// 多出来的那个槽位是照着真机上点亮过的长度发的；只发 168 字节设备认不认没试过。
//
// 84 是 YOGO 75 的灯数。这个驱动认得的两个 PID 都是它，
// 以后接别的 ATK 型号时灯数要跟着型号走，不能还写死在这里。
const (
	ledCount       = 84
	backlightBytes = (ledCount + 1) * 2
	// backlightChunk 是一条报文能带的背光数据：报文去掉头。
	backlightChunk = reportBytes - headerBytes
)

// Keyboard 是一把 ATK 键盘，实现 device.Sink。
type Keyboard struct {
	info       hid.Info
	vault      device.Vault
	brightness uint8

	// mu 的粒度是「一次完整交互」而不是单次读写：一条命令是「发请求 + 等应答」
	// 两步，只锁住其中一步，两个 goroutine 的应答就会串台（都在同一个
	// 输入端点上排队，各自读到对方的那条）。
	mu      sync.Mutex
	dev     *hid.Device
	seq     uint16
	retakes int
	// backlight 是最后推上去的那帧背光（已编码），nil 表示背光现在归键盘自己管。
	// Verify 靠它重推，Close 靠它知道要不要把背光交还。
	backlight []byte
}

var (
	_ device.Sink      = (*Keyboard)(nil)
	_ device.Releaser  = (*Keyboard)(nil)
	_ device.Dimmable  = (*Keyboard)(nil)
	_ device.USBDevice = (*Keyboard)(nil)
)

// New 按一个 HID 接口构造驱动，此时还没碰设备。brightness 传 0 用默认值。
func New(info hid.Info, vault device.Vault, brightness uint8) *Keyboard {
	if brightness == 0 || brightness > 100 {
		brightness = defaultBrightness
	}
	return &Keyboard{info: info, vault: vault, brightness: brightness}
}

// ID 返回稳定标识。
//
// 不能用 info.Path：Windows 给 `\\?\HID#VID_...`、macOS 给 IOService 路径，
// 格式不同而且重新插拔就变，拿它当保险库的键会导致每次插拔都认成一台新设备。
func (k *Keyboard) ID() string {
	serial := k.info.Serial
	if serial == "" {
		// 有的接口不报序列号。同型号只插一把的情况下这样够用，
		// 真要插两把同型号再说，那时候得靠别的办法区分
		serial = "default"
	}
	return fmt.Sprintf("atk-%04x-%s", k.info.ProductID, serial)
}

// 面的 id。
const (
	surfaceMatrix = "matrix"
	surfaceKeys   = "keys"
)

// Surfaces 返回设备上的面。
//
// 点阵屏和逐键背光两个面。背光面不带灯的坐标（Keys 为空）：哪颗灯在哪个键下面
// 写在键盘文件里，由上层填进来——驱动只认灯号，不认配列。
func (k *Keyboard) Surfaces() []device.Surface {
	wireless := k.info.ProductID == pidWireless
	return []device.Surface{{
		ID:   surfaceMatrix,
		Kind: device.SurfaceMatrix,
		Caps: device.Caps{
			Width:  width,
			Height: height,
			Color:  device.ColorRGB,
			PerKey: false,
			Text:   false,
			// 15fps 是真机上验证过能稳定跑的帧率；更高没测过，不是测出来的上限
			MaxFPS:   15,
			Wireless: wireless,
		},
	}, {
		ID:   surfaceKeys,
		Kind: device.SurfaceKeys,
		Caps: device.Caps{
			Width:  ledCount,
			Height: 1,
			Color:  device.ColorRGB,
			PerKey: true,
			// 背光一帧在接收器上要 8 条报文，加上点阵的 5 条；15fps 是两个面一起跑的节拍
			MaxFPS:   15,
			Wireless: wireless,
		},
	}}
}

// USBID 返回匹配到的接口的 VID / PID，供按键盘文件自动匹配用。
func (k *Keyboard) USBID() (vid, pid uint16) { return k.info.VendorID, k.info.ProductID }

// Open 接管设备：握手、把原始配置存进保险库、切到外部帧模式。
func (k *Keyboard) Open(ctx context.Context) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.dev != nil {
		return nil
	}

	dev, err := hid.Open(k.info.Path)
	if err != nil {
		return err
	}
	k.dev = dev

	fail := func(err error) error {
		_ = k.dev.Close()
		k.dev = nil
		return err
	}

	// 16 号是全局开关。不先发它，后面每条命令都回 0x0F 被拒，
	// 现象是「设备在、能打开、就是不理你」，很容易误判成接口选错了
	if _, err := k.command(cmdHandshake, 0, nil, 0, true); err != nil {
		return fail(fmt.Errorf("键盘握手失败: %w", err))
	}

	cfg, err := k.readConfig()
	if err != nil {
		return fail(fmt.Errorf("读键盘配置失败: %w", err))
	}

	// 先入保险库，再改设备。顺序不能颠倒：改了设备却没存下原值，
	// 用户自己的亮度、灯效就永久丢了（Remember 对已有记录不覆盖，所以重复调用安全）
	if err := k.vault.Remember(k.ID(), cfg); err != nil {
		return fail(fmt.Errorf("保存键盘原始配置失败: %w", err))
	}

	if err := k.takeOver(cfg); err != nil {
		return fail(fmt.Errorf("切换键盘到外部帧模式失败: %w", err))
	}
	return nil
}

// takeOver 把配置改成「收外部帧」。调用方须持锁。
//
// 只动模式和亮度两个字节，不碰 29 号灯效：目前没有证据说明内置灯效会盖掉外部帧，
// 真机上多推几次就知道了，在那之前少改一个字节就少一处要还原的东西。
func (k *Keyboard) takeOver(cfg []byte) error {
	// 灯效清零是照搬前身项目在真机上点亮过的做法：内置灯效会不会盖掉外部帧没单独验证过，
	// 但「不清零也能亮」同样没验证过，在拿到证据之前跟着已知能用的走
	cfg[offsetEffect] = 0
	cfg[offsetMode] = modeExternal
	cfg[offsetBrightness] = k.brightness
	return k.writeConfig(cfg)
}

// Show 往点阵屏或背光上推一帧。
func (k *Keyboard) Show(ctx context.Context, surfaceID string, f device.Frame) error {
	if surfaceID == surfaceKeys {
		return k.showKeys(f)
	}
	if surfaceID != surfaceMatrix {
		return fmt.Errorf("没有叫 %q 的面，这个驱动只有 %q 和 %q", surfaceID, surfaceMatrix, surfaceKeys)
	}
	if f.W != width || f.H != height || len(f.Pix) != width*height {
		return fmt.Errorf("帧尺寸不对: 期望 %dx%d 共 %d 格，实际 %dx%d 共 %d 格",
			width, height, width*height, f.W, f.H, len(f.Pix))
	}

	k.mu.Lock()
	defer k.mu.Unlock()
	if k.dev == nil {
		return errors.New("键盘还没打开")
	}

	buf := make([]byte, frameBytes)
	for i, c := range f.Pix {
		buf[i*3], buf[i*3+1], buf[i*3+2] = c.R, c.G, c.B
	}

	for off := 0; off < frameBytes; off += frameChunk {
		// 最后一包只有 12 字节有效数据，但长度字段照样填 24、后面补零：
		// 前身项目一直这么发，真机认这个；填 12 设备收不收没验证过
		chunk := make([]byte, frameChunk)
		copy(chunk, buf[off:min(off+frameChunk, frameBytes)])
		// 推帧不等应答。一帧要发 5 条报文，每条都等一个来回的话单帧要几十毫秒，
		// 帧率直接掉到个位数；不等应答的话一帧 5ms 左右
		if _, err := k.command(cmdWriteFrame, uint16(off), chunk, frameChunk, false); err != nil {
			return fmt.Errorf("推帧失败（偏移 %d）: %w", off, err)
		}
	}
	return nil
}

// encodeBacklight 把一帧背光编码成设备要的字节：每颗灯 RGB565 小端。
func encodeBacklight(pix []core.RGB) []byte {
	buf := make([]byte, backlightBytes)
	for i, c := range pix {
		v := uint16(c.R>>3)<<11 | uint16(c.G>>2)<<5 | uint16(c.B>>3)
		binary.LittleEndian.PutUint16(buf[i*2:], v)
	}
	return buf
}

// showKeys 往逐键背光上推一帧，像素下标就是灯号。
func (k *Keyboard) showKeys(f device.Frame) error {
	if f.W != ledCount || f.H != 1 || len(f.Pix) != ledCount {
		return fmt.Errorf("背光帧尺寸不对: 期望 %d 颗灯，实际 %dx%d 共 %d 格", ledCount, f.W, f.H, len(f.Pix))
	}
	buf := encodeBacklight(f.Pix)

	k.mu.Lock()
	defer k.mu.Unlock()
	if k.dev == nil {
		return errors.New("键盘还没打开")
	}
	if err := k.pushBacklight(buf, false); err != nil {
		return err
	}
	k.backlight = buf
	return nil
}

// pushBacklight 把编码好的一帧背光分包发出去。调用方须持锁。
//
// 和点阵一样平时不等应答（理由见 Show）。ack 为真时等第一包的应答：
// 那是 Verify 用来确认「键盘还收背光命令」的，一帧等一包就够了。
func (k *Keyboard) pushBacklight(buf []byte, ack bool) error {
	for off := 0; off < len(buf); off += backlightChunk {
		// 和点阵不同，最后一包按实际长度（2 字节）发：真机上就是这么点亮的
		part := buf[off:min(off+backlightChunk, len(buf))]
		if _, err := k.command(cmdWriteBacklight, uint16(off), part, byte(len(part)), ack && off == 0); err != nil {
			return fmt.Errorf("推背光失败（偏移 %d）: %w", off, err)
		}
	}
	return nil
}

// Release 实现 device.Releaser：把背光交还给键盘，它自己的灯效随即回来。
//
// 没东西要显示时必须走这里而不是推一帧全黑：背光是用户自己在键盘上设好的，
// tally 一启动就把它关成黑的、agent 干活时才亮一下，等于抢了用户的灯。
// 点阵屏不交还：它已经被切到外部帧模式，不推就是黑的，本来就该是黑的。
func (k *Keyboard) Release(ctx context.Context, surfaceID string) error {
	if surfaceID != surfaceKeys {
		return fmt.Errorf("面 %q 不能交还，只有 %q 可以", surfaceID, surfaceKeys)
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.dev == nil {
		return errors.New("键盘还没打开")
	}
	return k.endBacklight()
}

// endBacklight 结束背光同步，被拒时补一次握手再发。调用方须持锁。
func (k *Keyboard) endBacklight() error {
	_, err := k.command(cmdEndBacklight, 0, nil, 0, true)
	if errors.Is(err, errRejected) {
		if _, err := k.command(cmdHandshake, 0, nil, 0, true); err != nil {
			return fmt.Errorf("键盘握手已失效，重新握手失败: %w", err)
		}
		k.retakes++
		_, err = k.command(cmdEndBacklight, 0, nil, 0, true)
	}
	if err != nil {
		return fmt.Errorf("交还背光失败: %w", err)
	}
	k.backlight = nil
	return nil
}

// Verify 核对设备是否还在外部帧模式，掉出去了就抢回来。
//
// 这个方法不是点缀。设备自己退出模式 6 之后（睡醒重载配置、厂商软件插一手都有可能），
// 推帧照样被收下、照样回 ACK、日志一片祥和，屏幕却是黑的。
// 这种「成功地什么都没发生」只能靠主动核对发现——前身项目查了很久才明白这点。
func (k *Keyboard) Verify(ctx context.Context) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.dev == nil {
		return errors.New("键盘还没打开")
	}

	cfg, err := k.readConfig()
	if err != nil {
		return fmt.Errorf("核对键盘状态失败: %w", err)
	}
	if cfg[offsetMode] != modeExternal || cfg[offsetBrightness] != k.brightness {
		k.retakes++
		if err := k.takeOver(cfg); err != nil {
			return fmt.Errorf("重新接管键盘失败: %w", err)
		}
	}
	return k.verifyBacklight()
}

// verifyBacklight 核对背光。调用方须持锁，且刚读过配置（握手是新鲜的）。
//
// 背光同步在配置区里不留任何痕迹（真机上同步前、中、后 64 字节一模一样），
// 没有「模式字节」可读，所以没法像点阵那样问设备「你还在同步吗」。
// 能做的只有两件：把最后一帧整帧重推一遍（键盘要是自己退出了同步，这就又进去了），
// 并等其中一包的应答，确认它确实还在收背光命令而不是一路拒绝。
func (k *Keyboard) verifyBacklight() error {
	if k.backlight == nil {
		return nil
	}
	if err := k.pushBacklight(k.backlight, true); err != nil {
		return fmt.Errorf("核对背光失败: %w", err)
	}
	return nil
}

// Close 释放设备。restore 为真时把点阵屏那段配置还原成保险库里的原始值。
func (k *Keyboard) Close(ctx context.Context, restore bool) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.dev == nil {
		return nil
	}

	var errs []error
	// 背光不管 restore 是真是假都要交还：它不是配置，不交还的话键盘的背光
	// 就定在我们推的最后一帧上，直到重新插拔
	if k.backlight != nil {
		if err := k.endBacklight(); err != nil {
			errs = append(errs, err)
		}
	}
	if restore {
		if err := k.restore(); err != nil {
			errs = append(errs, err)
		}
	}
	if err := k.dev.Close(); err != nil {
		errs = append(errs, err)
	}
	k.dev = nil
	return errors.Join(errs...)
}

// restore 把点阵屏那段配置贴回原始值。调用方须持锁。
func (k *Keyboard) restore() error {
	raw, ok, err := k.vault.Recall(k.ID())
	if err != nil {
		return fmt.Errorf("读键盘原始配置失败: %w", err)
	}
	// 没有记录就不猜。瞎写一个「看起来正常」的值等于替用户做决定
	if !ok {
		return nil
	}
	if len(raw) < configSize {
		return fmt.Errorf("键盘原始配置长度不对: 期望 %d，实际 %d", configSize, len(raw))
	}

	cur, err := k.readConfig()
	if err != nil {
		return fmt.Errorf("读键盘当前配置失败: %w", err)
	}
	// 已经不在外部帧模式，说明别的东西接管了设备，这时候写回去等于把人家顶掉
	if cur[offsetMode] != modeExternal {
		return nil
	}

	// 只贴回点阵屏那一段，不整块覆盖 64 字节：按键映射、回报率这些
	// 可能在我们接管期间被用户用厂商软件改过，整块写会把那些改动抹掉
	copy(cur[offsetEffect:dotSectionEnd], raw[offsetEffect:dotSectionEnd])

	if cur[offsetMode] == modeExternal {
		cur[offsetMode] = modeFallback
	}
	if cur[offsetBrightness] == 0 {
		cur[offsetBrightness] = defaultBrightness
	}
	return k.writeConfig(cur)
}

// readConfig 读回完整 64 字节配置，被拒时补一次握手再读。调用方须持锁。
//
// 握手状态存在键盘 / 接收器上，不分进程：别的程序（厂商软件、同类工具）退出时发一条
// 17 号「结束通信」，我们这边的每条命令就都回 0x0F。推帧不读应答所以毫无察觉，
// 只有读配置会撞上。真机上见过 Verify 因此连续失败九分多钟，直到别的进程碰巧握了一次手。
// 补握手放在这里而不是只放在 Verify 里，是因为还原（restore）也要先读配置：
// 被关在门外时退出，用户的原始设置就还不回去了。
func (k *Keyboard) readConfig() ([]byte, error) {
	cfg, err := k.readConfigOnce()
	if !errors.Is(err, errRejected) {
		return cfg, err
	}
	if _, err := k.command(cmdHandshake, 0, nil, 0, true); err != nil {
		return nil, fmt.Errorf("键盘握手已失效，重新握手失败: %w", err)
	}
	k.retakes++
	return k.readConfigOnce()
}

// readConfigOnce 读一遍 64 字节配置，不做任何重试。调用方须持锁。
func (k *Keyboard) readConfigOnce() ([]byte, error) {
	cfg := make([]byte, configSize)
	for _, c := range configChunks {
		addr, n := c[0], c[1]
		reply, err := k.command(cmdReadConfig, uint16(addr), nil, byte(n), true)
		if err != nil {
			return nil, fmt.Errorf("读配置段 %d 失败: %w", addr, err)
		}
		if len(reply) < headerBytes+n {
			return nil, fmt.Errorf("配置段 %d 的应答太短: 期望 %d 字节，实际 %d", addr, headerBytes+n, len(reply))
		}
		copy(cfg[addr:addr+n], reply[headerBytes:headerBytes+n])
	}
	return cfg, nil
}

// writeConfig 写回完整 64 字节配置。调用方须持锁。
func (k *Keyboard) writeConfig(cfg []byte) error {
	if len(cfg) != configSize {
		return fmt.Errorf("配置长度不对: 期望 %d，实际 %d", configSize, len(cfg))
	}
	// 写配置前先发 61（结束点阵同步）。前身项目每次写配置前都发，真机上一直这么跑；
	// 不发的话设备在推帧状态下收不收配置写入没验证过，这条命令便宜，没理由省
	if _, err := k.command(cmdEndSync, 0, nil, 0, true); err != nil {
		return fmt.Errorf("结束点阵同步失败: %w", err)
	}
	for _, c := range configChunks {
		addr, n := c[0], c[1]
		if _, err := k.command(cmdWriteConfig, uint16(addr), cfg[addr:addr+n], byte(n), true); err != nil {
			return fmt.Errorf("写配置段 %d 失败: %w", addr, err)
		}
	}
	return nil
}

// command 发一条命令。wantReply 为假时发完就返回。调用方须持锁。
func (k *Keyboard) command(cmd byte, address uint16, payload []byte, length byte, wantReply bool) ([]byte, error) {
	k.seq++
	if k.seq == 0 {
		k.seq = 1
	}
	seq := k.seq

	// 多出来的第一个字节是 report id，hidapi 要求的，不算在 32 字节报文里。
	// 算错长度的话 Windows 直接返回参数错误、包根本没发出去，看着像设备不理你
	report := make([]byte, reportBytes+1)
	report[1] = frameMagic
	report[2] = cmd
	binary.LittleEndian.PutUint16(report[3:5], address)
	report[5] = length
	binary.LittleEndian.PutUint16(report[6:8], seq)
	// report[8] 是状态位，请求方向固定填 0
	copy(report[1+headerBytes:], payload)

	if err := k.dev.Write(report); err != nil {
		return nil, err
	}
	if !wantReply {
		return nil, nil
	}
	return k.await(seq, time.Now().Add(replyTimeout))
}

// await 等一条序号匹配的应答。调用方须持锁。
func (k *Keyboard) await(seq uint16, deadline time.Time) ([]byte, error) {
	buf := make([]byte, reportBytes+1)
	for {
		remain := time.Until(deadline)
		if remain <= 0 {
			return nil, fmt.Errorf("等键盘应答超时（命令序号 %d）", seq)
		}
		n, err := k.dev.Read(buf, remain)
		if err != nil {
			if errors.Is(err, hid.ErrTimeout) {
				continue
			}
			return nil, err
		}

		msg := buf[:n]
		// 有的接口会在报文最前面多带一个 0 字节（report id 原样回传），剥掉
		if len(msg) > 1 && msg[0] == 0 && msg[1] == frameMagic {
			msg = msg[1:]
		}
		if len(msg) < headerBytes || msg[0] != frameMagic {
			continue
		}
		// 设备会主动推报文（刚打开时的设备信息就是一条），序号对不上就不是给我们的。
		// 不做这个过滤的话，第一条命令十有八九读到那条推送然后报「状态不对」
		if binary.LittleEndian.Uint16(msg[5:7]) != seq {
			continue
		}
		if msg[statusOffset] != statusOK {
			if msg[statusOffset] == statusReject {
				return nil, fmt.Errorf("命令 %d: %w", msg[1], errRejected)
			}
			return nil, fmt.Errorf("键盘拒绝了命令 %d（状态 0x%02x）", msg[1], msg[statusOffset])
		}
		return msg, nil
	}
}

// SetBrightness 改亮度并立刻写进设备。
func (k *Keyboard) SetBrightness(b uint8) error {
	if b == 0 || b > 100 {
		return fmt.Errorf("亮度 %d 超出范围，要在 1 到 100 之间", b)
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.brightness = b
	if k.dev == nil {
		return nil
	}
	cfg, err := k.readConfig()
	if err != nil {
		return fmt.Errorf("读键盘配置失败: %w", err)
	}
	if err := k.takeOver(cfg); err != nil {
		return fmt.Errorf("写入亮度失败: %w", err)
	}
	return nil
}

// Retakes 返回至今抢回设备的次数（掉出外部帧模式、握手失效都算），给诊断端点用。
func (k *Keyboard) Retakes() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.retakes
}

// Info 返回底层 HID 接口信息，给诊断端点用。
func (k *Keyboard) Info() hid.Info { return k.info }

// Discover 列出所有候选的 ATK 接口。
func Discover() ([]hid.Info, error) {
	all, err := hid.Enumerate()
	if err != nil {
		return nil, err
	}
	var out []hid.Info
	for _, i := range all {
		if i.VendorID != vendorID || i.UsagePage != usagePage || i.Usage != usage {
			continue
		}
		if !slices.Contains(productIDs, i.ProductID) {
			continue
		}
		out = append(out, i)
	}
	return out, nil
}

// OpenFirst 打开第一把能握手成功的 ATK 键盘。
//
// 为什么要逐个试：同一把键盘可能同时暴露有线口和 2.4G 接收器两套
// 0xFF60/0x61 接口，光看描述符分不出哪个真的收命令，只能握手一下看谁应答。
func OpenFirst(ctx context.Context, vault device.Vault, brightness uint8) (*Keyboard, error) {
	return openMatching(ctx, vault, brightness, nil)
}

func openMatching(ctx context.Context, vault device.Vault, brightness uint8, accept device.USBFilter) (*Keyboard, error) {
	cands, err := Discover()
	if err != nil {
		return nil, err
	}
	if len(cands) == 0 {
		return nil, errors.New("没找到 ATK 键盘，确认已连接、且没有被厂商软件独占")
	}

	var errs []error
	for _, info := range cands {
		if accept != nil && !accept(info.VendorID, info.ProductID) {
			continue
		}
		k := New(info, vault, brightness)
		if err := k.Open(ctx); err != nil {
			errs = append(errs, fmt.Errorf("%04x:%04x: %w", info.VendorID, info.ProductID, err))
			continue
		}
		return k, nil
	}
	if len(errs) == 0 {
		return nil, errors.New("所选设备没有匹配的 ATK 接口")
	}
	return nil, fmt.Errorf("找到 %d 个 ATK 接口，但都没能握手成功: %w", len(errs), errors.Join(errs...))
}

// Open 是给设备注册表用的打开函数，签名对上 device.Opener。
//
// 不能直接把 OpenFirst 塞进注册表：它返回 *Keyboard，失败时那个 nil 指针
// 装进接口之后就不是 nil 了，调用方判 `s != nil` 会以为打开成功。
func Open(ctx context.Context, vault device.Vault, brightness uint8, accept device.USBFilter) (device.Sink, error) {
	k, err := openMatching(ctx, vault, brightness, accept)
	if err != nil {
		return nil, err
	}
	return k, nil
}
