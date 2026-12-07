package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/ZluxYao/tally/internal/core"
	"github.com/ZluxYao/tally/internal/rules"
)

// knownSources 是界面在事件里能直接点选的来源。
//
// 来源 id 是开放的（任何人都能往 /v1/event 发一个新的），这张表只是常用的几个，
// 正在上报的其它来源由 handler 现查现补。名字放在后端：加一个来源，界面不用跟着改。
var knownSources = []struct{ ID, Name string }{
	{"claude-code", "Claude Code"},
	{"claude", "Claude 桌面版"},
	{"codex", "Codex"},
	{"chatgpt", "ChatGPT 桌面版"},
}

func (s *Server) needLooks(w http.ResponseWriter) bool {
	if s.rules == nil {
		writeError(w, http.StatusServiceUnavailable, "这个进程没有加载灯效。")
		return false
	}
	return true
}

func (s *Server) handleGetLooks(w http.ResponseWriter, r *http.Request) {
	if !s.needLooks(w) {
		return
	}
	s.writeLooks(w)
}

// writeLooks 把三个库和事件连同可选项一起回：界面的选项由这里决定，
// 后端加一种效果，界面不用跟着改。
func (s *Server) writeLooks(w http.ResponseWriter) {
	type named struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	anims := make([]named, 0, len(core.Anims))
	for _, a := range core.Anims {
		anims = append(anims, named{a.ID, a.Name})
	}
	set := s.rules.Get()

	sources := make([]named, 0, len(knownSources))
	seen := map[string]bool{}
	add := func(id, name string) {
		if id != "" && !seen[id] {
			seen[id] = true
			sources = append(sources, named{id, name})
		}
	}
	for _, k := range knownSources {
		add(k.ID, k.Name)
	}
	// 正在上报的、以及事件里已经写了的来源也列出来，不然界面上选不到也显示不出名字
	for _, e := range s.agg.Snapshot(time.Now()).Events {
		add(e.Source, e.Source)
	}
	for _, e := range set.Events {
		for _, src := range e.Sources {
			add(src, src)
		}
	}

	// 先把库序列化成新格式，再往上加可选项：库的 JSON 形状只在 rules 里定义一份
	raw, err := json.Marshal(set)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "灯效序列化失败："+err.Error())
		return
	}
	out := map[string]any{}
	if err := json.Unmarshal(raw, &out); err != nil {
		writeError(w, http.StatusInternalServerError, "灯效序列化失败："+err.Error())
		return
	}
	delete(out, "version")
	out["kinds"] = rules.Kinds
	out["matrix_effects"] = rules.MatrixEffects
	out["keys_effects"] = rules.KeysEffects
	out["anims"] = anims
	out["sources"] = sources
	// 画板要拿预设当起点、也要能「恢复预设」，预设只在 core 里定义一份
	out["grid"] = core.PatternGrid
	out["presets"] = map[string][][2]int{
		string(core.IntentCheck): core.CheckCells,
		string(core.IntentCross): core.CrossCells,
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePutLooks(w http.ResponseWriter, r *http.Request) {
	if !s.needLooks(w) {
		return
	}
	// 三个库加起来比别的请求体大得多（每个自己画的图案几十个格子）
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var body map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "请求体不是合法的 JSON，形状见 GET /v1/looks。")
		return
	}
	// 四样必须都给：整份替换，漏了一个库等于把它清空，多半是调用方写错了
	for _, k := range []string{"matrix", "keys", "scenes", "events"} {
		if _, ok := body[k]; !ok {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("请求体缺 %q。四样都要给：matrix、keys、scenes、events。", k))
			return
		}
	}
	raw, _ := json.Marshal(body)
	var set rules.Set
	if err := json.Unmarshal(raw, &set); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.rules.Put(set); err != nil {
		writeError(w, http.StatusInternalServerError, "灯效没保存成功，键盘上的显示没有变："+err.Error())
		return
	}
	s.writeLooks(w)
}

