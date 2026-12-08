// Package app 是 tallyd 和桌面版共用的启动逻辑：读配置、占端口、起 HTTP、接管键盘。
//
// 两个入口只差「有没有窗口」，核心必须是同一份，否则迟早出现
// 「桌面版能亮、守护进程不亮」这种只在一边复现的问题。
package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/ZluxYao/tally/internal/api"
	"github.com/ZluxYao/tally/internal/config"
	"github.com/ZluxYao/tally/internal/core"
	"github.com/ZluxYao/tally/internal/device"
	"github.com/ZluxYao/tally/internal/device/drivers/atk"
	"github.com/ZluxYao/tally/internal/device/drivers/via"
	"github.com/ZluxYao/tally/internal/keys"
	"github.com/ZluxYao/tally/internal/layout"
	"github.com/ZluxYao/tally/internal/render"
	"github.com/ZluxYao/tally/internal/rules"
	"github.com/ZluxYao/tally/internal/runner"
	"github.com/ZluxYao/tally/internal/source/desktopchat"
)

// retryEvery 是没找到键盘时重新扫描的间隔。
//
// 进程不能因为「键盘还没插」就退出：开机自启时 USB 枚举经常比我们慢，
// 2.4G 接收器更是要等键盘醒过来才报到。HTTP 入口先起来，hook 打过来的事件
// 照收不误，键盘一出现就接上。
const retryEvery = 3 * time.Second

// previewFPS 是预览动画的帧率。
const previewFPS = 15

// fallbackCaps 是既没连设备、键盘文件里也没有点阵屏时，界面镜像用的画布。
// 取 6×6 是因为图案的设计网格就是 6×6（core.PatternGrid），在它上面不失真。
var fallbackCaps = device.Caps{Width: 6, Height: 6, Color: device.ColorRGB, MaxFPS: previewFPS}

// drivers 是这个进程认得的设备驱动。加一种设备就在这里多注册一行，
// 打开流程（drive）不用跟着改。
func drivers() *device.Registry {
	r := &device.Registry{}
	r.Register("atk", atk.Open)
	r.Register("via", via.Open)
	return r
}

// App 是一个跑起来的 tally。
type App struct {
	url    string
	srv    *api.Server
	keys   *keys.Service
	cancel context.CancelFunc
	wg     sync.WaitGroup
	// failed 在 HTTP 入口异常退出时收到错误。
	failed chan error
}

// Start 读配置、占端口、起 HTTP 入口，并在后台开始找键盘。
// web 是界面的静态文件，传 nil 表示不带界面。
func Start(version string, web fs.FS) (*App, error) {
	return start(version, web, false)
}

// StartDesktop 启用桌面专用的状态来源。
func StartDesktop(version string, web fs.FS) (*App, error) { return start(version, web, true) }

