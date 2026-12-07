import { useEffect, useState, type ReactNode } from "react";
import { BTN } from "./text";

/** 新建一项的 id：前缀加短随机串，和库里已有的撞了就再抽一次。后端要求小写字母、数字、连字符。 */
export function newId(prefix: string, taken: { id: string }[]): string {
  for (;;) {
    const id = `${prefix}-${Math.random().toString(36).slice(2, 8)}`;
    if (!taken.some((t) => t.id === id)) return id;
  }
}

/** 复制时起的名字：「蓝色转圈 副本」，重名就加序号。 */
export function copyName(name: string, taken: { name: string }[]): string {
  const base = `${name} 副本`;
  if (!taken.some((t) => t.name === base)) return base;
  for (let n = 2; ; n++)
    if (!taken.some((t) => t.name === `${base} ${n}`)) return `${base} ${n}`;
}

interface Item {
  id: string;
  name: string;
}

interface Props<T extends Item> {
  label: string;
  items: T[];
  selected: string;
  onSelect: (id: string) => void;
  /** 名字前面的小标记。故意不是动画预览：一个库几十项各自轮播太吃性能，预览只在右边放一份 */
  thumb: (item: T) => ReactNode;
  /** 名字下面那一行小字，一般是效果名 */
  sub: (item: T) => string;
  /** 谁在用这一项；非空时不能删 */
  usedBy: (item: T) => string[];
  onNew: () => void;
  onCopy: (item: T) => void;
  onDelete: (item: T) => void;
}

/** 一个库的列表：缩略预览 + 名字 + 效果名，底下是新建、复制、删除。改名在右边编辑区。 */
export function Library<T extends Item>(p: Props<T>) {
  const cur = p.items.find((i) => i.id === p.selected);
  const users = cur ? p.usedBy(cur) : [];
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] content-start gap-2">
      <ul
        className="grid grid-cols-[minmax(0,1fr)] content-start gap-1 rounded-2xl bg-plate p-2"
        aria-label={p.label}
      >
        {p.items.length === 0 && (
          <li className="px-2 py-3 text-sm text-dim">
            还没有，点下面「新建」。
          </li>
        )}
        {p.items.map((it) => {
          const active = it.id === p.selected;
          return (
            <li key={it.id}>
              <button
                aria-current={active}
                onClick={() => p.onSelect(it.id)}
                className={`flex w-full items-center gap-3 rounded-xl px-2 py-1.5 text-left ${active ? "bg-white font-medium shadow-sm" : "hover:bg-white/60"}`}
              >
                {p.thumb(it)}
                <span className="min-w-0">
                  <span className="block truncate">{it.name || it.id}</span>
                  <span className="block truncate text-xs font-normal text-dim">
                    {p.sub(it)}
                  </span>
                </span>
              </button>
            </li>
          );
        })}
      </ul>
      <div className="flex flex-wrap gap-2">
        <button className={BTN} onClick={p.onNew}>
          新建
        </button>
        <button
          className={BTN}
          disabled={!cur}
          onClick={() => cur && p.onCopy(cur)}
        >
          复制
        </button>
        <button
          className={BTN}
          disabled={!cur || users.length > 0}
          title={
            users.length ? `被 ${users.join("、")} 用着，不能删` : undefined
          }
          onClick={() => cur && p.onDelete(cur)}
        >
          删除
        </button>
      </div>
      {users.length > 0 && (
        <p className="text-xs text-dim">
          被 {users.join("、")} 用着，先在那边换掉才能删。
        </p>
      )}
    </div>
  );
}

/** 名字输入框：打字时只改本地，失焦或回车才保存，免得每个字都 PUT 一次。 */
export function NameInput({
  value,
  onCommit,
}: {
  value: string;
  onCommit: (name: string) => void;
}) {
  const [v, setV] = useState(value);
  useEffect(() => setV(value), [value]);
  const commit = () => {
    const t = v.trim();
    if (t && t !== value) onCommit(t);
    else setV(value);
  };
  return (
    <label className="grid gap-1 text-sm">
      <span className="text-dim">名字</span>
      <input
        className="rounded-lg border border-line bg-white px-2 py-1.5 text-2xl font-semibold tracking-tight"
        value={v}
        maxLength={60}
        onChange={(e) => setV(e.target.value)}
        onBlur={commit}
        onKeyDown={(e) =>
          e.key === "Enter" && (e.target as HTMLInputElement).blur()
        }
      />
    </label>
  );
}
