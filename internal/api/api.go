// Package api 是 tally 的本地 HTTP/JSON 接口：agent hook、CI 脚本和 UI 都从这里进。
//
// 为什么跨进程状态只走环回 HTTP、不走共享目录：hook 由 agent 拉起，可能落在带路径
// 重定向的沙箱里，daemon 是用户自己的进程、在沙箱外。两侧对同一个路径算出的字符串
// 完全一致、readdir 也不报错，但一边有文件、另一边是空的。
// `http://127.0.0.1:PORT` 在两侧指同一个东西，文件路径不是。
//
// 这个包只认 core 的类型，不认设备，也不认任何具体 source：设备那边的诊断信息靠
// Diagnosable 注入进来，否则依赖方向就反了（api → device → ...）。
package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/ZluxYao/tally/internal/core"
	"github.com/ZluxYao/tally/internal/keys"
	"github.com/ZluxYao/tally/internal/rules"
)

// maxBodyBytes 是请求体上限。
//
// 事件体正常只有几百字节，给到 64 KiB 已经很宽松；留这个限制是为了一个畸形请求
// （比如忘了关引号的一兆 JSON）不会把内存吃满。
const maxBodyBytes = 64 << 10

// defaultPingInterval 是 SSE 心跳间隔。
//
// 心跳不是给客户端保活用的（订阅是推送式的，不需要轮询），而是给中间的代理看：
// 闲置连接会被它们掐掉，而客户端此时还以为自己订着，状态就永远停在最后一帧。
const defaultPingInterval = 15 * time.Second

// Diagnosable 让调用方把设备侧的诊断信息注入进来。
//
// 故意只收一个 map 而不是具体类型：api 包不能 import 设备驱动，那会把依赖方向
// 搞反（core 不 import 任何内部包，device 只朝 core 看）。设备那边想报什么就报什么，
// 这里只负责原样塞进 /v1/diag 的 JSON。
type Diagnosable interface {
	// Diag 返回一组可以直接 marshal 成 JSON 的诊断字段，例如循环次数、推帧数、
	// 自检结果。返回 nil 表示暂时没什么可报的。
	Diag() map[string]any
}

// Options 是 New 的参数。
type Options struct {
	// ChatGPT 是可选的桌面窗口联动开关。
	ChatGPT DesktopChatControl
	// Claude 是 Claude 桌面窗口联动开关。
	Claude DesktopChatControl
	// Aggregator 是事件的去处，必填。
	Aggregator *core.Aggregator
	// Token 是 Bearer token，必填：空 token 会让除 /v1/health 以外的所有端点一律拒绝，
	// 而不是放行所有人。
	Token string
	// Version 是进程版本号，/v1/health 和 /v1/diag 都会报它。
	Version string
	// Device 是设备侧诊断信息的来源，可空（无头跑、还没接设备时就是空的）。
	Device Diagnosable
	// PingInterval 覆盖 SSE 心跳间隔，为 0 时用 defaultPingInterval。
	PingInterval time.Duration
	// Rules 是显示规则，可空（为空时规则相关端点回 503）。
	Rules *rules.Store
	// Screen 是屏幕那一侧的操作入口，可空。
	Screen Screen
	// Web 是界面的静态文件，可空（无界面构建）。
	Web fs.FS
	// Keys 是实体按键服务，可空（为空时按键端点回 503）。
	Keys *keys.Service
	// Keyboard 是键盘文件和各个面的入口，可空（为空时键盘端点回 503）。
	Keyboard Keyboard
}

// DesktopChatControl 让桌面版向本地界面提供联动状态和开关。
type DesktopChatControl interface {
	Status() string
	SetEnabled(bool) error
	// Inspect 返回窗口结构诊断，客户端改版导致识别不到时靠它定位。
	Inspect() string
}

