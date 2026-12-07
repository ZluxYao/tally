package api

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/ZluxYao/tally/internal/core"
)

// Picture 是一帧画面，给界面画镜像和预览用。
type Picture struct {
	W, H int
	Pix  []core.RGB
}

// Screen 是屏幕那一侧的操作入口，由调用方注入。
//
// 和 Diagnosable 一个道理：api 包不 import 渲染层和设备驱动，
// 「现在屏上是什么」「这个效果长什么样」都由调用方算好交进来。
type Screen interface {
	// Frame 返回 now 这一刻屏幕上的画面，以及有没有连着设备。
	// 没连设备时照样返回画面，界面上的镜像因此不依赖键盘在不在。
	Frame(now time.Time) (pic Picture, connected bool)
	// Preview 返回某个效果循环一遍的各帧，以及帧间隔。静止的效果只有一帧。
	Preview(in core.Intent) (frames []Picture, interval time.Duration)
	// Brightness 返回当前亮度，1..100。
	Brightness() uint8
	// SetBrightness 改亮度：落盘，并立刻写进已连接的设备。
	SetBrightness(b uint8) error
}

// PartialError 表示操作只完成了一部分：设置已经存下，但没能写进设备。
type PartialError struct{ Msg string }

// Error 实现 error。
func (e *PartialError) Error() string { return e.Msg }

// maxDemo 是「试一下」最长能占屏多久。
// 它会盖住真实状态，时间给长了等于让屏幕在这段时间里说谎。
const maxDemo = 15 * time.Second

// previewProgress 是预览和试进度条时显示的进度，取一个一眼能看出「填了一部分」的值。
const previewProgress = 0.6

// frameView 是一帧画面过 HTTP 时的形状。
//
// 像素写成一串十六进制（每格 rrggbb，行优先）而不是嵌套数组：
// 界面每秒要拉十几次，36 格的嵌套数组光是标点就比数据长。
type frameView struct {
	W         int    `json:"w"`
	H         int    `json:"h"`
	Pix       string `json:"pix"`
	Connected bool   `json:"connected"`
}

func encodePix(p Picture) string {
	raw := make([]byte, 0, len(p.Pix)*3)
	for _, c := range p.Pix {
		raw = append(raw, c.R, c.G, c.B)
	}
	return hex.EncodeToString(raw)
}

func (s *Server) handleFrame(w http.ResponseWriter, r *http.Request) {
	if s.screen == nil {
		writeError(w, http.StatusServiceUnavailable, "这个进程没有接屏幕。")
		return
	}
	pic, connected := s.screen.Frame(time.Now())
	writeJSON(w, http.StatusOK, frameView{W: pic.W, H: pic.H, Pix: encodePix(pic), Connected: connected})
}

// settingsView 是 /v1/settings 的请求和响应。
type settingsView struct {
	Brightness uint8 `json:"brightness"`
	// Warning 非空表示设置存下了，但没能写进键盘。
	Warning string `json:"warning,omitempty"`
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	if s.screen == nil {
		writeError(w, http.StatusServiceUnavailable, "这个进程没有接屏幕。")
		return
	}
	writeJSON(w, http.StatusOK, settingsView{Brightness: s.screen.Brightness()})
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	if s.screen == nil {
		writeError(w, http.StatusServiceUnavailable, "这个进程没有接屏幕。")
		return
	}
	var req settingsView
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, `请求体不是合法的 JSON，例如 {"brightness":75}。`)
		return
	}
	if req.Brightness < 1 || req.Brightness > 100 {
		writeError(w, http.StatusBadRequest, "亮度要在 1 到 100 之间。")
		return
	}
	out := settingsView{Brightness: req.Brightness}
	if err := s.screen.SetBrightness(req.Brightness); err != nil {
		var partial *PartialError
		if !errors.As(err, &partial) {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		// 不报假成功：设置存下了，但键盘没改过来，两件事要分开告诉界面
		out.Warning = partial.Error()
	}
	writeJSON(w, http.StatusOK, out)
}