func start(version string, web fs.FS, desktop bool) (*App, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}

	// 先抢端口。端口就是单实例锁，抢不到说明已经有一个在跑，
	// 这时候连设备都不能碰——两个进程同时往一块屏上推帧会互相把对方的配置改掉
	ln, err := config.Acquire(cfg.Port)
	if err != nil {
		return nil, err
	}

	fail := func(err error) (*App, error) {
		_ = ln.Close()
		return nil, err
	}

	vault, err := config.OpenVault()
	if err != nil {
		return fail(err)
	}
	set, err := config.LoadRules()
	if err != nil {
		return fail(err)
	}

	bindings, err := config.LoadKeys()
	if err != nil {
		return fail(err)
	}

	// 键盘文件读不出来不该让整个程序起不来：屏幕和 hook 照样能用，只是界面画不出键盘
	var lib *layout.Library
	if dir, err := config.Dir(); err == nil {
		lib, err = layout.Load(filepath.Join(dir, "keyboards"))
		if err != nil {
			log.Printf("读键盘文件出错，只用内置的: %v", err)
		}
	}
	if lib == nil {
		lib, _ = layout.Load("")
	}
	if lib == nil {
		lib = &layout.Library{}
	}

	agg := core.NewAggregator()
	store := rules.NewStore(set, config.SaveRules)
	// 键盘选择读不出来同理：当作没选过，界面照常可用
	kbs, err := config.LoadKeyboards()
	if err != nil {
		log.Printf("%v", err)
	}
	scr := &screen{agg: agg, rules: store, cfg: cfg, lib: lib, kbs: kbs, selection: make(chan struct{}, 1)}

	ctx, cancel := context.WithCancel(context.Background())
	a := &App{
		url:    fmt.Sprintf("http://%s/", ln.Addr()),
		cancel: cancel,
		failed: make(chan error, 1),
		keys:   keys.New(bindings, config.SaveKeys),
	}
	scr.pressed = a.keys.Pressed
	// 按键监听起不来（比如在还没实现的系统上）不影响屏幕，原因留给界面显示
	if err := a.keys.Start(); err != nil {
		log.Printf("实体按键不可用: %v", err)
	}
	var watches []*desktopchat.Watch
	var gpt, claude api.DesktopChatControl
	if desktop && runtime.GOOS == "darwin" {
		for _, client := range []desktopchat.Client{desktopchat.ChatGPT, desktopchat.Claude} {
			enabled := cfg.ChatGPT
			if client == desktopchat.Claude {
				enabled = cfg.Claude
			}
			watch := desktopchat.New(client, enabled, func(on bool) error { return scr.setDesktopChat(client, on) })
			if client == desktopchat.Claude {
				// Claude 桌面版的 Code 对话同时会触发 Claude Code 的 hook，见决策 0009。
				const hookSource = "claude-code"
				watch.Link(desktopchat.Hooks{
					Sessions: func(now time.Time) []desktopchat.Session {
						var out []desktopchat.Session
						for _, e := range agg.Snapshot(now).Events {
							if e.Source == hookSource {
								out = append(out, desktopchat.Session{Key: e.Key, Kind: e.Kind})
							}
						}
						return out
					},
					Viewed: func(key string) {
						agg.Put(core.Event{Source: hookSource, Key: key, Kind: core.KindIdle})
					},
				})
			}
			watches = append(watches, watch)
			if client == desktopchat.Claude {
				claude = watch
			} else {
				gpt = watch
			}
		}
	}
	a.srv = api.New(api.Options{
		Claude: claude, ChatGPT: gpt,
		Aggregator: agg,
		Token:      cfg.Token,
		Version:    version,
		Device:     scr,
		Rules:      store,
		Screen:     scr,
		Web:        web,
		Keys:       a.keys,
		Keyboard:   scr,
	})

	for _, watch := range watches {
		a.wg.Go(func() { _ = watch.Run(ctx, a.srv.Publish) })
	}
	go func() {
		// HTTP 入口挂了就没有事件来源了，接着跑只会让人以为一切正常，所以要报出去
		if err := a.srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			a.failed <- fmt.Errorf("HTTP 入口异常退出: %w", err)
		}
	}()

	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		drive(ctx, drivers(), agg, vault, store, scr)
	}()

	log.Printf("tally %s 已启动，界面和入口在 %s", version, a.url)
	return a, nil
}

// URL 返回界面地址。
func (a *App) URL() string { return a.url }

// Failed 在 HTTP 入口异常退出时给出错误。
func (a *App) Failed() <-chan error { return a.failed }

// Stop 停掉一切，并等键盘还原完才返回。
//
// 必须等：不等的话进程先退了，键盘就停在「等外部帧」的模式上，是一块黑屏。
func (a *App) Stop() {
	// 先松开替用户按住的快捷键，再慢慢收拾别的，见 keys.Service.Stop
	a.keys.Stop()
	a.cancel()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = a.srv.Shutdown(ctx)
	a.wg.Wait()
	log.Printf("tally 已退出")
}

