package keys

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestParseCombo(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		want    string
		wantErr string
	}{
		{"标准写法", "Ctrl+Shift+Space", "Ctrl+Shift+Space", ""},
		{"大小写和别名都认，修饰键排好序", "shift+control+return", "Ctrl+Shift+Enter", ""},
		{"Mac 写法映射到 Win", "Cmd+Space", "Win+Space", ""},
		{"只有修饰键也行", "Ctrl", "Ctrl", ""},
		{"两个普通键被拒", "A+B", "", "两个普通键"},
		{"修饰键写两次被拒", "Ctrl+ctrl+A", "", "两次"},
		{"不认识的键被拒", "Ctrl+Banana", "", "认不出来"},
		{"空段被拒", "Ctrl++A", "", "写得不对"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseCombo(c.in)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("错误 = %v，期望包含 %q", err, c.wantErr)
				}
				return
			}
			if err != nil || got.String() != c.want {
				t.Fatalf("得到 %q, %v，期望 %q", got, err, c.want)
			}
		})
	}
}

func TestValidate(t *testing.T) {
	cases := []struct {
		name    string
		in      []Binding
		wantErr string
	}{
		{"开箱绑定能过", Default(), ""},
		{"触发键不是 F 键被拒", []Binding{{Key: "A", Action: ActionTap}}, "F1 到 F24"},
		{"同一个触发键绑两次被拒", []Binding{{Key: "F13", Action: ActionTap}, {Key: "F13", Action: ActionRun}}, "两次"},
		{"不存在的动作被拒", []Binding{{Key: "F13", Action: "fly"}}, "不存在"},
		{"快捷键设成自己被拒", []Binding{{Key: "F13", Action: ActionTap, Keys: "f13"}}, "它自己"},
		{"快捷键写错被拒", []Binding{{Key: "F13", Action: ActionHold, Keys: "Ctrl+?"}}, "认不出来"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Validate(c.in)
			if c.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("错误 = %v，期望包含 %q", err, c.wantErr)
			}
		})
	}
}

// recorder 记下服务替用户做了什么，代替真的往系统里注入按键。
type recorder struct{ log []string }

func (r *recorder) send(c Combo, down bool) error {
	if down {
		r.log = append(r.log, "按下 "+c.String())
	} else {
		r.log = append(r.log, "松开 "+c.String())
	}
	return nil
}

func (r *recorder) run(cmd string) error { r.log = append(r.log, "运行 "+cmd); return nil }

func newTestService(b []Binding) (*Service, *recorder) {
	rec := &recorder{}
	s := New(b, nil)
	s.send, s.run = rec.send, rec.run
	return s, rec
}

func press(s *Service, key string, down bool) { s.handle(event{key: key, down: down, at: time.Now()}) }

func TestHandle(t *testing.T) {
	bindings := []Binding{
		{Key: "F13", Action: ActionHold, Keys: "Ctrl+Space"},
		{Key: "F14", Action: ActionTap, Keys: "Ctrl+Shift+M"},
		{Key: "F15", Action: ActionRun, Command: "notepad"},
		{Key: "F16", Action: ActionHold}, // 没填快捷键
	}
	cases := []struct {
		name  string
		steps func(s *Service)
		want  []string
	}{
		{"按住说话：按下按住、松开松开", func(s *Service) {
			press(s, "F13", true)
			press(s, "F13", false)
		}, []string{"按下 Ctrl+Space", "松开 Ctrl+Space"}},
		{"按住不放时系统重复发的按下只认第一下", func(s *Service) {
			press(s, "F13", true)
			press(s, "F13", true)
			press(s, "F13", true)
			press(s, "F13", false)
		}, []string{"按下 Ctrl+Space", "松开 Ctrl+Space"}},
		{"按一下发一次快捷键", func(s *Service) {
			press(s, "F14", true)
			press(s, "F14", false)
		}, []string{"按下 Ctrl+Shift+M", "松开 Ctrl+Shift+M"}},
		{"运行命令", func(s *Service) {
			press(s, "F15", true)
			press(s, "F15", false)
		}, []string{"运行 notepad"}},
		{"没填完整的绑定什么都不做", func(s *Service) {
			press(s, "F16", true)
			press(s, "F16", false)
		}, nil},
		{"按住期间改了绑定，松开时仍松开当初按下的那组", func(s *Service) {
			press(s, "F13", true)
			_, _ = s.Put([]Binding{{Key: "F13", Action: ActionHold, Keys: "Alt+V"}})
			press(s, "F13", false)
		}, []string{"按下 Ctrl+Space", "松开 Ctrl+Space"}},
		{"没见过按下的松开不理", func(s *Service) {
			press(s, "F13", false)
		}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, rec := newTestService(bindings)
			c.steps(s)
			if !reflect.DeepEqual(rec.log, c.want) {
				t.Fatalf("做了 %q，期望 %q", rec.log, c.want)
			}
		})
	}
}

