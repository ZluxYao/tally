import { useEffect, useRef, useState } from "react";
import {
  api,
  type KeyboardInfo,
  type KeysLook,
  type LooksBody,
  type LooksDoc,
  type MatrixLook,
  type Scene,
} from "./api";
import { Library, NameInput, copyName, newId } from "./Library";
import { FrameCode } from "./FrameCode";
import { KeysCode } from "./KeysCode";
import { FrameEditor, blankFrame } from "./FrameEditor";
import { DemoButton, KbPreview, MatrixPreview } from "./Preview";
import { BTN, EFFECT_TEXT, SELECT } from "./text";

type Tab = "scenes" | "matrix" | "keys";

interface Props {
  doc: LooksDoc | null;
  notice: string;
  onSave: (next: LooksBody) => void;
  onError: (msg: string) => void;
}

const body = (d: LooksDoc): LooksBody => ({
  matrix: d.matrix,
  keys: d.keys,
  scenes: d.scenes,
  events: d.events,
  idle: d.idle ?? "",
});

/** 列表里名字前面的色块。不放动画预览：一屏十几个各自轮播太吃性能，预览只在右边放一份。 */
function Swatch({ effect, color }: { effect?: string; color?: string }) {
  const bg =
    !effect || effect === "off"
      ? "transparent"
      : effect === "rainbow"
        ? "linear-gradient(90deg,#f44,#fc3,#3c6,#39f,#a5f)"
        : effect === "follow"
          ? "repeating-linear-gradient(45deg,#9aa1ad 0 3px,#fff 3px 6px)"
          : (color ?? "transparent");
  return (
    <span
      aria-hidden
      className="size-4 shrink-0 rounded-full border border-line"
      style={{ background: bg }}
    />
  );
}

/**
 * 拖颜色、滑块、在画板上连着画时每一下都会触发 change：先改本地，停手 250ms 后再保存。
 * 编辑区关掉（换了一项、切了页）时还没存的那一份要立刻存掉，不然最后几笔就丢了。
 */
function useDebounced<T>(save: (v: T) => void) {
  const timer = useRef(0);
  const pending = useRef<{ v: T } | null>(null);
  const latest = useRef(save);
  latest.current = save;
  const flush = () => {
    clearTimeout(timer.current);
    const p = pending.current;
    pending.current = null;
    if (p) latest.current(p.v);
  };
  useEffect(() => flush, []);
  return (v: T) => {
    clearTimeout(timer.current);
    pending.current = { v };
    timer.current = window.setTimeout(flush, 250);
  };
}

