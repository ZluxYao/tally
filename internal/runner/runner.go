// Package runner 是渲染循环：取聚合快照 → 套规则 → 渲染 → 推帧，顺带定期跟设备核对。
//
// 单独成一个包而不是塞进 cmd/tallyd，是因为这里攒着整个项目最值钱的那几个计数器。
// 设备类故障的典型形态不是报错，而是「成功地什么都没发生」——每条命令都回 ACK、
// 日志一片祥和，屏幕却是黑的。能把这种故障认出来，全靠这里记下的
// 「循环跑了几轮 / 真推了几帧 / 被去重跳过几帧 / 最后一帧点亮了几格」。
package runner

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ZluxYao/tally/internal/core"
	"github.com/ZluxYao/tally/internal/device"
	"github.com/ZluxYao/tally/internal/render"
	"github.com/ZluxYao/tally/internal/rules"
)

const (
	// defaultFPS 是设备没报刷新上限时的兜底帧率。
	defaultFPS = 15

	// defaultVerifyEvery 是跟设备核对状态的间隔。
	//
	// 不能只在接管那一刻核对一次。设备会自己掉出被接管的状态（睡醒重载配置、
	// 厂商软件插一手都有可能），而掉出去之后推帧照样被收下、照样回 ACK。
	// 所以宁可每隔几秒多花几条读命令，也不要让屏幕黑着而没人知道。
	defaultVerifyEvery = 5 * time.Second

	// maxConsecutiveFails 是连续多少次推帧 / 核对失败后认定设备句柄已经死了。
	//
	// 不能只计数不退出：macOS 上键盘睡眠、USB 重新枚举之后，旧句柄每次写都回
	// 「Device is disconnected」，而循环只在原地计数，外层永远等不到它返回，
	// 也就永远不会重新枚举、重新打开设备 —— 键盘醒了屏幕却一直黑着。
	// 15fps 下 30 次约两秒：偶发一两次写失败不至于触发整套重新接管。
	maxConsecutiveFails = 30
)

// ErrDeviceLost 表示设备连续失败太多次，渲染循环已放弃当前句柄，调用方应重新打开设备。
var ErrDeviceLost = errors.New("设备连续失败，放弃当前句柄等待重新接管")

// Options 是渲染循环的可调项，零值都有合理默认。
type Options struct {
	// Rules 是运行中的规则，界面改了这里立刻生效。为 nil 时用开箱预设。
	Rules *rules.Store
	// FPS 为 0 时按设备能力取，设备也没报就用 15。
	FPS int
	// VerifyEvery 为 0 时用 5 秒。
	VerifyEvery time.Duration
	// Place 给驱动报的面补上只有上层知道的东西，目前就是逐键背光每颗灯的坐标
	// （写在键盘文件里，驱动不认配列）。每一帧都问一次：用户校准完灯号立刻生效。
	// 为 nil 时原样用驱动报的面。
	Place func(device.Surface) device.Surface
	// Pressed 报告此刻各个键该多亮，「按下才亮」的背光效果每一帧问一次。
	// 为 nil 时那个效果一个键都不亮。
	Pressed func(now time.Time, fade time.Duration) map[string]float64
}

// Stats 是渲染循环的运行计数，给诊断端点用。
type Stats struct {
	StartedAt time.Time
	Ticks     int64
	Pushes    int64
	// Releases 计入主动交还灯光的成功次数，只有整组灯的设备空闲时可以一直不推帧。
	Releases   int64
	Deduped    int64
	Verifies   int64
	PushErrs   int64
	VerifyErrs int64
	LastKind   core.Kind
	LastPushAt time.Time
	// LastLit 是最后一帧点亮了多少格，多个面时是各面最后一帧加起来。
	//
	// 这个数字看着无聊，但它是唯一能从外面分辨「在推一帧黑屏」和
	// 「在推一帧有内容的画面」的证据。前身项目正是靠它发现状态一直是 idle 的。
	LastLit int
	LastErr string
}

