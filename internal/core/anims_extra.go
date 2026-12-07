package core

import "time"

// 这两个动画有规律可循，用几行代码生成比手写几十行十六进制更不容易写错。
// 形状是我们自己定的：一个是说话时的声波，一个是来回扫的一道光。
func init() {
	Anims = append(Anims,
		Anim{ID: "wave_bars", Name: "声波", Frame: 110 * time.Millisecond, Frames: waveFrames()},
		Anim{ID: "scan_line", Name: "扫描", Frame: 80 * time.Millisecond, Frames: scanFrames()},
	)
}

// waveFrames 是六根上下对称的竖条，高矮像一个波一样从左往右走。
func waveFrames() [][]uint8 {
	heights := [PatternGrid]int{2, 4, 6, 4, 2, 2}
	out := make([][]uint8, 0, PatternGrid)
	for t := 0; t < PatternGrid; t++ {
		g := make([]uint8, PatternGrid*PatternGrid)
		for x := 0; x < PatternGrid; x++ {
			h := heights[(x-t+PatternGrid)%PatternGrid]
			for y := PatternGrid/2 - h/2; y < PatternGrid/2+h/2; y++ {
				g[y*PatternGrid+x] = 255
			}
		}
		out = append(out, g)
	}
	return out
}

// scanFrames 是一道竖线从左扫到右再扫回来，身后拖两列渐暗的尾巴。
func scanFrames() [][]uint8 {
	trail := []uint8{255, 102, 34}
	var out [][]uint8
	frame := func(x, dir int) {
		g := make([]uint8, PatternGrid*PatternGrid)
		for i, v := range trail {
			cx := x - i*dir
			if cx < 0 || cx >= PatternGrid {
				continue
			}
			for y := 0; y < PatternGrid; y++ {
				g[y*PatternGrid+cx] = v
			}
		}
		out = append(out, g)
	}
	for x := 0; x < PatternGrid; x++ {
		frame(x, 1)
	}
	for x := PatternGrid - 2; x > 0; x-- {
		frame(x, -1)
	}
	return out
}
