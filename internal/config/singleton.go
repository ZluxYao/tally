package config

import (
	"errors"
	"fmt"
	"net"
	"runtime"
	"strconv"
	"syscall"
)

// wsaeAddrInUse 是 Windows 的 WSAEADDRINUSE。
//
// 标准库在 Windows 上的 syscall.EADDRINUSE 是 Go 自己编的一个常量，
// 和 Winsock 实际返回的 10048 不相等，只比 EADDRINUSE 的话 Windows 上永远认不出来。
// 写成字面量而不是 import golang.org/x/sys/windows：为一个数字不值得加依赖。
const wsaeAddrInUse = syscall.Errno(10048)

// Acquire 在 127.0.0.1:port 上监听并返回 listener，拿到它就等于拿到了单实例锁。
// 调用方应当直接拿这个 listener 起 HTTP 服务，并在进程存活期间一直持有。
//
// 为什么用端口而不是 pid 文件当锁：pid 文件在崩溃后会留下陈旧内容，还得去判断
// 那个 pid 现在是不是真的还活着 —— 而 pid 会被复用，判断本身就不可靠。
// 端口被占这件事由内核维护，进程一死就自动释放，不存在陈旧状态。
// 顺带它和 HTTP 服务是同一个资源，不会出现「锁拿到了、端口却被别人占了」这种裂开的情况。
//
// 只绑 127.0.0.1，不绑 0.0.0.0：这个端口背后是能改用户键盘的 API，不该对局域网开放。
func Acquire(port int) (net.Listener, error) {
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	// 不用担心上一个进程刚崩、端口还在 TIME_WAIT 导致重启失败：Go 在类 Unix 上
	// 给监听 socket 设了 SO_REUSEADDR，Windows 上 TIME_WAIT 本来就不挡监听。
	// 真正挡住我们的只有「有人正在监听」，这正是锁要表达的语义。
	ln, err := net.Listen("tcp", addr)
	if err == nil {
		return ln, nil
	}
	if addrInUse(err) {
		return nil, fmt.Errorf("端口 %d 已被占用：很可能已经有一个 tally 在运行了。"+
			"如果确认没有，那是别的程序占了这个端口，请在配置文件里把 port 改成别的值，"+
			"并重新安装各 agent 的 hook（端口烘在 hook 命令行里）", port)
	}
	return nil, fmt.Errorf("监听 %s 失败: %w", addr, err)
}

// addrInUse 判断监听失败是不是因为端口被占。
func addrInUse(err error) bool {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return false
	}
	if runtime.GOOS == "windows" {
		return errno == wsaeAddrInUse
	}
	return errno == syscall.EADDRINUSE
}