/** 灯效页：三个库（场景 / 点阵效果 / 背光效果），左边列表，右边编辑选中的那一项。 */
export function Effects({ doc, notice, onSave, onError }: Props) {
  const [tab, setTab] = useState<Tab>("scenes");
  const [sel, setSel] = useState<Record<Tab, string>>({
    scenes: "",
    matrix: "",
    keys: "",
  });
  // 界面正在看的那把键盘：决定显示哪几个库，也是整键盘预览的底图
  const [info, setInfo] = useState<KeyboardInfo | null>(null);
  useEffect(() => {
    api.keyboard().then(setInfo, () => {});
  }, []);
  // 读不到键盘信息时两种面都显示，宁可多不要少
  const hasMatrix = !info || info.surfaces.some((s) => s.kind === "matrix");
  const hasKeys = !info || info.surfaces.some((s) => s.kind === "keys" || s.kind === "lighting");
  const profile = info?.profile ?? null;

  const tabs: { id: Tab; name: string }[] = [
    { id: "scenes", name: "场景" },
    ...(hasMatrix ? [{ id: "matrix" as const, name: "点阵效果" }] : []),
    ...(hasKeys ? [{ id: "keys" as const, name: "背光效果" }] : []),
  ];
  const cur = tabs.some((t) => t.id === tab) ? tab : "scenes";

  if (!doc) {
    return (
      <div>
        <h2 className="text-lg font-semibold">灯效</h2>
        {notice && (
          <p role="alert" className="mt-2 text-sm text-red-700">
            {notice}
          </p>
        )}
        <p className="mt-6 text-dim">正在读取灯效…</p>
      </div>
    );
  }

  const save = (patch: Partial<LooksBody>) =>
    onSave({ ...body(doc), ...patch });
  const pick = (id: string) => setSel({ ...sel, [cur]: id });
  const selected = (list: { id: string }[]) =>
    list.some((i) => i.id === sel[cur]) ? sel[cur] : (list[0]?.id ?? "");

  const eventUsers = (sceneId: string) => [
    ...doc.events.flatMap((e, i) =>
      e.scene === sceneId ? [`事件第 ${i + 1} 条`] : [],
    ),
    ...(doc.idle === sceneId ? ["默认场景"] : []),
  ];
  const sceneUsers = (key: "matrix" | "keys", id: string) =>
    doc.scenes.filter((s) => s[key] === id).map((s) => `场景「${s.name}」`);

  return (
    <div>
      <h2 className="text-lg font-semibold">灯效</h2>
      <p className="mt-1 text-sm text-dim">
        点阵效果和背光效果各自攒成库，场景把两者配成一对；「事件」页决定什么时候亮哪个场景。
      </p>
      <div
        role="tablist"
        aria-label="灯效库"
        className="mt-4 inline-flex gap-1 rounded-xl bg-plate p-1"
      >
        {tabs.map((t) => (
          <button
            key={t.id}
            role="tab"
            aria-selected={cur === t.id}
            onClick={() => setTab(t.id)}
            className={`rounded-lg px-3 py-1.5 text-sm ${cur === t.id ? "bg-white font-semibold shadow-sm" : "text-dim hover:text-ink"}`}
          >
            {t.name}
          </button>
        ))}
      </div>
      {notice && (
        <p role="alert" className="mt-3 text-sm text-red-700">
          {notice}
        </p>
      )}

      {cur === "scenes" && (
        <label className="mt-4 flex flex-wrap items-center gap-3 rounded-2xl bg-plate p-4 text-sm">
          <span className="font-semibold">默认场景</span>
          <select
            className={SELECT}
            aria-label="默认场景"
            value={doc.idle ?? ""}
            onChange={(e) => save({ idle: e.target.value })}
          >
            <option value="">不设置</option>
            {doc.scenes.map((s) => (
              <option key={s.id} value={s.id}>
                {s.name}
              </option>
            ))}
          </select>
          <span className="text-dim">
            {doc.idle
              ? "什么都没触发时显示这个场景。"
              : "什么都没触发时点阵屏熄灭，按键背光用键盘自带的灯效（比如你在键盘上设的单点亮）。"}
          </span>
        </label>
      )}

      <div className="mt-5 grid gap-5 lg:grid-cols-[minmax(0,18rem)_minmax(0,1fr)]">
        {cur === "matrix" &&
          (() => {
            const id = selected(doc.matrix);
            const item = doc.matrix.find((m) => m.id === id);
            return (
              <>
                <Library<MatrixLook>
                  label="点阵效果"
                  items={doc.matrix}
                  selected={id}
                  onSelect={pick}
                  thumb={(m) => <Swatch effect={m.effect} color={m.color} />}
                  sub={(m) =>
                    m.effect === "frames"
                      ? `${m.frames?.length ?? 0} 帧`
                      : (EFFECT_TEXT[m.effect] ?? m.effect)
                  }
                  usedBy={(m) => sceneUsers("matrix", m.id)}
                  onNew={() => {
                    const m: MatrixLook = {
                      id: newId("m", doc.matrix),
                      name: "新的点阵效果",
                      effect: "frames",
                      color: "#008cff",
                      frames: [blankFrame(doc.grid)],
                      frame_ms: 100,
                    };
                    save({ matrix: [...doc.matrix, m] });
                    pick(m.id);
                  }}
                  onCopy={(m) => {
                    const c = {
                      ...m,
                      id: newId("m", doc.matrix),
                      name: copyName(m.name, doc.matrix),
                    };
                    save({ matrix: [...doc.matrix, c] });
                    pick(c.id);
                  }}
                  onDelete={(m) =>
                    save({ matrix: doc.matrix.filter((x) => x.id !== m.id) })
                  }
                />
                {item && (
                  <MatrixEditor
                    key={item.id}
                    item={item}
                    doc={doc}
                    onChange={(n) =>
                      save({
                        matrix: doc.matrix.map((x) => (x.id === n.id ? n : x)),
                      })
                    }
                    onError={onError}
                  />
                )}
              </>
            );
          })()}

        {cur === "keys" &&
          (() => {
            const id = selected(doc.keys);
            const item = doc.keys.find((k) => k.id === id);
            return (
              <>
                <Library<KeysLook>
                  label="背光效果"
                  items={doc.keys}
                  selected={id}
                  onSelect={pick}
                  thumb={(k) => <Swatch effect={k.effect} color={k.color} />}
                  sub={(k) => EFFECT_TEXT[k.effect] ?? k.effect}
                  usedBy={(k) => sceneUsers("keys", k.id)}
                  onNew={() => {
                    const k: KeysLook = {
                      id: newId("k", doc.keys),
                      name: "新的背光效果",
                      effect: doc.keys_effects[0] ?? "sweep",
                      color: "#008cff",
                    };
                    save({ keys: [...doc.keys, k] });
                    pick(k.id);
                  }}
                  onCopy={(k) => {
                    const c = {
                      ...k,
                      id: newId("k", doc.keys),
                      name: copyName(k.name, doc.keys),
                    };
                    save({ keys: [...doc.keys, c] });
                    pick(c.id);
                  }}
                  onDelete={(k) =>
                    save({ keys: doc.keys.filter((x) => x.id !== k.id) })
                  }
                />
                {item && (
                  <KeysEditor
                    key={item.id}
                    item={item}
                    doc={doc}
                    profile={profile}
                    onChange={(n) =>
                      save({
                        keys: doc.keys.map((x) => (x.id === n.id ? n : x)),
                      })
                    }
                    onError={onError}
                  />
                )}
              </>
            );
          })()}

        {cur === "scenes" &&
          (() => {
            const id = selected(doc.scenes);
            const item = doc.scenes.find((s) => s.id === id);
            const look = (s: Scene) => ({
              matrix:
                (hasMatrix && doc.matrix.find((m) => m.id === s.matrix)) ||
                null,
              keys: (hasKeys && doc.keys.find((k) => k.id === s.keys)) || null,
            });
            return (
              <>
                <Library<Scene>
                  label="场景"
                  items={doc.scenes}
                  selected={id}
                  onSelect={pick}
                  thumb={(s) => {
                    const l = look(s);
                    return (
                      <span className="flex shrink-0 gap-1">
                        {hasMatrix && (
                          <Swatch
                            effect={l.matrix?.effect}
                            color={l.matrix?.color}
                          />
                        )}
                        {hasKeys && (
                          <Swatch
                            effect={l.keys?.effect}
                            color={l.keys?.color}
                          />
                        )}
                      </span>
                    );
                  }}
                  sub={(s) =>
                    (doc.idle === s.id ? "默认 · " : "") +
                    [
                      hasMatrix &&
                        (doc.matrix.find((m) => m.id === s.matrix)?.name ??
                          "点阵熄灭"),
                      hasKeys &&
                        (doc.keys.find((k) => k.id === s.keys)?.name ??
                          "背光用键盘自带"),
                    ]
                      .filter(Boolean)
                      .join(" + ")
                  }
                  usedBy={(s) => eventUsers(s.id)}
                  onNew={() => {
                    const s: Scene = {
                      id: newId("s", doc.scenes),
                      name: "新的场景",
                      matrix: doc.matrix[0]?.id ?? "",
                      keys: doc.keys[0]?.id ?? "",
                    };
                    save({ scenes: [...doc.scenes, s] });
                    pick(s.id);
                  }}
                  onCopy={(s) => {
                    const c = {
                      ...s,
                      id: newId("s", doc.scenes),
                      name: copyName(s.name, doc.scenes),
                    };
                    save({ scenes: [...doc.scenes, c] });
                    pick(c.id);
                  }}
                  onDelete={(s) =>
                    save({ scenes: doc.scenes.filter((x) => x.id !== s.id) })
                  }
                />
                {item && (
                  <section
                    className="rounded-2xl bg-plate p-5"
                    aria-label={`场景「${item.name}」的设置`}
                  >
                    <div className="grid gap-4">
                      <NameInput
                        value={item.name}
                        onCommit={(name) =>
                          save({
                            scenes: doc.scenes.map((x) =>
                              x.id === item.id ? { ...item, name } : x,
                            ),
                          })
                        }
                      />
                      <div className="flex flex-wrap gap-4">
                        {hasMatrix && (
                          <label className="grid gap-1 text-sm">
                            <span className="text-dim">点阵屏</span>
                            <select
                              className={SELECT}
                              value={item.matrix}
                              onChange={(e) =>
                                save({
                                  scenes: doc.scenes.map((x) =>
                                    x.id === item.id
                                      ? { ...item, matrix: e.target.value }
                                      : x,
                                  ),
                                })
                              }
                            >
                              <option value="">熄灭</option>
                              {doc.matrix.map((m) => (
                                <option key={m.id} value={m.id}>
                                  {m.name}
                                </option>
                              ))}
                            </select>
                          </label>
                        )}
                        {hasKeys && (
                          <label className="grid gap-1 text-sm">
                            <span className="text-dim">按键背光</span>
                            <select
                              className={SELECT}
                              value={item.keys}
                              onChange={(e) =>
                                save({
                                  scenes: doc.scenes.map((x) =>
                                    x.id === item.id
                                      ? { ...item, keys: e.target.value }
                                      : x,
                                  ),
                                })
                              }
                            >
                              <option value="">键盘自带的灯效</option>
                              {doc.keys.map((k) => (
                                <option key={k.id} value={k.id}>
                                  {k.name}
                                </option>
                              ))}
                            </select>
                          </label>
                        )}
                      </div>
                      <KbPreview profile={profile} {...look(item)} big />
                      <div className="flex flex-wrap items-center gap-3">
                        <DemoButton
                          target={{ scene: item.id }}
                          onError={onError}
                        />
                        <label className="flex items-center gap-2 text-sm">
                          <input
                            type="checkbox"
                            checked={doc.idle === item.id}
                            onChange={(e) =>
                              save({ idle: e.target.checked ? item.id : "" })
                            }
                          />
                          设为默认场景（什么都没触发时显示）
                        </label>
                        <span className="text-xs text-dim">
                          预览 · 和键盘上画的是同一份
                        </span>
                      </div>
                    </div>
                  </section>
                )}
              </>
            );
          })()}
      </div>
    </div>
  );
}

