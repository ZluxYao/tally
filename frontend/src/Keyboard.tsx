import { useState } from "react";
import {
  api,
  isMissingEndpoint,
  token,
  type ChatStatus,
  type Diag,
  type KeyboardDevice,
  type KeyboardInfo,
  type KeyboardList,
  type SurfaceInfo,
  type Tier,
} from "./api";
import { Calibrate } from "./Calibrate";
import { KeyboardMap } from "./KeyboardMap";
import { Matrix } from "./Matrix";
import { usePoll } from "./poll";
import { BTN, SELECT, STATE_TEXT, ago } from "./text";

const TIER: Record<Tier, { text: string; tip: string; cls: string }> = {
  native: {
    text: "已适配",
    tip: "tally 直接控制这把键盘",
    cls: "border-emerald-600/40 bg-emerald-50 text-emerald-800",
  },
  generic: {
    text: "通用",
    tip: "通过通用灯光通道控制",
    cls: "border-sky-600/40 bg-sky-50 text-sky-800",
  },
  preview: {
    text: "仅预览",
    tip: "只在界面上预览灯效",
    cls: "border-amber-600/40 bg-amber-50 text-amber-800",
  },
};

const SURFACE_NAME: Record<string, string> = {
  matrix: "点阵屏",
  keys: "按键背光",
  lighting: "整组灯光",
};

// 帧轮询约 14 帧每秒：够看清动画，又不至于让 tally 一直忙着渲染给界面看
const FRAME_MS = 70;
// 键盘信息（连没连上、档位）变得慢，两秒一次
const INFO_MS = 2000;

interface Props {
  diag: Diag | null;
  diagError: Error | null;
  onNotice: (msg: string) => void;
}