// drive 找键盘、接管、跑渲染循环；键盘掉了就回头重新找，直到 ctx 取消。
func drive(ctx context.Context, reg *device.Registry, agg *core.Aggregator, vault device.Vault, store *rules.Store, scr *screen) {
	var kb device.Sink
	var name string
	open := func(id string) (device.Sink, string, error) {
		scr.mu.Lock()
		hidden := slices.Clone(scr.kbs.Hidden)
		scr.mu.Unlock()
		return reg.OpenFirst(ctx, vault, scr.Brightness(), func(vid, pid uint16) bool {
			key := portID(vid, pid)
			return (id == "" || key == id) && !slices.Contains(hidden, key)
		})
	}
	for ctx.Err() == nil {
		if kb == nil {
			if want := scr.Viewing(); want != "" {
				kb, name, _ = open(want)
			}
		}
		if kb == nil {
			var err error
			kb, name, err = open("")
			if err != nil {
				scr.detach(err)
				select {
				case <-ctx.Done():
					return
				case <-scr.selection:
				case <-time.After(retryEvery):
				}
				continue
			}
		}

		log.Printf("已接管键盘（驱动 %s）", name)
		r := runner.New(agg, kb, runner.Options{Rules: store, Place: scr.place, Pressed: scr.pressed})
		scr.attach(kb, r, name)
		// 先让新设备完成握手。点到鼠标接收器等只能预览的设备时，原键盘继续显示。
		runCtx, stop := context.WithCancel(ctx)
		done := make(chan error, 1)
		go func() { done <- r.Run(runCtx) }()
		active := ""
		if usb, ok := kb.(device.USBDevice); ok {
			active = portID(usb.USBID())
		}
		pluggedIn := func(p plugged) bool { return portID(p.vid, p.pid) == active }
		wasListed := active != "" && slices.ContainsFunc(scr.scan.get(), pluggedIn)
		var next device.Sink
		var nextName string
		ticker := time.NewTicker(retryEvery)
	run:
		for {
			select {
			case err := <-done:
				if err != nil {
					log.Printf("键盘失联，准备重新接管: %v", err)
				}
				done = nil
				break run
			case <-ctx.Done():
				break run
			case <-ticker.C:
				// 空闲的整组灯光不推帧。靠 USB 拔出通知的枚举结果及时换设备，
				// 不必等渲染循环攒满写入失败次数。
				if wasListed && !slices.ContainsFunc(scr.scan.get(), pluggedIn) {
					break run
				}
			case <-scr.selection:
			}
			want := scr.Viewing()
			if want != "" && want != active {
				next, nextName, _ = open(want)
				if next != nil {
					break run
				}
			}
		}
		ticker.Stop()
		stop()
		if done != nil {
			<-done
		}

		// 先摘掉再还原：还原期间界面要是来改亮度，写进去的值会被还原覆盖掉，
		// 或者反过来把还原好的配置又改乱
		scr.detach(errors.New("键盘已释放"))

		// 还原用新的 context：走到这里多半是 ctx 已经取消了，
		// 拿它去发还原命令会立刻失败，键盘就停在黑屏上
		closeCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if err := kb.Close(closeCtx, scr.restore()); err != nil {
			log.Printf("释放键盘时出错: %v", err)
		}
		cancel()
		kb, name = next, nextName
	}
	// 新设备刚握手成功时也可能收到退出信号。
	if kb != nil {
		closeCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = kb.Close(closeCtx, scr.restore())
	}
}

// screen 把「当前接管着的设备」包成一个总是可用的对象，同时充当
// api.Diagnosable 和 api.Screen。
//
// api.Server 在启动时就要拿到它，而键盘可能几秒后才出现、中途还会拔掉重插。
// 直接把驱动交给 api 的话，「还没找到键盘」这个最常见的状态就没处表达了。
type screen struct {
	agg   *core.Aggregator
	rules *rules.Store
	lib   *layout.Library
	scan  scanner

	mu        sync.Mutex
	cfg       config.Config
	kbs       config.Keyboards
	kb        device.Sink
	runner    *runner.Runner
	driver    string
	selection chan struct{}
	waiting   error
	// pressed 是按键监听那边的「此刻按着哪些键」，给「按下才亮」的背光用；没有监听时是 nil。
	pressed func(now time.Time, fade time.Duration) map[string]float64
}

func (s *screen) attach(kb device.Sink, r *runner.Runner, driver string) {
	s.mu.Lock()
	s.kb, s.runner, s.waiting = kb, r, nil
	s.driver = driver
	s.mu.Unlock()
}

func (s *screen) detach(why error) {
	s.mu.Lock()
	s.kb, s.runner, s.waiting = nil, nil, why
	s.mu.Unlock()
}

func (s *screen) restore() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.Restore
}

