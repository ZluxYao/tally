import { useEffect, useRef, useState } from "react";
import { api, type KeyboardDevice, type KeyboardList } from "./api";

interface Props {
  list: KeyboardList | null;
  /** 换了一把之后叫一声，让外面立刻重取列表 */
  onChanged: () => void;
  onError: (msg: string) => void;
}

const label = (d: KeyboardDevice) => d.name || `未命名设备 ${d.id}`;
const sub = (d: KeyboardDevice, viewing: boolean) =>
  `${d.held ? "tally 控制中" : viewing ? "仅预览" : "选中检测"} · ${
    d.adapted ? d.profile : d.profile ? `通用 · ${d.profile}` : "通用 · 还没选配列"
  }`;

/**
 * 侧栏顶上的设备选择：每一页都看得到现在在看哪把键盘，点开就能换。
 * 藏掉设备、选配列这些细活仍然在键盘页，这里只管切换。
 */
export function DeviceSwitch({ list, onChanged, onError }: Props) {
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  // 点到外面或按 Esc 就收起来
  useEffect(() => {
    if (!open) return;
    const down = (e: PointerEvent) => {
      if (!box.current?.contains(e.target as Node)) setOpen(false);
    };
    const key = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    document.addEventListener("pointerdown", down);
    document.addEventListener("keydown", key);
    return () => {
      document.removeEventListener("pointerdown", down);
      document.removeEventListener("keydown", key);
    };
  }, [open]);

  const devices = (list?.devices ?? []).filter((d) => !d.hidden);
  if (!list?.devices) return null;
  const cur = devices.find((d) => d.id === list.viewing);

  const view = async (id: string) => {
    setBusy(true);
    try {
      await api.viewKeyboard(id);
      onChanged();
      setOpen(false);
    } catch (e) {
      onError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div ref={box} className="relative sm:mb-4">
      <button
        type="button"
        aria-haspopup="listbox"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
        className="flex w-full items-center gap-2 rounded-lg border border-line bg-white px-3 py-2 text-left text-sm hover:border-ink/40"
      >
        <span
          className={`size-2 shrink-0 rounded-full ${cur?.held ? "bg-emerald-500" : "border border-dim"}`}
          aria-hidden
        />
        <span className="min-w-0 flex-1 truncate font-medium">
          {cur ? label(cur) : "没有键盘"}
        </span>
        <span aria-hidden className="text-dim">
          ›
        </span>
      </button>
      {open && (
        <div
          role="listbox"
          aria-label="选择设备"
          className="absolute top-full left-0 z-20 mt-2 w-72 rounded-2xl border border-line bg-plate p-3 shadow-lg sm:top-0 sm:left-full sm:mt-0 sm:ml-3"
        >
          <p className="px-1 pb-2 text-sm font-semibold">选择设备</p>
          {devices.length === 0 && (
            <p className="px-1 text-sm text-dim">
              没有插着的键盘。插上后这里会自己出现。
            </p>
          )}
          <ul className="grid gap-2">
            {devices.map((d) => {
              const on = d.id === list.viewing;
              return (
                <li key={d.id}>
                  <button
                    type="button"
                    role="option"
                    aria-selected={on}
                    disabled={busy}
                    onClick={() => view(d.id)}
                    className={`grid w-full gap-0.5 rounded-xl border bg-white px-3 py-2 text-left text-sm hover:border-ink/40 disabled:opacity-60 ${on ? "border-ink" : "border-line"}`}
                  >
                    <span className="flex items-center gap-2 font-medium">
                      {/* 实心点 = tally 真的在控制，空心圈 = 只能在界面上预览 */}
                      <span
                        className={`size-2 shrink-0 rounded-full ${d.held ? "bg-emerald-500" : "border border-dim"}`}
                        aria-hidden
                      />
                      <span className="truncate">{label(d)}</span>
                    </span>
                    <span className="text-xs text-dim">{sub(d, on)}</span>
                  </button>
                </li>
              );
            })}
          </ul>
          <p className="px-1 pt-2 text-xs text-dim">
            藏掉不是键盘的设备、给没适配的选配列，在「键盘」页。
          </p>
        </div>
      )}
    </div>
  );
}
