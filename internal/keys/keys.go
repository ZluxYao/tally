// Package keys 让键盘上的实体按键触发动作：按住某个键时替用户按住一个快捷键（按住说话），
// 或者按一下发一个快捷键、跑一条命令。
//
// 键怎么到达这里：在厂商软件里把实体键改成某个 F 键（F13–F24 最好，普通键盘上没有；
// 厂商软件不给的话就用 F1–F12）。tally 在系统层面监听它们，就不用逐家适配键盘的改键协议，
// 换一把键盘也照样能用。代价是：选了 F11，键盘上原本那个 F11 也会被 tally 接管——
// 系统层面两者是同一个键，分不出来。
//
// 这个包和状态显示那条链路（source → … → sink）没有关系，方向是反的：输入 → 动作。
// 它也不 import 任何内部包。
package keys

import (
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Action 是按下触发键之后做的事。
type Action string

const (
	// ActionHold 按住触发键期间替用户按住快捷键，松开时一起松开。按住说话就是它。
	ActionHold Action = "hold"
	// ActionTap 按一下触发键，发一次快捷键。
	ActionTap Action = "tap"
	// ActionRun 按一下触发键，运行一条命令。
	ActionRun Action = "run"
	// ActionNone 不做事，也不拦这个键。
	ActionNone Action = "none"
)

// Actions 是可选的动作，顺序就是界面上的排列顺序。
var Actions = []Action{ActionHold, ActionTap, ActionRun, ActionNone}

// Triggers 是可以当触发键的键：F1–F24。
//
// 只开放 F 键：它们不参与打字，被拦下顶多少一个功能键；字母、修饰键被拦下会直接影响输入。
var Triggers = func() []string {
	out := make([]string, 0, 24)
	for i := 1; i <= 24; i++ {
		out = append(out, fmt.Sprintf("F%d", i))
	}
	return out
}()

// Modifiers 是快捷键里能用的修饰键，顺序就是写出来的顺序。
var Modifiers = []string{"Ctrl", "Shift", "Alt", "Win"}

// KeyNames 是快捷键里能用的普通键。
var KeyNames = func() []string {
	var out []string
	for c := 'A'; c <= 'Z'; c++ {
		out = append(out, string(c))
	}
	for c := '0'; c <= '9'; c++ {
		out = append(out, string(c))
	}
	for i := 1; i <= 24; i++ {
		out = append(out, fmt.Sprintf("F%d", i))
	}
	return append(out, "Space", "Enter", "Tab", "Esc", "Backspace", "Delete", "Insert",
		"Home", "End", "PageUp", "PageDown", "Up", "Down", "Left", "Right")
}()

// aliases 是各种写法到标准名的映射，键全小写。
// 用户会照着别的软件的写法填（Cmd+Space、Control+Return），不该因为写法不同就报错。
var aliases = map[string]string{
	"control": "Ctrl", "cmd": "Win", "command": "Win", "meta": "Win", "super": "Win",
	"option": "Alt", "return": "Enter", "escape": "Esc", "del": "Delete", "ins": "Insert",
	"pgup": "PageUp", "pgdn": "PageDown", "arrowup": "Up", "arrowdown": "Down",
	"arrowleft": "Left", "arrowright": "Right",
}

// Combo 是解析过的快捷键。
type Combo struct {
	// Mods 是修饰键，按 Modifiers 的顺序排好。
	Mods []string
	// Key 是普通键，可以为空：有的软件拿单独一个 Ctrl 当按住说话键。
	Key string
}

// ParseCombo 解析 "Ctrl+Shift+Space" 这样的快捷键，大小写和常见别名都认。
func ParseCombo(s string) (Combo, error) {
	var c Combo
	seen := map[string]bool{}
	for _, part := range strings.Split(s, "+") {
		name := canonical(strings.TrimSpace(part))
		switch {
		case name == "":
			return Combo{}, fmt.Errorf("快捷键 %q 写得不对，用加号连接，例如 Ctrl+Shift+Space", s)
		case slices.Contains(Modifiers, name):
			if seen[name] {
				return Combo{}, fmt.Errorf("快捷键 %q 里 %s 写了两次", s, name)
			}
			seen[name] = true
		case slices.Contains(KeyNames, name):
			if c.Key != "" {
				return Combo{}, fmt.Errorf("快捷键 %q 里有 %s 和 %s 两个普通键，只能有一个", s, c.Key, name)
			}
			c.Key = name
		default:
			return Combo{}, fmt.Errorf("快捷键 %q 里的 %q 认不出来。修饰键可以用 %s，普通键可以用字母、数字、F1–F24、Space、Enter、方向键等",
				s, strings.TrimSpace(part), strings.Join(Modifiers, "、"))
		}
	}
	for _, m := range Modifiers {
		if seen[m] {
			c.Mods = append(c.Mods, m)
		}
	}
	return c, nil
}

// String 写成标准形式，例如 "Ctrl+Shift+Space"。
func (c Combo) String() string {
	parts := slices.Clone(c.Mods)
	if c.Key != "" {
		parts = append(parts, c.Key)
	}
	return strings.Join(parts, "+")
}

// names 返回按下的顺序：先修饰键，再普通键。松开时倒过来。
func (c Combo) names() []string {
	if c.Key == "" {
		return slices.Clone(c.Mods)
	}
	return append(slices.Clone(c.Mods), c.Key)
}

func canonical(name string) string {
	lower := strings.ToLower(name)
	if a, ok := aliases[lower]; ok {
		return a
	}
	for _, n := range Modifiers {
		if strings.ToLower(n) == lower {
			return n
		}
	}
	for _, n := range KeyNames {
		if strings.ToLower(n) == lower {
			return n
		}
	}
	return name
}

// Binding 是一个触发键绑定的动作。
type Binding struct {
	// Key 是触发键，取 Triggers 里的值。
	Key string `json:"key"`
	// Action 是要做的事。
	Action Action `json:"action"`
	// Keys 是快捷键，hold 和 tap 用。存的是标准形式。
	Keys string `json:"keys,omitempty"`
	// Command 是要运行的命令，run 用。
	Command string `json:"command,omitempty"`
}

// active 表示这个绑定填完整了、真的会做事。
//
// 没填完整的绑定照样能保存（用户可能先选动作、过一会儿再填快捷键），
// 但它既不做事，也不拦触发键——拦下一个什么都不做的键，等于让这个键凭空失灵。
func (b Binding) active() bool {
	switch b.Action {
	case ActionHold, ActionTap:
		return b.Keys != ""
	case ActionRun:
		return strings.TrimSpace(b.Command) != ""
	}
	return false
}

// Default 返回开箱的绑定：两个触发键都还没填快捷键，等用户在界面上配。
// 取 F11/F12 是因为 ATK HUB 的改键里没有 F13/F14，这是它能给的最不碍事的一对。
func Default() []Binding {
	return []Binding{{Key: "F11", Action: ActionHold}, {Key: "F12", Action: ActionTap}}
}

// Validate 校验一组绑定，返回整理过的副本（快捷键统一成标准写法）。
func Validate(in []Binding) ([]Binding, error) {
	out := make([]Binding, 0, len(in))
	seen := map[string]bool{}
	for _, b := range in {
		if !slices.Contains(Triggers, b.Key) {
			return nil, fmt.Errorf("触发键 %q 不能用，只能用 F1 到 F24", b.Key)
		}
		if seen[b.Key] {
			return nil, fmt.Errorf("触发键 %s 绑了两次", b.Key)
		}
		seen[b.Key] = true
		if !slices.Contains(Actions, b.Action) {
			return nil, fmt.Errorf("%s 的动作 %q 不存在，可选的是 %v", b.Key, b.Action, Actions)
		}
		if strings.TrimSpace(b.Keys) != "" {
			c, err := ParseCombo(b.Keys)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", b.Key, err)
			}
			if c.Key == b.Key {
				// 自己触发自己：按下 F11 → 发 F11 → 又被当成按下 F11
				return nil, fmt.Errorf("%s 不能把快捷键设成它自己", b.Key)
			}
			b.Keys = c.String()
		} else {
			b.Keys = ""
		}
		b.Command = strings.TrimSpace(b.Command)
		out = append(out, b)
	}
	return out, nil
}

