//go:build !windows && !darwin

package keys

import "time"

const actionsSupported = false

func listen(chan<- event, func(string) bool, func(uint32, bool, bool, time.Time)) (func(), error) {
	return nil, errUnsupported
}

func send(Combo, bool) error { return errUnsupported }

func run(string) error { return errUnsupported }

// backlightDiag 只有 macOS 需要：那里监听能建成功却收不到按键。
func backlightDiag() (int64, string) { return 0, "" }
