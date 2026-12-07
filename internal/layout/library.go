package layout

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// 内置键盘文件编进二进制：桌面版和 tallyd 都是单文件分发，不能指望旁边有个 profiles 目录。
//
//go:embed profiles/*.json
var builtinFS embed.FS

// Library 是一组键盘文件：内置的加上用户配置目录里的。
type Library struct {
	// mu 护着 profiles：校准灯位会在运行中换掉一份键盘文件，而渲染循环每一帧都在读。
	mu       sync.RWMutex
	profiles []Profile
	warnings []string
}

// Load 读入内置的键盘文件，再叠上 userDir 里的（同 id 时用户的覆盖内置的）。
// userDir 为空或不存在时只用内置的。
//
// 用户目录里坏掉的文件（读不了、JSON 不对、校验不过）不会让 Load 失败，只会被跳过并记进
// Warnings()：键盘文件是用户手拼或从别处拷来的，一个写错的文件不该让整个程序起不来，
// 内置键盘照样能用。内置文件坏了则直接返回错误——那是我们自己的 bug，测试里就该拦住。
func Load(userDir string) (*Library, error) {
	byID := map[string]Profile{}

	entries, err := fs.Glob(builtinFS, "profiles/*.json")
	if err != nil {
		return nil, err
	}
	for _, name := range entries {
		data, err := builtinFS.ReadFile(name)
		if err != nil {
			return nil, fmt.Errorf("读内置键盘文件 %s：%w", path.Base(name), err)
		}
		p, err := Parse(data)
		if err != nil {
			return nil, fmt.Errorf("内置键盘文件 %s：%w", path.Base(name), err)
		}
		if _, dup := byID[p.ID]; dup {
			return nil, fmt.Errorf("内置键盘文件 %s：id %q 重复", path.Base(name), p.ID)
		}
		byID[p.ID] = p
	}

	l := &Library{}
	if userDir != "" {
		l.loadUser(userDir, byID)
	}

	for _, p := range byID {
		l.profiles = append(l.profiles, p)
	}
	l.sort()
	return l, nil
}

// sort 把键盘文件排成 List 承诺的顺序。调用方须持写锁，或者库还没交出去。
func (l *Library) sort() {
	sort.Slice(l.profiles, func(i, j int) bool {
		a, b := l.profiles[i], l.profiles[j]
		if (a.Kind == KindDevice) != (b.Kind == KindDevice) {
			return a.Kind == KindDevice
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ID < b.ID
	})
}

// Put 把一份键盘文件放进库里，同 id 的换掉。只改内存，落盘是 Save 的事。
func (l *Library) Put(p Profile) error {
	if err := p.Validate(); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := range l.profiles {
		if l.profiles[i].ID == p.ID {
			l.profiles[i] = p
			l.sort()
			return nil
		}
	}
	l.profiles = append(l.profiles, p)
	l.sort()
	return nil
}

func (l *Library) loadUser(dir string, byID map[string]Profile) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			l.warnings = append(l.warnings, fmt.Sprintf("读不了键盘目录 %s：%v", dir, err))
		}
		return
	}
	// 同一目录里两个文件同 id 时，按文件名排序后者生效，并记一条警告，免得用户不知道哪份在用。
	seen := map[string]string{}
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			l.warnings = append(l.warnings, fmt.Sprintf("键盘文件 %s 读不了，已跳过：%v", e.Name(), err))
			continue
		}
		p, err := Parse(data)
		if err != nil {
			l.warnings = append(l.warnings, fmt.Sprintf("键盘文件 %s 有问题，已跳过：%v", e.Name(), err))
			continue
		}
		if prev, ok := seen[p.ID]; ok {
			l.warnings = append(l.warnings, fmt.Sprintf("键盘文件 %s 和 %s 的 id 都是 %q，用 %s", prev, e.Name(), p.ID, e.Name()))
		}
		seen[p.ID] = e.Name()
		byID[p.ID] = p
	}
}

// Warnings 返回加载用户键盘文件时跳过的文件和原因，给界面或日志展示。没有问题时为空。
func (l *Library) Warnings() []string { return append([]string(nil), l.warnings...) }

// List 返回全部键盘文件：具体键盘在前，模板在后，各自按名字排序。
func (l *Library) List() []Profile {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return append([]Profile(nil), l.profiles...)
}

// Get 按 id 取一份键盘文件。
func (l *Library) Get(id string) (Profile, bool) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	for _, p := range l.profiles {
		if p.ID == id {
			return p, true
		}
	}
	return Profile{}, false
}

// Match 按 VID / PID 找适配过的键盘。只看 device 类的文件，模板没有匹配条件。
func (l *Library) Match(vid, pid uint16) (Profile, bool) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	for _, p := range l.profiles {
		if p.Kind != KindDevice {
			continue
		}
		for _, m := range p.Match {
			if matchHex(m.VID, vid) && matchHex(m.PID, pid) {
				return p, true
			}
		}
	}
	return Profile{}, false
}

