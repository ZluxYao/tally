import { useState } from "react";
import { api, type KeysEffect } from "./api";
import { BTN, EFFECT_TEXT } from "./text";

/** 一个背光效果写成代码时带的字段。名字和 id 不在里面：导入只换效果本身。 */
const toCode = (k: KeysEffect) =>
  JSON.stringify(
    {
      effect: k.effect,
      color: k.color,
      period_ms: k.period_ms,
      reverse: k.reverse || undefined,
      width: k.width || undefined,
      frame_ms: k.effect === "pick" ? (k.frame_ms ?? 300) : undefined,
      steps: k.effect === "pick" ? (k.steps ?? []) : undefined,
    },
    null,
    2,
  );

// 每种效果一句话，贴给 AI 用。格式以后端为准（internal/rules 的 KeysEffects），改了那边这里要跟着改
const EFFECT_HELP: Record<string, string> = {
  sweep: "一道光从左到右扫过整板。可带 reverse、width。",
  fill: "从左往右逐渐铺满。可带 reverse。",
  burst: "从中间向两边炸开。可带 reverse。",
  breathe: "整板一起呼吸。",
  wave: "明暗波从左到右流动。可带 reverse、width。",
  rainbow: "彩虹流动，不用 color。可带 reverse、width。",
  follow: "把所在场景的点阵效果铺到整板，不用 color。",
  pick: "自己指定哪些键亮：steps 是若干步，每步是一组键的 id，按 frame_ms 一步一步轮着亮；只有一步就是常亮。",
  react: "按下才亮：哪个键被按下哪个键亮，松开后在 period_ms 毫秒里暗下去。",
  progress: "按任务进度从左亮到右。",
  solid: "整板常亮。",
  off: "不亮。",
};

const prompt = (effects: string[], ids: string[]) =>
  `请为一把逐键 RGB 背光的键盘设计一个灯光效果，只输出一段 JSON，不要任何解释。

格式（用不到的字段不要写）：
{"effect":"pick","color":"#rrggbb","period_ms":2000,"reverse":false,"width":0.3,"frame_ms":300,"steps":[["w","a","s","d"]]}

effect 只能是下面之一：
${effects.map((e) => `- ${e}（${EFFECT_TEXT[e] ?? e}）：${EFFECT_HELP[e] ?? ""}`).join("\n")}

规则：
- color 是整个效果唯一的颜色，写成 #rrggbb。
- period_ms 是动画一圈多少毫秒，0 到 60000，不写用默认速度。pick 不用它。
- reverse 为 true 表示反方向走；width 是光头或一个波占整板宽度的比例，0 到 1。
- pick 专用：frame_ms 是每步停多少毫秒（20 到 10000）；steps 最多 64 步，某一步可以是空数组（全灭，用来做闪烁），但不能每一步都空。
- steps 里只能用这些键的 id：
${ids.join(" ")}
- 键的位置按普通键盘的排列理解（esc 在左上角，space 在最下面一排中间）。

我想要的效果是：`;

interface Props {
  item: KeysEffect;
  /** 后端收哪些效果 */
  effects: string[];
  /** 这把键盘上有哪些键，写进给 AI 的说明里 */
  keyIds: string[];
  onApply: (k: KeysEffect) => void;
}

/**
 * 背光效果的代码形式：可以复制出去存着，也可以把别处（比如 AI）写好的贴进来。
 * 对不对由后端说了算：导入前先拿去渲染一次预览，后端不收的这里就不收。
 */
export function KeysCode({ item, effects, keyIds, onApply }: Props) {
  const [text, setText] = useState(() => toCode(item));
  const [msg, setMsg] = useState("");
  const [bad, setBad] = useState(false);
  const say = (m: string, isBad = false) => {
    setMsg(m);
    setBad(isBad);
  };
  const copy = (s: string, done: string) =>
    navigator.clipboard.writeText(s).then(
      () => say(done),
      () => say("复制不了，请手动选中文字复制。", true),
    );

  const load = async () => {
    let raw: unknown;
    try {
      // AI 常把 JSON 包在 ``` 里，或者前后带一句话：只取第一个 { 到最后一个 }
      const a = text.indexOf("{");
      const b = text.lastIndexOf("}");
      raw = JSON.parse(a >= 0 && b > a ? text.slice(a, b + 1) : text);
    } catch {
      say("这不是一段合法的 JSON，检查一下括号和引号。", true);
      return;
    }
    const d = raw as Record<string, unknown>;
    if (!d || typeof d.effect !== "string") {
      say("里面没有 effect。", true);
      return;
    }
    const pick = d.effect === "pick";
    const next: KeysEffect = {
      effect: d.effect,
      color: typeof d.color === "string" ? d.color : item.color,
      period_ms:
        !pick && typeof d.period_ms === "number" && d.period_ms > 0
          ? d.period_ms
          : undefined,
      reverse: d.reverse === true || undefined,
      width: typeof d.width === "number" && d.width > 0 ? d.width : undefined,
      frame_ms: pick ? (typeof d.frame_ms === "number" ? d.frame_ms : 300) : undefined,
      steps:
        pick && Array.isArray(d.steps)
          ? d.steps.map((s) => (Array.isArray(s) ? s.map(String) : []))
          : undefined,
    };
    try {
      await api.previewKeyboard({ matrix: null, keys: next });
    } catch (e) {
      say((e as Error).message, true);
      return;
    }
    onApply(next);
    say(`已导入：${EFFECT_TEXT[next.effect] ?? next.effect}。`);
  };

  return (
    <details className="border-t border-line pt-4 text-sm">
      <summary className="cursor-pointer font-semibold">
        用代码导入 / 导出（可以让 AI 写灯光）
      </summary>
      <div className="mt-3 grid gap-3">
        <p className="text-dim">
          这个背光效果的全部内容就是下面这段文字。让 AI 写的话：复制说明发给它，在末尾写上想要什么，再把它回的
          JSON 贴到这里点导入。
        </p>
        <textarea
          className="h-48 w-full rounded-lg border border-line bg-white p-2 font-mono text-xs"
          spellCheck={false}
          aria-label="背光效果代码"
          value={text}
          onChange={(e) => setText(e.target.value)}
        />
        <div className="flex flex-wrap items-center gap-2">
          <button type="button" className={BTN} onClick={load}>
            导入
          </button>
          <button
            type="button"
            className={BTN}
            onClick={() => {
              setText(toCode(item));
              say("");
            }}
          >
            换回当前的
          </button>
          <button
            type="button"
            className={BTN}
            onClick={() => copy(toCode(item), "已复制当前效果的代码。")}
          >
            复制代码
          </button>
          <button
            type="button"
            className={BTN}
            onClick={() =>
              copy(prompt(effects, keyIds), "已复制，贴给 AI 并在末尾写上想要的效果。")
            }
          >
            复制给 AI 的说明
          </button>
        </div>
        {msg && (
          <p role={bad ? "alert" : "status"} className={bad ? "text-red-700" : "text-dim"}>
            {msg}
          </p>
        )}
      </div>
    </details>
  );
}