export function Keyboard({ diag, diagError, onNotice }: Props) {
  const [info, infoError, setInfo] = usePoll<KeyboardInfo>(
    api.keyboard,
    INFO_MS,
  );
  // 旧版后端没有 /v1/keyboard：退回旧的单块点阵镜像，别白屏
  const legacy = !info && isMissingEndpoint(infoError);
  const [kbFrame] = usePoll(api.keyboardFrame, FRAME_MS, !!info);
  const [oldFrame] = usePoll(api.frame, FRAME_MS, legacy);
  // 插拔键盘要能在列表里看到，所以和键盘信息一个节奏
  const [list, , setList] = usePoll<KeyboardList>(
    api.keyboards,
    INFO_MS,
    !!info,
  );
  // 在看的不是 tally 控制着的那把：平面图只是预览，文案不能再说「已连接」
  const other = !!info?.device && !info.device.held;
  const [calibrating, setCalibrating] = useState(false);
  // 只有键盘上真的会亮的背光才校准得了
  const liveKeys = info?.connected
    ? info.surfaces.find((s) => s.kind === "keys" && s.live)
    : undefined;

  const kind = diag?.state.kind ?? "idle";
  const dev = diag?.device;
  const connected = info?.connected ?? dev?.connected ?? false;
  const setup = new URLSearchParams(location.hash.slice(1));

  return (
    <div className="grid gap-8">
      <header className="flex flex-wrap items-start justify-between gap-x-6 gap-y-3">
        <div className="min-w-0">
          <h1 className="text-3xl leading-tight font-semibold tracking-tight">
            {((other || info?.tier === "generic") && info?.device?.name) ||
              info?.profile.name ||
              (legacy ? "键盘" : "…")}
          </h1>
          <p className="mt-1 flex items-center gap-2 text-sm">
            <span
              className={`size-2 rounded-full ${connected ? "bg-emerald-500" : "bg-line"}`}
              aria-hidden
            />
            {diagError
              ? diagError.message
              : other
                ? `已检测到设备 · 按「${info?.profile.name ?? "通用配列"}」预览`
                : connected
                  ? `已连接${dev?.device_id ? ` · ${dev.device_id}` : ""}`
                  : "没连上。插上后会自动接管。"}
          </p>
        </div>
        {info && <TierBadge tier={info.tier} />}
      </header>

      {info && list?.devices && (
        <DeviceList
          devices={list.devices}
          viewing={info.device?.id ?? ""}
          onView={(k) => {
            setInfo(k);
            api.keyboards().then(setList, () => {});
          }}
          onList={setList}
          onNotice={onNotice}
        />
      )}

      {info && (
        <LiveNote
          info={info}
          reason={
            other
              ? "选中设备后会自动检测灯光协议，接管成功后这里会显示可控制的灯光。"
              : dev?.reason
          }
        />
      )}
      {legacy && (
        <p className="rounded-xl border border-amber-600/30 bg-amber-50 px-4 py-3 text-sm text-amber-900">
          正在运行的 tally
          版本较旧，还不会描述键盘的样子，这里只能显示点阵屏。更新 tally
          后会显示整把键盘。
        </p>
      )}
      {infoError && !legacy && !info && (
        <p className="text-sm text-red-700">{infoError.message}</p>
      )}

      <figure className="m-0">
        {info && calibrating && liveKeys ? (
          <Calibrate
            profile={info.profile}
            count={liveKeys.count ?? 0}
            onNotice={onNotice}
            onDone={(k) => {
              if (k) setInfo(k);
              setCalibrating(false);
            }}
          />
        ) : info ? (
          <KeyboardMap profile={info.profile} frame={kbFrame} />
        ) : legacy ? (
          <div className="glass mx-auto max-w-80 rounded-[2rem] p-[7%]">
            <Matrix
              w={oldFrame?.w ?? 6}
              h={oldFrame?.h ?? 6}
              pix={oldFrame?.pix ?? ""}
              gap={10}
              glow={22}
            />
          </div>
        ) : (
          <div className="kb-plate aspect-[3/1] rounded-[1.4rem]" aria-busy />
        )}
        {info &&
          !calibrating &&
          info.surfaces.some((s) => s.kind === "keys") && (
            <figcaption className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-dim">
              {!info.profile.led_verified && (
                <span>
                  这份键盘文件里的灯位置没在真机上核对过，
                  {liveKeys
                    ? "键盘上的灯效可能串行。"
                    : "预览和实物可能对不上。"}
                </span>
              )}
              {liveKeys && (
                <button
                  type="button"
                  className="underline hover:text-ink"
                  onClick={() => setCalibrating(true)}
                >
                  {info.profile.led_verified ? "重新校准灯位" : "校准灯位"}
                </button>
              )}
            </figcaption>
          )}
      </figure>

      {info &&
        list &&
        (info.profile.kind === "template" || !info.connected) && (
          <ProfilePicker
            list={list}
            current={info.profile.id}
            remembered={!!info.device}
            onPicked={setInfo}
            onNotice={onNotice}
          />
        )}

      <section aria-live="polite">
        <h2 className="text-4xl leading-none font-semibold tracking-tight">
          {diag?.state.unread
            ? diag.state.outstanding
              ? "部分任务已完成"
              : "任务已完成"
            : (STATE_TEXT[kind] ?? kind)}
        </h2>
        <p className="mt-2 text-dim">
          {diag?.state.unread
            ? `${diag.state.unread} 个完成的对话待查看，切回对应对话即可清除提醒。`
            : kind === "idle"
              ? "没有软件在报状态，灯是灭的。"
              : `已经持续 ${ago(diag?.state.since)}`}
        </p>
        {dev?.warning && (
          <p className="mt-2 text-sm text-amber-700">{dev.warning}</p>
        )}
        {setup.has("codexError") && (
          <p className="mt-2 text-sm text-red-700">
            Codex 自动接入失败。{setup.get("codexError")}
          </p>
        )}
        {!diag?.chatgpt &&
          setup.get("codex") === "ready" &&
          diag &&
          !diag.sources.codex && (
            <p className="mt-2 text-sm text-dim">
              已配置 Codex，等待首次上报。首次使用请在终端运行 codex，输入
              /hooks，信任 tally 的 5 条命令后新开一个本地对话。
            </p>
          )}
        {token === "" && (
          <p className="mt-2 text-sm text-red-700">
            开发模式下没有 token，在 frontend/.env.local 里写 VITE_TALLY_TOKEN。
          </p>
        )}
      </section>

      <div className="grid gap-4 sm:grid-cols-2">
        <Brightness onNotice={onNotice} />
        {diag?.chatgpt && <ChatLink app="chatgpt" status={diag.chatgpt} />}
        {diag?.claude && <ChatLink app="claude" status={diag.claude} />}
      </div>
    </div>
  );
}

function TierBadge({ tier }: { tier: Tier }) {
  const t = TIER[tier] ?? TIER.preview;
  return (
    <span
      className={`rounded-full border px-3 py-1 text-sm font-medium ${t.cls}`}
      title={t.tip}
    >
      {t.text}
    </span>
  );
}