// Server 是本地 API 服务。
//
// 它不自己监听端口：listener 由调用方创建后传给 Serve。端口同时是单实例锁
// （绑不上就说明已经有一个 tally 在跑），这件事不该在两个地方各做一遍。
type Server struct {
	chatgpt      DesktopChatControl
	claude       DesktopChatControl
	agg          *core.Aggregator
	token        string
	version      string
	device       Diagnosable
	pingInterval time.Duration
	rules        *rules.Store
	screen       Screen
	keys         *keys.Service
	keyboard     Keyboard
	web          http.Handler
	startedAt    time.Time
	srv          *http.Server

	mu sync.Mutex
	// lastSeen 记各 source 最近一次上报的时间。
	//
	// 不能从聚合状态里反推：事件过期会被清掉、source 报 idle 也会被清掉，
	// 而「这个 hook 到底有没有在打过来」恰恰是最需要回答的问题。
	lastSeen map[string]time.Time
}

// New 按 opts 建一个 Server。
func New(opts Options) *Server {
	ping := opts.PingInterval
	if ping <= 0 {
		ping = defaultPingInterval
	}
	s := &Server{
		chatgpt:      opts.ChatGPT,
		claude:       opts.Claude,
		agg:          opts.Aggregator,
		token:        opts.Token,
		version:      opts.Version,
		device:       opts.Device,
		pingInterval: ping,
		rules:        opts.Rules,
		screen:       opts.Screen,
		keys:         opts.Keys,
		keyboard:     opts.Keyboard,
		web:          newWeb(opts.Web, opts.Token),
		startedAt:    time.Now(),
		lastSeen:     make(map[string]time.Time),
	}
	s.srv = &http.Server{
		Handler: s.routes(),
		// 只设读头超时：SSE 是长连接，写超时会在第一次心跳之前就把它掐掉。
		ReadHeaderTimeout: 10 * time.Second,
	}
	return s
}

// Handler 返回路由，供测试和把本服务挂进别的 http.Server 的调用方使用。
func (s *Server) Handler() http.Handler {
	return s.srv.Handler
}

// Serve 在 ln 上提供服务，直到 Shutdown 被调用。
//
// listener 由外面传进来：它必须绑在环回地址上，而且和单实例锁是同一个资源。
func (s *Server) Serve(ln net.Listener) error {
	err := s.srv.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Shutdown 优雅关闭服务。
func (s *Server) Shutdown(ctx context.Context) error {
	return s.srv.Shutdown(ctx)
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	// 带方法的模式（Go 1.22）顺手把「路径对、方法不对」变成 405，不用自己判。
	mux.HandleFunc("PUT /v1/claude", s.authed(desktopChatHandler(s.claude)))
	mux.HandleFunc("PUT /v1/chatgpt", s.authed(desktopChatHandler(s.chatgpt)))
	mux.HandleFunc("GET /v1/diag/claude", s.authed(desktopChatInspect(s.claude)))
	mux.HandleFunc("GET /v1/diag/chatgpt", s.authed(desktopChatInspect(s.chatgpt)))
	mux.HandleFunc("GET /v1/health", s.handleHealth)
	mux.HandleFunc("POST /v1/event", s.authed(s.handleEvent))
	mux.HandleFunc("POST /v1/hook/{source}/{action}", s.authed(s.handleHook))
	mux.HandleFunc("GET /v1/state", s.authed(s.handleState))
	mux.HandleFunc("GET /v1/stream", s.authed(s.handleStream))
	mux.HandleFunc("GET /v1/diag", s.authed(s.handleDiag))
	mux.HandleFunc("GET /v1/looks", s.authed(s.handleGetLooks))
	mux.HandleFunc("PUT /v1/looks", s.authed(s.handlePutLooks))
	mux.HandleFunc("POST /v1/preview/keyboard", s.authed(s.handlePreviewKeyboard))
	mux.HandleFunc("POST /v1/demo", s.authed(s.handleDemo))
	mux.HandleFunc("GET /v1/frame", s.authed(s.handleFrame))
	mux.HandleFunc("POST /v1/preview", s.authed(s.handlePreview))
	mux.HandleFunc("GET /v1/settings", s.authed(s.handleGetSettings))
	mux.HandleFunc("PUT /v1/settings", s.authed(s.handlePutSettings))
	mux.HandleFunc("GET /v1/keys", s.authed(s.handleGetKeys))
	mux.HandleFunc("PUT /v1/keys", s.authed(s.handlePutKeys))
	mux.HandleFunc("GET /v1/keyboards", s.authed(s.handleGetKeyboards))
	mux.HandleFunc("PUT /v1/keyboards/{id}", s.authed(s.handlePutKeyboardPort))
	mux.HandleFunc("GET /v1/keyboard", s.authed(s.handleGetKeyboard))
	mux.HandleFunc("PUT /v1/keyboard", s.authed(s.handlePutKeyboard))
	mux.HandleFunc("GET /v1/keyboard/frame", s.authed(s.handleKeyboardFrame))
	mux.HandleFunc("POST /v1/keyboard/calibrate", s.authed(s.handleCalibrate))
	mux.HandleFunc("PUT /v1/keyboard/leds", s.authed(s.handlePutLEDs))
	if s.web != nil {
		mux.Handle("GET /", s.web)
	}
	return mux
}

// authed 包一层 Bearer token 校验。
//
// 这里刻意不吐任何 CORS 响应头：浏览器因此读不到跨源响应，带 Authorization 的
// 跨源请求也会卡在预检上。这就是「检查 Origin」那条要求的落点 ——
// 否则任何网页都能悄悄戳用户的键盘。
func (s *Server) authed(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.checkToken(r.Header.Get("Authorization")) {
			writeError(w, http.StatusUnauthorized,
				"token 不对。请求头要带 `Authorization: Bearer <token>`，token 在配置目录里。")
			return
		}
		h(w, r)
	}
}

