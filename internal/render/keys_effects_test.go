package render

import (
	"testing"
	"time"

	"github.com/ZluxYao/tally/internal/core"
	"github.com/ZluxYao/tally/internal/device"
)

func TestRenderKeysFillAndBurst(t *testing.T) {
	keys := row(11)
	c := core.RGB{R: 200}
	half := drawPeriod / 2
	f := RenderKeys(core.Intent{Kind: core.IntentFill, Color: c}, keys, half)
	if left(f, 0) == (core.RGB{}) || left(f, 10) != (core.RGB{}) {
		t.Fatalf("铺满应该从左边开始：%v", f.Pix)
	}
	f = RenderKeys(core.Intent{Kind: core.IntentBurst, Color: c}, keys, half)
	if f.Pix[5] == (core.RGB{}) || f.Pix[0] != (core.RGB{}) || f.Pix[10] != (core.RGB{}) {
		t.Fatalf("炸开应该从中间开始：%v", f.Pix)
	}
	for _, k := range []core.IntentKind{core.IntentFill, core.IntentBurst} {
		if n := lit(RenderKeys(core.Intent{Kind: k, Color: c}, keys, 5*time.Second)); n != 11 {
			t.Fatalf("%s 铺完之后应该全亮，亮了 %d 颗", k, n)
		}
	}
}

func TestRenderKeysWaveNeverDark(t *testing.T) {
	keys := row(12)
	in := core.Intent{Kind: core.IntentWave, Color: core.RGB{G: 255}}
	a := RenderKeys(in, keys, 0)
	b := RenderKeys(in, keys, wavePeriod/3)
	if lit(a) != 12 || lit(b) != 12 {
		t.Fatal("明暗波任何时刻都不该有全黑的键")
	}
	same, flat := true, true
	for i := range a.Pix {
		same = same && a.Pix[i] == b.Pix[i]
		flat = flat && a.Pix[i] == a.Pix[0]
	}
	if same || flat {
		t.Fatal("明暗波应该横向有起伏，并且随时间流动")
	}
}

func TestRenderKeysRainbow(t *testing.T) {
	keys := row(12)
	// 彩虹不用颜色：给黑色也得亮
	in := core.Intent{Kind: core.IntentRainbow}
	a := RenderKeys(in, keys, 0)
	if lit(a) != 12 {
		t.Fatalf("彩虹应该每颗都亮，亮了 %d 颗", lit(a))
	}
	if a.Pix[0] == a.Pix[4] || a.Pix[4] == a.Pix[8] {
		t.Fatalf("彩虹横向应该是不同的颜色：%v", a.Pix)
	}
	if b := RenderKeys(in, keys, rainbowPeriod/4); a.Pix[0] == b.Pix[0] {
		t.Fatal("彩虹应该随时间流动")
	}
	// 一个周期之后回到原样，预览循环才接得上
	if b := RenderKeys(in, keys, rainbowPeriod); a.Pix[3] != b.Pix[3] {
		t.Fatalf("彩虹一个周期后应该回到原样：%v %v", a.Pix[3], b.Pix[3])
	}
}

func TestHueIsSaturated(t *testing.T) {
	if hue(0) != (core.RGB{R: 255}) {
		t.Fatalf("色相 0 应该是纯红，得到 %v", hue(0))
	}
	if hue(1.0/3) != (core.RGB{G: 255}) || hue(2.0/3) != (core.RGB{B: 255}) {
		t.Fatalf("三分之一圈是绿、三分之二圈是蓝，得到 %v %v", hue(1.0/3), hue(2.0/3))
	}
	if hue(-0.25) != hue(0.75) || hue(1.5) != hue(0.5) {
		t.Fatal("色相应该绕回")
	}
}

// 跟随点阵：背光画的是点阵那一帧，按键的位置决定取哪一格。
func TestFollowMapsMatrixOntoKeys(t *testing.T) {
	// 两行、每行 6 颗，正好和 6 列对上
	var keys []device.KeyPos
	for y := 0; y < 2; y++ {
		for x := 0; x < 6; x++ {
			keys = append(keys, device.KeyPos{X: float64(x), Y: float64(y), W: 1, H: 1})
		}
	}
	keys = append(keys, device.KeyPos{}) // 一个没有灯的下标
	sf := device.Surface{ID: "keys", Kind: device.SurfaceKeys, Keys: keys}

	// 自己画一个只点亮左上角一格的图案
	look := core.Look{
		Matrix: core.Intent{Kind: core.IntentPattern, Color: core.RGB{R: 200}, Cells: [][2]int{{0, 0}}},
		Keys:   core.Intent{Kind: core.IntentFollow},
	}
	f := RenderSurface(look, sf, time.Minute)
	if f.W != len(keys) || lit(f) != 1 || f.Pix[0] == (core.RGB{}) {
		t.Fatalf("只有左上角那颗该亮：%v", f.Pix)
	}
	if f.Pix[0].R >= 200 {
		t.Fatalf("跟随点阵时背光应该比点阵暗一点，得到 %v", f.Pix[0])
	}

	// 点阵不显示时，跟随的背光也不显示
	look.Matrix = core.Intent{Kind: core.IntentOff}
	if n := lit(RenderSurface(look, sf, 0)); n != 0 {
		t.Fatalf("点阵不显示时背光也该全灭，亮了 %d 颗", n)
	}
}

func TestRenderSurfacePicksBySurfaceKind(t *testing.T) {
	look := core.Look{
		Matrix: core.Intent{Kind: core.IntentSolid, Color: core.RGB{R: 9}},
		Keys:   core.Intent{Kind: core.IntentSolid, Color: core.RGB{B: 9}},
	}
	m := RenderSurface(look, device.Surface{Kind: device.SurfaceMatrix, Caps: device.Caps{Width: 2, Height: 2, Color: device.ColorRGB}}, 0)
	k := RenderSurface(look, device.Surface{Kind: device.SurfaceKeys, Keys: row(3)}, 0)
	if m.Pix[0] != (core.RGB{R: 9}) || k.Pix[0] != (core.RGB{B: 9}) {
		t.Fatalf("点阵面画 Matrix、背光面画 Keys，得到 %v %v", m.Pix[0], k.Pix[0])
	}
	// 只属于背光的效果画到点阵上按不显示处理
	look.Matrix.Kind = core.IntentRainbow
	m = RenderSurface(look, device.Surface{Kind: device.SurfaceMatrix, Caps: device.Caps{Width: 2, Height: 2, Color: device.ColorRGB}}, 0)
	if lit(m) != 0 {
		t.Fatal("背光效果画到点阵上应该是全黑")
	}
}

func TestLookLoop(t *testing.T) {
	off := core.Intent{Kind: core.IntentOff}
	if d := LookLoop(core.Look{Matrix: off, Keys: off}); d != 0 {
		t.Fatalf("两个面都静止时没有循环，得到 %v", d)
	}
	l := core.Look{Matrix: core.Intent{Kind: core.IntentSpinner}, Keys: core.Intent{Kind: core.IntentRainbow}}
	if d := LookLoop(l); d != rainbowPeriod {
		t.Fatalf("取两个面里长的那个周期，得到 %v", d)
	}
	l = core.Look{Matrix: core.Intent{Kind: core.IntentSpinner}, Keys: core.Intent{Kind: core.IntentFollow}}
	if d := LookLoop(l); d != spinnerPeriod {
		t.Fatalf("跟随点阵时周期由点阵给，得到 %v", d)
	}
}
