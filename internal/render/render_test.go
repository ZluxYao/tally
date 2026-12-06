package render

import (
	"strings"
	"testing"
	"time"

	"github.com/ZluxYao/tally/internal/core"
	"github.com/ZluxYao/tally/internal/device"
)

// draw 把一帧画成字符画，测试失败时一眼能看出画歪在哪。
func draw(f device.Frame) string {
	var b strings.Builder
	for y := 0; y < f.H; y++ {
		for x := 0; x < f.W; x++ {
			if f.Pix[y*f.W+x] == (core.RGB{}) {
				b.WriteByte('.')
			} else {
				b.WriteByte('#')
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func TestShapesOn6x6(t *testing.T) {
	caps := device.Caps{Width: 6, Height: 6, Color: device.ColorRGB}
	white := core.RGB{R: 255, G: 255, B: 255}
	cases := []struct {
		name  string
		kind  core.IntentKind
		cells [][2]int
		want  string
	}{
		{"对号是用户挑定的手写样子，中间有一竖", core.IntentCheck, nil, "" +
			".....#\n" +
			"....#.\n" +
			"#..#..\n" +
			".#.#..\n" +
			"..##..\n" +
			"......\n"},
		{"叉号两条对角线从角到角铺满整屏", core.IntentCross, nil, "" +
			"#....#\n" +
			".#..#.\n" +
			"..##..\n" +
			"..##..\n" +
			".#..#.\n" +
			"#....#\n"},
		{"自己画的图案按给的格子画", core.IntentPattern, [][2]int{{0, 0}, {5, 5}}, "" +
			"#.....\n" +
			"......\n" +
			"......\n" +
			"......\n" +
			"......\n" +
			".....#\n"},
		{"对号也能被自己画的格子覆盖", core.IntentCheck, [][2]int{{2, 2}}, "" +
			"......\n" +
			"......\n" +
			"..#...\n" +
			"......\n" +
			"......\n" +
			"......\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := core.Intent{Kind: c.kind, Color: white, Cells: c.cells}
			got := draw(Render(in, caps, time.Hour))
			if got != c.want {
				t.Fatalf("画出来是:\n%s期望:\n%s", got, c.want)
			}
		})
	}
}

func TestPatternDrawsCellByCell(t *testing.T) {
	caps := device.Caps{Width: 6, Height: 6, Color: device.ColorRGB}
	in := core.Intent{Kind: core.IntentCheck, Color: core.RGB{G: 255}}
	prev := 0
	for ms := 0; ms <= 700; ms += 20 {
		n := strings.Count(draw(Render(in, caps, time.Duration(ms)*time.Millisecond)), "#")
		if n < prev {
			t.Fatalf("%dms 时点亮 %d 格，比之前的 %d 格少：画出来的笔画不该缩回去", ms, n, prev)
		}
		prev = n
	}
	if want := len(core.CheckCells); prev != want {
		t.Fatalf("画完应点亮 %d 格，实际 %d", want, prev)
	}
}

func TestPatternScalesToOtherSizes(t *testing.T) {
	// 12x12 的屏上，6x6 网格的四个角仍然落在四个角上
	caps := device.Caps{Width: 12, Height: 12, Color: device.ColorRGB}
	in := core.Intent{Kind: core.IntentPattern, Color: core.RGB{R: 255}, Cells: [][2]int{{0, 0}, {5, 0}, {0, 5}, {5, 5}}}
	f := Render(in, caps, time.Hour)
	for _, p := range [][2]int{{0, 0}, {11, 0}, {0, 11}, {11, 11}} {
		if f.Pix[p[1]*12+p[0]] == (core.RGB{}) {
			t.Errorf("(%d,%d) 应当亮着:\n%s", p[0], p[1], draw(f))
		}
	}
}
