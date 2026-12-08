package desktopchat

import (
	"fmt"
	"strings"

	"github.com/ebitengine/purego/objc"
)

// inspectLimit 限制每类元素的输出条数：侧栏可能有上百条对话，诊断只需要看清结构。
const inspectLimit = 400

// inspect 把客户端窗口里采样依赖的那几类元素原样列出来，给「识别不到」的问题留证据。
//
// 客户端一改版，类名和标签就会变，而采样只会安静地返回空结果。这份输出必须由
// 运行中的 tally 自己产生：辅助功能授权跟着进程走，另起一个调试进程读不到任何东西。
// 对话标题、输入框内容只输出长度，不输出文字。
func inspect(client Client) string {
	defer pool()()
	s := scan{client: client}
	defer func() {
		for _, v := range s.owned {
			release(v)
		}
	}()
	var b strings.Builder
	bundle := "com.openai.codex"
	if client == Claude {
		bundle = "com.anthropic.claudefordesktop"
	}
	front := frontmostPID()
	apps := objc.ID(objc.GetClass("NSRunningApplication")).Send(objc.RegisterName("runningApplicationsWithBundleIdentifier:"), str(bundle))
	for _, running := range items(apps) {
		pid := int32(running.Send(objc.RegisterName("processIdentifier")))
		app := s.keep(createApp(pid))
		timeout(app, 1)
		setAttr(app, str("AXManualAccessibility"), number(1))
		focused := s.attr(app, "AXFocusedWindow")
		fmt.Fprintf(&b, "app frontmost=%t\n", pid == front)
		for i, win := range items(s.attr(app, "AXWindows")) {
			fmt.Fprintf(&b, "window %d focused=%t\n", i, focused != 0 && same(win, focused))
			s.inspectNode(win, &b, 0)
		}
	}
	return b.String()
}

func (s *scan) text(v objc.ID) string {
	if v == 0 {
		return ""
	}
	d := v.Send(objc.RegisterName("description"))
	if d == 0 {
		return ""
	}
	return strings.Join(strings.Fields(objc.Send[string](d, objc.RegisterName("UTF8String"))), " ")
}

// describe 输出一个元素的识别特征。private 为真时标题类文字只留长度。
func (s *scan) describe(el objc.ID, private bool) string {
	label := func(name string) string {
		v := s.text(s.attr(el, name))
		if private || len([]rune(v)) > 32 {
			return fmt.Sprintf("<%d>", len([]rune(v)))
		}
		return fmt.Sprintf("%q", v)
	}
	return fmt.Sprintf("role=%s sub=%s title=%s desc=%s help=%s current=%q busy=%s selected=%s id=%q class=%s",
		s.text(s.attr(el, "AXRole")), s.text(s.attr(el, "AXSubrole")), label("AXTitle"), label("AXDescription"), label("AXHelp"),
		s.text(s.attr(el, "AXARIACurrent")), s.text(s.attr(el, "AXElementBusy")), s.text(s.attr(el, "AXSelected")),
		s.text(s.attr(el, "AXDOMIdentifier")), s.text(s.attr(el, "AXDOMClassList")))
}

func (s *scan) inspectNode(node objc.ID, b *strings.Builder, depth int) {
	if depth > 16 {
		return
	}
	if !equal(s.attr(node, "AXRole"), "AXWebArea") {
		for _, child := range items(s.attr(node, "AXChildren")) {
			s.inspectNode(child, b, depth+1)
		}
		return
	}
	fmt.Fprintf(b, " webarea depth=%d\n", depth)
	for _, key := range []string{"AXButtonSearchKey", "AXLinkSearchKey", "AXTextFieldSearchKey"} {
		els, ok := s.search(node, key)
		fmt.Fprintf(b, "  %s ok=%t n=%d\n", key, ok, len(els))
		// 按钮标题是界面文字，识别「停止」要靠它；链接和输入框里是用户内容。
		private := key != "AXButtonSearchKey"
		for i, el := range els {
			if i == inspectLimit {
				fmt.Fprintf(b, "   …\n")
				break
			}
			fmt.Fprintf(b, "   %s\n", s.describe(el, private))
			up := el
			levels := 3
			if key == "AXTextFieldSearchKey" {
				levels = 12
			}
			for level := 1; level <= levels; level++ {
				if up = s.attr(up, "AXParent"); up == 0 {
					break
				}
				fmt.Fprintf(b, "     ^%d %s\n", level, s.describe(up, true))
			}
			if key == "AXLinkSearchKey" {
				// 运行标记可能挂在链接的兄弟节点上，所以从整行往下列两层。
				for _, child := range items(s.attr(s.attr(el, "AXParent"), "AXChildren")) {
					fmt.Fprintf(b, "     > %s value=<%d>\n", s.describe(child, true), len([]rune(s.text(s.attr(child, "AXValue")))))
					for _, grand := range items(s.attr(child, "AXChildren")) {
						fmt.Fprintf(b, "     >> %s value=<%d>\n", s.describe(grand, true), len([]rune(s.text(s.attr(grand, "AXValue")))))
					}
				}
			}
		}
	}
}