// Diag 实现 api.Diagnosable。
func (s *screen) Diag() map[string]any {
	s.mu.Lock()
	r, waiting := s.runner, s.waiting
	s.mu.Unlock()

	if r != nil {
		d := r.Diag()
		d["connected"] = true
		return d
	}
	out := map[string]any{"connected": false}
	if waiting != nil {
		out["reason"] = waiting.Error()
	}
	return out
}

// caps 返回界面镜像和预览用的点阵画布，以及有没有连着设备。
//
// 连着设备时取它报的第一个点阵面；没连时按当前键盘文件里的点阵屏模块定尺寸，
// 这样选了别的键盘，预览就是那把键盘的屏的样子；都没有才用 fallbackCaps。
func (s *screen) caps() (device.Caps, bool) {
	s.mu.Lock()
	kb := s.kb
	s.mu.Unlock()
	if kb != nil {
		for _, sf := range kb.Surfaces() {
			if sf.Kind == device.SurfaceMatrix {
				return sf.Caps, true
			}
		}
	}
	p, _ := api.PickProfile(s.lib, s.Device(), s.Selected())
	for _, m := range p.Modules {
		if m.Type == layout.ModuleMatrix && m.Cols > 0 && m.Rows > 0 {
			return device.Caps{Width: m.Cols, Height: m.Rows, Color: device.ColorRGB, MaxFPS: previewFPS}, false
		}
	}
	return fallbackCaps, false
}

// Frame 实现 api.Screen。
//
// 画面是按同一套规则现算的，不是从渲染循环里抄的最后一帧：
// 这样没连键盘时界面上照样有镜像，而规则和动画只有一份，两边不会画得不一样。
func (s *screen) Frame(now time.Time) (api.Picture, bool) {
	caps, connected := s.caps()
	look, since := s.rules.Resolve(s.agg.Snapshot(now), now)
	var elapsed time.Duration
	if !since.IsZero() {
		elapsed = now.Sub(since)
	}
	return picture(render.Render(look.Matrix, caps, elapsed)), connected
}

// Preview 实现 api.Screen。
func (s *screen) Preview(in core.Intent) ([]api.Picture, time.Duration) {
	caps, _ := s.caps()
	interval := time.Second / previewFPS

	// 逐帧动画按它自己的帧长采样，一帧不多一帧不少
	if tick := render.Tick(in); tick > 0 {
		interval = tick
	}

	loop := render.Loop(in)
	if loop <= 0 {
		return []api.Picture{picture(render.Render(in, caps, 0))}, interval
	}
	n := int(loop / interval)
	frames := make([]api.Picture, 0, n)
	for i := 0; i < n; i++ {
		frames = append(frames, picture(render.Render(in, caps, time.Duration(i)*interval)))
	}
	return frames, interval
}

// Brightness 实现 api.Screen。
func (s *screen) Brightness() uint8 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.Brightness
}

func (s *screen) setDesktopChat(client desktopchat.Client, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.cfg
	if client == desktopchat.Claude {
		next.Claude = on
	} else {
		next.ChatGPT = on
	}
	if err := config.Save(next); err != nil {
		return err
	}
	s.cfg = next
	return nil
}

// SetBrightness 实现 api.Screen。
func (s *screen) SetBrightness(b uint8) error {
	s.mu.Lock()
	next := s.cfg
	next.Brightness = b
	kb, _ := s.kb.(device.Dimmable)
	// 配置是整份替换，和联动开关串行保存，避免一次操作覆盖另一次。
	if err := config.Save(next); err != nil {
		s.mu.Unlock()
		return err
	}
	s.cfg = next
	s.mu.Unlock()

	if kb == nil {
		return nil
	}
	if err := kb.SetBrightness(b); err != nil {
		return &api.PartialError{Msg: "亮度已保存，但没能写进键盘，重新插一下键盘就会生效。原因：" + err.Error()}
	}
	return nil
}

func picture(f device.Frame) api.Picture {
	return api.Picture{W: f.W, H: f.H, Pix: f.Pix}
}

// Library 实现 api.Keyboard。
func (s *screen) Library() *layout.Library { return s.lib }

