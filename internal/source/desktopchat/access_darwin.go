package desktopchat

import (
	"fmt"
	"runtime"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// macOS 的 AX 对象用 CoreFoundation 管理。把本次采样持有的引用一起释放，
// 避免窗口在查询期间销毁，也避免每秒累积原生对象。
type scan struct {
	owned  []objc.ID
	client Client
}

var (
	createApp func(int32) objc.ID
	copyAttr  func(objc.ID, objc.ID, *objc.ID) int32
	copyParam func(objc.ID, objc.ID, objc.ID, *objc.ID) int32
	setAttr   func(objc.ID, objc.ID, objc.ID) int32
	timeout   func(objc.ID, float32) int32
	trust     func(objc.ID) bool
	release   func(objc.ID)
	hash      func(objc.ID) uintptr
	same      func(objc.ID, objc.ID) bool
)
var loadAX = sync.OnceFunc(func() {
	framework := func(name string) uintptr {
		h, err := purego.Dlopen("/System/Library/Frameworks/"+name+".framework/"+name, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			panic(err)
		}
		return h
	}
	framework("AppKit")
	ax := framework("ApplicationServices")
	cf := framework("CoreFoundation")
	purego.RegisterLibFunc(&createApp, ax, "AXUIElementCreateApplication")
	purego.RegisterLibFunc(&copyAttr, ax, "AXUIElementCopyAttributeValue")
	purego.RegisterLibFunc(&copyParam, ax, "AXUIElementCopyParameterizedAttributeValue")
	purego.RegisterLibFunc(&setAttr, ax, "AXUIElementSetAttributeValue")
	purego.RegisterLibFunc(&timeout, ax, "AXUIElementSetMessagingTimeout")
	purego.RegisterLibFunc(&trust, ax, "AXIsProcessTrustedWithOptions")
	purego.RegisterLibFunc(&release, cf, "CFRelease")
	purego.RegisterLibFunc(&hash, cf, "CFHash")
	purego.RegisterLibFunc(&same, cf, "CFEqual")
})

func pool() func() {
	runtime.LockOSThread()
	loadAX()
	p := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
	return func() { p.Send(objc.RegisterName("drain")); runtime.UnlockOSThread() }
}

func str(s string) objc.ID {
	return objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), s)
}
func number(n int) objc.ID {
	return objc.ID(objc.GetClass("NSNumber")).Send(objc.RegisterName("numberWithInteger:"), n)
}
func dictionary(pairs map[string]objc.ID) objc.ID {
	d := objc.ID(objc.GetClass("NSMutableDictionary")).Send(objc.RegisterName("dictionary"))
	for k, v := range pairs {
		d.Send(objc.RegisterName("setObject:forKey:"), v, str(k))
	}
	return d
}

func permitted(prompt bool) bool {
	defer pool()()
	allowed := trust(0)
	if !prompt || allowed {
		return allowed
	}
	return trust(dictionary(map[string]objc.ID{"AXTrustedCheckOptionPrompt": objc.ID(objc.GetClass("NSNumber")).Send(objc.RegisterName("numberWithBool:"), true)}))
}

func (s *scan) keep(v objc.ID) objc.ID {
	if v != 0 {
		s.owned = append(s.owned, v)
	}
	return v
}
func (s *scan) attr(el objc.ID, name string) objc.ID {
	var out objc.ID
	if copyAttr(el, str(name), &out) != 0 {
		return 0
	}
	return s.keep(out)
}
func items(list objc.ID) []objc.ID {
	n := int(list.Send(objc.RegisterName("count")))
	result := make([]objc.ID, 0, n)
	for i := 0; i < n; i++ {
		result = append(result, list.Send(objc.RegisterName("objectAtIndex:"), i))
	}
	return result
}
func equal(v objc.ID, s string) bool {
	return v != 0 && same(v, str(s))
}

