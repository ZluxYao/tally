import { useState } from "react";
import { api, type MatrixEffect } from "./api";
import { BTN } from "./text";

/** 一段动画写成代码时带的字段。名字和 id 不在里面：导入只换动画本身。 */
const toCode = (m: MatrixEffect) =>
  JSON.stringify(
    {
      color: m.color,
      frame_ms: m.frame_ms ?? 100,
      once: !!m.once,
      frames: m.frames ?? [],
    },
    null,
    2,
  );

// 贴给 AI 的说明。格式以后端为准（internal/rules 的 frames），改了那边这里要跟着改
const AI_PROMPT = `请为一块 6×6 的单色点阵屏设计一段逐帧动画，只输出一段 JSON，不要任何解释。

格式：
{"color":"#rrggbb","frame_ms":100,"once":false,"frames":["000000 000000 000000 000000 000000 000000"]}

规则：
- frames 里每个字符串是一帧：6 组十六进制数字，用空格隔开。一组是一行（从上到下），一位是一格（从左到右）。
- 每一位是这一格的亮度：0 是灭，f 是最亮，中间的数字越小越暗（可以用来做拖尾、渐变）。
- 整段动画只有 color 这一种颜色，写成 #rrggbb。
- frame_ms 是每帧停多少毫秒，范围 20 到 10000。
- once 为 true 表示只播一遍并停在最后一帧（适合对号这类「画出来」的图案）；false 表示循环。
- 最少 1 帧，最多 64 帧。屏幕很小，形状要简单、对比要大才认得出来。

我想要的动画是：`;

interface Props {
  item: MatrixEffect;
  onApply: (m: Partial<MatrixEffect>) => void;
}

/**
 * 点阵动画的代码形式：可以复制出去存着、发给别人，也可以把别处（比如 AI）写好的贴进来。
 * 对不对由后端说了算：导入前先拿去渲染一次预览，后端不收的这里就不收。
 */
export function FrameCode({ item, onApply }: Props) {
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
    if (!d || !Array.isArray(d.frames)) {
      say("里面没有 frames。", true);
      return;
    }
    const next: MatrixEffect = {
      effect: "frames",
      color: typeof d.color === "string" ? d.color : item.color,
      // 一帧写成六个字符串的数组也收，人手写时这样更好对齐
      frames: d.frames.map((f) => (Array.isArray(f) ? f.join(" ") : String(f))),
      frame_ms: typeof d.frame_ms === "number" ? d.frame_ms : 100,
      once: d.once === true,
    };
    try {
      await api.preview(next);
    } catch (e) {
      say((e as Error).message, true);
      return;
    }
    onApply({ ...next, period_ms: undefined });
    say(`已导入 ${next.frames?.length ?? 0} 帧。`);
  };

  return (
    <details className="mt-5 border-t border-line pt-4 text-sm">
      <summary className="cursor-pointer font-semibold">
        用代码导入 / 导出（可以让 AI 生成）
      </summary>
      <div className="mt-3 grid gap-3">
        <p className="text-dim">
          这一项动画的全部内容就是下面这段文字。让 AI 画的话：复制说明发给它，在末尾写上想要什么，再把它回的
          JSON 贴到这里点导入。
        </p>
        <textarea
          className="h-48 w-full rounded-lg border border-line bg-white p-2 font-mono text-xs"
          spellCheck={false}
          aria-label="动画代码"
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
            onClick={() => copy(toCode(item), "已复制当前动画的代码。")}
          >
            复制代码
          </button>
          <button
            type="button"
            className={BTN}
            onClick={() => copy(AI_PROMPT, "已复制，贴给 AI 并在末尾写上想要的动画。")}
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