// Device 实现 api.Keyboard。
func (s *screen) Device() api.KeyboardDevice {
	s.mu.Lock()
	kb, driver := s.kb, s.driver
	s.mu.Unlock()
	if kb == nil {
		return api.KeyboardDevice{}
	}
	d := api.KeyboardDevice{Connected: true, Generic: driver == "via"}
	if u, ok := kb.(device.USBDevice); ok {
		d.USB = true
		d.VID, d.PID = u.USBID()
	}
	for _, sf := range kb.Surfaces() {
		d.Live = append(d.Live, sf.ID)
	}
	return d
}

// Selected 实现 api.Keyboard。
func (s *screen) Selected() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.Keyboard
}

// Select 实现 api.Keyboard。
func (s *screen) Select(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.cfg
	next.Keyboard = id
	if err := config.Save(next); err != nil {
		return err
	}
	s.cfg = next
	return nil
}

// surfaces 是一份键盘文件加上已连接设备报的面：设备报了的用设备的规格
// （它才是真的），键盘文件里有而设备没报的照样列出来，界面靠它们预览。
//
// held 为假表示界面在看的不是接管着的那把，这时不能把接管设备的面混进来，
// 否则一把普通键盘的平面图上会凭空多出一块点阵屏。
func (s *screen) surfaces(p layout.Profile, held bool) []device.Surface {
	var kb device.Sink
	if held {
		s.mu.Lock()
		kb = s.kb
		s.mu.Unlock()
	}

	var out []device.Surface
	seen := map[string]bool{}
	if kb != nil {
		for _, sf := range kb.Surfaces() {
			out = append(out, placeKeys(sf, p))
			seen[sf.ID] = true
			if sf.Kind == device.SurfaceLighting {
				seen["keys"] = true
			}
		}
	}
	for _, sf := range profileSurfaces(p) {
		if !seen[sf.ID] {
			out = append(out, sf)
			seen[sf.ID] = true
		}
	}
	return out
}

// profileSurfaces 从键盘文件里算出它有哪些面：每个点阵屏模块一个 matrix 面，
// 有带灯的键就再加一个 id 为 "keys" 的逐键背光面。
func profileSurfaces(p layout.Profile) []device.Surface {
	var out []device.Surface
	for _, m := range p.Modules {
		if m.Type != layout.ModuleMatrix || m.Cols <= 0 || m.Rows <= 0 {
			continue
		}
		out = append(out, device.Surface{
			ID: m.ID, Kind: device.SurfaceMatrix,
			Caps: device.Caps{Width: m.Cols, Height: m.Rows, Color: device.ColorRGB, MaxFPS: previewFPS},
		})
	}
	if n := p.LEDCount(); n > 0 {
		out = append(out, placeKeys(device.Surface{
			ID: "keys", Kind: device.SurfaceKeys,
			Caps: device.Caps{Width: n, Height: 1, Color: device.ColorRGB, PerKey: true, MaxFPS: previewFPS},
		}, p))
	}
	return out
}

// placeKeys 给一个还没有坐标的逐键背光面填上每颗灯的位置，位置来自键盘文件。
//
// 驱动只知道「有 84 颗灯」，哪颗在哪个键下面写在键盘文件里。灯数以面报的为准：
// 键盘文件里超出去的灯号丢掉，没有键占用的下标留空（W、H 为 0），见 device.KeyPos。
func placeKeys(sf device.Surface, p layout.Profile) device.Surface {
	if sf.Kind != device.SurfaceKeys || len(sf.Keys) > 0 {
		return sf
	}
	pos := make([]device.KeyPos, sf.Caps.Width)
	names := make([]string, sf.Caps.Width)
	for _, k := range p.Keys {
		if k.LED != nil && *k.LED >= 0 && *k.LED < len(pos) {
			pos[*k.LED] = device.KeyPos{X: k.X, Y: k.Y, W: max(k.W, 1e-3), H: max(k.H, 1e-3)}
			names[*k.LED] = k.ID
		}
	}
	sf.Keys, sf.Names = pos, names
	return sf
}

// place 是交给渲染循环的 runner.Options.Place：按接管着的那把键盘的键盘文件摆灯。
func (s *screen) place(sf device.Surface) device.Surface {
	if sf.Kind != device.SurfaceKeys {
		return sf
	}
	dev := s.Device()
	s.mu.Lock()
	selected := s.cfg.Keyboard
	if own := s.kbs.Profiles[portID(dev.VID, dev.PID)]; dev.USB && own != "" {
		selected = own
	}
	s.mu.Unlock()
	p, _ := api.PickProfile(s.lib, dev, selected)
	return placeKeys(sf, p)
}