// matchHex 比较四位十六进制字符串和数值；按数值比，大小写自然不敏感。
func matchHex(s string, v uint16) bool {
	var n uint16
	if _, err := fmt.Sscanf(s, "%04x", &n); err != nil || !hexRe.MatchString(s) {
		return false
	}
	return n == v
}

// LEDCount 返回逐键背光面的灯数（最大灯下标加一），没有灯时为 0。
func (p Profile) LEDCount() int {
	n := 0
	for _, k := range p.Keys {
		if k.LED != nil && *k.LED+1 > n {
			n = *k.LED + 1
		}
	}
	return n
}

// Parse 解析并校验一份键盘文件的 JSON。未知字段报错：键盘文件多半是手写的，
// 拼错的字段名（比如 "cloumns"）静默忽略只会让人对着预览纳闷。
func Parse(data []byte) (Profile, error) {
	var p Profile
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return Profile{}, fmt.Errorf("JSON 格式不对：%w", err)
	}
	if err := p.Validate(); err != nil {
		return Profile{}, err
	}
	return p, nil
}

var (
	idRe  = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	hexRe = regexp.MustCompile(`^[0-9a-fA-F]{4}$`)
)

// Validate 检查键盘文件的结构是否自洽。只查会让渲染或匹配出错的问题，不查布局好不好看。
func (p Profile) Validate() error {
	if !idRe.MatchString(p.ID) {
		return fmt.Errorf("id %q 不合法：只能用小写字母、数字和连字符", p.ID)
	}
	if strings.TrimSpace(p.Name) == "" {
		return errors.New("name 不能为空")
	}
	switch p.Kind {
	case KindDevice:
		if len(p.Match) == 0 {
			return errors.New("device 类键盘至少要有一条 match")
		}
	case KindTemplate:
	default:
		return fmt.Errorf("kind %q 不对：只能是 device 或 template", p.Kind)
	}
	for i, m := range p.Match {
		if !hexRe.MatchString(m.VID) || !hexRe.MatchString(m.PID) {
			return fmt.Errorf("第 %d 条 match 的 vid / pid 要写成四位十六进制，现在是 %q / %q", i+1, m.VID, m.PID)
		}
	}
	if len(p.Keys) == 0 {
		return errors.New("至少要有一个键")
	}
	// 键和模块共用一个 id 空间：界面上按 id 选中部件，撞名就分不清点的是哪个。
	ids := map[string]bool{}
	leds := map[int]string{}
	for _, k := range p.Keys {
		if k.ID == "" {
			return errors.New("有个键没写 id")
		}
		if ids[k.ID] {
			return fmt.Errorf("id %q 重复", k.ID)
		}
		ids[k.ID] = true
		if err := checkRect(k.X, k.Y, k.W, k.H); err != nil {
			return fmt.Errorf("键 %q：%w", k.ID, err)
		}
		if k.LED != nil {
			if *k.LED < 0 {
				return fmt.Errorf("键 %q 的 led 下标不能为负", k.ID)
			}
			if other, ok := leds[*k.LED]; ok {
				return fmt.Errorf("键 %q 和 %q 的 led 下标都是 %d", other, k.ID, *k.LED)
			}
			leds[*k.LED] = k.ID
		}
	}
	for _, m := range p.Modules {
		if m.ID == "" {
			return errors.New("有个模块没写 id")
		}
		if ids[m.ID] {
			return fmt.Errorf("id %q 重复", m.ID)
		}
		ids[m.ID] = true
		if err := checkRect(m.X, m.Y, m.W, m.H); err != nil {
			return fmt.Errorf("模块 %q：%w", m.ID, err)
		}
		switch m.Type {
		case ModuleMatrix:
			if m.Cols <= 0 || m.Rows <= 0 {
				return fmt.Errorf("点阵屏 %q 要写正的 cols 和 rows", m.ID)
			}
		case ModuleKnob:
		case ModuleMacro:
			if m.Count < 0 {
				return fmt.Errorf("宏键 %q 的 count 不能为负", m.ID)
			}
		default:
			return fmt.Errorf("模块 %q 的 type %q 不认识", m.ID, m.Type)
		}
	}
	return nil
}

func checkRect(x, y, w, h float64) error {
	if x < 0 || y < 0 {
		return fmt.Errorf("坐标不能为负（x=%g, y=%g）", x, y)
	}
	if w <= 0 || h <= 0 {
		return fmt.Errorf("宽高必须为正（w=%g, h=%g）", w, h)
	}
	return nil
}

// Save 校验后把键盘文件写到 userDir/<id>.json，目录不存在时创建。
// 先写临时文件再改名，免得写到一半被杀留下一个坏文件。
func Save(userDir string, p Profile) error {
	if err := p.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(userDir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	dst := filepath.Join(userDir, p.ID+".json")
	tmp, err := os.CreateTemp(userDir, p.ID+".*.tmp")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(append(data, '\n'))
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		os.Remove(tmp.Name())
		return errors.Join(werr, cerr)
	}
	if err := os.Rename(tmp.Name(), dst); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}
