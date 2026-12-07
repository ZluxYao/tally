package via

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ZluxYao/tally/internal/core"
	"github.com/ZluxYao/tally/internal/device"
	"github.com/ZluxYao/tally/internal/device/hid"
)

type memoryVault struct {
	pristine []byte
	pending  bool
}

func (v *memoryVault) Remember(_ string, p []byte) error {
	if v.pristine == nil {
		v.pristine = bytes.Clone(p)
	}
	return nil
}
func (v *memoryVault) Recall(string) ([]byte, bool, error) {
	return bytes.Clone(v.pristine), v.pristine != nil, nil
}
func (v *memoryVault) PendingRestore(string) (bool, error)      { return v.pending, nil }
func (v *memoryVault) SetPendingRestore(_ string, b bool) error { v.pending = b; return nil }

// replay 模拟标准应答，原始参数和亮度少一档的行为取自无线接收器实测。
type replay struct {
	version, channel byte
	state            lighting
	reply            [32]byte
	echo, rejectSet  bool
	writes           int
	timeoutOnce      bool
}

func (r *replay) Write(report []byte) error {
	if len(report) != 33 || report[0] != 0 {
		return errors.New("报文长度或 report ID 错误")
	}
	p := report[1:]
	copy(r.reply[:], p)
	if p[0] == getVersion {
		r.reply[1], r.reply[2] = 0, r.version
		return nil
	}
	if p[0] != getValue && p[0] != setValue {
		return errors.New("禁止发送保存或其它命令")
	}
	if p[1] != r.channel {
		r.reply[0] = 0xff
		return nil
	}
	if r.echo {
		return nil
	}
	if p[0] == setValue {
		r.writes++
		if r.rejectSet {
			r.reply[0] = 0xff
			return nil
		}
		switch p[2] {
		case effectID:
			r.state.mode = p[3]
		case brightnessID:
			r.state.value = byte(max(int(p[3])-1, 0))
		case colorID:
			r.state.hue, r.state.sat = p[3], p[4]
		default:
			return errors.New("意外的灯光字段")
		}
	} else {
		switch p[2] {
		case effectID:
			r.reply[3] = r.state.mode
		case brightnessID:
			r.reply[3] = r.state.value
		case colorID:
			r.reply[3], r.reply[4] = r.state.hue, r.state.sat
		}
	}
	return nil
}
func (r *replay) Read(p []byte, _ time.Duration) (int, error) {
	if r.timeoutOnce {
		r.timeoutOnce = false
		return 0, hid.ErrTimeout
	}
	return copy(p, r.reply[:]), nil
}
func (*replay) Close() error { return nil }

func TestStandardRGBChannels(t *testing.T) {
	for _, channel := range []byte{3, 2} {
		original := lighting{22, 163, 255, 254}
		wire := &replay{version: 12, channel: channel, state: original, timeoutOnce: true}
		if channel == 2 {
			wire.version = 13
		}
		v := &memoryVault{}
		k := &keyboard{dev: wire, vault: v, brightness: 75}
		ctx := context.Background()
		if err := k.detect(ctx); err != nil {
			t.Fatal(err)
		}
		if k.channel != channel || wire.state != original || !bytes.Equal(v.pristine, []byte{22, 163, 255, 254}) {
			t.Fatal("初次探测未保留原值")
		}
		frame := device.Frame{W: 1, H: 1, Pix: []core.RGB{{G: 255}}}
		if err := k.Show(ctx, "lighting", frame); err != nil {
			t.Fatal(err)
		}
		green := lighting{1, 85, 255, 190}
		if wire.state != green || !v.pending {
			t.Fatalf("实际灯光 %+v", wire.state)
		}
		before := wire.writes
		if err := k.Verify(ctx); err != nil || wire.writes != before {
			t.Fatalf("量化后的亮度不应触发重写: %v", err)
		}
		wire.state = original
		if err := k.Verify(ctx); err != nil || wire.state != green {
			t.Fatalf("没有抢回颜色: %v, %+v", err, wire.state)
		}
		// 换进程后仍从首次备份还原，即使原来的进程没来得及 Close。
		again := &keyboard{dev: wire, vault: v, brightness: 75}
		if err := again.detect(ctx); err != nil {
			t.Fatal(err)
		}
		if err := again.Release(ctx, "lighting"); err != nil || wire.state != original || v.pending {
			t.Fatalf("未恢复原值: %v, %+v", err, wire.state)
		}
		// 用户自己在厂商工具里选了常亮，空闲时打开 tally 必须保留。
		wire.state = green
		if err := again.detect(ctx); err != nil {
			t.Fatal(err)
		}
		if err := again.Release(ctx, "lighting"); err != nil || wire.state != green {
			t.Fatal("覆盖了用户自选的常亮")
		}
	}
}
func TestRejectUnsupportedLighting(t *testing.T) {
	for _, wire := range []*replay{
		{version: 9, channel: 3}, {version: 13, channel: 0}, {version: 12, channel: 3, echo: true}, {version: 12, channel: 3, rejectSet: true},
	} {
		k := &keyboard{dev: wire, vault: &memoryVault{}}
		if err := k.detect(context.Background()); err == nil {
			t.Fatal("不支持的接口被当作能写的灯光")
		}
	}
}
