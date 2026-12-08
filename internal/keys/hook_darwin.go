package keys

import (
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ebitengine/purego"
)

// 背光只观察按键。快捷键动作还需要拦截和注入，不能用被动监听冒充已支持。
const actionsSupported = false

const (
	macKeyDown      = 10
	macKeyUp        = 11
	macFlagsChanged = 12
	macTapTimeout   = 0xfffffffe
	macTapDisabled  = 0xffffffff
)

type macAPI struct {
	createTap     func(uint32, uint32, uint32, uint64, uintptr, uintptr) uintptr
	enableTap     func(uintptr, bool)
	eventInteger  func(uintptr, uint32) int64
	keyState      func(int32, uint16) bool
	listenAllowed func() bool
	requestListen func() bool
	createSource  func(uintptr, uintptr, int64) uintptr
	createString  func(uintptr, string, uint32) uintptr
	currentLoop   func() uintptr
	addSource     func(uintptr, uintptr, uintptr)
	removeSource  func(uintptr, uintptr, uintptr)
	runLoop       func(uintptr, float64, bool) int32
	invalidate    func(uintptr)
	release       func(uintptr)
}

// 复用已有 purego 依赖，避免在 HID 包以外引入 cgo。系统库和回调与进程同寿命。
var loadMacAPI = sync.OnceValues(func() (*macAPI, error) {
	cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY|purego.RTLD_LOCAL)
	if err != nil {
		return nil, err
	}
	cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY|purego.RTLD_LOCAL)
	if err != nil {
		return nil, err
	}
	a := &macAPI{}
	purego.RegisterLibFunc(&a.createTap, cg, "CGEventTapCreate")
	purego.RegisterLibFunc(&a.enableTap, cg, "CGEventTapEnable")
	purego.RegisterLibFunc(&a.eventInteger, cg, "CGEventGetIntegerValueField")
	purego.RegisterLibFunc(&a.keyState, cg, "CGEventSourceKeyState")
	purego.RegisterLibFunc(&a.listenAllowed, cg, "CGPreflightListenEventAccess")
	purego.RegisterLibFunc(&a.requestListen, cg, "CGRequestListenEventAccess")
	purego.RegisterLibFunc(&a.createSource, cf, "CFMachPortCreateRunLoopSource")
	purego.RegisterLibFunc(&a.createString, cf, "CFStringCreateWithCString")
	purego.RegisterLibFunc(&a.currentLoop, cf, "CFRunLoopGetCurrent")
	purego.RegisterLibFunc(&a.addSource, cf, "CFRunLoopAddSource")
	purego.RegisterLibFunc(&a.removeSource, cf, "CFRunLoopRemoveSource")
	purego.RegisterLibFunc(&a.runLoop, cf, "CFRunLoopRunInMode")
	purego.RegisterLibFunc(&a.invalidate, cf, "CFMachPortInvalidate")
	purego.RegisterLibFunc(&a.release, cf, "CFRelease")
	return a, nil
})

type macListener struct {
	api  *macAPI
	tap  uintptr
	note func(uint32, bool, bool, time.Time)
}

var macTarget atomic.Pointer[macListener]

// macEvents 数收到的按键事件，只用于诊断，不记是哪个键。
var macEvents atomic.Int64

// backlightDiag 报告收到过多少按键事件，以及系统是否允许监听。
func backlightDiag() (int64, string) {
	a, err := loadMacAPI()
	if err != nil {
		return 0, err.Error()
	}
	if !a.listenAllowed() {
		return macEvents.Load(), "系统没有授予输入监控权限（从终端启动时要授权给终端）"
	}
	return macEvents.Load(), ""
}

var macCallback = purego.NewCallback(func(_ uintptr, kind uint32, ev uintptr, _ uintptr) uintptr {
	if l := macTarget.Load(); l != nil {
		l.receive(kind, ev, time.Now())
	}
	return ev
})