/** 每个面亮不亮写清楚：拼出平面图不等于灯能亮，这一点不能让用户自己猜。 */
function LiveNote({ info, reason }: { info: KeyboardInfo; reason?: string }) {
  const nothingLive =
    info.tier === "preview" ||
    !info.connected ||
    !info.surfaces.some((s) => s.live);
  const why = !info.connected
    ? (reason ?? "键盘没连上。")
    : info.tier === "preview"
      ? (reason ?? "tally 还不会控制这把键盘的灯。")
      : (reason ?? "");
  return (
    <div className="grid gap-2">
      {nothingLive && (
        <p className="rounded-xl border border-amber-600/30 bg-amber-50 px-4 py-3 text-sm text-amber-900">
          <strong className="font-semibold">
            界面上能看灯效，键盘本身不会亮。
          </strong>
          {why && <> 原因：{why}</>}
        </p>
      )}
      {info.surfaces.length > 0 && (
        <ul
          className="flex flex-wrap gap-2 text-sm"
          aria-label="各部分是否真的会亮"
        >
          {info.surfaces.map((s) => (
            <SurfaceChip key={s.id} s={s} live={s.live && info.connected} />
          ))}
        </ul>
      )}
    </div>
  );
}

function SurfaceChip({ s, live }: { s: SurfaceInfo; live: boolean }) {
  const size = s.kind === "lighting" ? "VIA · 统一变色" : s.kind === "matrix" ? `${s.w}×${s.h}` : `${s.count} 颗灯`;
  return (
    <li className="flex items-center gap-2 rounded-full border border-line bg-white px-3 py-1">
      {/* 实心点 = 键盘上真的亮，空心圈 = 只在界面上看；文字也写明，不只靠颜色 */}
      <span
        className={`size-2 rounded-full ${live ? "bg-emerald-500" : "border border-dim"}`}
        aria-hidden
      />
      <span>{SURFACE_NAME[s.kind] ?? s.id}</span>
      <span className="text-dim">
        {size} · {live ? "键盘上会亮" : "仅预览"}
      </span>
    </li>
  );
}

/**
 * 已连接的键盘。只有一把时也显示：以前只有一把就整个藏起来，
 * 结果用户以为设备列表根本没做，也看不出 tally 现在控制的是哪一把。
 */
