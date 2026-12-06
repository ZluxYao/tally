package api

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ZluxYao/tally/internal/core"
)

const testToken = "test-token"

type fakeDevice struct{}

func (fakeDevice) Diag() map[string]any { return map[string]any{"frames": 5} }

func newTestServer() (*Server, *core.Aggregator) {
	agg := core.NewAggregator()
	return New(Options{Aggregator: agg, Token: testToken, Version: "0.0.0-test", Device: fakeDevice{}}), agg
}

func do(t *testing.T, h http.Handler, method, path, auth, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestEndpoints(t *testing.T) {
	bearer := "Bearer " + testToken
	cases := []struct {
		name     string
		method   string
		path     string
		auth     string
		body     string
		wantCode int
		// wantBody 是响应体里必须出现的片段。
		wantBody []string
		// check 在请求之后检查聚合器。
		check func(t *testing.T, agg *core.Aggregator)
	}{
		{name: "没带 token 被拒", method: "GET", path: "/v1/state", wantCode: 401, wantBody: []string{"Authorization"}},
		{name: "token 错被拒", method: "GET", path: "/v1/state", auth: "Bearer nope", wantCode: 401},
		{name: "不是 Bearer 方案被拒", method: "GET", path: "/v1/state", auth: testToken, wantCode: 401},
		{name: "上报端点同样要 token", method: "POST", path: "/v1/event", body: `{"source":"x","kind":"busy"}`, wantCode: 401,
			check: func(t *testing.T, agg *core.Aggregator) {
				if n := len(agg.Snapshot(time.Now()).Events); n != 0 {
					t.Fatalf("未鉴权的事件不该进聚合器，实际有 %d 条", n)
				}
			}},
		{name: "health 不需要 token", method: "GET", path: "/v1/health", wantCode: 200, wantBody: []string{`"version":"0.0.0-test"`}},
		{name: "合法事件进聚合器", method: "POST", path: "/v1/event", auth: bearer,
			body: `{"source":"claude-code","kind":"busy","key":"s1","ttl":60,"data":{"cwd":"/tmp"}}`, wantCode: 200,
			check: func(t *testing.T, agg *core.Aggregator) {
				st := agg.Snapshot(time.Now())
				if st.Kind != core.KindBusy || len(st.Events) != 1 {
					t.Fatalf("聚合结果不对：%+v", st)
				}
				e := st.Events[0]
				if e.Key != "s1" || e.TTL != time.Minute || e.Data["cwd"] != "/tmp" {
					t.Fatalf("事件字段没传对：%+v", e)
				}
			}},
		{name: "客户端传的 at 被忽略", method: "POST", path: "/v1/event", auth: bearer,
			body: `{"source":"ci","kind":"done","at":"2000-01-01T00:00:00Z"}`, wantCode: 200,
			check: func(t *testing.T, agg *core.Aggregator) {
				at := agg.Snapshot(time.Now()).Events[0].At
				if time.Since(at) > time.Minute {
					t.Fatalf("应该用服务端时间，实际是 %v", at)
				}
			}},
		{name: "非法 kind 返回 400 并列出合法值", method: "POST", path: "/v1/event", auth: bearer,
			body: `{"source":"ci","kind":"running"}`, wantCode: 400, wantBody: []string{"running", "busy", "waiting", "idle"}},
		{name: "缺 source 返回 400", method: "POST", path: "/v1/event", auth: bearer, body: `{"kind":"busy"}`, wantCode: 400, wantBody: []string{"source"}},
		{name: "progress 越界返回 400", method: "POST", path: "/v1/event", auth: bearer,
			body: `{"source":"ci","kind":"progress","progress":60}`, wantCode: 400, wantBody: []string{"0.6"}},
		{name: "坏 JSON 返回 400", method: "POST", path: "/v1/event", auth: bearer, body: `{"source":`, wantCode: 400},
		{name: "请求体过大返回 413", method: "POST", path: "/v1/event", auth: bearer,
			body: `{"source":"` + strings.Repeat("a", maxBodyBytes) + `"}`, wantCode: 413},
		{name: "方法不对返回 405", method: "GET", path: "/v1/event", auth: bearer, wantCode: 405},
		{name: "diag 带设备信息", method: "GET", path: "/v1/diag", auth: bearer, wantCode: 200,
			wantBody: []string{`"frames":5`, `"uptimeSec"`, `"sources"`}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, agg := newTestServer()
			rec := do(t, srv.Handler(), tc.method, tc.path, tc.auth, tc.body)
			if rec.Code != tc.wantCode {
				t.Fatalf("状态码 = %d，想要 %d；响应：%s", rec.Code, tc.wantCode, rec.Body)
			}
			for _, want := range tc.wantBody {
				if !strings.Contains(rec.Body.String(), want) {
					t.Errorf("响应里缺 %q：%s", want, rec.Body)
				}
			}
			if tc.check != nil {
				tc.check(t, agg)
			}
		})
	}
}

func TestStateReflectsEvents(t *testing.T) {
	bearer := "Bearer " + testToken
	cases := []struct {
		name     string
		events   []string
		wantKind string
		wantN    int
	}{
		{name: "上报后能读到", events: []string{`{"source":"claude-code","kind":"busy","key":"a"}`}, wantKind: "busy", wantN: 1},
		{name: "多路时 waiting 优先", events: []string{
			`{"source":"claude-code","kind":"busy","key":"a"}`,
			`{"source":"claude-code","kind":"waiting","key":"b"}`,
		}, wantKind: "waiting", wantN: 2},
		{name: "报 idle 清掉这一路", events: []string{
			`{"source":"claude-code","kind":"busy","key":"a"}`,
			`{"source":"claude-code","kind":"idle","key":"a"}`,
		}, wantKind: "idle", wantN: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, _ := newTestServer()
			h := srv.Handler()
			for _, ev := range tc.events {
				if rec := do(t, h, "POST", "/v1/event", bearer, ev); rec.Code != 200 {
					t.Fatalf("上报失败：%d %s", rec.Code, rec.Body)
				}
			}
			rec := do(t, h, "GET", "/v1/state", bearer, "")
			var st stateResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
				t.Fatalf("响应不是合法 JSON：%v；%s", err, rec.Body)
			}
			if st.Kind != tc.wantKind || len(st.Events) != tc.wantN {
				t.Fatalf("state = %s/%d 条，想要 %s/%d 条", st.Kind, len(st.Events), tc.wantKind, tc.wantN)
			}
		})
	}
}

// TestStream 走真实连接：httptest.ResponseRecorder 不支持 Flush，测不出 SSE 的推送。
func TestStream(t *testing.T) {
	srv, agg := newTestServer()
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", ts.URL+"/v1/stream", nil)
	req.Header.Set("Authorization", "Bearer "+testToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("Content-Type = %q", ct)
	}

	sc := bufio.NewScanner(resp.Body)
	nextData := func() string {
		for sc.Scan() {
			if line, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				return line
			}
		}
		t.Fatalf("流提前结束：%v", sc.Err())
		return ""
	}

	if first := nextData(); !strings.Contains(first, `"kind":"idle"`) {
		t.Fatalf("连上后的第一条应该是当前状态 idle：%s", first)
	}
	agg.Put(core.Event{Source: "ci", Kind: core.KindFailed})
	if got := nextData(); !strings.Contains(got, `"kind":"failed"`) {
		t.Fatalf("状态变化后应推送 failed：%s", got)
	}
}
