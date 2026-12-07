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
import { PatternEditor } from "./PatternEditor";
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
});

/** 拖颜色、周期滑块时每一帧都会触发 change：先改本地，停手 250ms 后再保存 */
function useDebounced<T>(save: (v: T) => void) {
  const timer = useRef(0);
  useEffect(() => () => clearTimeout(timer.current), []);
  return (v: T) => {
    clearTimeout(timer.current);
    timer.current = window.setTimeout(() => save(v), 250);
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
  const hasKeys = !info || info.surfaces.some((s) => s.kind === "keys");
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

  const eventUsers = (sceneId: string) =>
    doc.events.flatMap((e, i) =>
      e.scene === sceneId ? [`事件第 ${i + 1} 条`] : [],
    );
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
                  thumb={(m) => <MatrixPreview effect={m} />}
                  sub={(m) => EFFECT_TEXT[m.effect] ?? m.effect}
                  usedBy={(m) => sceneUsers("matrix", m.id)}
                  onNew={() => {
                    const m: MatrixLook = {
                      id: newId("m", doc.matrix),
                      name: "新的点阵效果",
                      effect: doc.matrix_effects[0] ?? "spinner",
                      color: "#008cff",
                    };
                    if (m.effect === "anim") m.anim = doc.anims[0]?.id;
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
                  thumb={(k) => (
                    <KbPreview
                      profile={profile}
                      matrix={
                        k.effect === "follow" ? (doc.matrix[0] ?? null) : null
                      }
                      keys={k}
                    />
                  )}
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
                  thumb={(s) => <KbPreview profile={profile} {...look(s)} />}
                  sub={(s) =>
                    [
                      hasMatrix &&
                        (doc.matrix.find((m) => m.id === s.matrix)?.name ??
                          "点阵不显示"),
                      hasKeys &&
                        (doc.keys.find((k) => k.id === s.keys)?.name ??
                          "背光不显示"),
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
                              <option value="">不显示</option>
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
                              <option value="">不显示</option>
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
            <span>一圈多久</span>
            <span className="tabular-nums">
              {p.period ? `${(p.period / 1000).toFixed(1)} 秒` : "默认速度"}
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
  const { item, doc } = p;
  const anims = doc.anims ?? [];
  const [drawing, setDrawing] = useState(false);
  const drawable =
    item.effect === "check" ||
    item.effect === "cross" ||
    item.effect === "pattern";
  const preset = doc.presets[item.effect];

  // 换效果时图案不跟着走：对号的图案带到叉号上，叉号就画成了对号。
  // 切到「自己画」时拿对号当起点，空画板不知道从哪下手。
  const pickEffect = (effect: string) => {
    const next: MatrixLook = {
      id: item.id,
      name: item.name,
      effect,
      color: item.color,
      period_ms: item.period_ms,
    };
    if (effect === "pattern")
      next.cells = item.cells?.length ? item.cells : doc.presets.check;
    // 动画库必须指明是哪一个，后端不收空的；先给第一个，用户再换
    if (effect === "anim") next.anim = item.anim ?? anims[0]?.id;
    p.onChange(next);
  };

  const [color, setColor] = useState(item.color);
  useEffect(() => setColor(item.color), [item.color]);
  const [period, setPeriod] = useState(item.period_ms ?? 0);
  useEffect(() => setPeriod(item.period_ms ?? 0), [item.period_ms]);
  const later = useDebounced(p.onChange);
  const local: MatrixLook = { ...item, color, period_ms: period || undefined };

  return (
    <section
      className="rounded-2xl bg-plate p-5"
      aria-label={`点阵效果「${item.name}」的设置`}
    >
      <div className="flex flex-wrap items-start gap-6">
        <div className="grid w-full max-w-64 justify-items-center gap-2">
          <MatrixPreview effect={local} big />
          <span className="text-xs text-dim">预览 · 和键盘上画的是同一份</span>
        </div>
        <div className="grid min-w-56 flex-1 content-start gap-4">
          <NameInput
            value={item.name}
            onCommit={(name) => p.onChange({ ...item, name })}
          />
          <label className="grid gap-1 text-sm">
            <span className="text-dim">效果</span>
            <select
              className={SELECT}
              value={item.effect}
              onChange={(e) => pickEffect(e.target.value)}
            >
              {doc.matrix_effects.map((e) => (
                <option key={e} value={e}>
                  {EFFECT_TEXT[e] ?? e}
                </option>
              ))}
            </select>
          </label>
          {item.effect === "anim" && (
            <label className="grid gap-1 text-sm">
              <span className="text-dim">用哪个动画</span>
              <select
                className={SELECT}
                value={item.anim ?? ""}
                onChange={(e) => p.onChange({ ...item, anim: e.target.value })}
              >
                {anims.map((a) => (
                  <option key={a.id} value={a.id}>
                    {a.name}
                  </option>
                ))}
              </select>
            </label>
          )}
          <ColorPeriod
            color={color}
            period={period}
            showColor
            showPeriod={item.effect !== "off" && item.effect !== "solid"}
            onColor={(c) => {
              setColor(c);
              later({ ...item, color: c });
            }}
            onPeriod={(v) => {
              setPeriod(v);
              later({ ...item, color, period_ms: v || undefined });
            }}
          />
          <div className="flex flex-wrap gap-2">
            {drawable && (
              <button
                className={BTN}
                aria-expanded={drawing}
                onClick={() => setDrawing(!drawing)}
              >
                {drawing ? "收起画板" : "改图案"}
              </button>
            )}
            <DemoButton target={{ matrix: item.id }} onError={p.onError} />
          </div>
        </div>
      </div>
      {drawable && drawing && (
        <div className="mt-6 border-t border-line pt-5">
          <PatternEditor
            grid={doc.grid}
            color={color}
            cells={item.cells?.length ? item.cells : (preset ?? [])}
            preset={preset}
            onChange={(cells) => p.onChange({ ...item, cells })}
          />
        </div>
      )}
    </section>
  );
}

// 这几种背光效果自己决定颜色（彩虹、跟随点阵）或者干脆不亮，颜色选了也没用
const NO_COLOR = new Set(["rainbow", "follow", "off"]);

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
  const later = useDebounced(p.onChange);
  const local: KeysLook = { ...item, color, period_ms: period || undefined };
  // follow 跟的是所在场景的点阵效果；单独预览时没有场景，借库里第一个点阵效果看个样子
  const follow = item.effect === "follow";
  const borrowed = follow ? (doc.matrix[0] ?? null) : null;

  return (
    <section
      className="rounded-2xl bg-plate p-5"
      aria-label={`背光效果「${item.name}」的设置`}
    >
      <div className="grid gap-4">
        <NameInput
          value={item.name}
          onCommit={(name) => p.onChange({ ...item, name })}
        />
        <div className="flex flex-wrap items-end gap-x-6 gap-y-4">
          <label className="grid gap-1 text-sm">
            <span className="text-dim">效果</span>
            <select
              className={SELECT}
              value={item.effect}
              onChange={(e) => p.onChange({ ...item, effect: e.target.value })}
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
                item.effect !== "off" && item.effect !== "solid" && !follow
              }
              onColor={(c) => {
                setColor(c);
                later({ ...item, color: c });
              }}
              onPeriod={(v) => {
                setPeriod(v);
                later({ ...item, color, period_ms: v || undefined });
              }}
            />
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
        <KbPreview profile={p.profile} matrix={borrowed} keys={local} big />
        <div className="flex flex-wrap items-center gap-3">
          <DemoButton target={{ keys: item.id }} onError={p.onError} />
          <span className="text-xs text-dim">预览 · 和键盘上画的是同一份</span>
        </div>
      </div>
    </section>
  );
}