// Runner 是一条渲染循环。一个 Runner 对应一台设备，带着它的全部面。
//
// 一台设备一条循环而不是一个面一条：Verify 是按设备核对的，接管状态掉了，
// 所有面一起黑；而且同一台设备的命令要串行发，分开跑只会在驱动的锁上排队。
type Runner struct {
	agg      *core.Aggregator
	sink     device.Sink
	surfaces []device.Surface
	opt      Options

	mu    sync.Mutex
	stats Stats
	// last 是每个面上一帧真正推上去的像素，用来去重，下标和 surfaces 对应。
	// nil 表示「不确定面上是什么」，下一帧必推。各面分开去重：
	// 点阵屏的对号画完就定住了，背光还在呼吸，混在一起比的话谁都跳不过去。
	last [][]core.RGB
	// lit 是每个面最后一帧点亮了多少格，加起来就是 Stats.LastLit。
	lit []int
	// released 标记哪些面已经交还给设备自己了，免得空闲时每一轮都发一遍交还。
	released []bool
	// fails 是连续失败次数，任何一次成功的推帧或核对都会清零。
	fails int
	// hold 是「这个面先别管规则，就显示这些像素」，校准灯号用，见 Hold。
	hold map[string]held
}

// held 是一个面上被钉住的画面。
type held struct {
	pix   []core.RGB
	until time.Time
}

// New 建一条渲染循环。
func New(agg *core.Aggregator, sink device.Sink, opt Options) *Runner {
	if opt.Rules == nil {
		opt.Rules = rules.NewStore(rules.Default(), nil)
	}
	// 面是接管时定下的，循环期间不变；驱动要是中途多出一个面，得重新接管
	surfaces := sink.Surfaces()
	if opt.FPS <= 0 {
		// 取各面里最低的上限：一条循环一个节拍，按最快的那个面跑会把慢的那个推爆
		for _, sf := range surfaces {
			if fps := sf.Caps.MaxFPS; fps > 0 && (opt.FPS <= 0 || fps < opt.FPS) {
				opt.FPS = fps
			}
		}
		if opt.FPS <= 0 {
			opt.FPS = defaultFPS
		}
	}
	if opt.VerifyEvery <= 0 {
		opt.VerifyEvery = defaultVerifyEvery
	}
	return &Runner{
		agg:      agg,
		sink:     sink,
		surfaces: surfaces,
		opt:      opt,
		stats:    Stats{StartedAt: time.Now()},
		last:     make([][]core.RGB, len(surfaces)),
		lit:      make([]int, len(surfaces)),
		released: make([]bool, len(surfaces)),
		hold:     map[string]held{},
	}
}

// Hold 让某个面在 until 之前只显示 pix，不管规则算出来是什么；pix 为 nil 表示取消。
//
// 这是给校准灯号用的口子：校准要「只点亮第 N 颗灯」，而意图是按物理位置画的，
// 说不出「第 N 颗」。它故意只能按面 id 钉像素、带过期时间：界面关了没人取消，
// 到点自己恢复，不会把键盘留在一颗白灯上。pix 长度不对时返回错误。
func (r *Runner) Hold(surfaceID string, pix []core.RGB, until time.Time) error {
	for _, sf := range r.surfaces {
		if sf.ID != surfaceID {
			continue
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		if pix == nil {
			delete(r.hold, surfaceID)
			return nil
		}
		if len(pix) != sf.Caps.Width*sf.Caps.Height {
			return fmt.Errorf("面 %s 有 %d 格，给了 %d 格", surfaceID, sf.Caps.Width*sf.Caps.Height, len(pix))
		}
		r.hold[surfaceID] = held{pix: slices.Clone(pix), until: until}
		return nil
	}
	return fmt.Errorf("设备上没有叫 %q 的面", surfaceID)
}

// Run 跑渲染循环，直到 ctx 被取消或设备连续失败。
//
// ctx 取消是正常退出路径（Ctrl-C、关窗口），返回 nil。
// 偶发的推帧和核对失败不会中断循环；连续失败 maxConsecutiveFails 次返回
// ErrDeviceLost，交给调用方关掉旧句柄、重新枚举打开 —— 拔插和睡眠唤醒之后
// 旧句柄不会自己好起来。
func (r *Runner) Run(ctx context.Context) error {
	tick := time.NewTicker(time.Second / time.Duration(r.opt.FPS))
	defer tick.Stop()

	// 立刻核对一次，不等第一个间隔：接管之后到第一帧之间如果设备已经掉出去了，
	// 用户看到的就是一块黑屏，而那正是最容易让人以为「这软件根本没用」的时刻
	nextVerify := time.Now()

	for {
		select {
		case <-ctx.Done():
			return nil
		case now := <-tick.C:
			if !now.Before(nextVerify) {
				nextVerify = now.Add(r.opt.VerifyEvery)
				r.verify(ctx)
			}
			r.step(ctx, now)
			if r.lost() {
				return ErrDeviceLost
			}
		}
	}
}

// lost 判断是否已经连续失败到该放弃当前句柄。
func (r *Runner) lost() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.fails >= maxConsecutiveFails
}

