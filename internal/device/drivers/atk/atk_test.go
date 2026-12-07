package atk

import (
	"testing"

	"github.com/ZluxYao/tally/internal/core"
	"github.com/ZluxYao/tally/internal/device"
	"github.com/ZluxYao/tally/internal/device/hid"
)

func hidInfo() hid.Info { return hid.Info{VendorID: vendorID, ProductID: pidWireless} }

// 背光帧的线上格式是在真机上点亮过的：每颗灯 RGB565 小端，84 颗灯加一个空槽位共 170 字节。
func TestEncodeBacklight(t *testing.T) {
	pix := make([]core.RGB, ledCount)
	pix[0] = core.RGB{R: 0xff}
	pix[1] = core.RGB{G: 0xff}
	pix[83] = core.RGB{R: 0xff, G: 0xff, B: 0xff}
	buf := encodeBacklight(pix)
	if len(buf) != 170 {
		t.Fatalf("一帧应该是 170 字节，得到 %d", len(buf))
	}
	want := map[int]byte{0: 0x00, 1: 0xf8, 2: 0xe0, 3: 0x07, 166: 0xff, 167: 0xff, 168: 0, 169: 0}
	for i, b := range want {
		if buf[i] != b {
			t.Errorf("第 %d 字节应该是 %#02x，得到 %#02x", i, b, buf[i])
		}
	}
}

func TestSurfacesAndFrameChecks(t *testing.T) {
	k := New(hidInfo(), nil, 0)
	sfs := k.Surfaces()
	if len(sfs) != 2 || sfs[1].ID != "keys" || sfs[1].Kind != device.SurfaceKeys || sfs[1].Caps.Width != 84 {
		t.Fatalf("应该报点阵和 84 颗灯的背光两个面：%+v", sfs)
	}
	// 尺寸不对的帧在碰设备之前就该被拒
	if err := k.Show(t.Context(), "keys", device.Frame{W: 3, H: 1, Pix: make([]core.RGB, 3)}); err == nil {
		t.Fatal("灯数不对的背光帧应该报错")
	}
	if err := k.Show(t.Context(), "keys", device.Frame{W: 84, H: 1, Pix: make([]core.RGB, 84)}); err == nil {
		t.Fatal("没打开设备时推帧应该报错")
	}
	if err := k.Release(t.Context(), "matrix"); err == nil {
		t.Fatal("点阵屏不能交还")
	}
}
