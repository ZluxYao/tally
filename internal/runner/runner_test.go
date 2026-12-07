package runner

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/ZluxYao/tally/internal/core"
	"github.com/ZluxYao/tally/internal/device"
)

// deadSink 模拟睡眠唤醒后句柄已失效的设备：每次写都失败。
type deadSink struct{}

func (deadSink) ID() string { return "dead" }
func (deadSink) Surfaces() []device.Surface {
	return []device.Surface{{ID: "matrix", Kind: device.SurfaceMatrix,
		Caps: device.Caps{Width: 6, Height: 6, Color: device.ColorRGB, MaxFPS: 200}}}
}
func (deadSink) Open(context.Context) error { return nil }
func (deadSink) Show(context.Context, string, device.Frame) error {
	return errors.New("Device is disconnected")
}
func (deadSink) Verify(context.Context) error      { return errors.New("Device is disconnected") }
func (deadSink) Close(context.Context, bool) error { return nil }

// 句柄失效时渲染循环必须自己退出，外层才会重新打开设备；以前它会永远原地计数。
func TestRunGivesUpOnDeadDevice(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := New(core.NewAggregator(), deadSink{}, Options{}).Run(ctx)
	if !errors.Is(err, ErrDeviceLost) {
		t.Fatalf("期望 ErrDeviceLost，得到 %v", err)
	}
}

// twoFaceSink 有一个点阵屏和一个逐键背光面，记下每个面收到了几帧。
type twoFaceSink struct {
	mu    sync.Mutex
	shown map[string]int
	sizes map[string]int
}

func (*twoFaceSink) ID() string { return "two" }
func (*twoFaceSink) Surfaces() []device.Surface {
	return []device.Surface{
		{ID: "matrix", Kind: device.SurfaceMatrix, Caps: device.Caps{Width: 6, Height: 6, Color: device.ColorRGB, MaxFPS: 30}},
		{ID: "keys", Kind: device.SurfaceKeys, Caps: device.Caps{Width: 3, Height: 1, Color: device.ColorRGB, PerKey: true, MaxFPS: 20},
			Keys: []device.KeyPos{{X: 0, W: 1, H: 1}, {X: 1, W: 1, H: 1}, {X: 2, W: 1, H: 1}}},
	}
}
func (*twoFaceSink) Open(context.Context) error { return nil }
func (s *twoFaceSink) Show(_ context.Context, id string, f device.Frame) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.shown[id]++
	s.sizes[id] = len(f.Pix)
	return nil
}
func (*twoFaceSink) Verify(context.Context) error      { return nil }
func (*twoFaceSink) Close(context.Context, bool) error { return nil }

// 每个面单独渲染、单独推；静止画面各面各自去重，不会互相拖着重推。
func TestStepPushesEverySurface(t *testing.T) {
	agg := core.NewAggregator()
	agg.Put(core.Event{Source: "ci", Kind: core.KindFailed, At: time.Now()})
	sink := &twoFaceSink{shown: map[string]int{}, sizes: map[string]int{}}
	r := New(agg, sink, Options{})
	if r.opt.FPS != 20 {
		t.Fatalf("帧率应取各面里最低的 20，实际 %d", r.opt.FPS)
	}
	now := time.Now()
	r.step(context.Background(), now)
	if sink.shown["matrix"] != 1 || sink.shown["keys"] != 1 {
		t.Fatalf("两个面都该推一帧：%v", sink.shown)
	}
	if sink.sizes["matrix"] != 36 || sink.sizes["keys"] != 3 {
		t.Fatalf("帧尺寸要按各面的能力来：%v", sink.sizes)
	}
	st := r.Stats()
	if st.Ticks != 1 || st.Pushes != 2 || st.LastLit == 0 {
		t.Fatalf("计数不对：%+v", st)
	}
	d := r.Diag()
	if d["device_size"] != "6x6" {
		t.Fatalf("device_size 应该报第一个面：%v", d["device_size"])
	}
}

// handBack 是能把背光交还给设备的 sink，记下交还了几次。
type handBack struct {
	twoFaceSink
	released int
	last     []core.RGB
}

func (s *handBack) Show(ctx context.Context, id string, f device.Frame) error {
	if id == "keys" {
		s.last = f.Pix
	}
	return s.twoFaceSink.Show(ctx, id, f)
}
func (s *handBack) Release(context.Context, string) error { s.released++; return nil }

// 空闲时背光交还给键盘自己（只交还一次），而不是推一帧全黑把用户的背光关掉；
// 点阵屏照常推黑帧。有东西要显示时重新接管。
func TestIdleBacklightIsReleased(t *testing.T) {
	agg := core.NewAggregator()
	sink := &handBack{twoFaceSink: twoFaceSink{shown: map[string]int{}, sizes: map[string]int{}}}
	r := New(agg, sink, Options{})
	now := time.Now()
	for i := 0; i < 3; i++ {
		r.step(context.Background(), now.Add(time.Duration(i)*time.Second))
	}
	if sink.released != 1 || sink.shown["keys"] != 0 || sink.shown["matrix"] != 1 {
		t.Fatalf("空闲时背光该交还一次、不推帧：released=%d shown=%v", sink.released, sink.shown)
	}
	agg.Put(core.Event{Source: "ci", Kind: core.KindFailed, At: now, TTL: time.Minute})
	r.step(context.Background(), now.Add(4*time.Second))
	if sink.shown["keys"] != 1 {
		t.Fatalf("有状态时应该重新推背光：%v", sink.shown)
	}
	r.verify(context.Background())
	if sink.released != 1 {
		t.Fatalf("核对之后不该重发交还，released=%d", sink.released)
	}
}

// 校准时钉住的画面盖过规则，到点自己恢复。
func TestHoldOverridesRules(t *testing.T) {
	sink := &handBack{twoFaceSink: twoFaceSink{shown: map[string]int{}, sizes: map[string]int{}}}
	r := New(core.NewAggregator(), sink, Options{})
	now := time.Now()
	white := core.RGB{R: 255, G: 255, B: 255}
	if err := r.Hold("keys", []core.RGB{{}, white, {}}, now.Add(10*time.Second)); err != nil {
		t.Fatal(err)
	}
	if r.Hold("keys", []core.RGB{white}, now) == nil || r.Hold("nope", nil, now) == nil {
		t.Fatal("尺寸不对或者面不存在应该报错")
	}
	r.step(context.Background(), now)
	if sink.released != 0 || len(sink.last) != 3 || sink.last[1] != white || sink.last[0] != (core.RGB{}) {
		t.Fatalf("钉住期间应该只亮那一颗：released=%d last=%v", sink.released, sink.last)
	}
	r.step(context.Background(), now.Add(11*time.Second))
	if sink.released != 1 {
		t.Fatalf("到点之后应该回到规则（空闲就交还），released=%d", sink.released)
	}
}

// Place 给驱动没带坐标的背光面补上位置。
func TestPlaceFillsKeyPositions(t *testing.T) {
	agg := core.NewAggregator()
	agg.Put(core.Event{Source: "ci", Kind: core.KindDone, At: time.Now(), TTL: time.Minute})
	sink := &handBack{twoFaceSink: twoFaceSink{shown: map[string]int{}, sizes: map[string]int{}}}
	called := 0
	r := New(agg, sink, Options{Place: func(sf device.Surface) device.Surface { called++; return sf }})
	r.step(context.Background(), time.Now())
	if called != 2 {
		t.Fatalf("每个面每一帧都该问一次 Place，问了 %d 次", called)
	}
}