// calibrateHold 是校准时一颗灯最多亮多久。界面每换一颗都会重新点，
// 这个时间只管「界面关了、没人来结束」的情况。
const calibrateHold = 2 * time.Minute

// LightLED 实现 api.Keyboard。
func (s *screen) LightLED(led int) (int, error) {
	s.mu.Lock()
	kb, r := s.kb, s.runner
	s.mu.Unlock()
	if kb == nil || r == nil {
		return 0, errors.New("现在没有接管着键盘")
	}
	for _, sf := range kb.Surfaces() {
		if sf.Kind != device.SurfaceKeys {
			continue
		}
		n := sf.Caps.Width
		if led < 0 {
			return n, r.Hold(sf.ID, nil, time.Time{})
		}
		if led >= n {
			return n, fmt.Errorf("这把键盘只有 %d 颗灯，灯号从 0 到 %d", n, n-1)
		}
		pix := make([]core.RGB, n)
		pix[led] = core.RGB{R: 0xff, G: 0xff, B: 0xff}
		return n, r.Hold(sf.ID, pix, time.Now().Add(calibrateHold))
	}
	return 0, errors.New("这把键盘没有能逐颗控制的背光")
}

// SaveProfile 实现 api.Keyboard。先落盘再换进库里，理由和灯效一样：
// 盘没写成功就不能让键盘先变。
func (s *screen) SaveProfile(p layout.Profile) error {
	dir, err := config.Dir()
	if err != nil {
		return err
	}
	if err := layout.Save(filepath.Join(dir, "keyboards"), p); err != nil {
		return err
	}
	return s.lib.Put(p)
}

// Surfaces 实现 api.Keyboard。
func (s *screen) Surfaces(p layout.Profile, held bool) []api.SurfaceInfo {
	sfs := s.surfaces(p, held)
	out := make([]api.SurfaceInfo, 0, len(sfs))
	for _, sf := range sfs {
		out = append(out, api.SurfaceInfo{ID: sf.ID, Kind: string(sf.Kind), W: sf.Caps.Width, H: sf.Caps.Height})
	}
	return out
}

// Render 实现 api.Keyboard。和 Frame 一样是按同一套规则现算的。
func (s *screen) Render(p layout.Profile, held bool, now time.Time) map[string]api.Picture {
	look, since := s.rules.Resolve(s.agg.Snapshot(now), now)
	var elapsed time.Duration
	if !since.IsZero() {
		elapsed = now.Sub(since)
	}
	look = render.WithPressed(look, s.pressed, now)
	out := map[string]api.Picture{}
	for _, sf := range s.surfaces(p, held) {
		out[sf.ID] = picture(render.RenderSurface(look, sf, elapsed))
	}
	return out
}

// maxPreviewFrames 是整把键盘预览最多给多少帧。彩虹默认 6 秒一圈、用户还能把周期拉到一分钟，
// 不封顶的话一次预览就是上千帧、每帧八十多颗灯。
const maxPreviewFrames = 120

// PreviewLook 实现 api.Keyboard：把一个 Look 在这份键盘文件的各个面上渲染成一段循环。
func (s *screen) PreviewLook(p layout.Profile, held bool, look core.Look) ([]map[string]api.Picture, time.Duration) {
	sfs := s.surfaces(p, held)
	interval := time.Second / previewFPS
	n := 1
	if loop := render.LookLoop(look); loop > 0 {
		n = int(loop / interval)
		if n > maxPreviewFrames {
			// 帧数封顶，靠拉长帧间隔把整个循环放完，而不是只放开头一段
			n = maxPreviewFrames
			interval = loop / maxPreviewFrames
		}
		n = max(n, 1)
	}
	frames := make([]map[string]api.Picture, 0, n)
	for i := 0; i < n; i++ {
		one := make(map[string]api.Picture, len(sfs))
		for _, sf := range sfs {
			one[sf.ID] = picture(render.RenderSurface(look, sf, time.Duration(i)*interval))
		}
		frames = append(frames, one)
	}
	return frames, interval
}