/** 颜色 + 周期两个控件，点阵和背光编辑器共用。拖动时只改本地，停手再保存。 */
function ColorPeriod(p: {
  color: string;
  period: number;
  showColor: boolean;
  showPeriod: boolean;
  /** 速度那一栏叫什么，不给就是「一圈多久」 */
  periodLabel?: string;
  onColor: (c: string) => void;
  onPeriod: (v: number) => void;
}) {
  return (
    <>
      {p.showColor && (
        <label className="flex items-center gap-3 text-sm">
          <span className="w-12 text-dim">颜色</span>
          <input
            type="color"
            className="size-9 cursor-pointer rounded-lg border border-line bg-white p-0.5"
            value={p.color}
            onChange={(e) => p.onColor(e.target.value)}
          />
          <span className="font-mono text-xs text-dim">{p.color}</span>
        </label>
      )}
      {p.showPeriod && (
        <label className="grid gap-1 text-sm">
          <span className="flex justify-between text-dim">
            <span>{p.periodLabel ?? "一圈多久"}</span>
            <span className="tabular-nums">
              {p.period
                ? `${(p.period / 1000).toFixed(1)} 秒`
                : p.periodLabel
                  ? "默认"
                  : "默认速度"}
            </span>
          </span>
          <input
            type="range"
            min={0}
            max={6000}
            step={100}
            value={p.period}
            onChange={(e) => p.onPeriod(Number(e.target.value))}
          />
        </label>
      )}
    </>
  );
}

