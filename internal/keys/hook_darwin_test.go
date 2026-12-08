package keys

import (
	"testing"
	"time"

	"github.com/ebitengine/purego"
)

func TestMacKeyPositions(t *testing.T) {
	for code, want := range map[int]string{
		0x00: "a", 0x06: "z", 0x10: "y", 0x12: "n1", 0x1d: "n0",
		0x18: "equal", 0x2a: "backslash", 0x32: "grave", 0x33: "backspace",
		0x24: "enter", 0x4c: "kpenter", 0x52: "kp0", 0x59: "kp7", 0x47: "numlock",
		0x36: "rwin", 0x37: "lwin", 0x38: "lshift", 0x3c: "rshift",
		0x3a: "lalt", 0x3d: "ralt", 0x3b: "lctrl", 0x3e: "rctrl",
		0x73: "home", 0x75: "delete", 0x7a: "f1", 0x6f: "f12", 0x7e: "up",
	} {
		key := macKeys[code]
		i := key.vk
		if key.extended {
			i |= 0x100
		}
		if got := keyIDs[i]; got != want {
			t.Errorf("mac key %02x 对应 %q，想要 %q", code, got, want)
		}
	}
}

func TestMacEventsAndRecovery(t *testing.T) {
	s := New(nil, nil)
	now := time.Now()
	var code int64
	states := map[uint16]bool{}
	resumed := 0
	l := macListener{note: s.presses.note, tap: 42, api: &macAPI{
		eventInteger: func(uintptr, uint32) int64 { return code },
		keyState: func(state int32, key uint16) bool {
			if state != 0 {
				t.Fatal("修饰键应读取 session 状态")
			}
			return states[key]
		},
		enableTap: func(tap uintptr, enabled bool) {
			if tap != 42 || !enabled {
				t.Fatal("应恢复当前的监听")
			}
			resumed++
		},
	}}
	l.receive(macKeyDown, 1, now)
	if got := s.Pressed(now, time.Second); len(got) != 0 {
		t.Fatal("效果未启用时不应记按键", got)
	}
	l.receive(macKeyDown, 1, now)
	l.receive(macKeyDown, 1, now) // 自动重复不能把状态翻成松开。
	if got := s.Pressed(now, time.Second); got["a"] != 1 {
		t.Fatal("按着的 a 应常亮", got)
	}
	l.receive(macKeyUp, 1, now)
	if got := s.Pressed(now.Add(500*time.Millisecond), time.Second); got["a"] != 0.5 {
		t.Fatal("松开后应按既有余晖渐暗", got)
	}
	for _, code = range []int64{0x38, 0x3c} {
		states[uint16(code)] = true
		l.receive(macFlagsChanged, 1, now)
	}
	code = 0x38
	states[uint16(code)] = false
	l.receive(macFlagsChanged, 1, now)
	if got := s.Pressed(now, 0); got["lshift"] != 0 || got["rshift"] != 1 {
		t.Fatal("松开左 Shift 时右 Shift 应继续亮", got)
	}
	for _, kind := range []uint32{macTapTimeout, macTapDisabled} {
		code = 0x00
		l.receive(macKeyDown, 1, now)
		l.receive(kind, 0, now)
		if got := s.Pressed(now, 0); len(got) != 0 {
			t.Fatal("监听中断后不能留下按住的键", got)
		}
	}
	if resumed != 2 {
		t.Fatal("两种中断都应恢复监听")
	}
	for _, code = range []int64{-1, 128, 0x3f} {
		l.receive(macKeyDown, 1, now)
	}
	if got := s.Pressed(now, 0); len(got) != 0 {
		t.Fatal("未映射的键应忽略", got)
	}
}

// 用原生事件验证 purego ABI 和 macOS 键码读取，不把测试按键投递给其它应用。
func TestMacNativeEvent(t *testing.T) {
	a, err := loadMacAPI()
	if err != nil {
		t.Fatal(err)
	}
	cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY|purego.RTLD_LOCAL)
	if err != nil {
		t.Fatal(err)
	}
	defer purego.Dlclose(cg)
	var create func(uintptr, uint16, bool) uintptr
	purego.RegisterLibFunc(&create, cg, "CGEventCreateKeyboardEvent")
	ev := create(0, 0x4c, true)
	if ev == 0 {
		t.Fatal("创建原生键盘事件失败")
	}
	defer a.release(ev)
	s := New(nil, nil)
	now := time.Now()
	s.Pressed(now, time.Second)
	l := macListener{api: a, note: s.presses.note}
	if !macTarget.CompareAndSwap(nil, &l) {
		t.Fatal("测试前不应已有监听")
	}
	defer macTarget.Store(nil)
	var callback func(uintptr, uint32, uintptr, uintptr) uintptr
	purego.RegisterFunc(&callback, macCallback)
	if callback(0, macKeyDown, ev, 0) != ev {
		t.Fatal("被动监听应原样放行事件")
	}
	if got := s.Pressed(now, time.Second); got["kpenter"] != 1 || got["enter"] != 0 {
		t.Fatal("原生小键盘回车应点亮 kpenter", got)
	}
}

func TestMacListenerLifecycle(t *testing.T) {
	a, err := loadMacAPI()
	if err != nil {
		t.Fatal(err)
	}
	if !a.listenAllowed() {
		t.Skip("本机未授权输入监控，常规测试不弹出权限申请")
	}
	s := New(Default(), nil)
	for range 2 {
		if err := s.Start(); err != nil {
			t.Fatal(err)
		}
		live := s.Live()
		s.Stop()
		if !live.BacklightSupported || live.Supported {
			t.Fatal("被动监听只应报告背光可用", live)
		}
		if s.Live().BacklightSupported {
			t.Fatal("停止后不能继续报告背光监听可用")
		}
	}
}
