# tally

把机器的状态变成桌面上的光。

AI agent（Claude Code、Codex 等）、CI、构建、长任务的状态，变成键盘点阵屏上的一个画面 ——
**扫一眼键盘就知道是还在跑，还是干完了。**

名字取自广播行业的 tally light：摄像机上那颗告诉所有人哪一路正在直播的红灯。

> ⚠️ **开发中，还不能用。** 目前只有骨架和架构。能跑的版本会在 Releases 里发。

## 它解决什么问题

你把活交给 AI agent，然后切去别的窗口。它跑完了没有？卡在等你确认？还是早就失败了？
你得切回去看。

tally 把这个状态推到你本来就在看的地方 —— 键盘上。转圈圈就是在跑，绿色对号就是干完了。

## 设计

核心是**事件和设备之间永远隔着两层**，所以加软件和加键盘互不影响：

```
Source ──▶ Event ──▶ Aggregator ──▶ Rules ──▶ Intent ──▶ Renderer ──▶ Sink
（软件）             （优先级/TTL）  （可配）           （按设备能力栅格化）（设备）
```

- **Source** 只说「发生了什么」，不关心屏幕
- **Sink** 只管画一帧，不关心是谁触发的
- Sink 不限于键盘：Stream Deck、灯带、Home Assistant，同一套抽象都能接

详见 [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)。

## 设备支持策略

| 层级 | 范围 | 代价 |
|---|---|---|
| **通用 VIA 灯光** | 固件实现 VIA 协议 `0x000C` / `0x000D` 的标准 RGB Matrix 或 RGBLight 通道 | 自动探测，整组变色；已在 SKN 青龙 4.0 Knob 的无线接收器上验证 |
| **厂商私有命令集** | ATK 等闭源固件，逐个适配 | 一个设备一份 `PROTOCOL.md` |
| **tally 原生协议** | 自己刷固件的人，几十行实现 | 一份文档化的命令集 |

接新设备的流程见 [docs/adding-a-keyboard.md](docs/adding-a-keyboard.md)。
**运行时不碰浏览器**，也不依赖厂商软件。

## 平台

Windows 和 macOS 为主，Linux 可以跑无头 daemon。

## 技术栈

Go + [Wails v3](https://wails.io/)，前端 React + Vite + Tailwind，HID 走 hidapi。

## 参与

读 [AGENTS.md](AGENTS.md) —— 那里面是硬约束，每一条都是踩过坑换来的。
没有对应硬件也能开发：用 `fake` sink。

## 许可

[Apache-2.0](LICENSE)