function MatrixEditor(p: {
  item: MatrixLook;
  doc: LooksDoc;
  onChange: (m: MatrixLook) => void;
  onError: (msg: string) => void;
}) {
  const { doc } = p;
  // 编辑中的这一份以本地为准：在画板上连着画时，等后端存完再回来的那份总是慢一拍，
  // 拿它盖本地会把刚画的几格吃掉。换一项时组件按 id 重建，不用从 props 同步。
  const [draft, setDraft] = useState(p.item);
  const live = useRef(draft);
  const later = useDebounced(p.onChange);
  const change = (patch: Partial<MatrixLook>) => {
    const next = { ...live.current, ...patch };
    live.current = next;
    setDraft(next);
    later(next);
  };
  const preset = doc.matrix_presets?.[draft.id];
  const templates = doc.matrix_templates ?? [];
  // 套模板、恢复预设只换动画本身，名字留着；模板连颜色也留着
  const shape = (e: MatrixLook | LooksDoc["matrix_templates"][0]["effect"]) => ({
    effect: e.effect,
    frames: e.frames,
    frame_ms: e.frame_ms,
    once: e.once,
    period_ms: e.period_ms,
  });
  const isFrames = draft.effect === "frames";

  return (
    <section
      className="rounded-2xl bg-plate p-5"
      aria-label={`点阵效果「${draft.name}」的设置`}
    >
      <div className="flex flex-wrap items-start gap-6">
        <div className="grid w-full max-w-64 justify-items-center gap-2">
          <MatrixPreview effect={draft} big />
          <span className="text-xs text-dim">预览 · 和键盘上画的是同一份</span>
        </div>
        <div className="grid min-w-56 flex-1 content-start gap-4">
          <NameInput value={draft.name} onCommit={(name) => change({ name })} />
          <label className="flex items-center gap-3 text-sm">
            <span className="w-12 text-dim">颜色</span>
            <input
              type="color"
              className="size-9 cursor-pointer rounded-lg border border-line bg-white p-0.5"
              value={draft.color}
              onChange={(e) => change({ color: e.target.value })}
            />
            <span className="font-mono text-xs text-dim">{draft.color}</span>
          </label>
          <label className="grid gap-1 text-sm">
            <span className="text-dim">换成一个现成的动画</span>
            <select
              className={SELECT}
              value=""
              onChange={(e) => {
                const t = templates.find((x) => x.name === e.target.value);
                if (t) change(shape(t.effect));
              }}
            >
              <option value="">挑一个当起点，之后随便改…</option>
              {templates.map((t) => (
                <option key={t.name} value={t.name}>
                  {t.name}
                </option>
              ))}
            </select>
          </label>
          <div className="flex flex-wrap gap-2">
            <DemoButton target={{ matrix: draft.id }} onError={p.onError} />
            {preset && (
              <button
                className={BTN}
                onClick={() => change({ ...shape(preset), color: preset.color })}
              >
                恢复预设
              </button>
            )}
          </div>
        </div>
      </div>
      <div className="mt-6 border-t border-line pt-5">
        {isFrames ? (
          <FrameEditor
            grid={doc.grid}
            color={draft.color}
            frames={draft.frames?.length ? draft.frames : [blankFrame(doc.grid)]}
            frameMs={draft.frame_ms || 100}
            once={!!draft.once}
            onChange={change}
          />
        ) : (
          <p className="text-sm text-dim">
            进度条画多长取决于任务当时的进度，所以它没有帧可以画，只能改颜色。
            想自己画的话，从上面挑一个现成的动画换掉它。
          </p>
        )}
      </div>
      <FrameCode item={draft} onApply={change} />
    </section>
  );
}

