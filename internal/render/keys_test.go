package render

import (
	"testing"
	"time"

	"github.com/ZluxYao/tally/internal/core"
	"github.com/ZluxYao/tally/internal/device"
)

// row 是一排 n 个等宽的键，灯下标故意倒着排（模拟蛇形走线），
// 用来确认动画按物理坐标走而不是按下标走。
func row(n int) []device.KeyPos {
	keys := make([]device.KeyPos, n)
	for i := range keys {
		keys[n-1-i] = device.KeyPos{X: float64(i), W: 1, H: 1}
	}
	return keys
}

func lum(c core.RGB) int { return int(c.R) + int(c.G) + int(c.B) }

// left 返回物理位置第 i 个（从左数）键对应的像素，row 里下标是倒着的。
func left(f device.Frame, i int) core.RGB { return f.Pix[f.W-1-i] }

func TestRenderKeysShape(t *testing.T) {
	f := RenderKeys(core.Intent{Kind: core.IntentSolid, Color: core.RGB{R: 255}}, row(10), 0)
	if f.W != 10 || f.H != 1 || len(f.Pix) != 10 {
		t.Fatalf("帧尺寸不对: %dx%d %d", f.W, f.H, len(f.Pix))
	}
	for i, c := range f.Pix {
		if c != (core.RGB{R: 255}) {
			t.Fatalf("solid 第 %d 颗灯是 %v", i, c)
		}
	}
	if f := RenderKeys(core.Intent{Kind: core.IntentSolid}, nil, 0); f.W != 0 || len(f.Pix) != 0 {
		t.Fatalf("没有灯时应该是空帧: %+v", f)
	}
}

func TestRenderKeysOff(t *testing.T) {
	f := RenderKeys(core.Intent{Kind: core.IntentOff, Color: core.RGB{G: 255}}, row(5), time.Second)
	if lit(f) != 0 {
		t.Fatalf("off 应该全黑")
	}
}

func lit(f device.Frame) int {
	n := 0
	for _, c := range f.Pix {
		if c != (core.RGB{}) {
			n++
		}
	}
	return n
}

// 追光要从左往右走，而且有暗底，不会整板黑掉。
func TestRenderKeysSweepMovesRight(t *testing.T) {
	in := core.Intent{Kind: core.IntentSpinner, Color: core.RGB{R: 255, G: 255, B: 255}}
	keys := row(20)
	brightest := func(el time.Duration) int {
		f := RenderKeys(in, keys, el)
		best, at := -1, -1
		for i := 0; i < 20; i++ {
			if v := lum(left(f, i)); v > best {
				best, at = v, i
			}
		}
		if lit(f) != 20 {
			t.Fatalf("追光要带暗底，%v 时只亮了 %d 颗", el, lit(f))
		}
		return at
	}
	a := brightest(sweepPeriod * 3 / 10)
	b := brightest(sweepPeriod * 6 / 10)
	if b <= a {
		t.Fatalf("追光应该往右走：%d → %d", a, b)
	}
}

// 对号从左扫进来；叉号从中间向两侧；扫完之后整板亮着。
func TestRenderKeysEntrance(t *testing.T) {
	keys := row(11)
	c := core.RGB{G: 255}
	half := drawPeriod / 2

	f := RenderKeys(core.Intent{Kind: core.IntentCheck, Color: c}, keys, half)
	if left(f, 0) == (core.RGB{}) || left(f, 10) != (core.RGB{}) {
		t.Fatalf("对号扫到一半时左边该亮右边该黑")
	}
	f = RenderKeys(core.Intent{Kind: core.IntentCross, Color: c}, keys, half)
	if left(f, 5) == (core.RGB{}) || left(f, 0) != (core.RGB{}) || left(f, 10) != (core.RGB{}) {
		t.Fatalf("叉号扫到一半时中间该亮两头该黑")
	}
	for _, k := range []core.IntentKind{core.IntentCheck, core.IntentCross, core.IntentPattern} {
		for _, el := range []time.Duration{drawPeriod, drawPeriod + breathePeriod/2, drawPeriod + breathePeriod} {
			if n := lit(RenderKeys(core.Intent{Kind: k, Color: c}, keys, el)); n != 11 {
				t.Fatalf("%s 扫完 %v 后应该整板亮（呼吸也不灭），实际 %d 颗", k, el, n)
			}
		}
	}
}

func TestRenderKeysProgress(t *testing.T) {
	keys := row(10)
	f := RenderKeys(core.Intent{Kind: core.IntentProgress, Color: core.RGB{B: 255}, Progress: 0.5}, keys, 0)
	if left(f, 0) == (core.RGB{}) || left(f, 9) != (core.RGB{}) {
		t.Fatalf("进度一半时左边该亮右边该黑")
	}
	if n := lit(f); n < 4 || n > 6 {
		t.Fatalf("进度一半应该亮一半左右，实际 %d 颗", n)
	}
	if n := lit(RenderKeys(core.Intent{Kind: core.IntentProgress, Color: core.RGB{B: 255}, Progress: 1}, keys, 0)); n != 10 {
		t.Fatalf("进度满了应该全亮，实际 %d", n)
	}
	if n := lit(RenderKeys(core.Intent{Kind: core.IntentProgress, Color: core.RGB{B: 255}}, keys, 0)); n != 0 {
		t.Fatalf("进度 0 应该全黑，实际 %d", n)
	}
}

func TestRenderKeysBlink(t *testing.T) {
	in := core.Intent{Kind: core.IntentCheck, Color: core.RGB{R: 255}, Blink: true}
	if n := lit(RenderKeys(in, row(6), 600*time.Millisecond)); n != 0 {
		t.Fatalf("闪烁的灭相应该全黑，实际 %d", n)
	}
	// 亮相直接是扫完的样子，不重播入场
	if n := lit(RenderKeys(in, row(6), 10*time.Millisecond)); n != 6 {
		t.Fatalf("闪烁的亮相应该整板亮，实际 %d", n)
	}
}

// 灯下标不连续时，空出来的下标不亮。
func TestRenderKeysGap(t *testing.T) {
	keys := []device.KeyPos{{X: 0, W: 1, H: 1}, {}, {X: 2, W: 1, H: 1}}
	f := RenderKeys(core.Intent{Kind: core.IntentSolid, Color: core.RGB{R: 1}}, keys, 0)
	if f.Pix[1] != (core.RGB{}) || f.Pix[0] == (core.RGB{}) || f.Pix[2] == (core.RGB{}) {
		t.Fatalf("空下标不该亮: %v", f.Pix)
	}
}