func (s *Server) checkToken(header string) bool {
	// 没配 token 就一律拒绝：放行所有人比拒绝所有人危险得多，宁可让人发现服务起不来。
	if s.token == "" {
		return false
	}
	const prefix = "Bearer "
	if len(header) <= len(prefix) || header[:len(prefix)] != prefix {
		return false
	}
	got := header[len(prefix):]
	// 用常量时间比较：`==` 会在第一个不同的字节就返回，比较耗时能被用来逐字节猜 token。
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) == 1
}

// handleHealth 回「这东西到底起来了没」。
//
// 唯一不鉴权的端点：排查问题的第一步就是它，这一步不该再被 token 配错挡住。
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"version": s.version,
	})
}

// eventRequest 是 POST /v1/event 的请求体。
//
// 和 core.Event 不是一对一：对外用秒而不是 time.Duration（纳秒整数没人想手写），
// 而且**不收 at** —— 事件时间一律取服务端的，hook 可能跑在时钟跑偏的容器里，
// 让它自己报时间会把「已经忙了多久」算成负数。
type eventRequest struct {
	Source   string            `json:"source"`
	Kind     string            `json:"kind"`
	Key      string            `json:"key"`
	TTL      float64           `json:"ttl"` // 秒；省略或 <=0 表示不过期
	Progress float64           `json:"progress"`
	Data     map[string]string `json:"data"`
}

// validKinds 是 kind 的合法取值，顺序决定报错时列出的顺序。
//
// 含 idle：source 用它清掉自己某一路的记录（agent 的 SessionEnd 就是这么收尾的），
// 所以它必须能从外面报进来，不能因为「聚合专用」就挡掉。
var validKinds = []core.Kind{
	core.KindBusy, core.KindWaiting, core.KindDone,
	core.KindFailed, core.KindProgress, core.KindIdle,
}