func (l *macListener) receive(kind uint32, ev uintptr, now time.Time) {
	if kind == macTapTimeout || kind == macTapDisabled {
		// 中断时可能漏掉松开，先清掉按住状态，避免某个键永久亮着。
		for _, key := range macKeys {
			if key.vk != 0 {
				l.note(key.vk, key.extended, false, now)
			}
		}
		l.api.enableTap(l.tap, true)
		return
	}
	if ev == 0 || (kind != macKeyDown && kind != macKeyUp && kind != macFlagsChanged) {
		return
	}
	macEvents.Add(1)
	code := l.api.eventInteger(ev, 9) // kCGKeyboardEventKeycode
	if code < 0 || code >= int64(len(macKeys)) {
		return
	}
	key := macKeys[code]
	if key.vk == 0 {
		return
	}
	down := kind == macKeyDown
	if kind == macFlagsChanged {
		// 聚合的 Shift/Ctrl 标志分不清左右键，必须查询发生变化的那个键。
		down = l.api.keyState(0, uint16(code)) // combined session state
	}
	l.note(key.vk, key.extended, down, now)
}

func listen(_ chan<- event, _ func(string) bool, note func(uint32, bool, bool, time.Time)) (func(), error) {
	a, err := loadMacAPI()
	if err != nil {
		return nil, fmt.Errorf("加载 macOS 按键监听失败: %w", err)
	}
	// 没有权限时系统照样把监听建出来，只是一个按键都不送：看起来一切正常，灯就是不亮。
	// 所以先问权限，不能等建失败了再问。
	if !a.listenAllowed() {
		a.requestListen()
		return nil, fmt.Errorf("按下才亮需要输入监控权限，请在系统设置 → 隐私与安全性 → 输入监控中允许 tally（从终端启动时显示的是终端），然后重新启动 tally")
	}
	l := &macListener{api: a, note: note}
	if !macTarget.CompareAndSwap(nil, l) {
		return nil, fmt.Errorf("macOS 按键监听已经启动")
	}
	ready := make(chan error, 1)
	quit, done := make(chan struct{}), make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)
		defer macTarget.Store(nil)
		// session + tail append + listen only：监听不改变系统收到的任何按键。
		l.tap = a.createTap(1, 1, 1, 1<<macKeyDown|1<<macKeyUp|1<<macFlagsChanged, macCallback, 0)
		if l.tap == 0 {
			if !a.listenAllowed() {
				a.requestListen()
				ready <- fmt.Errorf("按下才亮需要输入监控权限，请在系统设置 → 隐私与安全性 → 输入监控中允许 tally（从终端启动时也可能显示终端名称），然后重新启动 tally")
			} else {
				ready <- fmt.Errorf("macOS 无法创建按键监听，请重新启动 tally")
			}
			return
		}
		defer a.release(l.tap)
		defer a.invalidate(l.tap)
		source := a.createSource(0, l.tap, 0)
		if source == 0 {
			ready <- fmt.Errorf("创建 macOS 按键事件源失败")
			return
		}
		defer a.release(source)
		mode := a.createString(0, "kCFRunLoopDefaultMode", 0x08000100)
		if mode == 0 {
			ready <- fmt.Errorf("创建 macOS 按键循环模式失败")
			return
		}
		defer a.release(mode)
		loop := a.currentLoop()
		a.addSource(loop, source, mode)
		defer a.removeSource(loop, source, mode)
		ready <- nil
		for {
			select {
			case <-quit:
				return
			default:
				// 有界等待避免启动与停止竞争；退出会等回调结束后才关闭 Service 的队列。
				a.runLoop(mode, 0.25, false)
			}
		}
	}()
	if err := <-ready; err != nil {
		<-done
		return nil, err
	}
	return sync.OnceFunc(func() { close(quit); <-done }), nil
}

func send(Combo, bool) error { return errUnsupported }