function DeviceList({
  devices,
  viewing,
  onView,
  onList,
  onNotice,
}: {
  devices: KeyboardDevice[];
  viewing: string;
  onView: (k: KeyboardInfo) => void;
  onList: (l: KeyboardList) => void;
  onNotice: (m: string) => void;
}) {
  const [busy, setBusy] = useState(false);
  const shown = devices.filter((d) => !d.hidden);
  const hidden = devices.filter((d) => d.hidden);
  if (devices.length === 0) return null;
  const run = async (fn: () => Promise<void>) => {
    setBusy(true);
    try {
      await fn();
      onNotice("");
    } catch (e) {
      onNotice((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const view = (id: string) =>
    run(async () => onView(await api.viewKeyboard(id)));
  const hide = (id: string, h: boolean) =>
    run(async () => {
      onList(await api.hideKeyboard(id, h));
      // 藏掉的可能正是在看的那把，键盘信息跟着重取
      onView(await api.keyboard());
    });
  const label = (d: KeyboardDevice) => d.name || `未命名设备 ${d.id}`;
  return (
    <section aria-label="已连接的键盘" className="grid gap-2">
      <h2 className="text-sm font-semibold">
        设备 <span className="font-normal text-dim">· 插着 {shown.length} 把</span>
      </h2>
      <ul className="flex flex-wrap gap-2">
        {shown.map((d) => {
          const on = d.id === viewing;
          return (
            <li
              key={d.id}
              className={`flex items-stretch overflow-hidden rounded-xl border bg-white ${on ? "border-ink" : "border-line"}`}
            >
              <button
                type="button"
                disabled={busy}
                aria-pressed={on}
                onClick={() => view(d.id)}
                className="grid gap-0.5 px-3 py-2 text-left text-sm hover:bg-plate disabled:opacity-60"
              >
                <span className="font-medium">{label(d)}</span>
                <span className="text-xs text-dim">
                  {d.held ? "tally 控制中" : on ? "仅预览" : "选中检测"} ·{" "}
                  {d.adapted
                    ? d.profile
                    : d.profile
                      ? `通用 · ${d.profile}`
                      : "通用 · 还没选配列"}
                </span>
              </button>
              {!d.held && (
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => hide(d.id, true)}
                  title="这不是键盘，从列表里藏掉"
                  aria-label={`把 ${label(d)} 从列表里藏掉`}
                  className="border-l border-line px-2 text-dim hover:bg-plate hover:text-ink disabled:opacity-60"
                >
                  ×
                </button>
              )}
            </li>
          );
        })}
      </ul>
      {hidden.length > 0 && (
        <p className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-dim">
          <span>已藏掉：</span>
          {hidden.map((d) => (
            <button
              key={d.id}
              type="button"
              disabled={busy}
              onClick={() => hide(d.id, false)}
              className="underline hover:text-ink"
              title="放回列表"
            >
              {label(d)}
            </button>
          ))}
        </p>
      )}
      {shown.some((d) => !d.held) && (
        <p className="text-xs text-dim">
          鼠标接收器有时也会被当成键盘列出来，点 × 藏掉就行。
        </p>
      )}
    </section>
  );
}

function ProfilePicker({
  list,
  current,
  remembered,
  onPicked,
  onNotice,
}: {
  list: KeyboardList;
  current: string;
  /** 选择会记在这把键盘名下 */
  remembered: boolean;
  onPicked: (k: KeyboardInfo) => void;
  onNotice: (m: string) => void;
}) {
  const [busy, setBusy] = useState(false);
  if (list.profiles.length === 0) return null;
  const pick = async (id: string) => {
    setBusy(true);
    try {
      onPicked(await api.selectKeyboard(id));
      onNotice("");
    } catch (e) {
      onNotice((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const devices = list.profiles.filter((p) => p.kind === "device");
  const templates = list.profiles.filter((p) => p.kind !== "device");
  return (
    <section className="flex flex-wrap items-center gap-3 rounded-2xl bg-plate p-4 text-sm">
      <label htmlFor="profile" className="font-medium">
        配列
      </label>
      <select
        id="profile"
        className={SELECT}
        disabled={busy}
        value={current}
        onChange={(e) => pick(e.target.value)}
      >
        {devices.length > 0 && (
          <optgroup label="适配过的键盘">
            {devices.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
          </optgroup>
        )}
        {templates.length > 0 && (
          <optgroup label="通用配列">
            {templates.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
          </optgroup>
        )}
      </select>
      <span className="text-dim">
        没认出这把键盘，选一个长得最像的，就能在上面预览灯效。
        {remembered && "选过一次会记住，下次插上自动用。"}
      </span>
    </section>
  );
}

function Brightness({ onNotice }: { onNotice: (msg: string) => void }) {
  const [value, setValue] = useState<number | null>(null);
  const [loaded] = usePoll(api.settings, 60000);
  const shown = value ?? loaded?.brightness ?? null;
  const save = (v: number) =>
    api.saveSettings(v).then(
      (s) => onNotice(s.warning ?? ""),
      (e: Error) => onNotice(e.message),
    );
  return (
    <section className="rounded-2xl bg-plate p-4">
      <h3 className="text-sm font-medium">亮度</h3>
      <div className="mt-3 flex items-center gap-4">
        <input
          type="range"
          min={1}
          max={100}
          aria-label="亮度"
          className="flex-1"
          disabled={shown === null}
          value={shown ?? 75}
          onChange={(e) => setValue(Number(e.target.value))}
          onPointerUp={(e) => save(Number(e.currentTarget.value))}
          onKeyUp={(e) => save(Number(e.currentTarget.value))}
        />
        <span className="w-10 text-right tabular-nums">{shown ?? "–"}</span>
      </div>
    </section>
  );
}

function ChatLink({
  app,
  status,
}: {
  app: "chatgpt" | "claude";
  status: ChatStatus;
}) {
  const name = app === "claude" ? "Claude" : "ChatGPT";
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const change = async (enabled: boolean) => {
    setPending(true);
    setError("");
    try {
      await api.desktopChat(app, enabled);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setPending(false);
    }
  };
  const enabled = status !== "off";
  return (
    <section
      className="rounded-2xl bg-plate p-4 text-sm"
      aria-label={`${name} 桌面联动`}
    >
      <div className="flex items-center justify-between gap-3">
        <h3 className="font-medium">{name} 桌面联动</h3>
        <button
          disabled={pending}
          onClick={() => change(!enabled)}
          className={BTN}
        >
          {enabled ? "关闭" : "开启"}
        </button>
      </div>
      <p className="mt-2 text-dim" role="status">
        {
          {
            off:
              app === "claude"
                ? "让键盘跟随 Claude 桌面窗口里的对话。"
                : "让键盘跟随 Mac 桌面窗口里的普通聊天和 Codex 对话。",
            permission:
              "请在系统设置 → 隐私与安全性 → 辅助功能里允许 tally，允许后会自动连接。",
            waiting: `联动已开启，等待 ${name} 窗口显示对话输入框。`,
            watching: `联动已开启，正在跟随 ${name} 窗口里的对话。`,
          }[status]
        }
      </p>
      {error && (
        <p role="alert" className="mt-2 text-red-700">
          {error}
        </p>
      )}
    </section>
  );
}
