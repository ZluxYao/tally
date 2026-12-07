package layout

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mustLoad(t *testing.T, dir string) *Library {
	t.Helper()
	l, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return l
}

func TestBuiltinProfiles(t *testing.T) {
	l := mustLoad(t, "")
	want := map[string]int{
		"template-65": 68, "template-75": 84, "template-87": 87,
		"template-100": 100, "template-108": 108, "atk-yogo75pro": 84,
	}
	list := l.List()
	if len(list) != len(want) {
		t.Fatalf("内置文件 %d 个，想要 %d 个", len(list), len(want))
	}
	for _, p := range list {
		n, ok := want[p.ID]
		if !ok {
			t.Errorf("多出来的内置文件 %s", p.ID)
			continue
		}
		if len(p.Keys) != n {
			t.Errorf("%s 有 %d 个键，想要 %d", p.ID, len(p.Keys), n)
		}
		if p.LEDCount() != len(p.Keys) {
			t.Errorf("%s 灯数 %d 和键数 %d 对不上", p.ID, p.LEDCount(), len(p.Keys))
		}
		checkNoOverlap(t, p)
	}
	// 具体键盘排在模板前面。
	if list[0].Kind != KindDevice {
		t.Errorf("第一个应该是具体键盘，拿到 %s", list[0].ID)
	}
}

// checkNoOverlap 检查同一行（同 y）的键在 x 方向不重叠。
func checkNoOverlap(t *testing.T, p Profile) {
	t.Helper()
	rows := map[float64][]Key{}
	for _, k := range p.Keys {
		rows[k.Y] = append(rows[k.Y], k)
	}
	for y, ks := range rows {
		for i := range ks {
			for j := i + 1; j < len(ks); j++ {
				a, b := ks[i], ks[j]
				if a.X < b.X+b.W && b.X < a.X+a.W {
					t.Errorf("%s 第 y=%g 行 %s 和 %s 重叠", p.ID, y, a.ID, b.ID)
				}
			}
		}
	}
}

func TestYogo(t *testing.T) {
	l := mustLoad(t, "")
	p, ok := l.Match(0x373b, 0x11ff)
	if !ok || p.ID != "atk-yogo75pro" {
		t.Fatalf("Match(373b, 11ff) = %q, %v", p.ID, ok)
	}
	if _, ok := l.Match(0x373B, 0x119B); !ok {
		t.Error("Match(373b, 119b) 没命中")
	}
	if _, ok := l.Match(0x373b, 0x0001); ok {
		t.Error("不该命中的 pid 命中了")
	}
	if p.LEDCount() != 84 {
		t.Errorf("LEDCount = %d", p.LEDCount())
	}
	rowCounts := map[float64]int{}
	for _, k := range p.Keys {
		rowCounts[k.Y]++
	}
	for y, n := range map[float64]int{0: 16, 1.25: 15, 2.25: 15, 3.25: 14, 4.25: 14, 5.25: 10} {
		if rowCounts[y] != n {
			t.Errorf("y=%g 行有 %d 个键，想要 %d", y, rowCounts[y], n)
		}
	}
	types := map[ModuleType]bool{}
	for _, m := range p.Modules {
		types[m.Type] = true
	}
	if !types[ModuleMatrix] || !types[ModuleKnob] || !types[ModuleMacro] {
		t.Errorf("模块不全：%v", types)
	}
}

func TestMatchUpperCaseInFile(t *testing.T) {
	dir := t.TempDir()
	p := sample("my-board")
	p.Kind = KindDevice
	p.Match = []Match{{VID: "ABCD", PID: "00Ef"}}
	if err := Save(dir, p); err != nil {
		t.Fatal(err)
	}
	if got, ok := mustLoad(t, dir).Match(0xabcd, 0x00ef); !ok || got.ID != "my-board" {
		t.Errorf("大写十六进制没匹配上：%q %v", got.ID, ok)
	}
}

