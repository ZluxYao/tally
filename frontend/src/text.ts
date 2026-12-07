// 界面上反复用到的文案。状态名和效果名的权威列表在后端，这里只管翻译成人话；
// 没列到的原样显示，后端加了新状态界面也不会坏。

export const STATE_TEXT: Record<string, string> = {
  idle: "空闲",
  busy: "正在干活",
  waiting: "等你回话",
  done: "干完了",
  failed: "出错了",
  progress: "进行中",
};

export const EFFECT_TEXT: Record<string, string> = {
  frames: "逐帧动画",
  spinner: "转圈",
  claude: "Claude 星号",
  anim: "动画库",
  breathe: "呼吸",
  check: "对号",
  cross: "叉号",
  pattern: "自己画",
  progress: "进度条",
  solid: "常亮",
  off: "不显示",
  // 下面这些只有按键背光有
  sweep: "流光",
  fill: "从左铺满",
  burst: "从中间炸开",
  wave: "明暗波",
  rainbow: "彩虹",
  follow: "跟随点阵",
  pick: "自己选键",
  react: "按下才亮",
};

export function ago(iso: string | null | undefined): string {
  if (!iso) return "";
  const s = Math.max(
    0,
    Math.round((Date.now() - new Date(iso).getTime()) / 1000),
  );
  if (s < 60) return `${s} 秒`;
  if (s < 3600) return `${Math.floor(s / 60)} 分钟`;
  return `${Math.floor(s / 3600)} 小时 ${Math.floor((s % 3600) / 60)} 分钟`;
}

/** 统一的按钮样式：白底细边，焦点环由 index.css 的 :focus-visible 给。 */
export const BTN =
  "rounded-lg border border-line bg-white px-3 py-1.5 text-sm hover:border-ink/40 disabled:opacity-50";
export const SELECT = "rounded-lg border border-line bg-white px-2 py-1.5";