func sample(client Client) observation {
	defer pool()()
	s := scan{client: client}
	defer func() {
		for _, v := range s.owned {
			release(v)
		}
	}()
	out := observation{tasks: map[string]bool{}, badges: map[string]bool{}, badgeDriven: map[string]bool{}}
	frontPID := frontmostPID()
	out.focusKnown = frontPID != 0
	bundle := "com.openai.codex"
	if client == Claude {
		bundle = "com.anthropic.claudefordesktop"
	}
	apps := objc.ID(objc.GetClass("NSRunningApplication")).Send(objc.RegisterName("runningApplicationsWithBundleIdentifier:"), str(bundle))
	for _, running := range items(apps) {
		pid := int32(running.Send(objc.RegisterName("processIdentifier")))
		app := s.keep(createApp(pid))
		timeout(app, 0.3)
		// Chromium 按需构建辅助功能树；未开启时窗口只有几个空分组。
		setAttr(app, str("AXManualAccessibility"), number(1))
		var focused objc.ID
		if pid == frontPID {
			out.focusKnown = false
			focused = s.attr(app, "AXFocusedWindow")
		}
		for _, win := range items(s.attr(app, "AXWindows")) {
			s.window(win, pid, &out, focused != 0 && same(win, focused), 0)
		}
	}
	// 采样时可能刚好切换应用；前后台证据不一致时等下一帧。
	if out.viewed != "" && frontmostPID() != frontPID {
		out.focusKnown = false
	}
	return out
}

func frontmostPID() int32 {
	workspace := objc.ID(objc.GetClass("NSWorkspace")).Send(objc.RegisterName("sharedWorkspace"))
	front := workspace.Send(objc.RegisterName("frontmostApplication"))
	return int32(front.Send(objc.RegisterName("processIdentifier")))
}

func (s *scan) window(node objc.ID, pid int32, out *observation, focused bool, depth int) {
	if depth > 16 {
		return
	}
	if equal(s.attr(node, "AXRole"), "AXWebArea") {
		controls := map[string]bool{}
		selected := s.sidebar(node, pid, out)
		if s.client == Claude {
			s.claudeComposers(node, pid, controls)
		} else {
			s.composers(node, pid, controls)
		}
		// 一个窗口可能有分屏。只有能唯一定位到对话时才确认查看。
		for key, busy := range controls {
			if len(controls) == 1 && selected != "" {
				key = selected
			}
			out.tasks[key] = busy || out.tasks[key]
			if focused && len(controls) == 1 {
				out.viewed = key
				out.focusKnown = true
			}
		}
		if len(controls) == 0 && selected != "" && focused {
			out.viewed = selected
			out.focusKnown = true
		}
		return
	}
	for _, child := range items(s.attr(node, "AXChildren")) {
		s.window(child, pid, out, focused, depth+1)
	}
}

func (s *scan) composers(web objc.ID, pid int32, out map[string]bool) {
	buttons, _ := s.search(web, "AXButtonSearchKey")
	for _, button := range buttons {
		classes := s.attr(button, "AXDOMClassList")
		if classes.Send(objc.RegisterName("containsObject:"), str("size-token-button-composer")) == 0 {
			continue
		}
		title := s.attr(button, "AXTitle")
		busy := equal(title, "停止") || equal(title, "Stop")
		if !busy && !equal(title, "发送") && !equal(title, "Send") {
			continue
		}
		parent := s.attr(button, "AXParent")
		if parent != 0 {
			out[fmt.Sprintf("%d-%x", pid, hash(parent))] = busy
		}
	}
}

func (s *scan) search(node objc.ID, key string) ([]objc.ID, bool) {
	q := dictionary(map[string]objc.ID{"AXSearchKey": str(key), "AXDirection": str("AXDirectionNext"), "AXResultsLimit": number(-1)})
	var matches objc.ID
	if copyParam(node, str("AXUIElementsForSearchPredicate"), q, &matches) != 0 || matches == 0 {
		return nil, false
	}
	return items(s.keep(matches)), true
}

func (s *scan) hasClass(el objc.ID, name string) bool {
	return s.attr(el, "AXDOMClassList").Send(objc.RegisterName("containsObject:"), str(name)) != 0
}