// verify 跟设备核对一次状态。
func (r *Runner) verify(ctx context.Context) {
	err := r.sink.Verify(ctx)

	r.mu.Lock()
	defer r.mu.Unlock()
	r.stats.Verifies++
	if err != nil {
		r.stats.VerifyErrs++
		r.stats.LastErr = err.Error()
		r.fails++
	} else {
		r.fails = 0
	}
	// 核对之后一律把去重缓存作废。
	//
	// 设备可能刚刚被 Verify 内部重新接管过，屏上的画面已经没了。
	// 这时候要是因为「要推的帧和上次一样」而跳过，屏幕就一直黑着，
	// 而计数器里 Ticks 在涨、错误是零——最难查的那种故障。宁可多推一帧。
	clear(r.last)
}

// step 渲染并推一帧。
func (r *Runner) step(ctx context.Context, now time.Time) {
	agg := r.agg.Snapshot(now)
	look, since := r.opt.Rules.Resolve(agg, now)
	look = render.WithPressed(look, r.opt.Pressed, now)

	// 动画相位从「这个状态开始的那一刻」算起，而不是从进程启动算起。
	// 这样状态一变成 done，对号就是从头一笔笔画出来的，不会上来就是半截定格的样子。
	var elapsed time.Duration
	if !since.IsZero() {
		elapsed = now.Sub(since)
	}

	r.mu.Lock()
	r.stats.Ticks++
	r.stats.LastKind = agg.Kind
	for id, h := range r.hold {
		if !now.Before(h.until) {
			delete(r.hold, id)
		}
	}
	holds := make(map[string][]core.RGB, len(r.hold))
	for id, h := range r.hold {
		holds[id] = h.pix
	}
	r.mu.Unlock()

	rel, canRelease := r.sink.(device.Releaser)
	for i, sf := range r.surfaces {
		if r.opt.Place != nil {
			sf = r.opt.Place(sf)
		}
		if pix, ok := holds[sf.ID]; ok {
			r.push(ctx, i, sf, device.Frame{W: sf.Caps.Width, H: sf.Caps.Height, Pix: pix}, now)
			continue
		}
		if canRelease && render.Idle(look, sf) {
			r.release(ctx, i, sf, rel)
			continue
		}
		r.push(ctx, i, sf, render.RenderSurface(look, sf, elapsed), now)
	}
}

// release 把第 i 个面交还给设备自己，已经交还过就什么都不做。
//
// 核对之后不重发：交还不是一帧画面，设备重启了它本来就归设备自己管；
// 每 5 秒重发一次的话，键盘自己的灯效有可能每 5 秒从头开始一次。
func (r *Runner) release(ctx context.Context, i int, sf device.Surface, rel device.Releaser) {
	r.mu.Lock()
	done := r.released[i]
	r.mu.Unlock()
	if done {
		return
	}
	err := rel.Release(ctx, sf.ID)

	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil {
		r.stats.PushErrs++
		r.stats.LastErr = fmt.Sprintf("%s: %v", sf.ID, err)
		r.fails++
		return
	}
	r.fails = 0
	r.released[i] = true
	r.stats.Releases++
	r.last[i] = nil
	r.lit[i] = 0
	r.sumLit()
}

// sumLit 把各面点亮的格数加成 Stats.LastLit。调用方须持锁。
func (r *Runner) sumLit() {
	r.stats.LastLit = 0
	for _, n := range r.lit {
		r.stats.LastLit += n
	}
}

// push 把一帧推到第 i 个面上，和这个面的上一帧一样就跳过。
func (r *Runner) push(ctx context.Context, i int, sf device.Surface, f device.Frame, now time.Time) {
	r.mu.Lock()
	if slices.Equal(r.last[i], f.Pix) {
		r.stats.Deduped++
		r.mu.Unlock()
		return
	}
	r.last[i] = slices.Clone(f.Pix)
	// 写灯报错时设备也可能已经改了一半；下一轮进入空闲仍须还原。
	r.released[i] = false
	r.mu.Unlock()

	// 推帧放在锁外：持锁期间不做 I/O
	err := r.sink.Show(ctx, sf.ID, f)

	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil {
		r.stats.PushErrs++
		r.stats.LastErr = fmt.Sprintf("%s: %v", sf.ID, err)
		// 这一帧并没真的上去，把缓存作废，免得下一轮以为「和面上一样」而跳过
		r.last[i] = nil
		r.fails++
		return
	}
	r.fails = 0
	r.released[i] = false
	r.stats.Pushes++
	r.stats.LastPushAt = now
	r.lit[i] = lit(f.Pix)
	r.sumLit()
}

