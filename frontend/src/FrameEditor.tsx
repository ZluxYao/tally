import { useRef, useState } from "react";
import { BTN } from "./text";

const HEX = "0123456789abcdef";

/** 一帧全灭。 */
export const blankFrame = (n: number) =>
  Array.from({ length: n }, () => "0".repeat(n)).join(" ");

/** 把后端的一帧（每格一位十六进制，行之间可以有空格）拆成 0..15 的亮度。 */
const parse = (s: string, n: number): number[] => {
  const d = s.replace(/\s/g, "");
  return Array.from({ length: n * n }, (_, i) =>
    Math.max(0, HEX.indexOf(d[i] ?? "0")),
  );
};

const format = (g: number[], n: number) =>
  Array.from({ length: n }, (_, y) =>
    g
      .slice(y * n, y * n + n)
      .map((v) => HEX[v])
      .join(""),
  ).join(" ");

// 画笔的几档亮度。帧里能存 16 档，画的时候给五档就够用，多了反而挑不准
const BRUSHES = [
  { v: 15, name: "最亮" },
  { v: 10, name: "亮" },
  { v: 6, name: "中" },
  { v: 3, name: "暗" },
  { v: 0, name: "擦掉" },
];

// 和后端 core.MaxFrames 一致；超了后端也会拒，这里只是提前把按钮关掉
const MAX_FRAMES = 64;

// 屏幕比 LED 暗部压得狠，和 Matrix.tsx 的 lift 用同一个 gamma，画板上的明暗才和预览对得上
const shade = (v: number) => Math.pow(v / 15, 0.55);

export interface FramesPatch {
  frames?: string[];
  frame_ms?: number;
  once?: boolean;
}

interface Props {
  grid: number;
  color: string;
  frames: string[];
  frameMs: number;
  once: boolean;
  onChange: (p: FramesPatch) => void;
}

/**
 * 逐帧画板：下面一排是所有的帧，上面是选中那一帧的格子。
 * 这里只编辑数据（哪一格多亮），动起来的样子仍然看后端渲染的预览。
 */