// event 是触发键的一次按下或松开。
type event struct {
	key  string
	down bool
	at   time.Time
}

// eventBuffer 是监听线程和分发协程之间的缓冲。
//
// 监听线程不能等：Windows 的低级键盘钩子回调超时会被系统悄悄摘掉，之后再也收不到按键。
// 所以队列满了只能丢。分发协程只做发按键、起进程这种很快的事，256 条几乎不可能积满；
// 真积满了，丢掉的可能是一个「松开」，那样快捷键会一直按着——宁可缓冲给大一点。
const eventBuffer = 256

// Service 管着触发键的绑定、监听和分发。
type Service struct {
	save func([]Binding) error
	// send 和 run 是真正动手的地方，默认是各平台的实现，测试里替换掉，
	// 免得跑测试时真的往系统里注入按键。
	send func(c Combo, down bool) error
	run  func(command string) error

	// swallow 是当前要拦下的触发键。监听回调每次按键都要查它，不能去抢 mu。
	swallow atomic.Pointer[map[string]bool]

	mu        sync.Mutex
	bindings  []Binding
	state     map[string]*keyState
	held      map[string]Combo // 触发键 → 我们替用户按住着的快捷键
	supported bool
	reason    string
	lastErr   string

	events chan event
	stop   func()
	done   chan struct{}

	// presses 是「按下才亮」的背光效果要的数据，见 pressed.go
	presses presses
}