// 切到「自己选键」时先点亮这几个键当起点，空着的话后端不收，用户也不知道从哪下手
const PICK_START = ["w", "a", "s", "d"];

// 这几种背光效果自己决定颜色（彩虹、跟随点阵）或者干脆不亮，颜色选了也没用
const NO_COLOR = new Set(["rainbow", "follow", "off"]);

// 按位置算的效果可以反过来走；其中这几个还能调宽度
const REVERSE_TEXT: Record<string, string> = {
  sweep: "从右往左",
  fill: "从右边铺过来",
  burst: "从两边往中间收",
  wave: "反方向",
  rainbow: "反方向",
};
const WIDTH_TEXT: Record<string, string> = {
  sweep: "光头多宽",
  wave: "一个波多宽",
  rainbow: "一轮颜色多宽",
};

function KeysEditor(p: {
  item: KeysLook;
  doc: LooksDoc;
  profile: KeyboardInfo["profile"] | null;
  onChange: (k: KeysLook) => void;
  onError: (msg: string) => void;
}) {
  const { item, doc } = p;
  const [color, setColor] = useState(item.color);
  useEffect(() => setColor(item.color), [item.color]);
  const [period, setPeriod] = useState(item.period_ms ?? 0);
  useEffect(() => setPeriod(item.period_ms ?? 0), [item.period_ms]);
  const [width, setWidth] = useState(item.width ?? 0);
  useEffect(() => setWidth(item.width ?? 0), [item.width]);
  const [stepMs, setStepMs] = useState(item.frame_ms || 300);
  useEffect(() => setStepMs(item.frame_ms || 300), [item.frame_ms]);
  const [at, setAt] = useState(0);
  const later = useDebounced(p.onChange);
  const local: KeysLook = {
    ...item,
    color,
    period_ms: period || undefined,
    width: width || undefined,
    frame_ms: item.effect === "pick" ? stepMs : undefined,
  };
  // follow 跟的是所在场景的点阵效果；单独预览时没有场景，借库里第一个点阵效果看个样子
  const follow = item.effect === "follow";
  const borrowed = follow ? (doc.matrix[0] ?? null) : null;
  const picking = item.effect === "pick";
  const reacting = item.effect === "react";
  const [reactiveReason, setReactiveReason] = useState("");
  useEffect(() => {
    let alive = true;
    setReactiveReason("");
    if (reacting) {
      api.keys().then(
        ({ live }) => {
          if (alive && live.backlight_supported === false) {
            setReactiveReason(live.reason ?? "当前系统无法监听背光按键。");
          }
        },
        () => {},
      );
    }
    return () => {
      alive = false;
    };
  }, [reacting]);
  const steps = item.steps?.length ? item.steps : [[]];
  const cur = Math.min(at, steps.length - 1);
  const lit = steps[cur];

  const pickEffect = (effect: string) => {
    // 换效果时只带走颜色和速度：选的键、方向、宽度都是上一个效果的东西
    const next: KeysLook = {
      id: item.id,
      name: item.name,
      effect,
      color,
      period_ms: item.period_ms,
    };
    if (effect === "pick") {
      const ids = p.profile?.keys.map((k) => k.id) ?? [];
      const start = PICK_START.filter((id) => ids.includes(id));
      next.steps = [start.length ? start : ids.length ? ids.slice(0, 1) : PICK_START];
      next.frame_ms = 300;
      next.period_ms = undefined;
    }
    setAt(0);
    p.onChange(next);
  };
  // 某一步可以一个键都不亮（用来做闪烁），但不能每一步都空：全空的话用「不显示」
  const setSteps = (next: string[][], sel = cur) => {
    if (next.every((s) => s.length === 0)) return;
    setAt(Math.max(0, Math.min(sel, next.length - 1)));
    p.onChange({ ...local, steps: next });
  };
  const toggle = (id: string) =>
    setSteps(
      steps.map((s, k) =>
        k !== cur ? s : s.includes(id) ? s.filter((x) => x !== id) : [...s, id],
      ),
    );
  const insert = (s: string[]) =>
    setSteps([...steps.slice(0, cur + 1), s, ...steps.slice(cur + 1)], cur + 1);

  return (
    <section
      className="rounded-2xl bg-plate p-5"
      aria-label={`背光效果「${item.name}」的设置`}
    >
      <div className="grid gap-4">
        <NameInput
          value={item.name}
          onCommit={(name) => p.onChange({ ...local, name })}
        />
        <div className="flex flex-wrap items-end gap-x-6 gap-y-4">
          <label className="grid gap-1 text-sm">
            <span className="text-dim">效果</span>
            <select
              className={SELECT}
              value={item.effect}
              onChange={(e) => pickEffect(e.target.value)}
            >
              {doc.keys_effects.map((e) => (
                <option key={e} value={e}>
                  {EFFECT_TEXT[e] ?? e}
                </option>
              ))}
            </select>
          </label>
          <div className="grid min-w-56 flex-1 gap-4">
            <ColorPeriod
              color={color}
              period={period}
              showColor={!NO_COLOR.has(item.effect)}
              showPeriod={
                item.effect !== "off" &&
                item.effect !== "solid" &&
                !follow &&
                !picking
              }
              periodLabel={reacting ? "松开后多久暗下去" : undefined}
              onColor={(c) => {
                setColor(c);
                later({ ...local, color: c });
              }}
              onPeriod={(v) => {
                setPeriod(v);
                later({ ...local, period_ms: v || undefined });
              }}
            />
            {WIDTH_TEXT[item.effect] && (
              <label className="grid gap-1 text-sm">
                <span className="flex justify-between text-dim">
                  <span>{WIDTH_TEXT[item.effect]}</span>
                  <span className="tabular-nums">
                    {width ? `整板的 ${Math.round(width * 100)}%` : "默认"}
                  </span>
                </span>
                <input
                  type="range"
                  min={0}
                  max={1}
                  step={0.05}
                  value={width}
                  onChange={(e) => {
                    const v = Number(e.target.value);
                    setWidth(v);
                    later({ ...local, width: v || undefined });
                  }}
                />
              </label>
            )}
            {REVERSE_TEXT[item.effect] && (
              <label className="flex items-center gap-2 text-sm">
                <input
                  type="checkbox"
                  checked={!!item.reverse}
                  onChange={(e) =>
                    p.onChange({ ...local, reverse: e.target.checked || undefined })
                  }
                />
                {REVERSE_TEXT[item.effect]}
              </label>
            )}
          </div>
        </div>
        {follow && (
          <p className="text-sm text-dim">
            跟随点阵：把所在场景的点阵效果按按键的位置铺到整把键盘上。
            {borrowed
              ? `这里先借「${borrowed.name}」预览。`
              : "点阵效果库是空的，预览不出来。"}
          </p>
        )}
        {reacting && (
          <p className="text-sm text-dim">
            按下才亮：哪个键按下去哪个键亮，松开就暗下去。下面的预览是一段演示（没有手指可跟）；
            放到键盘上以后跟着你真实的按键走。tally 只在这个效果正在显示时才看按键，
            只记「现在按着没有」，不保存、不记录你敲了什么。支持 Windows 和 macOS。
            macOS 需要在系统设置的「隐私与安全性 → 输入监控」中授权，授权后重启 tally。
          </p>
        )}
        {reacting && reactiveReason && (
          <p className="text-sm text-amber-700">{reactiveReason}</p>
        )}
        {picking && (
          <div className="grid gap-3 text-sm">
            <p className="text-dim">
              在下面的图上点键，点一下亮、再点一下灭。只有一步就是常亮；加几步就成了动画，一步一步轮着亮。
            </p>
            <div className="flex flex-wrap items-center gap-2">
              {steps.map((s, k) => (
                <button
                  key={k}
                  type="button"
                  aria-pressed={k === cur}
                  onClick={() => setAt(k)}
                  className={`rounded-lg border px-2 py-1 ${k === cur ? "border-ink bg-white font-semibold" : "border-line hover:bg-white"}`}
                >
                  第 {k + 1} 步 · {s.length} 键
                </button>
              ))}
              <button
                className={BTN}
                disabled={steps.length >= 64}
                onClick={() => insert([])}
              >
                加一步
              </button>
              <button
                className={BTN}
                disabled={steps.length >= 64}
                onClick={() => insert(lit)}
              >
                复制这一步
              </button>
              <button
                className={BTN}
                disabled={steps.length < 2}
                onClick={() => setSteps(steps.filter((_, k) => k !== cur))}
              >
                删掉这一步
              </button>
            </div>
            {steps.length > 1 && (
              <label className="grid max-w-md gap-1">
                <span className="flex justify-between text-dim">
                  <span>每步停多久</span>
                  <span className="tabular-nums">{stepMs} 毫秒</span>
                </span>
                <input
                  type="range"
                  min={20}
                  max={2000}
                  step={10}
                  value={stepMs}
                  onChange={(e) => {
                    const v = Number(e.target.value);
                    setStepMs(v);
                    later({ ...local, frame_ms: v });
                  }}
                />
              </label>
            )}
          </div>
        )}
        <KbPreview
          profile={p.profile}
          matrix={borrowed}
          keys={local}
          big
          choose={picking ? { chosen: lit, onToggle: toggle } : undefined}
        />
        <div className="flex flex-wrap items-center gap-3">
          <DemoButton target={{ keys: item.id }} onError={p.onError} />
          <span className="text-xs text-dim">预览 · 和键盘上画的是同一份</span>
        </div>
        {/* 换一项时按 id 重建，文本框里才是这一项的代码 */}
        <KeysCode
          key={item.id}
          item={local}
          effects={doc.keys_effects}
          keyIds={p.profile?.keys.map((k) => k.id) ?? []}
          onApply={(k) => {
            setAt(0);
            p.onChange({ id: item.id, name: item.name, ...k });
          }}
        />
      </div>
    </section>
  );
}