// handleDemo 是 POST /v1/demo：让键盘按库里的一个场景或一个效果显示几秒。
func (s *Server) handleDemo(w http.ResponseWriter, r *http.Request) {
	if !s.needLooks(w) {
		return
	}
	var req struct {
		Scene   string  `json:"scene"`
		Matrix  string  `json:"matrix"`
		Keys    string  `json:"keys"`
		Seconds float64 `json:"seconds"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, `请求体不是合法的 JSON，例如 {"scene":"s-done","seconds":4}。`)
		return
	}
	given := 0
	for _, v := range []string{req.Scene, req.Matrix, req.Keys} {
		if v != "" {
			given++
		}
	}
	if given != 1 {
		writeError(w, http.StatusBadRequest, `scene、matrix、keys 里给且只给一个，值是库里的 id，例如 {"scene":"s-done"}。`)
		return
	}
	set := s.rules.Get()
	var look core.Look
	var ok bool
	switch {
	case req.Scene != "":
		look, ok = set.SceneLook(req.Scene)
	case req.Matrix != "":
		look, ok = set.MatrixLook(req.Matrix)
	default:
		look, ok = set.KeysLook(req.Keys)
	}
	if !ok {
		writeError(w, http.StatusBadRequest, "库里没有这个 id，可选的见 GET /v1/looks。改动要先保存才试得了。")
		return
	}
	d := time.Duration(req.Seconds * float64(time.Second))
	if d <= 0 {
		d = 4 * time.Second
	}
	s.rules.Demo(look, min(d, maxDemo), time.Now())
	w.WriteHeader(http.StatusNoContent)
}

// handlePreview 是 POST /v1/preview，请求体是一个点阵效果，和库里一项的形状一样（不用带 id、name）。
//
// 预览由后端渲染、界面只管播：动画只定义一次（在 render 包里），
// 界面要是自己再实现一遍转圈和对号，两边迟早画得不一样。
// 用 POST 是因为自己画的图案放进查询串太长。
func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	if s.screen == nil {
		writeError(w, http.StatusServiceUnavailable, "这个进程没有接屏幕。")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	var one json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&one); err != nil {
		writeError(w, http.StatusBadRequest, `请求体不是合法的 JSON，例如 {"effect":"check","color":"#00ff78"}。`)
		return
	}
	in, err := rules.ParseMatrix(one)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Progress = previewProgress

	frames, interval := s.screen.Preview(in)
	out := struct {
		W          int      `json:"w"`
		H          int      `json:"h"`
		IntervalMs int64    `json:"interval_ms"`
		Frames     []string `json:"frames"`
	}{IntervalMs: interval.Milliseconds(), Frames: make([]string, 0, len(frames))}
	for _, f := range frames {
		out.W, out.H = f.W, f.H
		out.Frames = append(out.Frames, encodePix(f))
	}
	writeJSON(w, http.StatusOK, out)
}

// handlePreviewKeyboard 是 POST /v1/preview/keyboard：把一个点阵效果和一个背光效果
// （任一个可以是 null）在界面正在看的那把键盘上渲染成一段循环。
//
// 每一帧的形状和 /v1/keyboard/frame 的 surfaces 一样，界面拿同一个键盘图组件就能播。
func (s *Server) handlePreviewKeyboard(w http.ResponseWriter, r *http.Request) {
	if !s.needKeyboard(w) {
		return
	}
	var req struct {
		Matrix json.RawMessage `json:"matrix"`
		Keys   json.RawMessage `json:"keys"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, `请求体要像 {"matrix":{"effect":"spinner","color":"#008cff"},"keys":{"effect":"sweep","color":"#008cff"}}，任一个可以是 null。`)
		return
	}
	look := core.Look{Matrix: core.Intent{Kind: core.IntentOff}, Keys: core.Intent{Kind: core.IntentOff}}
	var err error
	if !isNull(req.Matrix) {
		if look.Matrix, err = rules.ParseMatrix(req.Matrix); err != nil {
			writeError(w, http.StatusBadRequest, "点阵效果："+err.Error())
			return
		}
	}
	if !isNull(req.Keys) {
		if look.Keys, err = rules.ParseKeys(req.Keys); err != nil {
			writeError(w, http.StatusBadRequest, "背光效果："+err.Error())
			return
		}
	}
	look.Matrix.Progress, look.Keys.Progress = previewProgress, previewProgress

	p, _, dev, _ := s.currentProfile()
	kinds := make(map[string]string)
	for _, si := range s.keyboard.Surfaces(p, dev.Connected) {
		kinds[si.ID] = si.Kind
	}
	frames, interval := s.keyboard.PreviewLook(p, dev.Connected, look)
	out := make([]map[string]keyFrameView, 0, len(frames))
	for _, f := range frames {
		one := make(map[string]keyFrameView, len(f))
		for id, pic := range f {
			v := keyFrameView{Pix: encodePix(pic)}
			if kinds[id] == "keys" {
				v.Count = len(pic.Pix)
			} else {
				v.W, v.H = pic.W, pic.H
			}
			one[id] = v
		}
		out = append(out, one)
	}
	writeJSON(w, http.StatusOK, map[string]any{"interval_ms": interval.Milliseconds(), "frames": out})
}

func isNull(raw json.RawMessage) bool {
	return len(raw) == 0 || slices.Equal(raw, []byte("null"))
}