export function FrameEditor(p: Props) {
  const { grid, color, frames } = p;
  const [at, setAt] = useState(0);
  const [brush, setBrush] = useState(15);
  // 一笔拖过去的过程中用哪个亮度：按下时定，松手前不变
  const stroke = useRef<number | null>(null);
  const cur = Math.min(at, frames.length - 1);
  const cells = parse(frames[cur] ?? "", grid);
  // 拖着画时两格之间可能来不及重新渲染，从 props 读会拿到上一格之前的帧，把刚画的吃掉
  const live = useRef(frames);
  live.current = frames;

  const setFrames = (next: string[], sel = cur) => {
    live.current = next;
    setAt(Math.max(0, Math.min(sel, next.length - 1)));
    p.onChange({ frames: next });
  };
  const paint = (i: number, v: number) => {
    const g = parse(live.current[cur] ?? "", grid);
    if (g[i] === v) return;
    g[i] = v;
    setFrames(live.current.map((f, k) => (k === cur ? format(g, grid) : f)));
  };
  const down = (i: number) => {
    // 点在已经是这个亮度的格子上就是擦掉，省得来回换画笔
    stroke.current = cells[i] === brush ? 0 : brush;
    paint(i, stroke.current);
  };
  const insert = (f: string) =>
    setFrames([...frames.slice(0, cur + 1), f, ...frames.slice(cur + 1)], cur + 1);
  const move = (d: number) => {
    const to = cur + d;
    if (to < 0 || to >= frames.length) return;
    const next = frames.slice();
    [next[cur], next[to]] = [next[to], next[cur]];
    setFrames(next, to);
  };
  const full = frames.length >= MAX_FRAMES;

  return (
    <div className="grid gap-5">
      <div className="flex flex-wrap items-start gap-5">
        <div
          className="grid w-56 touch-none gap-1.5 rounded-xl bg-glass p-3 select-none"
          style={{ gridTemplateColumns: `repeat(${grid}, 1fr)` }}
          role="grid"
          aria-label={`第 ${cur + 1} 帧的画板`}
        >
          {cells.map((v, i) => (
            <button
              key={i}
              type="button"
              aria-label={`第 ${Math.floor(i / grid) + 1} 行第 ${(i % grid) + 1} 列，亮度 ${v}`}
              onPointerDown={() => down(i)}
              onPointerEnter={(e) => {
                if (e.buttons === 1 && stroke.current !== null)
                  paint(i, stroke.current);
              }}
              // 键盘按回车、空格时没有 pointer 事件，detail 是 0
              onClick={(e) => {
                if (e.detail === 0) down(i);
              }}
              className="led hover:outline hover:outline-white/40"
              style={
                v > 0
                  ? {
                      background: color,
                      opacity: shade(v),
                      boxShadow: `0 0 6px ${color}`,
                    }
                  : undefined
              }
            />
          ))}
        </div>
        <div className="grid max-w-72 content-start gap-3 text-sm">
          <div>
            <span className="text-dim">画笔</span>
            <div className="mt-1 flex flex-wrap gap-1.5">
              {BRUSHES.map((b) => (
                <button
                  key={b.v}
                  type="button"
                  aria-pressed={brush === b.v}
                  onClick={() => setBrush(b.v)}
                  className={`flex items-center gap-1.5 rounded-lg border px-2 py-1 ${brush === b.v ? "border-ink bg-white font-semibold" : "border-line hover:bg-white"}`}
                >
                  <span
                    aria-hidden
                    className="size-3 rounded-sm border border-line"
                    style={
                      b.v ? { background: color, opacity: shade(b.v) } : undefined
                    }
                  />
                  {b.name}
                </button>
              ))}
            </div>
          </div>
          <p className="text-dim">
            按住拖动可以连着画。点在同样亮度的格子上是擦掉。
          </p>
          <div className="flex flex-wrap gap-2">
            <button
              type="button"
              className={BTN}
              onClick={() =>
                setFrames(
                  frames.map((f, k) => (k === cur ? blankFrame(grid) : f)),
                )
              }
            >
              清空这一帧
            </button>
          </div>
        </div>
      </div>

      <div>
        <div className="flex flex-wrap items-center gap-2 text-sm">
          <span className="text-dim">
            第 {cur + 1} 帧，共 {frames.length} 帧
          </span>
          <button
            type="button"
            className={BTN}
            disabled={full}
            onClick={() => insert(blankFrame(grid))}
          >
            加一帧
          </button>
          <button
            type="button"
            className={BTN}
            disabled={full}
            onClick={() => insert(frames[cur])}
          >
            复制这一帧
          </button>
          <button
            type="button"
            className={BTN}
            disabled={cur === 0}
            onClick={() => move(-1)}
          >
            前移
          </button>
          <button
            type="button"
            className={BTN}
            disabled={cur === frames.length - 1}
            onClick={() => move(1)}
          >
            后移
          </button>
          <button
            type="button"
            className={BTN}
            disabled={frames.length < 2}
            onClick={() => setFrames(frames.filter((_, k) => k !== cur))}
          >
            删掉这一帧
          </button>
        </div>
        <div className="mt-3 flex flex-wrap gap-2" aria-label="所有的帧">
          {frames.map((f, k) => (
            <button
              key={k}
              type="button"
              aria-label={`第 ${k + 1} 帧`}
              aria-pressed={k === cur}
              onClick={() => setAt(k)}
              className={`rounded-lg bg-glass p-1 ${k === cur ? "outline outline-2 outline-offset-1 outline-ink" : "opacity-80 hover:opacity-100"}`}
            >
              <span
                className="grid w-9 gap-px"
                style={{ gridTemplateColumns: `repeat(${grid}, 1fr)` }}
              >
                {parse(f, grid).map((v, i) => (
                  <i
                    key={i}
                    className="aspect-square rounded-[1px]"
                    style={{
                      background: v ? color : "rgb(255 255 255 / 0.08)",
                      opacity: v ? shade(v) : 1,
                    }}
                  />
                ))}
              </span>
            </button>
          ))}
        </div>
      </div>

      <div className="flex flex-wrap items-end gap-x-6 gap-y-3 text-sm">
        <label className="grid min-w-56 flex-1 gap-1">
          <span className="flex justify-between text-dim">
            <span>每帧停多久</span>
            <span className="tabular-nums">
              {p.frameMs} 毫秒 · 一遍{" "}
              {((p.frameMs * frames.length) / 1000).toFixed(1)} 秒
            </span>
          </span>
          <input
            type="range"
            min={20}
            max={1000}
            step={10}
            value={p.frameMs}
            onChange={(e) => p.onChange({ frame_ms: Number(e.target.value) })}
          />
        </label>
        <label className="flex items-center gap-2">
          <input
            type="checkbox"
            checked={p.once}
            onChange={(e) => p.onChange({ once: e.target.checked })}
          />
          只播一遍，停在最后一帧
        </label>
      </div>
    </div>
  );
}
