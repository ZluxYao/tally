package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/ZluxYao/tally/internal/layout"
)

// 支持档位，见 ADR 0004 第 4 节。界面必须把它写出来：拼出平面图不等于灯能亮。
const (
	// TierNative 表示有驱动接管着设备，驱动报的面真的在亮。
	TierNative = "native"
	// TierGeneric 表示走 OpenRGB 之类的通用通道，目前还不会产生。
	TierGeneric = "generic"
	// TierPreview 表示只能在界面上看灯效，键盘本身不亮。
	TierPreview = "preview"
)

// KeyboardDevice 是当前接管着的设备在键盘页面眼里的样子。
type KeyboardDevice struct {
	// Connected 表示有驱动接管着设备。
	Connected bool
	// USB 表示设备报了 VID / PID，可以拿去匹配键盘文件。
	USB      bool
	VID, PID uint16
	// Live 是驱动真的报了的面 id。
	Live []string
}

// SurfaceInfo 是一个面的规格。keys 面的 W 是灯数、H 为 1。
type SurfaceInfo struct {
	ID   string
	Kind string
	W, H int
}

// Keyboard 是键盘那一侧的入口，由调用方注入。
//
// 和 Screen 一个道理：api 不 import 渲染层和驱动，面怎么从键盘文件里算出来、
// 每个面怎么画，都由调用方做好交进来。这里只管「用哪份键盘文件」和 JSON 形状。
type Keyboard interface {
	// Library 返回键盘文件库，不能返回 nil。
	Library() *layout.Library
	// Device 返回当前设备的情况。
	Device() KeyboardDevice
	// Selected 返回用户手选的键盘文件 id，没选过是空串。
	Selected() string
	// Select 记下用户手选的键盘文件并落盘，空串表示清掉。
	Select(id string) error
	// Surfaces 返回这份键盘文件加上已连接设备报的面，按同一个 id 去重。
	// ok 为假（没有任何键盘文件）时 p 是零值，只剩设备自己报的面。
	Surfaces(p layout.Profile) []SurfaceInfo
	// Render 返回 now 这一刻 Surfaces(p) 里每个面的画面，键是面 id。
	// keys 面的像素按键盘文件里的 led 下标排列。
	Render(p layout.Profile, now time.Time) map[string]Picture
}

// PickProfile 决定当前用哪份键盘文件：已连接设备按 VID / PID 匹配到的 >
// 用户手选的 > 库里第一个模板 > 库里第一份。库是空的时返回 false。
//
// 设备匹配排最前：用户手选是「没认出来时的权宜之计」，插上一把认得的键盘之后
// 还画着手选的那个模板，等于界面在说谎。
func PickProfile(lib *layout.Library, dev KeyboardDevice, selected string) (layout.Profile, bool) {
	if lib == nil {
		return layout.Profile{}, false
	}
	if dev.Connected && dev.USB {
		if p, ok := lib.Match(dev.VID, dev.PID); ok {
			return p, true
		}
	}
	if selected != "" {
		if p, ok := lib.Get(selected); ok {
			return p, true
		}
	}
	all := lib.List()
	for _, p := range all {
		if p.Kind == layout.KindTemplate {
			return p, true
		}
	}
	if len(all) > 0 {
		return all[0], true
	}
	return layout.Profile{}, false
}

func (s *Server) currentProfile() (layout.Profile, bool, KeyboardDevice) {
	dev := s.keyboard.Device()
	p, ok := PickProfile(s.keyboard.Library(), dev, s.keyboard.Selected())
	return p, ok, dev
}

func (s *Server) needKeyboard(w http.ResponseWriter) bool {
	if s.keyboard == nil {
		writeError(w, http.StatusServiceUnavailable, "这个进程没有加载键盘文件。")
		return false
	}
	return true
}

// handleGetKeyboards 是 GET /v1/keyboards：列出全部键盘文件。
// selected 是**当前实际在用的**那一份（可能是自动匹配到的），界面高亮它。
func (s *Server) handleGetKeyboards(w http.ResponseWriter, r *http.Request) {
	if !s.needKeyboard(w) {
		return
	}
	type item struct {
		ID   string      `json:"id"`
		Name string      `json:"name"`
		Kind layout.Kind `json:"kind"`
	}
	all := s.keyboard.Library().List()
	out := make([]item, 0, len(all))
	for _, p := range all {
		out = append(out, item{ID: p.ID, Name: p.Name, Kind: p.Kind})
	}
	cur, ok, _ := s.currentProfile()
	sel := ""
	if ok {
		sel = cur.ID
	}
	writeJSON(w, http.StatusOK, map[string]any{"profiles": out, "selected": sel})
}

