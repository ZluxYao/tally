package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ZluxYao/tally/internal/core"
	"github.com/ZluxYao/tally/internal/layout"
)

// fakeKeyboard 是注入给 api 的键盘入口，库用测试自己写的键盘文件构造。
type fakeKeyboard struct {
	lib      *layout.Library
	dev      KeyboardDevice
	selected string
	ports    []KeyboardPort
	viewing  string
	// previewed 记下最近一次被要求预览的 Look
	previewed core.Look
	// lit 是最近一次被要求点亮的灯号，saved 是最近一次存下的键盘文件
	lit   int
	saved *layout.Profile
}

func (f *fakeKeyboard) LightLED(led int) (int, error) { f.lit = led; return 84, nil }
func (f *fakeKeyboard) SaveProfile(p layout.Profile) error {
	f.saved = &p
	return f.lib.Put(p)
}

func (f *fakeKeyboard) Ports() []KeyboardPort { return append([]KeyboardPort(nil), f.ports...) }
func (f *fakeKeyboard) Viewing() string       { return f.viewing }
func (f *fakeKeyboard) View(id string) error  { f.viewing = id; return nil }
func (f *fakeKeyboard) SelectFor(id, profile string) error {
	for i := range f.ports {
		if f.ports[i].ID == id {
			f.ports[i].Profile = profile
		}
	}
	return nil
}
func (f *fakeKeyboard) Hide(id string, hidden bool) error {
	for i := range f.ports {
		if f.ports[i].ID == id {
			f.ports[i].Hidden = hidden
		}
	}
	return nil
}

func (f *fakeKeyboard) Library() *layout.Library { return f.lib }
func (f *fakeKeyboard) Device() KeyboardDevice   { return f.dev }
func (f *fakeKeyboard) Selected() string         { return f.selected }
func (f *fakeKeyboard) Select(id string) error   { f.selected = id; return nil }
func (f *fakeKeyboard) Surfaces(p layout.Profile, _ bool) []SurfaceInfo {
	var out []SurfaceInfo
	for _, m := range p.Modules {
		if m.Type == layout.ModuleMatrix {
			out = append(out, SurfaceInfo{ID: m.ID, Kind: "matrix", W: m.Cols, H: m.Rows})
		}
	}
	if n := p.LEDCount(); n > 0 {
		out = append(out, SurfaceInfo{ID: "keys", Kind: "keys", W: n, H: 1})
	}
	return out
}
func (f *fakeKeyboard) Render(p layout.Profile, _ bool, _ time.Time) map[string]Picture {
	out := map[string]Picture{}
	for _, si := range f.Surfaces(p, false) {
		out[si.ID] = Picture{W: si.W, H: si.H, Pix: make([]core.RGB, si.W*si.H)}
	}
	return out
}

func (f *fakeKeyboard) PreviewLook(p layout.Profile, held bool, look core.Look) ([]map[string]Picture, time.Duration) {
	f.previewed = look
	return []map[string]Picture{f.Render(p, held, time.Time{}), f.Render(p, held, time.Time{})}, 66 * time.Millisecond
}