type keyState struct {
	pressed bool
	last    time.Time
	count   int
}

// New 建一个按键服务，此时还没开始监听。
func New(initial []Binding, save func([]Binding) error) *Service {
	s := &Service{
		save:  save,
		send:  send,
		run:   run,
		state: map[string]*keyState{},
		held:  map[string]Combo{},
	}
	s.setBindings(initial)
	return s
}

func (s *Service) setBindings(b []Binding) {
	sw := map[string]bool{}
	for _, x := range b {
		if x.active() {
			sw[x.Key] = true
		}
	}
	s.mu.Lock()
	s.bindings = b
	s.mu.Unlock()
	s.swallow.Store(&sw)
}

func (s *Service) shouldSwallow(key string) bool {
	return (*s.swallow.Load())[key]
}

// Start 开始监听。失败（比如这个系统还不支持）时返回错误，并记下原因给界面显示；
// 按键不可用不影响 tally 的其它功能，调用方不该因此退出。
func (s *Service) Start() error {
	events := make(chan event, eventBuffer)
	stop, err := listen(events, s.shouldSwallow, s.presses.note)
	if err != nil {
		s.mu.Lock()
		s.reason = err.Error()
		s.mu.Unlock()
		return err
	}
	s.mu.Lock()
	s.events, s.stop, s.supported, s.reason = events, stop, actionsSupported, ""
	if !actionsSupported {
		s.reason = errUnsupported.Error()
	}
	s.done = make(chan struct{})
	s.mu.Unlock()

	go func() {
		defer close(s.done)
		for e := range events {
			s.handle(e)
		}
	}()
	return nil
}

// Stop 停止监听，并松开所有替用户按住着的快捷键。
//
// 最后那一步不能省：tally 退出时如果正好按着按住说话键，不松开的话
// 那个快捷键会一直处于按下状态，Ctrl 粘住，整台电脑的键盘都会表现得很怪。
func (s *Service) Stop() {
	s.mu.Lock()
	stop, events, done := s.stop, s.events, s.done
	s.stop = nil
	s.mu.Unlock()
	if stop == nil {
		return
	}
	stop()
	close(events)
	<-done

	s.mu.Lock()
	held := s.held
	s.held = map[string]Combo{}
	s.mu.Unlock()
	for _, c := range held {
		_ = s.send(c, false)
	}
}

// Get 返回当前绑定的副本。
func (s *Service) Get() []Binding {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.bindings)
}

// Put 换上一组新绑定：先校验、再落盘、最后生效。盘没写成功就不生效。
//
// 不在这里松开正按着的快捷键：触发键松开时总会松开当时按下的那一组，
// 不管绑定在这期间改成了什么。
func (s *Service) Put(in []Binding) ([]Binding, error) {
	b, err := Validate(in)
	if err != nil {
		return nil, err
	}
	if s.save != nil {
		if err := s.save(b); err != nil {
			return nil, err
		}
	}
	s.setBindings(b)
	return slices.Clone(b), nil
}

