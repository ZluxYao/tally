package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"time"

	"github.com/ZluxYao/tally/internal/core"
	"github.com/ZluxYao/tally/internal/layout"
)

// 支持档位，见 ADR 0004 第 4 节。界面必须把它写出来：拼出平面图不等于灯能亮。
const (
	// TierNative 表示有驱动接管着设备，驱动报的面真的在亮。
	TierNative = "native"
	// TierGeneric 表示通过通用灯光协议接管了设备。
	TierGeneric = "generic"
	// TierPreview 表示只能在界面上看灯效，键盘本身不亮。
	TierPreview = "preview"
)

// KeyboardDevice 是当前接管着的设备在键盘页面眼里的样子。
type KeyboardDevice struct {
	// Connected 表示有驱动接管着设备。
	Connected bool
	// Generic 表示设备通过通用灯光协议接管。
	Generic bool
	// USB 表示设备报了 VID / PID，可以拿去匹配键盘文件。
	USB      bool
	VID, PID uint16
	// Live 是驱动真的报了的面 id。
	Live []string
}

// KeyboardPort 是电脑上插着的一把像键盘的设备，不管 tally 会不会控制它。
//
// ID 是 "vid:pid" 四位小写十六进制。不用序列号和设备路径：序列号是可识别信息，
// 路径重新插拔就变。代价是两把一模一样的键盘会并成一条，可以接受。
type KeyboardPort struct {
	ID       string
	VID, PID uint16
	// Name 是设备自己报的产品名，可能是空的。
	Name string
	// Held 表示驱动正接管着它。
	Held bool
	// Profile 是用户给这把键盘选的键盘文件 id，没选过是空串。
	Profile string
	// Hidden 表示用户把它从列表里藏掉了（比如其实是鼠标接收器）。
	Hidden bool
}

var portIDPattern = regexp.MustCompile(`^[0-9a-f]{4}:[0-9a-f]{4}$`)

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
	// 它不跟着哪把键盘走，是一把键盘都没插时的选择。
	Selected() string
	// Select 记下用户手选的键盘文件并落盘，空串表示清掉。
	Select(id string) error
	// Ports 返回电脑上插着的键盘，包括被藏掉的；顺序要稳定。
	Ports() []KeyboardPort
	// Viewing 返回用户在界面上点选的那把的 ID，空串表示跟着接管的那把走。
	Viewing() string
	// View 记下界面在看哪一把并落盘。
	View(id string) error
	// SelectFor 记下某一把键盘用哪份键盘文件并落盘，profile 为空表示清掉。
	SelectFor(id, profile string) error
	// Hide 把一把设备藏掉或者放回列表，并落盘。
	Hide(id string, hidden bool) error
	// Surfaces 返回这份键盘文件的面；held 为真时再并上接管着的设备报的面，
	// 按同一个 id 去重。没有任何键盘文件时 p 是零值，只剩设备自己报的面。
	Surfaces(p layout.Profile, held bool) []SurfaceInfo
	// Render 返回 now 这一刻 Surfaces(p, held) 里每个面的画面，键是面 id。
	// keys 面的像素按键盘文件里的 led 下标排列。
	Render(p layout.Profile, held bool, now time.Time) map[string]Picture
	// PreviewLook 把一个 Look 在 Surfaces(p, held) 的每个面上渲染成一段循环，
	// 返回每一帧（键是面 id）和帧间隔。静止画面只有一帧。
	PreviewLook(p layout.Profile, held bool, look core.Look) ([]map[string]Picture, time.Duration)
	// LightLED 在接管着的键盘上只点亮第 led 颗背光灯、其余全灭，校准灯位用；
	// led 为负表示结束校准。返回背光一共有几颗灯。没人来结束时过一会儿自己恢复。
	LightLED(led int) (count int, err error)
	// SaveProfile 把一份键盘文件存进用户的键盘目录并立刻生效，同 id 的内置文件被它盖住。
	SaveProfile(p layout.Profile) error
}

