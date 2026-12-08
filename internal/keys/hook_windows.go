//go:build windows

package keys

import (
	"fmt"
	"os/exec"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// 直接走 user32，不引 golang.org/x/sys/windows：只用到六七个函数，为它把间接依赖升成直接依赖不值。
var (
	user32                  = syscall.NewLazyDLL("user32.dll")
	kernel32                = syscall.NewLazyDLL("kernel32.dll")
	procSetWindowsHookExW   = user32.NewProc("SetWindowsHookExW")
	procUnhookWindowsHookEx = user32.NewProc("UnhookWindowsHookEx")
	procCallNextHookEx      = user32.NewProc("CallNextHookEx")
	procGetMessageW         = user32.NewProc("GetMessageW")
	procPeekMessageW        = user32.NewProc("PeekMessageW")
	procPostThreadMessageW  = user32.NewProc("PostThreadMessageW")
	procSendInput           = user32.NewProc("SendInput")
	procMapVirtualKeyW      = user32.NewProc("MapVirtualKeyW")
	procGetModuleHandleW    = kernel32.NewProc("GetModuleHandleW")
	procGetCurrentThreadId  = kernel32.NewProc("GetCurrentThreadId")
)

const actionsSupported = true

const (
	whKeyboardLL = 13
	wmKeyDown    = 0x0100
	wmSysKeyDown = 0x0104
	wmQuit       = 0x0012
	vkF1         = 0x70
	vkF24        = 0x87

	inputKeyboard    = 1
	keyEventExtended = 0x0001
	keyEventKeyUp    = 0x0002
	createNoWindow   = 0x08000000
	mapVKToScanCode  = 0
	pmNoRemove       = 0x0000
)

// injectedMark 写进我们注入的每个按键的 dwExtraInfo，钩子看到它就放过。
//
// 不用 LLKHF_INJECTED 标志来判断：别的改键工具（AutoHotkey 之类）注入的 F 键也带这个标志，
// 按标志一刀切会让这些用户的触发键全部失灵。只认自己的记号，才不会误伤。
const injectedMark = 0x74616C6C // "tall"

type kbdllhook struct {
	vkCode    uint32
	scanCode  uint32
	flags     uint32
	time      uint32
	extraInfo uintptr
}

type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      [2]int32
	private uint32
}

type hookTarget struct {
	events  chan<- event
	swallow func(string) bool
	// note 收所有键的按下和松开，给「按下才亮」的背光用。它自己决定记不记，见 pressed.go
	note func(vk uint32, extended, down bool, at time.Time)
}

// target 是钩子回调要把事件交给谁。回调是进程级的全局函数，只能通过全局变量找到接收方。
var target atomic.Pointer[hookTarget]

// hookCallback 只建一次：syscall.NewCallback 建出来的回调永不释放，且数量有上限。
var hookCallback = syscall.NewCallback(hookProc)

// hookProc 是低级键盘钩子回调。这里绝不能阻塞，见 eventBuffer 的注释。
func hookProc(nCode int32, wParam, lParam uintptr) uintptr {
	if nCode == 0 {
		// 这样转换而不是 (*kbdllhook)(unsafe.Pointer(lParam))，是为了过 go vet 的 unsafeptr 检查；
		// lParam 指向系统给的结构，在回调返回前一直有效。
		kb := *(**kbdllhook)(unsafe.Pointer(&lParam))
		t := target.Load()
		down := wParam == wmKeyDown || wParam == wmSysKeyDown
		if t != nil && kb.extraInfo != injectedMark {
			// 我们自己替用户按的快捷键不算：灯要跟着手指，不是跟着 tally
			t.note(kb.vkCode, kb.flags&llkhfExtended != 0, down, time.Now())
		}
		if t != nil && kb.vkCode >= vkF1 && kb.vkCode <= vkF24 && kb.extraInfo != injectedMark {
			name := fmt.Sprintf("F%d", 1+kb.vkCode-vkF1)
			select {
			case t.events <- event{key: name, down: down, at: time.Now()}:
			default:
			}
			if t.swallow(name) {
				return 1
			}
		}
	}
	r, _, _ := procCallNextHookEx.Call(0, uintptr(nCode), wParam, lParam)
	return r
}

