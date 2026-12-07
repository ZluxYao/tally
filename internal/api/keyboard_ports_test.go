package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

)

type keyboardReply struct {
	Device *struct {
		ID      string `json:"id"`
		Held    bool   `json:"held"`
		Adapted bool   `json:"adapted"`
		Profile string `json:"profile"`
	} `json:"device"`
	Profile struct {
		ID string `json:"id"`
	} `json:"profile"`
	Connected bool   `json:"connected"`
	Tier      string `json:"tier"`
	Surfaces  []struct {
		ID   string `json:"id"`
		Live bool   `json:"live"`
	} `json:"surfaces"`
}

func decodeKeyboard(t *testing.T, rec *httptest.ResponseRecorder) keyboardReply {
	t.Helper()
	var out keyboardReply
	if rec.Code != http.StatusOK {
		t.Fatalf("期望 200，得到 %d：%s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// twoKeyboards 是「接管着一把认得的，另外还插着一把不认得的」。
func twoKeyboards(t *testing.T) *fakeKeyboard {
	return &fakeKeyboard{
		lib: testLibrary(t, yogo(), tkl()),
		dev: KeyboardDevice{Connected: true, USB: true, VID: 0xfff1, PID: 0x0001, Live: []string{"matrix"}},
		ports: []KeyboardPort{
			{ID: "fff1:0001", VID: 0xfff1, PID: 0x0001, Name: "YOGO", Held: true},
			{ID: "aaaa:0002", VID: 0xaaaa, PID: 0x0002, Name: "Receiver"},
		},
	}
}

func TestKeyboardListsDevices(t *testing.T) {
	h := keyboardServer(twoKeyboards(t))
	rec := do(t, h, "GET", "/v1/keyboards", "Bearer "+testToken, "")
	var list struct {
		Devices []struct {
			ID      string `json:"id"`
			Held    bool   `json:"held"`
			Adapted bool   `json:"adapted"`
			Profile string `json:"profile"`
		} `json:"devices"`
		Viewing string `json:"viewing"`
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &list) != nil {
		t.Fatalf("得到 %d：%s", rec.Code, rec.Body.String())
	}
	if len(list.Devices) != 2 || list.Viewing != "fff1:0001" {
		t.Fatalf("应该列出两把、默认看接管着的那把，得到 %+v", list)
	}
	if d := list.Devices[0]; !d.Held || !d.Adapted || d.Profile != "YOGO" {
		t.Fatalf("接管着的那把应该标成已适配，得到 %+v", d)
	}
	if d := list.Devices[1]; d.Held || d.Adapted || d.Profile != "" {
		t.Fatalf("不认得的那把不该标成已适配，得到 %+v", d)
	}
}

// 切到没接管的那把：平面图换成通用配列，而且必须如实说「仅预览」，
// 不能把接管着的那把的 connected / live 带过来。
func TestKeyboardSwitchToUnheldIsPreviewOnly(t *testing.T) {
	kb := twoKeyboards(t)
	h := keyboardServer(kb)
	bearer := "Bearer " + testToken

	got := decodeKeyboard(t, do(t, h, "PUT", "/v1/keyboard", bearer, `{"device":"aaaa:0002"}`))
	if got.Device == nil || got.Device.ID != "aaaa:0002" || got.Device.Held {
		t.Fatalf("应该在看另一把，得到 %+v", got.Device)
	}
	if got.Connected || got.Tier != TierPreview {
		t.Fatalf("没接管的键盘应该是仅预览，得到 connected=%v tier=%s", got.Connected, got.Tier)
	}
	for _, s := range got.Surfaces {
		if s.Live {
			t.Fatalf("没接管的键盘不该有会亮的面：%+v", s)
		}
	}
	if got.Profile.ID == "test-board" {
		t.Fatal("不认得的键盘不该画成接管着的那把")
	}

	// 选的配列记在这把键盘名下，不动全局的那个
	got = decodeKeyboard(t, do(t, h, "PUT", "/v1/keyboard", bearer, `{"profile":"test-tpl"}`))
	if got.Profile.ID != "test-tpl" || kb.ports[1].Profile != "test-tpl" || kb.selected != "" {
		t.Fatalf("配列应该记在这把键盘名下，得到 profile=%q ports=%+v selected=%q", got.Profile.ID, kb.ports, kb.selected)
	}

	// 切回去：认得的那把不受刚才的选择影响
	got = decodeKeyboard(t, do(t, h, "PUT", "/v1/keyboard", bearer, `{"device":"fff1:0001"}`))
	if got.Profile.ID != "test-board" || !got.Connected || got.Tier != TierNative {
		t.Fatalf("切回接管着的那把应该恢复原样，得到 %+v", got)
	}

	if rec := do(t, h, "PUT", "/v1/keyboard", bearer, `{"device":"1234:5678"}`); rec.Code != 400 {
		t.Fatalf("没插着的键盘应该 400，得到 %d", rec.Code)
	}
}

func TestKeyboardHide(t *testing.T) {
	kb := twoKeyboards(t)
	kb.viewing = "aaaa:0002"
	h := keyboardServer(kb)
	bearer := "Bearer " + testToken

	if rec := do(t, h, "PUT", "/v1/keyboards/aaaa:0002", bearer, `{"hidden":true}`); rec.Code != 200 {
		t.Fatalf("藏掉应该成功，得到 %d：%s", rec.Code, rec.Body.String())
	}
	// 藏掉的不能再是正在看的那把，也不能再切过去
	got := decodeKeyboard(t, do(t, h, "GET", "/v1/keyboard", bearer, ""))
	if got.Device == nil || got.Device.ID != "fff1:0001" {
		t.Fatalf("藏掉正在看的那把后应该回到接管着的那把，得到 %+v", got.Device)
	}
	if rec := do(t, h, "PUT", "/v1/keyboard", bearer, `{"device":"aaaa:0002"}`); rec.Code != 400 {
		t.Fatalf("藏掉的键盘不该能切过去，得到 %d", rec.Code)
	}
	if rec := do(t, h, "PUT", "/v1/keyboards/fff1:0001", bearer, `{"hidden":true}`); rec.Code != 400 {
		t.Fatalf("接管着的键盘不该能藏掉，得到 %d", rec.Code)
	}
	if rec := do(t, h, "PUT", "/v1/keyboards/nope", bearer, `{"hidden":true}`); rec.Code != 400 {
		t.Fatalf("id 不像 vid:pid 应该 400，得到 %d", rec.Code)
	}
	if rec := do(t, h, "PUT", "/v1/keyboards/aaaa:0002", bearer, `{"hidden":false}`); rec.Code != 200 || kb.ports[1].Hidden {
		t.Fatalf("应该能放回列表，得到 %d", rec.Code)
	}
}

// 一把都没接管、但插着一把不认得的：照样能给它选配列。
func TestKeyboardUnheldOnly(t *testing.T) {
	kb := &fakeKeyboard{
		lib:   testLibrary(t, yogo(), tkl()),
		ports: []KeyboardPort{{ID: "aaaa:0002", VID: 0xaaaa, PID: 0x0002}},
	}
	h := keyboardServer(kb)
	got := decodeKeyboard(t, do(t, h, "GET", "/v1/keyboard", "Bearer "+testToken, ""))
	if got.Device == nil || got.Device.ID != "aaaa:0002" || got.Connected {
		t.Fatalf("应该在看唯一插着的那把，得到 %+v", got)
	}
}
