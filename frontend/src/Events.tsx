import { useState } from "react";
import type { LookEvent, LooksBody, LooksDoc } from "./api";
import { BTN, SELECT, STATE_TEXT } from "./text";

interface Props {
  doc: LooksDoc | null;
  notice: string;
  onSave: (next: LooksBody) => void;
}

/** 事件页：有序的「来源 + 状态 → 场景」表，从上往下第一条对得上的生效。 */
export function Events({ doc, notice, onSave }: Props) {
  if (!doc) {
    return (
      <div>
        <h2 className="text-lg font-semibold">事件</h2>
        {notice && (
          <p role="alert" className="mt-2 text-sm text-red-700">
            {notice}
          </p>
        )}
        <p className="mt-6 text-dim">正在读取事件…</p>
      </div>
    );
  }

  const all = (patch: Partial<LooksBody>) =>
    onSave({
      matrix: doc.matrix,
      keys: doc.keys,
      scenes: doc.scenes,
      events: doc.events,
      idle: doc.idle ?? "",
      ...patch,
    });
  const save = (events: LookEvent[]) => all({ events });
  const set = (i: number, e: LookEvent) =>
    save(doc.events.map((x, j) => (j === i ? e : x)));
  const move = (i: number, d: number) => {
    const next = [...doc.events];
    [next[i], next[i + d]] = [next[i + d], next[i]];
    save(next);
  };

  return (
    <div>
      <h2 className="text-lg font-semibold">什么时候亮哪个场景</h2>
      <p className="mt-1 text-sm text-dim">
        从上往下，第一条对得上的生效；来源指这个状态全部来自这些来源，一个都不选就是任意来源。都对不上时显示最下面的默认场景。
      </p>
      {notice && (
        <p role="alert" className="mt-2 text-sm text-red-700">
          {notice}
        </p>
      )}
      <ol className="mt-5 grid gap-2" aria-label="事件">
        {doc.events.length === 0 && (
          <li className="rounded-2xl bg-plate p-4 text-sm text-dim">
            还没有事件，键盘什么都不会显示。
          </li>
        )}
        {doc.events.map((e, i) => (
          <li
            key={i}
            className="flex flex-wrap items-center gap-3 rounded-2xl bg-plate p-3"
          >
            <span
              className="w-6 text-center text-sm text-dim tabular-nums"
              aria-label={`第 ${i + 1} 条`}
            >
              {i + 1}
            </span>
            <SourcePicker
              doc={doc}
              value={e.sources}
              onChange={(sources) => set(i, { ...e, sources })}
            />
            <label className="flex items-center gap-2 text-sm">
              <span className="text-dim">状态</span>
              <select
                className={SELECT}
                value={e.kind}
                onChange={(v) => set(i, { ...e, kind: v.target.value })}
              >
                {!doc.kinds.includes(e.kind) && (
                  <option value={e.kind}>{STATE_TEXT[e.kind] ?? e.kind}</option>
                )}
                {doc.kinds.map((k) => (
                  <option key={k} value={k}>
                    {STATE_TEXT[k] ?? k}
                  </option>
                ))}
              </select>
            </label>
            <span aria-hidden className="text-dim">
              →
            </span>
            <label className="flex items-center gap-2 text-sm">
              <span className="sr-only">场景</span>
              <select
                className={SELECT}
                value={e.scene}
                onChange={(v) => set(i, { ...e, scene: v.target.value })}
              >
                {!doc.scenes.some((s) => s.id === e.scene) && (
                  <option value={e.scene}>（找不到的场景 {e.scene}）</option>
                )}
                {doc.scenes.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.name}
                  </option>
                ))}
              </select>
            </label>
            <span className="ml-auto flex gap-1">
              <button
                className={BTN}
                disabled={i === 0}
                onClick={() => move(i, -1)}
                aria-label={`第 ${i + 1} 条上移`}
              >
                ↑
              </button>
              <button
                className={BTN}
                disabled={i === doc.events.length - 1}
                onClick={() => move(i, 1)}
                aria-label={`第 ${i + 1} 条下移`}
              >
                ↓
              </button>
              <button
                className={BTN}
                onClick={() => save(doc.events.filter((_, j) => j !== i))}
                aria-label={`删除第 ${i + 1} 条`}
              >
                删除
              </button>
            </span>
          </li>
        ))}
      </ol>
      <button
        className={`${BTN} mt-3`}
        disabled={doc.scenes.length === 0}
        title={doc.scenes.length === 0 ? "先在「灯效」页建一个场景" : undefined}
        onClick={() =>
          save([
            ...doc.events,
            {
              sources: [],
              kind: doc.kinds[0] ?? "busy",
              scene: doc.scenes[0]?.id ?? "",
            },
          ])
        }
      >
        加一条
      </button>

      <section className="mt-8 rounded-2xl bg-plate p-4">
        <h3 className="font-semibold">默认场景</h3>
        <p className="mt-1 text-sm text-dim">
          什么都没触发时（比如空闲）键盘显示什么。选「不设置」时点阵屏熄灭，按键背光用键盘自带的灯效（比如键盘上设的单点亮）。灯效页的场景列表上面也能改。
        </p>
        <select
          className={`${SELECT} mt-3 text-sm`}
          aria-label="默认场景"
          value={doc.idle ?? ""}
          onChange={(v) => all({ idle: v.target.value })}
        >
          <option value="">不设置</option>
          {doc.scenes.map((s) => (
            <option key={s.id} value={s.id}>
              {s.name}
            </option>
          ))}
        </select>
      </section>
    </div>
  );
}

/** 来源多选：已知来源加上事件里已有但不在表里的 id（原样显示），不选 = 任意来源。 */
function SourcePicker({
  doc,
  value,
  onChange,
}: {
  doc: LooksDoc;
  value: string[];
  onChange: (v: string[]) => void;
}) {
  const [open, setOpen] = useState(false);
  const known = doc.sources ?? [];
  const all = [
    ...known,
    ...value
      .filter((v) => !known.some((s) => s.id === v))
      .map((id) => ({ id, name: id })),
  ];
  const name = (id: string) => all.find((s) => s.id === id)?.name ?? id;
  const summary = value.length === 0 ? "任意来源" : value.map(name).join("、");
  const toggle = (id: string) =>
    onChange(
      value.includes(id) ? value.filter((v) => v !== id) : [...value, id],
    );
  return (
    <div className="relative">
      <button
        className={`${SELECT} max-w-64 truncate text-left text-sm`}
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      >
        <span className="text-dim">来源 </span>
        {summary}
      </button>
      {open && (
        <fieldset className="absolute top-full left-0 z-20 mt-1 grid min-w-48 gap-1 rounded-xl border border-line bg-white p-2 text-sm shadow-lg">
          <legend className="sr-only">来源</legend>
          {all.length === 0 && <p className="px-1 text-dim">没有已知来源</p>}
          {all.map((s) => (
            <label
              key={s.id}
              className="flex items-center gap-2 rounded-md px-1 py-0.5 hover:bg-plate"
            >
              <input
                type="checkbox"
                checked={value.includes(s.id)}
                onChange={() => toggle(s.id)}
              />
              {s.name}
            </label>
          ))}
          <div className="mt-1 flex gap-2 border-t border-line pt-2">
            <button
              className={BTN}
              disabled={value.length === 0}
              onClick={() => onChange([])}
            >
              任意来源
            </button>
            <button className={BTN} onClick={() => setOpen(false)}>
              好了
            </button>
          </div>
        </fieldset>
      )}
    </div>
  );
}