func run(string) error { return errUnsupported }

type macKey struct {
	vk       uint32
	extended bool
}

// macKeys 的下标来自 HIToolbox/Events.h 的 kVK_*，值接入现有 ANSI 键 id 映射。
// 用物理位置而非输入的字符，所以切换输入法、按住 Shift 不会改变亮灯位置。
var macKeys = [128]macKey{
	0x00: {0x41, false}, 0x01: {0x53, false}, 0x02: {0x44, false}, 0x03: {0x46, false},
	0x04: {0x48, false}, 0x05: {0x47, false}, 0x06: {0x5a, false}, 0x07: {0x58, false},
	0x08: {0x43, false}, 0x09: {0x56, false}, 0x0b: {0x42, false}, 0x0c: {0x51, false},
	0x0d: {0x57, false}, 0x0e: {0x45, false}, 0x0f: {0x52, false}, 0x10: {0x59, false},
	0x11: {0x54, false}, 0x12: {0x31, false}, 0x13: {0x32, false}, 0x14: {0x33, false},
	0x15: {0x34, false}, 0x16: {0x36, false}, 0x17: {0x35, false}, 0x18: {0xbb, false},
	0x19: {0x39, false}, 0x1a: {0x37, false}, 0x1b: {0xbd, false}, 0x1c: {0x38, false},
	0x1d: {0x30, false}, 0x1e: {0xdd, false}, 0x1f: {0x4f, false}, 0x20: {0x55, false},
	0x21: {0xdb, false}, 0x22: {0x49, false}, 0x23: {0x50, false}, 0x24: {0x0d, false},
	0x25: {0x4c, false}, 0x26: {0x4a, false}, 0x27: {0xde, false}, 0x28: {0x4b, false},
	0x29: {0xba, false}, 0x2a: {0xdc, false}, 0x2b: {0xbc, false}, 0x2c: {0xbf, false},
	0x2d: {0x4e, false}, 0x2e: {0x4d, false}, 0x2f: {0xbe, false}, 0x30: {0x09, false},
	0x31: {0x20, false}, 0x32: {0xc0, false}, 0x33: {0x08, false}, 0x35: {0x1b, false},
	0x36: {0x5c, false}, 0x37: {0x5b, false}, 0x38: {0xa0, false}, 0x39: {0x14, false},
	0x3a: {0xa4, false}, 0x3b: {0xa2, false}, 0x3c: {0xa1, false}, 0x3d: {0xa5, false},
	0x3e: {0xa3, false}, 0x41: {0x6e, false}, 0x43: {0x6a, false}, 0x45: {0x6b, false},
	0x47: {0x90, false}, 0x4b: {0x6f, false}, 0x4c: {0x0d, true}, 0x4e: {0x6d, false},
	0x52: {0x60, false}, 0x53: {0x61, false}, 0x54: {0x62, false}, 0x55: {0x63, false},
	0x56: {0x64, false}, 0x57: {0x65, false}, 0x58: {0x66, false}, 0x59: {0x67, false},
	0x5b: {0x68, false}, 0x5c: {0x69, false}, 0x60: {0x74, false}, 0x61: {0x75, false},
	0x62: {0x76, false}, 0x63: {0x72, false}, 0x64: {0x77, false}, 0x65: {0x78, false},
	0x67: {0x7a, false}, 0x6d: {0x79, false}, 0x6e: {0x5d, false}, 0x6f: {0x7b, false},
	0x72: {0x2d, true}, 0x73: {0x24, true}, 0x74: {0x21, true}, 0x75: {0x2e, true},
	0x76: {0x73, false}, 0x77: {0x23, true}, 0x78: {0x71, false}, 0x79: {0x22, true},
	0x7a: {0x70, false}, 0x7b: {0x25, true}, 0x7c: {0x27, true}, 0x7d: {0x28, true},
	0x7e: {0x26, true},
}