func TestSwallowOnlyActive(t *testing.T) {
	s, _ := newTestService([]Binding{{Key: "F13", Action: ActionHold, Keys: "Ctrl"}, {Key: "F14", Action: ActionTap}})
	if !s.shouldSwallow("F13") {
		t.Error("填完整的 F13 应当被拦下")
	}
	if s.shouldSwallow("F14") || s.shouldSwallow("F20") {
		t.Error("没填完整或没绑定的键不该拦，否则这个键会凭空失灵")
	}
}

func TestPutSaveFails(t *testing.T) {
	s := New(Default(), func([]Binding) error { return errors.New("盘满了") })
	if _, err := s.Put([]Binding{{Key: "F13", Action: ActionTap, Keys: "A"}}); err == nil {
		t.Fatal("应当报错")
	}
	if !reflect.DeepEqual(s.Get(), Default()) {
		t.Fatalf("没存成功就不该生效，实际 %+v", s.Get())
	}
}

func TestStopReleasesHeld(t *testing.T) {
	s, rec := newTestService([]Binding{{Key: "F13", Action: ActionHold, Keys: "Ctrl+Space"}})
	events := make(chan event, 1)
	s.events, s.stop, s.done = events, func() {}, make(chan struct{})
	close(s.done)
	press(s, "F13", true)
	s.Stop()
	want := []string{"按下 Ctrl+Space", "松开 Ctrl+Space"}
	if !reflect.DeepEqual(rec.log, want) {
		t.Fatalf("退出时应松开按住的快捷键，实际 %q", rec.log)
	}
}

// 按下才亮用的数据：没人问就不记；按着是 1，松开后渐暗；隔久了再问，旧的作废。
func TestPressed(t *testing.T) {
	s := New(nil, nil)
	now := time.Now()
	s.presses.note(0x41, false, true, now)
	if got := s.Pressed(now, time.Second); len(got) != 0 {
		t.Fatalf("没人问的时候不该记：%v", got)
	}
	s.presses.note(0x41, false, true, now)  // a
	s.presses.note(0x0d, true, true, now)   // 小键盘回车
	s.presses.note(0x24, true, true, now)   // 导航区 Home
	s.presses.note(0xa1, false, true, now)  // 右 Shift
	s.presses.note(0xa1, false, false, now) // 松开
	s.presses.note(0x42, false, false, now) // 没按过的 b 松开，不算
	got := s.Pressed(now.Add(500*time.Millisecond), time.Second)
	if got["a"] != 1 || got["kpenter"] != 1 || got["home"] != 1 || got["enter"] != 0 || got["b"] != 0 {
		t.Fatalf("按着的键不对：%v", got)
	}
	if v := got["rshift"]; v < 0.45 || v > 0.55 {
		t.Fatalf("松开半秒、余晖一秒，应该半亮：%v", v)
	}
	if got := s.Pressed(now.Add(time.Minute), time.Second); len(got) != 0 {
		t.Fatalf("隔了很久再问，之前记的应该作废：%v", got)
	}
}