func sample(id string) Profile {
	led := 0
	return Profile{
		ID: id, Name: "测试键盘", Kind: KindTemplate,
		Keys: []Key{{ID: "esc", Label: "Esc", W: 1, H: 1, LED: &led}},
	}
}

func TestUserOverrideAndBadFile(t *testing.T) {
	dir := t.TempDir()
	over := sample("template-65")
	over.Name = "我的 65"
	if err := Save(dir, over); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "broken.json"), []byte("{ not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bad-id.json"), []byte(`{"id":"Bad ID","name":"x","kind":"template","keys":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	l := mustLoad(t, dir)
	got, ok := l.Get("template-65")
	if !ok || got.Name != "我的 65" {
		t.Errorf("用户文件没覆盖内置的：%+v", got)
	}
	if len(l.List()) != 6 {
		t.Errorf("覆盖后应该还是 6 个，拿到 %d", len(l.List()))
	}
	w := strings.Join(l.Warnings(), "\n")
	if !strings.Contains(w, "broken.json") || !strings.Contains(w, "bad-id.json") {
		t.Errorf("警告里没有坏文件名：%s", w)
	}
}

func TestMissingUserDir(t *testing.T) {
	l := mustLoad(t, filepath.Join(t.TempDir(), "nope"))
	if len(l.Warnings()) != 0 {
		t.Errorf("目录不存在不该有警告：%v", l.Warnings())
	}
}

func TestSaveRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "keyboards")
	p := sample("custom-1")
	p.Modules = []Module{{ID: "screen", Type: ModuleMatrix, X: 2, W: 1, H: 1, Cols: 6, Rows: 6}}
	if err := Save(dir, p); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "custom-1.json"))
	if err != nil {
		t.Fatal(err)
	}
	back, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if back.ID != p.ID || len(back.Keys) != 1 || *back.Keys[0].LED != 0 || back.Modules[0].Cols != 6 {
		t.Errorf("往返不一致：%+v", back)
	}
	bad := sample("Bad")
	if err := Save(dir, bad); err == nil {
		t.Error("非法 id 应该存不进去")
	}
}

func TestValidate(t *testing.T) {
	neg := -1
	one := 0
	cases := map[string]func(p *Profile){
		"kind":       func(p *Profile) { p.Kind = "foo" },
		"dup id":     func(p *Profile) { p.Keys = append(p.Keys, Key{ID: "esc", W: 1, H: 1}) },
		"key/mod":    func(p *Profile) { p.Modules = []Module{{ID: "esc", Type: ModuleKnob, W: 1, H: 1}} },
		"neg x":      func(p *Profile) { p.Keys[0].X = -1 },
		"zero w":     func(p *Profile) { p.Keys[0].W = 0 },
		"neg led":    func(p *Profile) { p.Keys[0].LED = &neg },
		"dup led":    func(p *Profile) { p.Keys = append(p.Keys, Key{ID: "f1", W: 1, H: 1, LED: &one}) },
		"matrix":     func(p *Profile) { p.Modules = []Module{{ID: "m", Type: ModuleMatrix, W: 1, H: 1}} },
		"mod type":   func(p *Profile) { p.Modules = []Module{{ID: "m", Type: "lcd", W: 1, H: 1}} },
		"vid":        func(p *Profile) { p.Kind = KindDevice; p.Match = []Match{{VID: "373", PID: "11ff"}} },
		"no match":   func(p *Profile) { p.Kind = KindDevice },
		"upper id":   func(p *Profile) { p.ID = "Yogo" },
		"trail dash": func(p *Profile) { p.ID = "yogo-" },
	}
	if err := sample("ok").Validate(); err != nil {
		t.Fatalf("样例本身不合法：%v", err)
	}
	for name, mut := range cases {
		p := sample("ok")
		mut(&p)
		if err := p.Validate(); err == nil {
			t.Errorf("%s：应该校验失败", name)
		}
	}
}
