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
		{"对号是短边往下两格、一条斜线挑到右上角", core.IntentCheck, nil, "" +
			".....#\n" +
			"....#.\n" +
			"...#..\n" +
			"#.#...\n" +
			".#....\n" +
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

func TestClaudePlaysForwardThenBackward(t *testing.T) {
	caps := device.Caps{Width: 6, Height: 6, Color: device.ColorRGB}
	in := core.Intent{Kind: core.IntentClaude, Color: core.RGB{R: 255}}
	var got []string
	for ms := 60; ms < 1440; ms += 120 {
		got = append(got, draw(Render(in, caps, time.Duration(ms)*time.Millisecond)))
	}
	// 正着 0..5，再倒着 5..0
	for i := 0; i < 6; i++ {
		if got[i] != got[11-i] {
			t.Fatalf("第 %d 帧和第 %d 帧应当相同（倒着播回来）:\n%s\n%s", i, 11-i, got[i], got[11-i])
		}
		if i > 0 && got[i] == got[i-1] {
			t.Fatalf("第 %d 帧和前一帧一样，六个星形应当各不相同:\n%s", i, got[i])
		}
	}
}

func TestAnimLibraryPlays(t *testing.T) {
	caps := device.Caps{Width: 6, Height: 6, Color: device.ColorRGB}
	for _, a := range core.Anims {
		t.Run(a.ID, func(t *testing.T) {
			in := core.Intent{Kind: core.IntentAnim, Anim: a.ID, Color: core.RGB{R: 255}}
			seen := map[string]bool{}
			for i := range a.Frames {
				f := Render(in, caps, time.Duration(i)*a.Frame+a.Frame/2)
				// 每格的亮度应当就是这一帧存的亮度
				for j, v := range a.Frames[i] {
					if f.Pix[j].R != v {
						t.Fatalf("第 %d 帧第 %d 格亮度 %d，期望 %d", i, j, f.Pix[j].R, v)
					}
				}
				seen[draw(f)] = true
			}
			if len(seen) < 2 {
				t.Fatal("各帧画出来都一样，动画没有在动")
			}
			end := Render(in, caps, time.Hour)
			last := a.Frames[len(a.Frames)-1]
			same := true
			for j, v := range last {
				same = same && end.Pix[j].R == v
			}
			// 只播一遍的要停在最后一帧，不能过一会儿又从头来
			if a.Once && !same {
				t.Fatal("只播一遍的动画播完后没有停在最后一帧")
			}
			if Loop(in) <= 0 {
				t.Fatal("预览拿不到循环时长，界面上会是一张静止图")
			}
		})
	}
}

func TestAnimUnknownAndTinyDevices(t *testing.T) {
	// 规则里留着一个已经不存在的动画时画全黑，不能崩
	f := Render(core.Intent{Kind: core.IntentAnim, Anim: "gone", Color: core.RGB{R: 255}}, device.Caps{Width: 6, Height: 6, Color: device.ColorRGB}, 0)
	if strings.Contains(draw(f), "#") {
		t.Fatalf("不存在的动画不该点亮任何格子:\n%s", draw(f))
	}
	// 单颗灯画不出形状，退化成呼吸，总得亮着
	one := Render(core.Intent{Kind: core.IntentAnim, Anim: "spark_writing", Color: core.RGB{R: 255}}, device.Caps{Width: 1, Height: 1, Color: device.ColorRGB}, 0)
	if one.Pix[0] == (core.RGB{}) {
		t.Fatal("单颗灯上动画应退化成呼吸，不该是黑的")
	}
}

func TestAnimTickShowsEveryFrame(t *testing.T) {
	// 预览按 Tick 采样时，循环动画的每一帧都要恰好出现一次
	for _, a := range core.Anims {
		in := core.Intent{Kind: core.IntentAnim, Anim: a.ID, Color: core.RGB{R: 255}}
		if got := Tick(in); got != a.Frame {
			t.Fatalf("%s 的 Tick = %v，期望 %v", a.ID, got, a.Frame)
		}
		if !a.Once && int(Loop(in)/Tick(in)) != len(a.Frames) {
			t.Fatalf("%s 一轮采到 %d 帧，实际有 %d 帧", a.ID, int(Loop(in)/Tick(in)), len(a.Frames))
		}
	}
	if Tick(core.Intent{Kind: core.IntentSpinner}) != 0 {
		t.Fatal("不是逐帧动画时 Tick 应为 0")
	}
}