// testLibrary 把几份键盘文件写进临时目录再 Load。id 和 VID / PID 故意不和内置的撞，
// 库里同时会有内置键盘文件。
func testLibrary(t *testing.T, profiles ...layout.Profile) *layout.Library {
	t.Helper()
	dir := t.TempDir()
	for _, p := range profiles {
		raw, _ := json.Marshal(p)
		if err := os.WriteFile(filepath.Join(dir, p.ID+".json"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	lib, err := layout.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if w := lib.Warnings(); len(w) > 0 {
		t.Fatalf("测试用的键盘文件没通过校验: %v", w)
	}
	return lib
}

func led(i int) *int { return &i }

func yogo() layout.Profile {
	return layout.Profile{
		ID: "test-board", Name: "YOGO", Kind: layout.KindDevice, Driver: "atk",
		Match: []layout.Match{{VID: "fff1", PID: "0001"}},
		Keys: []layout.Key{
			{ID: "esc", X: 0, W: 1, H: 1, LED: led(0)},
			{ID: "f1", X: 1, W: 1, H: 1, LED: led(1)},
		},
		Modules: []layout.Module{{ID: "matrix", Type: layout.ModuleMatrix, X: 3, W: 1.5, H: 1.5, Cols: 6, Rows: 6}},
	}
}

func tkl() layout.Profile {
	return layout.Profile{ID: "test-tpl", Name: "87", Kind: layout.KindTemplate,
		Keys: []layout.Key{{ID: "esc", W: 1, H: 1, LED: led(0)}}}
}

func TestPickProfileOrder(t *testing.T) {
	lib := testLibrary(t, yogo(), tkl())
	if len(lib.List()) == 0 {
		t.Skip("layout.Load 还不读文件，库是空的")
	}
	usb := KeyboardDevice{Connected: true, USB: true, VID: 0xfff1, PID: 0x0001}
	if p, _ := PickProfile(lib, usb, "test-tpl"); p.ID != "test-board" {
		t.Fatalf("设备匹配应该压过手选，得到 %q", p.ID)
	}
	if p, _ := PickProfile(lib, KeyboardDevice{}, "test-board"); p.ID != "test-board" {
		t.Fatalf("没设备时用手选的，得到 %q", p.ID)
	}
	// 库里可能还有内置模板，所以期望值从库里现找第一个模板
	var first string
	for _, p := range lib.List() {
		if p.Kind == layout.KindTemplate {
			first = p.ID
			break
		}
	}
	if p, _ := PickProfile(lib, KeyboardDevice{}, "nope"); p.ID != first {
		t.Fatalf("手选的不存在时退到第一个模板 %q，得到 %q", first, p.ID)
	}
}

func TestPickProfileEmpty(t *testing.T) {
	if _, ok := PickProfile(&layout.Library{}, KeyboardDevice{Connected: true}, "x"); ok {
		t.Fatal("空库不该挑出键盘文件")
	}
	if _, ok := PickProfile(nil, KeyboardDevice{}, ""); ok {
		t.Fatal("nil 库不该挑出键盘文件")
	}
}

func keyboardServer(kb Keyboard) http.Handler {
	return New(Options{Aggregator: core.NewAggregator(), Token: testToken, Keyboard: kb}).Handler()
}

func TestKeyboardEndpointsNeedToken(t *testing.T) {
	h := keyboardServer(&fakeKeyboard{lib: &layout.Library{}})
	for _, c := range []struct{ m, p string }{
		{"GET", "/v1/keyboards"}, {"GET", "/v1/keyboard"}, {"PUT", "/v1/keyboard"}, {"GET", "/v1/keyboard/frame"},
	} {
		if rec := do(t, h, c.m, c.p, "", `{"profile":""}`); rec.Code != 401 {
			t.Fatalf("%s %s 没带 token 应该 401，得到 %d", c.m, c.p, rec.Code)
		}
	}
}

func TestKeyboardEndpointsWithoutKeyboard(t *testing.T) {
	h := keyboardServer(nil)
	if rec := do(t, h, "GET", "/v1/keyboard", "Bearer "+testToken, ""); rec.Code != 503 {
		t.Fatalf("没注入键盘入口应该 503，得到 %d", rec.Code)
	}
}

// 空库：接口照样能回，profile 是 null，tier 按设备算。
func TestKeyboardEmptyLibrary(t *testing.T) {
	kb := &fakeKeyboard{lib: &layout.Library{}, dev: KeyboardDevice{Connected: true, Live: []string{"matrix"}}}
	h := keyboardServer(kb)
	bearer := "Bearer " + testToken

	rec := do(t, h, "GET", "/v1/keyboards", bearer, "")
	var list struct {
		Profiles []any  `json:"profiles"`
		Selected string `json:"selected"`
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &list) != nil || list.Profiles == nil || list.Selected != "" {
		t.Fatalf("空库的列表不对: %d %s", rec.Code, rec.Body)
	}

	rec = do(t, h, "GET", "/v1/keyboard", bearer, "")
	var one map[string]any
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &one) != nil {
		t.Fatalf("GET /v1/keyboard: %d %s", rec.Code, rec.Body)
	}
	if one["profile"] != nil || one["tier"] != TierNative || one["connected"] != true {
		t.Fatalf("空库时 profile 应为 null、有设备就是 native: %s", rec.Body)
	}

	if rec := do(t, h, "PUT", "/v1/keyboard", bearer, `{"profile":"nope"}`); rec.Code != 400 {
		t.Fatalf("选不存在的键盘文件应该 400，得到 %d", rec.Code)
	}
	if rec := do(t, h, "PUT", "/v1/keyboard", bearer, `{}`); rec.Code != 400 {
		t.Fatalf("缺 profile 应该 400，得到 %d", rec.Code)
	}
	if rec := do(t, h, "PUT", "/v1/keyboard", bearer, `{"profile":""}`); rec.Code != 200 {
		t.Fatalf("清掉选择应该成功，得到 %d %s", rec.Code, rec.Body)
	}
}

// 有键盘文件时：surfaces 带 live，frame 对所有面都给画面。
func TestKeyboardWithProfile(t *testing.T) {
	lib := testLibrary(t, yogo(), tkl())
	if len(lib.List()) == 0 {
		t.Skip("layout.Load 还不读文件，库是空的")
	}
	kb := &fakeKeyboard{lib: lib, dev: KeyboardDevice{Connected: true, USB: true, VID: 0xfff1, PID: 0x0001, Live: []string{"matrix"}}}
	h := keyboardServer(kb)
	bearer := "Bearer " + testToken

	rec := do(t, h, "GET", "/v1/keyboard", bearer, "")
	var one struct {
		Profile  layout.Profile `json:"profile"`
		Tier     string         `json:"tier"`
		Surfaces []surfaceView  `json:"surfaces"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &one); err != nil {
		t.Fatal(err)
	}
	if one.Profile.ID != "test-board" || one.Tier != TierNative {
		t.Fatalf("应该自动匹配到 YOGO、native: %s", rec.Body)
	}
	live := map[string]surfaceView{}
	for _, s := range one.Surfaces {
		live[s.ID] = s
	}
	if !live["matrix"].Live || live["matrix"].W != 6 || live["keys"].Live || live["keys"].Count != 2 {
		t.Fatalf("matrix 该 live、keys 不该: %+v", one.Surfaces)
	}

	rec = do(t, h, "GET", "/v1/keyboard/frame", bearer, "")
	var fr struct {
		Surfaces map[string]keyFrameView `json:"surfaces"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &fr); err != nil {
		t.Fatal(err)
	}
	if fr.Surfaces["matrix"].W != 6 || len(fr.Surfaces["matrix"].Pix) != 6*6*6 ||
		fr.Surfaces["keys"].Count != 2 || len(fr.Surfaces["keys"].Pix) != 2*6 {
		t.Fatalf("frame 要给全部面: %s", rec.Body)
	}

	// 拔掉设备后用手选的模板，变成 preview
	kb.dev = KeyboardDevice{}
	rec = do(t, h, "PUT", "/v1/keyboard", bearer, `{"profile":"test-tpl"}`)
	if rec.Code != 200 || kb.selected != "test-tpl" {
		t.Fatalf("手选没存下: %d %s", rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &one); err != nil {
		t.Fatal(err)
	}
	if one.Profile.ID != "test-tpl" || one.Tier != TierPreview {
		t.Fatalf("没设备时应该用手选的、preview: %s", rec.Body)
	}
}

func TestCalibrate(t *testing.T) {
	kb := &fakeKeyboard{lib: testLibrary(t, yogo(), tkl()), lit: -2}
	h := New(Options{Aggregator: core.NewAggregator(), Token: testToken, Keyboard: kb}).Handler()
	bearer := "Bearer " + testToken

	// 没接管键盘时两个入口都不该动设备
	if rec := do(t, h, "POST", "/v1/keyboard/calibrate", bearer, `{"led":3}`); rec.Code != 409 || kb.lit != -2 {
		t.Fatalf("没接管时应该 409，得到 %d，lit=%d", rec.Code, kb.lit)
	}
	if rec := do(t, h, "PUT", "/v1/keyboard/leds", bearer, `{"leds":{"esc":1}}`); rec.Code != 409 {
		t.Fatalf("没接管时应该 409，得到 %d", rec.Code)
	}

	kb.dev = KeyboardDevice{Connected: true, USB: true, VID: 0xfff1, PID: 0x0001, Live: []string{"matrix", "keys"}}
	if rec := do(t, h, "POST", "/v1/keyboard/calibrate", bearer, `{"led":3}`); rec.Code != 200 || kb.lit != 3 {
		t.Fatalf("得到 %d：%s，lit=%d", rec.Code, rec.Body.String(), kb.lit)
	}
	if rec := do(t, h, "POST", "/v1/keyboard/calibrate", bearer, `{"led":null}`); rec.Code != 200 || kb.lit != -1 {
		t.Fatalf("null 应该结束校准，得到 %d，lit=%d", rec.Code, kb.lit)
	}
	for _, bad := range []string{`{"led":-1}`, `{`} {
		if rec := do(t, h, "POST", "/v1/keyboard/calibrate", bearer, bad); rec.Code != 400 {
			t.Errorf("%s 应该 400，得到 %d", bad, rec.Code)
		}
	}

	// 两颗灯对调，存下来之后立刻从 /v1/keyboard 读得到
	rec := do(t, h, "PUT", "/v1/keyboard/leds", bearer, `{"leds":{"esc":1,"f1":0}}`)
	if rec.Code != 200 || kb.saved == nil {
		t.Fatalf("得到 %d：%s", rec.Code, rec.Body.String())
	}
	got, _ := kb.lib.Get("test-board")
	if !got.LEDVerified || *got.Keys[0].LED != 1 || *got.Keys[1].LED != 0 {
		t.Fatalf("灯号没换上或者没标成核对过：%+v", got)
	}
	// 没出现的键记成没有灯
	if rec := do(t, h, "PUT", "/v1/keyboard/leds", bearer, `{"leds":{"esc":0}}`); rec.Code != 200 {
		t.Fatalf("得到 %d：%s", rec.Code, rec.Body.String())
	}
	if got, _ := kb.lib.Get("test-board"); got.Keys[1].LED != nil {
		t.Fatal("没出现的键应该没有灯")
	}
	for name, bad := range map[string]string{
		"两个键同一颗灯": `{"leds":{"esc":0,"f1":0}}`,
		"灯号超出范围":  `{"leds":{"esc":2}}`,
		"不存在的键":   `{"leds":{"nope":0}}`,
		"没带 leds": `{}`,
	} {
		if rec := do(t, h, "PUT", "/v1/keyboard/leds", bearer, bad); rec.Code != 400 {
			t.Errorf("%s：应该 400，得到 %d", name, rec.Code)
		}
	}
}
