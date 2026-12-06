# AGENTS.md

给在这个仓库里干活的 AI 编码助手看的约束。**先读这份，再动代码。**

## 项目是什么

tally：把机器的状态变成桌面上的光。

AI agent（Claude Code、Codex 等）、CI、构建、长任务的状态，经由适配器变成**语义事件**，
映射成**渲染意图**，推到键盘点阵屏 / 逐键 RGB / OLED / 其它能发光的设备上 ——
扫一眼键盘就知道是「还在跑」还是「干完了」。

名字取自广播行业的 tally light：摄像机上那颗告诉所有人哪一路正在直播的红灯。

- 后端：Go 1.25+，单一二进制
- 桌面外壳：Wails v3（**版本在 go.mod 里钉死，不要用 `@latest`**：v3 是周更节奏，
  官方自己建议钉版本）
- 前端：React 19 + Vite + Tailwind 4 + TypeScript
- 平台：Windows + macOS 为主，Linux 跑无头 daemon

## 核心约束：事件和设备之间永远隔着两层

这是整个项目的立项前提，**任何改动不得绕过它**：

```
Source ──▶ Event ──▶ Bus ──▶ Aggregator ──▶ Rules ──▶ Intent ──▶ Renderer ──▶ Frame ──▶ Sink
（软件）              （优先级 / TTL）      （用户可配）          （按设备能力栅格化）  （设备）
```

- **Source 只负责说「发生了什么」**，不关心屏幕、不关心有没有设备
- **Sink 只负责画一帧**，不关心是谁触发的
- 两边彼此不认识。加一个软件不该动键盘代码，加一个键盘不该动软件代码

一旦出现 `atk_claude.go` 这种把某个 source 和某个 sink 焊在一起的文件，就是走错了。

## 目录分层

```
cmd/tally/              桌面应用（Wails 外壳）
cmd/tallyd/             无头守护进程（Linux / 调试 / CI）
internal/core/          event · bus · aggregator · intent —— 项目的中间语言
internal/rules/         事件 → 意图 的映射，以及开箱预设
internal/keys/          实体按键：监听 F13–F24，按住说话 / 发快捷键 / 运行命令（和显示链路方向相反，不 import 内部包）
internal/render/        canvas · 参数化动画 · fit（按设备能力缩放降级）
internal/device/        Sink 接口 + Caps
internal/device/hid/    hidapi 封装 ← 唯一的 cgo 边界
internal/device/drivers/  atk · qmkraw · tallynative · fake
internal/source/        Source 接口
internal/source/pollers/  CI、系统指标等轮询型来源（还没有）
internal/api/           本地 HTTP/JSON API + 托管界面（UI 和 hook 共用一个端口，默认 3456）
internal/app/           tallyd 和桌面版共用的启动逻辑
internal/runner/        渲染循环 + 诊断计数器
internal/config/        配置、显示规则、设备原始配置保险库、单实例（端口即锁）
internal/autostart/     开机自启（按平台分文件，还没有）
frontend/               界面源码 + **提交进仓库的 dist**（go:embed 进二进制）
hooks/                  各 agent 的接入脚本
tools/                  hid-sniffer.js 等辅助工具
docs/                   架构、接入指南、决策记录、会话日志
```

依赖方向：**`core` 不 import 任何其它内部包。** `source` 和 `device` 都只朝 `core` 看。
`render` 可以看 `core` 和 `device`。不要反向 import。

## 五条硬规矩

这五条都是踩过坑换来的，看起来啰嗦但别删：

### 1. cgo 只准出现在 `internal/device/hid/`

HID 访问用 cgo 包 hidapi，这是必要的妥协（node-hid 底层同库，已在真机验证）。
但它必须关在一个包里：以后想换 purego 或纯 Go 实现，只动那一个包。
**其它任何包出现 `import "C"` 都是错的。**

cgo 的代价是**不能交叉编译** —— Windows 上编不出 mac 包。所以 release 走 CI 矩阵，
别试图本地出全平台包。（Wails v3.1 的「CGO-free 后端」指的是 Wails 自己，不是我们的 HID 层。）

### 2. Sink 必须实现 `Verify()`，而且不能是空实现

设备可能自己退出被接管的状态（睡醒重载配置、厂商软件插一手），
而此时**推帧照样成功、照样回 ACK、日志一片祥和，屏幕却是黑的**。

「成功地什么都没发生」是这类设备最难查的故障。`Verify()` 定期跟设备核对它还在不在
接管模式，掉出去就自己抢回来。这是接口契约，不是可选的点缀。

### 3. 接管设备前先把原始配置存进保险库

首次接管某设备时，把它**原始的**配置单独存一份到 `config/devices/<id>.pristine.json`，
还原永远读这一份。

为什么：进程被强杀（点窗口的 ✕、崩溃）时不会走还原流程，设备上留着我们写的值。
下次启动如果直接读设备当前配置当「原始值」，就会把**我们的**亮度记成用户的，
用户真正的设置永久丢失。这个坑在前身项目里真实发生过。

### 4. 跨进程传递状态只走环回 HTTP，**绝对不要用共享目录**

hook 由 agent 拉起，可能落在带路径重定向的沙箱里；daemon 是用户自己的进程，在沙箱外。
两侧对同一个路径，`path.resolve` 和 `realpath` 给出的字符串完全一致、`readdir` 也不报错，
但**一边有文件、另一边是空的**。