func (s *scan) claudeComposers(web objc.ID, pid int32, out map[string]bool) {
	editors, _ := s.search(web, "AXTextFieldSearchKey")
	for _, editor := range editors {
		if !s.hasClass(editor, "ProseMirror") {
			continue
		}
		// 空输入时 Claude 会收起发送按钮。用编辑器标识会话，匹配范围只到输入框外壳，
		// 因此历史消息或其它面板上的停止按钮不会把对话误报为忙。
		node := editor
		for depth := 0; node != 0 && depth < 12; depth++ {
			if s.hasClass(node, "rounded-composer") {
				if buttons, ok := s.search(node, "AXButtonSearchKey"); ok {
					out[fmt.Sprintf("%d-%x", pid, hash(editor))] = s.claudeBusy(buttons)
				}
				break
			}
			node = s.attr(node, "AXParent")
		}
	}
}

func (s *scan) claudeBusy(buttons []objc.ID) bool {
	for _, button := range buttons {
		for _, attr := range []string{"AXTitle", "AXDescription"} {
			value := s.attr(button, attr)
			for _, label := range []string{"Stop", "停止", "Stop response", "Stop Claude’s response", "Stop Claude's response", "停止回复", "停止回覆", "停止响应", "停止回應", "停止回答"} {
				if equal(value, label) {
					return true
				}
			}
		}
	}
	return false
}

// sidebar 利用客户端暴露的当前行和运行标记，切走后仍可跟踪列在侧栏的任务。
// 不读取对话正文或标题；两个同名任务由各自的辅助功能对象区分。
func (s *scan) sidebar(web objc.ID, pid int32, out *observation) string {
	var rows []objc.ID
	if s.client == Claude {
		links, _ := s.search(web, "AXLinkSearchKey")
		for _, link := range links {
			parent := s.attr(link, "AXParent")
			if parent != 0 && s.hasClass(parent, "data-[selected=focused]:bg-[var(--df-selected)]") {
				rows = append(rows, link)
			}
		}
	} else {
		buttons, _ := s.search(web, "AXButtonSearchKey")
		for _, button := range buttons {
			parent := s.attr(button, "AXParent")
			if parent != 0 && s.hasClass(parent, "data-[app-action-sidebar-thread-selected=true]:bg-secondary-ghost-hover") {
				rows = append(rows, parent)
			}
		}
	}
	selected := ""
	for _, row := range rows {
		key := fmt.Sprintf("%d-row-%x", pid, hash(row))
		current := equal(s.attr(row, "AXARIACurrent"), "page")
		if current {
			selected = key
		}
		busy := s.attr(row, "AXElementBusy").Send(objc.RegisterName("boolValue")) != 0
		if s.client == Claude {
			if parent := s.attr(row, "AXParent"); parent != 0 {
				busy = busy || s.attr(parent, "AXElementBusy").Send(objc.RegisterName("boolValue")) != 0
			}
		}
		children := s.attr(row, "AXChildren")
		if children == 0 && !busy {
			// 重绘时 AXChildren 可能读取失败，不能把缺失的状态图标报成一次完成。
			continue
		}
		badge := unreadLabel(s.attr(row, "AXHelp"))
		for _, child := range items(children) {
			if unreadLabel(s.attr(child, "AXDescription")) {
				badge = true
			}
			if (s.hasClass(child, "sr-only") || equal(s.attr(child, "AXRole"), "AXStaticText")) && unreadLabel(s.attr(child, "AXValue")) {
				badge = true
			}
			if !equal(s.attr(child, "AXRole"), "AXGroup") {
				continue
			}
			label := s.attr(child, "AXDescription")
			if equal(label, "处理中") || equal(label, "Working") || equal(label, "In progress") || equal(label, "Running") || equal(label, "进行中") || equal(label, "Needs input") || equal(label, "需要输入") || equal(label, "需要輸入") {
				busy = true
			}
		}
		out.tasks[key] = busy || out.tasks[key]
		if children != 0 {
			if s.client == ChatGPT && !current {
				out.badgeDriven[key] = true
			}
			out.badges[key] = badge || out.badges[key]
		}
	}
	return selected
}

func unreadLabel(value objc.ID) bool {
	return equal(value, "Unread") || equal(value, "Unread updates") || equal(value, "未读") || equal(value, "未读更新") || equal(value, "未讀") || equal(value, "未讀更新")
}