// PickProfile 决定当前用哪份键盘文件：设备按 VID / PID 匹配到的 >
// 用户手选的 > 库里第一个模板 > 库里第一份。库是空的时返回 false。
//
// 设备匹配排最前：用户手选是「没认出来时的权宜之计」，插上一把认得的键盘之后
// 还画着手选的那个模板，等于界面在说谎。
func PickProfile(lib *layout.Library, dev KeyboardDevice, selected string) (layout.Profile, bool) {
	if lib == nil {
		return layout.Profile{}, false
	}
	// 不看 Connected：插着但没被接管的键盘照样该认出来
	if dev.USB {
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

// viewedPort 决定界面现在看的是哪一把：用户点选的（还插着、没被藏掉）>
// 接管着的那把 > 列表里第一把。一把都没有时返回 nil，退回「没插键盘」的老行为。
func viewedPort(ports []KeyboardPort, want string) *KeyboardPort {
	var held, first *KeyboardPort
	for i := range ports {
		p := &ports[i]
		if p.Hidden {
			continue
		}
		if p.ID == want {
			return p
		}
		if p.Held && held == nil {
			held = p
		}
		if first == nil {
			first = p
		}
	}
	if held != nil {
		return held
	}
	return first
}

// currentProfile 算出界面现在看的那把键盘、它的设备状态和该画的键盘文件。
//
// 看的不是接管着的那把时，dev.Connected 一定是假：平面图画得出来不等于灯能亮，
// 档位和各个面的 live 都靠它如实降成「仅预览」。
func (s *Server) currentProfile() (layout.Profile, bool, KeyboardDevice, *KeyboardPort) {
	dev := s.keyboard.Device()
	selected := s.keyboard.Selected()
	port := viewedPort(s.keyboard.Ports(), s.keyboard.Viewing())
	if port != nil {
		if !port.Held {
			dev = KeyboardDevice{USB: true, VID: port.VID, PID: port.PID}
		}
		if port.Profile != "" {
			selected = port.Profile
		}
	}
	p, ok := PickProfile(s.keyboard.Library(), dev, selected)
	return p, ok, dev, port
}

// portView 是一把已连接键盘在 JSON 里的样子。
type portView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Held 为真才是 tally 真的在控制的那把。
	Held   bool `json:"held"`
	Hidden bool `json:"hidden"`
	// Adapted 表示库里有按 VID / PID 对上的键盘文件。
	Adapted bool `json:"adapted"`
	// Profile 是这把键盘现在会用的键盘文件名字；没适配也没选过时是空串。
	Profile string `json:"profile"`
}

func (s *Server) portView(p KeyboardPort) portView {
	v := portView{ID: p.ID, Name: p.Name, Held: p.Held, Hidden: p.Hidden}
	lib := s.keyboard.Library()
	if m, ok := lib.Match(p.VID, p.PID); ok {
		v.Adapted, v.Profile = true, m.Name
		if v.Name == "" {
			v.Name = m.Name
		}
	} else if c, ok := lib.Get(p.Profile); ok {
		v.Profile = c.Name
	}
	return v
}

func (s *Server) needKeyboard(w http.ResponseWriter) bool {
	if s.keyboard == nil {
		writeError(w, http.StatusServiceUnavailable, "这个进程没有加载键盘文件。")
		return false
	}
	return true
}

// handleGetKeyboards 是 GET /v1/keyboards：列出全部键盘文件和已连接的键盘。
// selected 是**当前实际在用的**那一份（可能是自动匹配到的），界面高亮它；
// viewing 是界面实际在看的那把键盘的 id，一把都没有时是空串。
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
	cur, ok, _, port := s.currentProfile()
	sel := ""
	if ok {
		sel = cur.ID
	}
	ports := s.keyboard.Ports()
	devices := make([]portView, 0, len(ports))
	for _, p := range ports {
		devices = append(devices, s.portView(p))
	}
	viewing := ""
	if port != nil {
		viewing = port.ID
	}
	writeJSON(w, http.StatusOK, map[string]any{"profiles": out, "selected": sel, "devices": devices, "viewing": viewing})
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
	p, ok, dev, port := s.currentProfile()
	tier := TierPreview
	if dev.Connected {
		tier = TierNative
		if dev.Generic {
			tier = TierGeneric
		}
	}
	live := make(map[string]bool, len(dev.Live))
	for _, id := range dev.Live {
		live[id] = dev.Connected
	}
	infos := s.keyboard.Surfaces(p, dev.Connected)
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
	var device any // 一把键盘都没插时是 null
	if port != nil {
		device = s.portView(*port)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"device":    device,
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

// handlePutKeyboard 是 PUT /v1/keyboard：切换界面看哪一把键盘（device），
// 或者给正在看的这把选键盘文件（profile）。两个可以一起给，先切再选。
//
// 选的键盘文件记在正在看的那把键盘名下，下次插上自动用；一把都没插时记成全局的。
// 设备自动匹配到的时候选了也照存，只是不起作用。
func (s *Server) handlePutKeyboard(w http.ResponseWriter, r *http.Request) {
	if !s.needKeyboard(w) {
		return
	}
	var req struct {
		Device  *string `json:"device"`
		Profile *string `json:"profile"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || (req.Profile == nil && req.Device == nil) {
		writeError(w, http.StatusBadRequest, `请求体要像 {"profile":"template-87"} 或 {"device":"373b:11ff"}，可选的值见 GET /v1/keyboards。`)
		return
	}
	// 先把两个都校验完再动手，免得切了键盘才发现键盘文件 id 是错的
	if req.Device != nil && *req.Device != "" {
		ok := false
		for _, p := range s.keyboard.Ports() {
			ok = ok || (p.ID == *req.Device && !p.Hidden)
		}
		if !ok {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("没有插着 id 为 %q 的键盘，现在插着的见 GET /v1/keyboards。", *req.Device))
			return
		}
	}
	if req.Profile != nil && *req.Profile != "" {
		if _, ok := s.keyboard.Library().Get(*req.Profile); !ok {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("没有 id 为 %q 的键盘文件，可选的见 GET /v1/keyboards。", *req.Profile))
			return
		}
	}
	if req.Device != nil {
		if err := s.keyboard.View(*req.Device); err != nil {
			writeError(w, http.StatusInternalServerError, "键盘选择没保存成功："+err.Error())
			return
		}
	}
	if req.Profile != nil {
		var err error
		if port := viewedPort(s.keyboard.Ports(), s.keyboard.Viewing()); port != nil {
			err = s.keyboard.SelectFor(port.ID, *req.Profile)
		} else {
			err = s.keyboard.Select(*req.Profile)
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "键盘选择没保存成功："+err.Error())
			return
		}
	}
	s.writeKeyboard(w)
}

// handlePutKeyboardPort 是 PUT /v1/keyboards/{id}：把一把设备从列表里藏掉或放回来。
//
// 很多鼠标接收器也报一个键盘接口，光靠 USB 信息分不出来，只能让用户自己说。
// 不要求设备此刻插着：藏掉之后拔了，也得能在不插回来的情况下放回列表。
func (s *Server) handlePutKeyboardPort(w http.ResponseWriter, r *http.Request) {
	if !s.needKeyboard(w) {
		return
	}
	id := r.PathValue("id")
	var req struct {
		Hidden *bool `json:"hidden"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Hidden == nil || !portIDPattern.MatchString(id) {
		writeError(w, http.StatusBadRequest, `地址里的 id 要像 373b:11ff，请求体要像 {"hidden":true}。`)
		return
	}
	if *req.Hidden {
		for _, p := range s.keyboard.Ports() {
			if p.ID == id && p.Held {
				writeError(w, http.StatusBadRequest, "tally 正控制着这把键盘，不能藏掉。")
				return
			}
		}
	}
	if err := s.keyboard.Hide(id, *req.Hidden); err != nil {
		writeError(w, http.StatusInternalServerError, "没保存成功："+err.Error())
		return
	}
	s.handleGetKeyboards(w, r)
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
	p, _, dev, _ := s.currentProfile()
	kinds := make(map[string]string)
	for _, si := range s.keyboard.Surfaces(p, dev.Connected) {
		kinds[si.ID] = si.Kind
	}
	pics := s.keyboard.Render(p, dev.Connected, time.Now())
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

// handleCalibrate 是 POST /v1/keyboard/calibrate：校准灯位时在键盘上只点亮一颗灯。
// 请求体 {"led": 12}，{"led": null} 表示结束校准。
//
// 灯号和键的对应关系没法从协议里读出来，只能点亮一颗、让人指出它在哪个键下面。
func (s *Server) handleCalibrate(w http.ResponseWriter, r *http.Request) {
	if !s.needKeyboard(w) {
		return
	}
	var req struct {
		LED *int `json:"led"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || (req.LED != nil && *req.LED < 0) {
		writeError(w, http.StatusBadRequest, `请求体要像 {"led": 12}，结束校准用 {"led": null}。`)
		return
	}
	if _, _, dev, _ := s.currentProfile(); !dev.Connected || !slices.Contains(dev.Live, "keys") {
		writeError(w, http.StatusConflict, "校准要在 tally 正控制着的那把键盘上做，先在列表里选中它。")
		return
	}
	led := -1
	if req.LED != nil {
		led = *req.LED
	}
	count, err := s.keyboard.LightLED(led)
	if err != nil {
		writeError(w, http.StatusConflict, "没能点亮这颗灯："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"count": count, "led": req.LED})
}

// handlePutLEDs 是 PUT /v1/keyboard/leds：保存校准结果。
// 请求体 {"leds": {"esc": 0, "f1": 1}}，键是键盘文件里键的 id，值是灯号；没出现的键记成没有灯。
func (s *Server) handlePutLEDs(w http.ResponseWriter, r *http.Request) {
	if !s.needKeyboard(w) {
		return
	}
	var req struct {
		LEDs map[string]int `json:"leds"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.LEDs == nil {
		writeError(w, http.StatusBadRequest, `请求体要像 {"leds": {"esc": 0, "f1": 1}}。`)
		return
	}
	p, ok, dev, _ := s.currentProfile()
	if !ok || !dev.Connected || !slices.Contains(dev.Live, "keys") {
		writeError(w, http.StatusConflict, "校准要在 tally 正控制着的那把键盘上做，先在列表里选中它。")
		return
	}
	// 灯数以设备报的为准：键盘文件里的最大灯号可能正是校准要改掉的东西
	count := 0
	for _, si := range s.keyboard.Surfaces(p, true) {
		if si.Kind == "keys" {
			count = si.W
		}
	}
	next, err := withLEDs(p, req.LEDs, count)
	if err == nil {
		err = next.Validate()
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "校准结果不对："+err.Error())
		return
	}
	if err := s.keyboard.SaveProfile(next); err != nil {
		writeError(w, http.StatusInternalServerError, "校准结果没保存成功："+err.Error())
		return
	}
	s.writeKeyboard(w)
}

// withLEDs 返回换上新灯号的键盘文件副本，并标成「在真机上核对过」。
func withLEDs(p layout.Profile, leds map[string]int, count int) (layout.Profile, error) {
	keys := make([]layout.Key, len(p.Keys))
	known := make(map[string]bool, len(p.Keys))
	for i, k := range p.Keys {
		known[k.ID] = true
		k.LED = nil
		if n, ok := leds[k.ID]; ok {
			if n < 0 || n >= count {
				return p, fmt.Errorf("键 %q 的灯号 %d 超出范围，这把键盘有 %d 颗灯", k.ID, n, count)
			}
			k.LED = &n
		}
		keys[i] = k
	}
	for id := range leds {
		if !known[id] {
			return p, fmt.Errorf("键盘文件里没有 id 为 %q 的键", id)
		}
	}
	p.Keys = keys
	p.LEDVerified = true
	return p, nil
}