// surfaceView 是 /v1/keyboard 里一个面的形状：matrix 面带 w/h，keys 面带 count。
type surfaceView struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	W     int    `json:"w,omitempty"`
	H     int    `json:"h,omitempty"`
	Count int    `json:"count,omitempty"`
	Live  bool   `json:"live"`
}

func (s *Server) writeKeyboard(w http.ResponseWriter) {
	p, ok, dev := s.currentProfile()
	tier := TierPreview
	if dev.Connected {
		tier = TierNative
	}
	live := make(map[string]bool, len(dev.Live))
	for _, id := range dev.Live {
		live[id] = dev.Connected
	}
	infos := s.keyboard.Surfaces(p)
	surfaces := make([]surfaceView, 0, len(infos))
	for _, si := range infos {
		v := surfaceView{ID: si.ID, Kind: si.Kind, Live: live[si.ID]}
		if si.Kind == "keys" {
			v.Count = si.W
		} else {
			v.W, v.H = si.W, si.H
		}
		surfaces = append(surfaces, v)
	}
	var profile any // 库是空的时回 null，而不是一份全是零值的假键盘
	if ok {
		profile = p
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"profile":   profile,
		"connected": dev.Connected,
		"tier":      tier,
		"surfaces":  surfaces,
	})
}

func (s *Server) handleGetKeyboard(w http.ResponseWriter, r *http.Request) {
	if !s.needKeyboard(w) {
		return
	}
	s.writeKeyboard(w)
}

// handlePutKeyboard 是 PUT /v1/keyboard：用户手选键盘文件。
// 设备自动匹配到的时候选了也照存，只是暂时不起作用，拔掉设备后就用它。
func (s *Server) handlePutKeyboard(w http.ResponseWriter, r *http.Request) {
	if !s.needKeyboard(w) {
		return
	}
	var req struct {
		Profile *string `json:"profile"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Profile == nil {
		writeError(w, http.StatusBadRequest, `请求体要像 {"profile":"atk-yogo75pro"}，id 从 GET /v1/keyboards 里挑。`)
		return
	}
	id := *req.Profile
	if id != "" {
		if _, ok := s.keyboard.Library().Get(id); !ok {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("没有 id 为 %q 的键盘文件，可选的见 GET /v1/keyboards。", id))
			return
		}
	}
	if err := s.keyboard.Select(id); err != nil {
		writeError(w, http.StatusInternalServerError, "键盘选择没保存成功："+err.Error())
		return
	}
	s.writeKeyboard(w)
}

// keyFrameView 是 /v1/keyboard/frame 里一个面的画面。
type keyFrameView struct {
	W     int    `json:"w,omitempty"`
	H     int    `json:"h,omitempty"`
	Count int    `json:"count,omitempty"`
	Pix   string `json:"pix"`
}

// handleKeyboardFrame 是 GET /v1/keyboard/frame：当前键盘文件里所有面此刻的画面。
//
// 不管面是不是 live 都画：没接管的面（比如 YOGO 的背光）界面上照样要能看到灯效，
// 而灯效只在后端定义一次，界面不能自己再画一遍。
func (s *Server) handleKeyboardFrame(w http.ResponseWriter, r *http.Request) {
	if !s.needKeyboard(w) {
		return
	}
	p, _, dev := s.currentProfile()
	kinds := make(map[string]string)
	for _, si := range s.keyboard.Surfaces(p) {
		kinds[si.ID] = si.Kind
	}
	pics := s.keyboard.Render(p, time.Now())
	out := make(map[string]keyFrameView, len(pics))
	for id, pic := range pics {
		v := keyFrameView{Pix: encodePix(pic)}
		if kinds[id] == "keys" {
			v.Count = len(pic.Pix)
		} else {
			v.W, v.H = pic.W, pic.H
		}
		out[id] = v
	}
	writeJSON(w, http.StatusOK, map[string]any{"connected": dev.Connected, "surfaces": out})
}