// Stats 返回当前运行计数的快照。
func (r *Runner) Stats() Stats {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stats
}

// Diag 返回诊断信息，供 HTTP 诊断端点注入。
//
// 键用 ASCII，值里的文字说明用中文：键要能被脚本直接取，说明是给人看的。
func (r *Runner) Diag() map[string]any {
	st := r.Stats()
	// device_size / device_color 报第一个面（有点阵屏的设备就是点阵屏），
	// 现有界面和脚本在读这两个键；全部面另外列在 surfaces 里
	var caps device.Caps
	surfaces := make([]string, 0, len(r.surfaces))
	for i, sf := range r.surfaces {
		if i == 0 {
			caps = sf.Caps
		}
		surfaces = append(surfaces, fmt.Sprintf("%s:%s:%dx%d", sf.ID, sf.Kind, sf.Caps.Width, sf.Caps.Height))
	}

	d := map[string]any{
		"device_id":     redact(r.sink.ID()),
		"device_size":   fmt.Sprintf("%dx%d", caps.Width, caps.Height),
		"device_color":  string(caps.Color),
		"surfaces":      surfaces,
		"fps":           r.opt.FPS,
		"uptime":        time.Since(st.StartedAt).Round(time.Second).String(),
		"ticks":         st.Ticks,
		"pushes":        st.Pushes,
		"deduped":       st.Deduped,
		"verifies":      st.Verifies,
		"push_errors":   st.PushErrs,
		"verify_errors": st.VerifyErrs,
		"last_kind":     string(st.LastKind),
		"last_lit":      st.LastLit,
	}
	if !st.LastPushAt.IsZero() {
		d["last_push_ago"] = time.Since(st.LastPushAt).Round(time.Millisecond).String()
	}
	if st.LastErr != "" {
		d["last_error"] = st.LastErr
	}
	if w := warn(st); w != "" {
		d["warning"] = w
	}
	return d
}

// warn 把几种「看着正常其实不正常」的组合翻译成一句人话。
//
// 这几条判断是整个诊断端点存在的理由：它们覆盖的恰恰是不会报错、
// 日志里也看不出来的那类故障，靠人盯计数器是盯不出来的。
func warn(st Stats) string {
	switch {
	case st.Ticks > 0 && st.Pushes == 0 && st.Releases == 0:
		return "循环在跑但一帧都没推出去，检查设备是否被厂商软件独占"
	case st.LastKind != core.KindIdle && st.LastLit == 0:
		return fmt.Sprintf("当前状态是 %s 却推的是全黑帧，规则配置可能漏了这个状态", st.LastKind)
	case st.Verifies > 0 && st.VerifyErrs == st.Verifies:
		return "每次跟设备核对都失败，设备可能已经拔掉"
	case st.PushErrs > 0 && st.PushErrs == st.Pushes+st.PushErrs:
		return "每一帧都推失败，设备可能已经拔掉"
	}
	return ""
}

// lit 数一帧里点亮了多少格。
func lit(pix []core.RGB) int {
	n := 0
	for _, c := range pix {
		if c.R != 0 || c.G != 0 || c.B != 0 {
			n++
		}
	}
	return n
}

// redact 把设备 ID 里的序列号段遮掉，只留末 4 位。
//
// 诊断输出是会被用户整段贴进 issue 的，而序列号属于可识别信息。
// 留末 4 位是为了插两把同型号时还能分得清是哪一把。
// 约定设备 ID 的最后一个 "-" 之后是序列号（见各 driver 的 ID 方法）。
func redact(id string) string {
	i := strings.LastIndexByte(id, '-')
	if i < 0 {
		return id
	}
	serial := id[i+1:]
	if len(serial) <= 4 {
		return id
	}
	return id[:i+1] + strings.Repeat("*", len(serial)-4) + serial[len(serial)-4:]
}
