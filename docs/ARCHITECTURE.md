# 架构

这份文档解释**为什么这么分层**。接口的细节看代码里的注释，这里只讲取舍。

## 一句话

事件和设备之间永远隔着两层，所以加软件和加键盘互不影响。

## 数据流

```
Source ──push/poll──▶ Event ──▶ Bus ──▶ Aggregator ──▶ Rules ──▶ Intent
  claude-code                            (优先级/TTL)   (用户可配)     │
  codex                                                               ▼
  github-actions                                              Canvas（分辨率无关）
                                                                      │
                                           ┌──────────────────────────┼─────────────┐
                                        Fit(6×6 RGB)            Fit(OLED 单色)   Fit(fake)
                                           │                           │             │
                                        ATK Sink                  QMK Sink      录制/UI预览
```

## 为什么中间必须有两层

直接把 source 接到 sink 上，是 N×M 的网：3 个软件 × 4 个键盘 = 12 处适配，
而且每加一个就得改另一边。

所以中间插两层：

1. **Aggregator** —— 把多路事件收成一个当前状态。多会话、多来源、过期清理都在这里。
   优先级：`waiting > failed > busy > done > idle`。
   `waiting` 排最前，因为那是唯一需要你立刻抬头看一眼的状态。

2. **Rules** —— 状态到画面的映射，用户可配。
   v1 只给预设，不做编辑器 —— 可视化规则编辑器是个无底洞，等真有人需要再说。

于是 source 不知道有键盘，sink 不知道有 agent。**一旦出现把某个 source 和某个 sink
焊在一起的文件，就是走错了。**

## 为什么 Intent 不带分辨率

`Intent` 只说「转圈圈」「对号」「进度 0.6」，不说画在多大的网格上。
每个 sink 拿同一个 Intent，按自己每个面（`matrix` 点阵 / `keys` 逐键背光）的 `Caps` 各自栅格化
（`render.Render` / `render.RenderKeys`），见 `docs/decisions/0004-键盘拆成面和控件.md`。

前身项目的动画是硬编码 6×6 的，这意味着第一个接入的设备尺寸会把所有动画永久锁死。
6×6 点阵、128×40 OLED、逐键 RGB、单颗灯，差异大到不可能共用一套像素数据。

降级路径由 `render/fit.go` 负责：RGB → 单色 → 单点亮灭。

## 核心接口

| 接口 | 位置 | 职责 |
|---|---|---|
| `core.Event` | `internal/core/event.go` | 语义事件，带 `Key` 分路、`TTL` 兜底 |
| `core.Intent` | `internal/core/intent.go` | 渲染意图，与设备无关 |
| `device.Sink` | `internal/device/sink.go` | 输出设备，由若干个面（`Surfaces`）组成，含 `Verify` |
| `device.Registry` | `internal/device/registry.go` | 驱动注册表，`internal/app` 启动时注册驱动 |
| `layout.Profile` | `internal/layout/` | 键盘文件：一把键盘的键位、模块、VID/PID |
| `source.Source` | `internal/source/source.go` | 状态来源，push 和 poll 共用 |

四个地方是刻意这样设计的，各自对应前身项目踩过的坑：

- **`Event.TTL`** —— 过期时间由事件自己带，不再有全局 `STALE_MS` 常量。
  hook 推的 busy 可以给一小时，CI 轮询给几分钟，没理由共用一个数
- **`Event.Key`** —— 多会话聚合是一等概念，不是事后补的 if
- **`Caps.MaxFPS`** —— 帧率是设备属性，前身项目把 15fps 写死在循环里
- **`Caps.Wireless`** —— 无线设备的省电策略是渲染层的输入，不是事后打的补丁

## 进程结构

```
┌─────────────────────────────────────────┐
│ tally（Wails 外壳）                      │
│  ├── 托盘常驻（主要交互入口）              │
│  └── WebView ──HTTP/SSE──┐              │
├──────────────────────────┼──────────────┤
│ 核心（同一个二进制内）      ▼              │
│  ├── api: 127.0.0.1 HTTP + SSE          │
│  ├── sources / aggregator / rules       │
│  └── renderer ──▶ sinks（cgo HID）       │
└─────────────────────────────────────────┘
          ▲
          │ 一行 curl
   agent hook（Claude Code / Codex）
```

`tallyd` 是同一个核心的无头版本，没有 Wails 外壳。

**UI 必须是这个 HTTP API 的普通客户端，不许直接调核心的 Go 函数。** 这样：

- Wails 哪天出问题，退回「托盘 + 浏览器打开本地页面」只要一天
- 无头模式免费得到
- hook 和 UI 共用一个入口，少一套机制

## 四个关键决定

细节见 `docs/decisions/`，这里只列结论：

1. **跨进程只走环回 HTTP，绝不用共享目录。** hook 和 daemon 可能处在不同的文件系统
   视图里，对同一路径一边有文件一边是空的，而且 `readdir` 不报错。
   端口顺带当单实例锁。
2. **cgo 只出现在 `internal/device/hid/`。** 代价是不能交叉编译，release 走 CI 矩阵。
3. **`Verify()` 是 Sink 的接口契约。** 设备会自己掉出接管模式，而此时推帧照样成功。
4. **接管前把原始配置存进保险库。** 进程被强杀时不走还原流程，不能拿设备当前值当原始值。

## 诊断是一等公民

`GET /v1/diag` 要能回答：循环跑了多少次、真正推出去多少帧、设备自检报什么、
当前聚合状态是什么。UI 里直接显示。

前身项目真正破案靠的是一对计数器 ——「调用 75 次 / 推 5 帧」，一眼就知道循环正常
而去重在吞帧。别人给你报 bug 的时候，你需要的就是这个。
