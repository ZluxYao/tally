// Package source 定义状态来源的抽象。
package source

import (
	"context"

	"github.com/ZluxYao/tally/internal/core"
)

// Emit 由运行时提供，source 调它把事件丢进总线。
type Emit func(core.Event)

// Source 是一个状态来源：一个 AI agent、一条 CI 流水线、一个系统指标。
type Source interface {
	// ID 返回来源的稳定标识，例如 "claude-code"。
	ID() string

	// Run 开始产出事件，直到 ctx 被取消。
	//
	// push 型（agent hook 打到本地 HTTP 端点）和 poll 型（定时查 CI）共用这一个
	// 接口：Run 内部自己决定是阻塞等推送还是起定时器，运行时只负责取消。
	// 多一个接口只会让注册和生命周期管理各写两遍。
	Run(ctx context.Context, emit Emit) error
}