func listen(events chan<- event, swallow func(string) bool, note func(uint32, bool, bool, time.Time)) (func(), error) {
	ready := make(chan error, 1)
	exited := make(chan struct{})
	var tid uintptr
	go func() {
		// 低级钩子的回调由装钩子的那个线程的消息循环来派发，所以装钩子和收消息必须在同一个系统线程上
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(exited)

		tid, _, _ = procGetCurrentThreadId.Call()
		target.Store(&hookTarget{events: events, swallow: swallow, note: note})
		defer target.Store(nil)

		mod, _, _ := procGetModuleHandleW.Call(0)
		h, _, err := procSetWindowsHookExW.Call(whKeyboardLL, hookCallback, mod, 0)
		if h == 0 {
			ready <- fmt.Errorf("装键盘钩子失败: %v", err)
			return
		}
		defer procUnhookWindowsHookEx.Call(h)

		// 先碰一下消息队列确保它已建好，否则 stop 里的 PostThreadMessage 可能投递失败、循环永远退不出
		var m msg
		procPeekMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, pmNoRemove)
		ready <- nil

		for {
			r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(r) <= 0 {
				return
			}
		}
	}()
	if err := <-ready; err != nil {
		<-exited
		return nil, err
	}
	return func() {
		procPostThreadMessageW.Call(tid, wmQuit, 0, 0)
		<-exited
	}, nil
}

// keybdInput 对应 Win32 的 INPUT（type = INPUT_KEYBOARD）。
// 末尾补 8 字节是因为 INPUT 是联合体，按最大的 MOUSEINPUT 算长度：64 位 40 字节，32 位 28 字节。
type keybdInput struct {
	typ uint32
	ki  struct {
		vk, scan  uint16
		flags     uint32
		time      uint32
		extraInfo uintptr
	}
	_ [8]byte
}

var virtualKeys = func() map[string]uint16 {
	m := map[string]uint16{
		"Ctrl": 0x11, "Shift": 0x10, "Alt": 0x12, "Win": 0x5B,
		"Space": 0x20, "Enter": 0x0D, "Tab": 0x09, "Esc": 0x1B, "Backspace": 0x08,
		"Delete": 0x2E, "Insert": 0x2D, "Home": 0x24, "End": 0x23, "PageUp": 0x21, "PageDown": 0x22,
		"Up": 0x26, "Down": 0x28, "Left": 0x25, "Right": 0x27,
	}
	for c := 'A'; c <= 'Z'; c++ {
		m[string(c)] = uint16(c)
	}
	for c := '0'; c <= '9'; c++ {
		m[string(c)] = uint16(c)
	}
	for i := 1; i <= 24; i++ {
		m[fmt.Sprintf("F%d", i)] = uint16(0x70 + i - 1)
	}
	return m
}()

// extendedKeys 要带 KEYEVENTF_EXTENDEDKEY，否则方向键会被当成小键盘上的 8246。
var extendedKeys = map[string]bool{
	"Win": true, "Delete": true, "Insert": true, "Home": true, "End": true,
	"PageUp": true, "PageDown": true, "Up": true, "Down": true, "Left": true, "Right": true,
}

// send 一次 SendInput 发完整组，中间不会被用户真实的按键插进来。
// 同时填扫描码：有些软件（游戏、部分语音软件）只看扫描码不看虚拟键码。
func send(c Combo, down bool) error {
	names := c.names()
	if !down {
		for i, j := 0, len(names)-1; i < j; i, j = i+1, j-1 {
			names[i], names[j] = names[j], names[i]
		}
	}
	inputs := make([]keybdInput, 0, len(names))
	for _, n := range names {
		vk, ok := virtualKeys[n]
		if !ok {
			return fmt.Errorf("快捷键里的 %s 在 Windows 上没有对应的键码", n)
		}
		var in keybdInput
		in.typ = inputKeyboard
		in.ki.vk = vk
		scan, _, _ := procMapVirtualKeyW.Call(uintptr(vk), mapVKToScanCode)
		in.ki.scan = uint16(scan)
		in.ki.extraInfo = injectedMark
		if extendedKeys[n] {
			in.ki.flags |= keyEventExtended
		}
		if !down {
			in.ki.flags |= keyEventKeyUp
		}
		inputs = append(inputs, in)
	}
	if len(inputs) == 0 {
		return nil
	}
	n, _, err := procSendInput.Call(uintptr(len(inputs)), uintptr(unsafe.Pointer(&inputs[0])), unsafe.Sizeof(inputs[0]))
	if int(n) != len(inputs) {
		// 最常见的原因是目标窗口以管理员身份运行，系统不允许普通权限的进程往里注入按键
		return fmt.Errorf("发快捷键 %s 没发全（%d/%d）: %v。如果前台软件是以管理员身份运行的，tally 也要以管理员身份运行才能给它发按键", c, n, len(inputs), err)
	}
	return nil
}

// run 用 cmd /C 跑命令，这样用户能直接写 start、管道、环境变量这些 cmd 语法。
// 不弹黑框；不等命令结束，免得一条慢命令堵住后面的按键。
func run(command string) error {
	cmd := exec.Command("cmd", "/C", command)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("运行命令 %q 失败: %w", command, err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// backlightDiag 只有 macOS 需要：那里监听能建成功却收不到按键。
func backlightDiag() (int64, string) { return 0, "" }