前身项目就是这么黑屏的，查了很久。`http://127.0.0.1:PORT` 在两侧指同一个东西，文件路径不是。

顺带白送两样：端口绑不上就是单实例锁；推送即时，不用轮询、不用保活心跳。

安全：绑 `127.0.0.1`、配置目录放 token 校验、检查 `Origin`。否则任何网页都能戳用户的键盘。

### 5. 不准把厂商的网页包、固件、反编译产物提进仓库

逆向出协议做互操作是正当的，连厂商代码一起传不是。抓包素材留在本地 `research/`（已 gitignore）。

## 新增一个 Sink（键盘 / 灯 / 其它设备）

1. `internal/device/drivers/<名字>/` 下实现 `device.Sink`，`Caps()` 要诚实填写
2. **同目录放一份 `PROTOCOL.md`**：命令号、报文布局、配置偏移、踩过的坑。
   这是整个项目最值钱的产出，不写不收
3. 配一份 `fake` 回放用例，让没有这台设备的人也能跑测试、CI 也能跑
4. 在 `internal/device/registry.go` 注册
5. 更新 `docs/adding-a-keyboard.md` 里的设备清单

接新设备的常规手段是抓厂商网页配置工具的 HID 流量，流程见 `docs/adding-a-keyboard.md`，
工具是 `tools/hid-sniffer.js`。**运行时一行浏览器代码都不碰** —— 网页只是抓规格的工具。

## 新增一个 Source（软件 / CI / 任何状态来源）

1. `internal/source/` 下实现 `source.Source`，push 型和 poll 型共用这一个接口
2. 事件必须带 `TTL`：来源崩了、hook 没来得及清理时靠它兜底
3. 并发单元（会话 id、任务 id）填进 `Event.Key`，聚合层靠它区分多路
4. 如果是 agent hook，接入脚本放 `hooks/<名字>/`，**必须是一行 `curl` 能搞定的**，
   不许要求用户装 Node / Python 之类的运行时

## 会话记录（这条是给你，也就是 AI 自己的）

每次会话**结束前**必须做两件事，不然下一个会话会把你踩过的坑再踩一遍：

1. 追加 `docs/journal/YYYY-MM-DD.md`：做了什么、为什么这么做、什么没做成、
   有哪个判断后来被推翻
2. 在 `docs/journal/INDEX.md` 加**一行**索引（没有索引，三十个文件之后就没人看了）

规矩：

- **只追加，不改写历史。** 结论错了就新写一条说明它错在哪，不要把旧的删掉 ——
  「我当时为什么判断错」比「正确答案」更有价值
- 有架构取舍的决定写 `docs/decisions/NNNN-slug.md`（ADR 风格，编号永不变更）
- 设备协议细节写对应 driver 目录下的 `PROTOCOL.md`，不要塞进 journal

## 构建与验证

改完至少跑：

```powershell
go build ./...
go vet ./...
go test ./...
```

- 涉及平台分支的改动要交叉编一次：`$env:GOOS="linux"; go build ./...; Remove-Item Env:GOOS`
  （注意：带 cgo 的 HID 包交叉编不过，这是预期的，用 build tag 隔开）
- 前端：`cd frontend; npm run build`（含类型检查）。**`frontend/dist` 是提交进仓库的**，
  Go 编译时把它嵌进二进制。改了 `frontend/src` 必须重新构建，并把新的 dist 和源码放在同一个提交里，
  否则二进制里还是旧界面
- 前端开发：先跑着一个 tally，再 `npm run dev`（端口 3457，`/v1` 转发到 3456）；
  token 写在 `frontend/.env.local` 的 `VITE_TALLY_TOKEN` 里（已忽略，不进仓库）
- 桌面版：`go build -tags production -trimpath -ldflags="-s -w -H windowsgui" -o bin/tally.exe ./cmd/tally`
  （macOS 去掉 `-H windowsgui`）。窗口里显示的就是本地端口上的界面，不用 Wails 的绑定和资源服务
- 动画只在 `internal/render` 里定义一次。界面上的镜像和预览都是后端渲染好的帧，
  **不要在前端再实现一遍转圈或对号**，两边迟早会画得不一样

**没有真设备时用 `fake` sink 开发**，别因为手上没那把键盘就不写测试。

## 代码风格

- Go：`gofmt`；**导出符号都写中文注释，以符号名开头**
- 注释写**为什么**，不复述代码在干嘛。踩过的坑、看起来多余但不能删的代码，
  要把原因写清楚
- 跟着周围代码的命名和写法走，不要顺手大面积重构、改格式、改无关文件
- 不要引入新依赖，除非确实必要并说明理由

## 安全与隐私

- 示例域名一律 `example.com`，公网 IP 用 RFC 5737 文档地址段（`203.0.113.x`）
- 不提交 `config/`、`state/`、`research/`、任何 token 或密钥
- 本地 API 的 token 不准打进日志
- 用户的设备序列号属于可识别信息，诊断信息里要脱敏

## Git 提交

- 提交信息用中文
- 标题写**用户能感知到的现象或改动**，而不是技术动作
- 正文讲清楚：原因是什么、为什么这样修、有什么取舍
- 一个提交做一件事
- 只在用户要求时提交 / 推送；不要改写已推送的历史
