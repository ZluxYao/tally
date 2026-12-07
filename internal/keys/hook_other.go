//go:build !windows

package keys

import "time"

// macOS 要走 CGEventTap，并且需要用户在「辅助功能」里授权；还没做。
// 在那之前这里如实报不支持，tally 的其它功能不受影响。

func listen(chan<- event, func(string) bool, func(uint32, bool, bool, time.Time)) (func(), error) {
	return nil, errUnsupported
}

func send(Combo, bool) error { return errUnsupported }

func run(string) error { return errUnsupported }