func (s *Server) handleEvent(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)

	var req eventRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge,
				fmt.Sprintf("请求体超过 %d KiB 上限。事件体只该放状态，别把日志正文塞进 data。", maxBodyBytes>>10))
			return
		}
		writeError(w, http.StatusBadRequest,
			"请求体不是合法的 JSON。至少要有 source 和 kind 两个字段，例如 {\"source\":\"claude-code\",\"kind\":\"busy\",\"ttl\":3600}。")
		return
	}

	ev, err := req.toEvent()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	s.Publish(ev)

	// 顺带把结果状态回给调用方：hook 多半是一行 curl，这样一眼能看出
	// 「我报的 busy 到底有没有上屏」，而不用再去查一次 /v1/state。
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":    true,
		"state": s.state(time.Now()),
	})
}

// toEvent 校验请求并转成 core.Event。
func (r eventRequest) toEvent() (core.Event, error) {
	if r.Source == "" {
		return core.Event{}, errors.New("缺少 source。填一个稳定的来源 id，例如 \"claude-code\"、\"github-actions\"。")
	}
	if !isValidKind(r.Kind) {
		return core.Event{}, fmt.Errorf("kind=%q 不是合法事件类型，可用：%s。"+
			"干活中报 busy，等人回话报 waiting，收尾报 done/failed，"+
			"这一路彻底结束报 idle（会清掉它的记录）。", r.Kind, kindList())
	}
	if r.TTL < 0 {
		return core.Event{}, errors.New("ttl 不能是负数。单位是秒，省略或填 0 表示不过期；" +
			"但 hook 推的状态最好给一个 ttl，这样进程被杀掉之后屏幕能自己恢复。")
	}
	if r.Progress < 0 || r.Progress > 1 {
		return core.Event{}, fmt.Errorf("progress=%v 超出范围。取值是 0 到 1 的小数，"+
			"百分之六十填 0.6，不是 60。", r.Progress)
	}
	return core.Event{
		Source: r.Source,
		Kind:   core.Kind(r.Kind),
		Key:    r.Key,
		// 服务端时间，见 eventRequest 的注释。
		At:       time.Now(),
		TTL:      time.Duration(r.TTL * float64(time.Second)),
		Progress: r.Progress,
		Data:     r.Data,
	}, nil
}

func isValidKind(k string) bool {
	for _, v := range validKinds {
		if core.Kind(k) == v {
			return true
		}
	}
	return false
}

func kindList() string {
	names := make([]string, len(validKinds))
	for i, k := range validKinds {
		names[i] = string(k)
	}
	return strings.Join(names, "、")
}

// eventView 是对外的事件形状。
//
// core.Event 没有 json tag，而且 TTL 是 time.Duration（marshal 出来是一串纳秒整数），
// 直接吐出去脚本和前端都得猜。
type eventView struct {
	Source   string            `json:"source"`
	Kind     string            `json:"kind"`
	Key      string            `json:"key,omitempty"`
	At       time.Time         `json:"at"`
	TTL      float64           `json:"ttl,omitempty"` // 秒
	Progress float64           `json:"progress,omitempty"`
	Data     map[string]string `json:"data,omitempty"`
}

// stateResponse 是 GET /v1/state 的响应。
type stateResponse struct {
	Unread      int `json:"unread,omitempty"`
	Outstanding int `json:"outstanding,omitempty"`
	// Kind 是当前上屏的主状态，没有活动时是 "idle"。
	Kind string `json:"kind"`
	// Since 是主状态最早一条事件的时间，idle 时为 null。
	Since *time.Time `json:"since"`
	// Progress 仅 kind 为 "progress" 时有意义。
	Progress float64 `json:"progress,omitempty"`
	// Events 是所有未过期的事件，诊断多路聚合要靠它。
	Events []eventView `json:"events"`
}

func (s *Server) state(now time.Time) stateResponse {
	agg := s.agg.Snapshot(now)
	out := stateResponse{
		Kind:   string(agg.Kind),
		Unread: agg.Unread, Outstanding: agg.Outstanding,
		Progress: agg.Progress,
		Events:   make([]eventView, 0, len(agg.Events)),
	}
	if !agg.Since.IsZero() {
		since := agg.Since
		out.Since = &since
	}
	for _, e := range agg.Events {
		out.Events = append(out.Events, eventView{
			Source:   e.Source,
			Kind:     string(e.Kind),
			Key:      e.Key,
			At:       e.At,
			TTL:      e.TTL.Seconds(),
			Progress: e.Progress,
			Data:     e.Data,
		})
	}
	return out
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.state(time.Now()))
}