// KeyLive 是一个触发键的实时状态。
type KeyLive struct {
	Pressed bool       `json:"pressed"`
	Last    *time.Time `json:"last"`
	Count   int        `json:"count"`
}

// Live 是按键服务的实时状态，给界面显示「这个键 tally 收到没有」。
type Live struct {
	// BacklightSupported 表示背光能收到按键；macOS 的被动监听不提供快捷键动作。
	BacklightSupported bool   `json:"backlight_supported"`
	Supported          bool   `json:"supported"`
	Reason             string `json:"reason,omitempty"`
	LastError          string `json:"last_error,omitempty"`
	// BacklightEvents 是监听启动以来收到的按键事件数。只有个数，不含是哪个键：
	// 监听建成功了却一个事件都收不到（权限没给全）时，别的字段看起来全都正常。
	BacklightEvents int64 `json:"backlight_events,omitempty"`
	// BacklightNote 是系统层面的提示，比如还缺哪项权限。
	BacklightNote string             `json:"backlight_note,omitempty"`
	Keys          map[string]KeyLive `json:"keys"`
}

// Live 返回实时状态。
//
// 「收到过没有」是这个功能里最要紧的诊断：键没反应时，先要分清是厂商软件没改好键、
// 还是 tally 没监听到、还是快捷键发出去了但目标软件没理。前两种看这里就够了。
func (s *Service) Live() Live {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := Live{BacklightSupported: s.stop != nil, Supported: s.supported, Reason: s.reason, LastError: s.lastErr, Keys: map[string]KeyLive{}}
	out.BacklightEvents, out.BacklightNote = backlightDiag()
	for k, st := range s.state {
		l := KeyLive{Pressed: st.pressed, Count: st.count}
		if !st.last.IsZero() {
			t := st.last
			l.Last = &t
		}
		out.Keys[k] = l
	}
	return out
}

// handle 处理一次按下或松开。只在分发协程里调用，所以按顺序执行。
func (s *Service) handle(e event) {
	s.mu.Lock()
	st := s.state[e.key]
	if st == nil {
		st = &keyState{}
		s.state[e.key] = st
	}
	if e.down {
		// 按住不放时系统会一直重复发「按下」，只认第一下
		if st.pressed {
			s.mu.Unlock()
			return
		}
		st.pressed, st.last = true, e.at
		st.count++
	} else {
		if !st.pressed {
			s.mu.Unlock()
			return
		}
		st.pressed = false
	}
	var b Binding
	found := false
	for _, x := range s.bindings {
		if x.Key == e.key {
			b, found = x, true
		}
	}
	held, wasHeld := s.held[e.key]
	if !e.down {
		delete(s.held, e.key)
	}
	s.mu.Unlock()

	// 发按键、起进程都在锁外做，持锁期间不做 I/O
	if !e.down {
		if wasHeld {
			s.report(s.send(held, false))
		}
		return
	}
	if !found || !b.active() {
		return
	}
	switch b.Action {
	case ActionHold:
		c, err := ParseCombo(b.Keys)
		if err != nil {
			s.report(err)
			return
		}
		if err := s.send(c, true); err != nil {
			s.report(err)
			return
		}
		s.mu.Lock()
		s.held[e.key] = c
		s.mu.Unlock()
	case ActionTap:
		c, err := ParseCombo(b.Keys)
		if err != nil {
			s.report(err)
			return
		}
		if err := s.send(c, true); err != nil {
			s.report(err)
			return
		}
		s.report(s.send(c, false))
	case ActionRun:
		s.report(s.run(b.Command))
	}
}

func (s *Service) report(err error) {
	if err == nil {
		return
	}
	log.Printf("实体按键: %v", err)
	s.mu.Lock()
	s.lastErr = err.Error()
	s.mu.Unlock()
}

// errUnsupported 是还没实现监听的平台上返回的错误。
var errUnsupported = errors.New("这个系统上还不支持实体按键动作（目前只做了 Windows）")
