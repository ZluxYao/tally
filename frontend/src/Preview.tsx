import { useEffect, useState } from "react";
import {
  api,
  type DemoTarget,
  type KeyboardPreview,
  type KeysEffect,
  type MatrixEffect,
  type Preview,
  type Profile,
} from "./api";
import { KeyboardMap, type Choose } from "./KeyboardMap";
import { Matrix } from "./Matrix";
import { BTN } from "./text";

// 预览：帧全部由后端渲染（POST /v1/preview、/v1/preview/keyboard），这里只按后端给的间隔轮播，
// 所以和键盘上画的一定一样。前端不自己画任何图案。

/** 按 interval 轮播帧。用户要求减少动效时停在最后一帧（对号画完的样子）；页面隐藏时不走。 */
function useFrames<T>(
  frames: T[] | undefined,
  interval: number | undefined,
): T | undefined {
  const [i, setI] = useState(0);
  useEffect(() => {
    setI(0);
    if (!frames || frames.length < 2) return;
    if (window.matchMedia("(prefers-reduced-motion: reduce)").matches) {
      setI(frames.length - 1);
      return;
    }
    const id = setInterval(() => {
      if (!document.hidden) setI((n) => (n + 1) % frames.length);
    }, interval || 100);
    return () => clearInterval(id);
  }, [frames, interval]);
  return frames?.[Math.min(i, frames.length - 1)];
}

/** 只取效果内容，去掉 id、name：预览接口不收它们，也免得改名时重新请求。 */
export function matrixBody(m: MatrixEffect): MatrixEffect {
  return {
    effect: m.effect,
    color: m.color,
    period_ms: m.period_ms,
    frames: m.frames,
    frame_ms: m.frame_ms,
    once: m.once,
  };
}

export function keysBody(k: KeysEffect): KeysEffect {
  return {
    effect: k.effect,
    color: k.color,
    period_ms: k.period_ms,
    steps: k.steps,
    frame_ms: k.frame_ms,
    reverse: k.reverse,
    width: k.width,
  };
}

/** 点阵效果的预览。big 是编辑区的大屏，否则是列表里的缩略图。 */
export function MatrixPreview({
  effect,
  big,
}: {
  effect: MatrixEffect;
  big?: boolean;
}) {
  const [pv, setPv] = useState<Preview | null>(null);
  // 只在效果内容变化时重新取：effect 每次渲染都是新对象，直接放进依赖会无限请求
  const body = JSON.stringify(matrixBody(effect));
  useEffect(() => {
    let alive = true;
    api.preview(JSON.parse(body)).then(
      (v) => alive && setPv(v),
      () => {},
    );
    return () => {
      alive = false;
    };
  }, [body]);
  const pix = useFrames(pv?.frames, pv?.interval_ms);
  return (
    <div
      className={
        big
          ? "glass w-full max-w-64 rounded-[1.6rem] p-[9%]"
          : "w-11 shrink-0 rounded-lg bg-glass p-1"
      }
    >
      <Matrix
        w={pv?.w ?? 6}
        h={pv?.h ?? 6}
        pix={pix ?? ""}
        gap={big ? 7 : 2}
        glow={big ? 14 : 3}
      />
    </div>
  );
}

interface KbProps {
  profile: Profile | null;
  matrix: MatrixEffect | null;
  keys: KeysEffect | null;
  big?: boolean;
  /** 给了就能在图上点键：自己选键的背光效果用 */
  choose?: Choose;
}

/** 整把键盘的预览：按界面正在看的那把键盘渲染，点阵和背光各画各的。 */
export function KbPreview({ profile, matrix, keys, big, choose }: KbProps) {
  const [pv, setPv] = useState<KeyboardPreview | null>(null);
  const body = JSON.stringify({
    matrix: matrix && matrixBody(matrix),
    keys: keys && keysBody(keys),
  });
  useEffect(() => {
    let alive = true;
    api.previewKeyboard(JSON.parse(body)).then(
      (v) => alive && setPv(v),
      () => {},
    );
    return () => {
      alive = false;
    };
  }, [body]);
  const surfaces = useFrames(pv?.frames, pv?.interval_ms);
  const cls = big ? "w-full" : "w-28 shrink-0";
  if (!profile) {
    return big ? (
      <p className="rounded-2xl bg-white/60 p-6 text-sm text-dim">
        正在读取键盘的样子…
      </p>
    ) : (
      <div className={cls} />
    );
  }
  return (
    <div className={cls} aria-hidden={big ? undefined : true}>
      <KeyboardMap
        profile={profile}
        frame={surfaces ? { connected: false, surfaces } : null}
        choose={choose}
      />
    </div>
  );
}

/** 「在键盘上试试」：让键盘演示 4 秒。 */
export function DemoButton({
  target,
  onError,
}: {
  target: DemoTarget;
  onError: (msg: string) => void;
}) {
  const [tried, setTried] = useState(false);
  const demo = () =>
    api.demo(target).then(
      () => {
        setTried(true);
        setTimeout(() => setTried(false), 4000);
      },
      (e: Error) => onError(e.message),
    );
  return (
    <button className={BTN} onClick={demo}>
      {tried ? "键盘上正在演示 4 秒…" : "在键盘上试试"}
    </button>
  );
}