// diagResponse 是 GET /v1/diag 的响应。
//
// 诊断是一等公民：别人报 bug 的时候，你需要的就是这一坨。前身项目真正破案靠的是
// 一对计数器（「调用 75 次 / 推 5 帧」），一眼就看出循环正常而去重在吞帧。
type diagResponse struct {
	ChatGPT   string    `json:"chatgpt,omitempty"`
	Claude    string    `json:"claude,omitempty"`
	Version   string    `json:"version"`
	StartedAt time.Time `json:"startedAt"`
	// UptimeSec 和 Uptime 是同一个数，一个给机器一个给人：粘进 issue 里的时候
	// 没人想把 93784 秒换算成天。
	UptimeSec float64       `json:"uptimeSec"`
	Uptime    string        `json:"uptime"`
	State     stateResponse `json:"state"`
	// Sources 是各来源最近一次上报的时间。为空说明压根没有 hook 打进来过，
	// 这时候该去查 hook 脚本，而不是查设备。
	Sources map[string]time.Time `json:"sources"`
	// Device 是设备层自报的诊断信息，为 null 表示调用方没注入 Diagnosable
	// （无头模式、或者还没接设备）。
	Device map[string]any `json:"device"`
}

func (s *Server) handleDiag(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	uptime := now.Sub(s.startedAt)

	s.mu.Lock()
	sources := make(map[string]time.Time, len(s.lastSeen))
	for k, v := range s.lastSeen {
		sources[k] = v
	}
	s.mu.Unlock()

	var dev map[string]any
	if s.device != nil {
		dev = s.device.Diag()
	}

	var claudeStatus string
	if s.claude != nil {
		claudeStatus = s.claude.Status()
	}
	var chatStatus string
	if s.chatgpt != nil {
		chatStatus = s.chatgpt.Status()
	}
	writeJSON(w, http.StatusOK, diagResponse{
		ChatGPT:   chatStatus,
		Claude:    claudeStatus,
		Version:   s.version,
		StartedAt: s.startedAt,
		UptimeSec: uptime.Seconds(),
		Uptime:    uptime.Round(time.Second).String(),
		State:     s.state(now),
		Sources:   sources,
		Device:    dev,
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	// 头已经发出去了，这里再出错也没法改状态码，只能让客户端看到截断的响应体。
	_ = json.NewEncoder(w).Encode(v)
}

// writeError 回一条给人看的中文错误。
//
// 调用方是 hook 脚本和手打的 curl，所以错误信息要说清楚哪里不对、该怎么改，
// 不要把底层的英文错误原样甩出去。
func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}

// Publish 将本机来源和 HTTP 事件计入同一份诊断。
func (s *Server) Publish(ev core.Event) {
	s.mu.Lock()
	s.lastSeen[ev.Source] = ev.At
	s.mu.Unlock()

	s.agg.Put(ev)
}

// desktopChatInspect 输出桌面窗口的结构诊断。对话标题在来源一侧已经换成长度。
func desktopChatInspect(control DesktopChatControl) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if control == nil {
			writeError(w, 503, "请使用 macOS 桌面版 tally")
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, control.Inspect())
	}
}

func desktopChatHandler(control DesktopChatControl) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if control == nil {
			writeError(w, 503, "请使用 macOS 桌面版 tally")
			return
		}
		var req struct {
			Enabled *bool `json:"enabled"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&req); err != nil || req.Enabled == nil {
			writeError(w, 400, "需要 enabled 布尔值")
			return
		}
		if err := control.SetEnabled(*req.Enabled); err != nil {
			writeError(w, 500, err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
