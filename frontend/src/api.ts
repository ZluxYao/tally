// 和 tally 本地接口打交道的全部代码。类型和 internal/api 里的响应一一对应，
// 后端加字段时这里要同步。

const baked =
  document.querySelector<HTMLMetaElement>('meta[name="tally-token"]')
    ?.content ?? "";
// 占位符没被替换，说明页面是 vite 开发服务器发的，token 改从环境变量取
// 只在开发构建里读：vite 会把 env 变量原样写进产物，生产构建要是也读，本机 token 就被打包进 dist 提交出去了
export const token: string = baked.startsWith("__")
  ? import.meta.env.DEV
    ? (import.meta.env.VITE_TALLY_TOKEN ?? "")
    : ""
  : baked;

export interface AgentEvent {
  source: string;
  kind: string;
  key?: string;
  at: string;
}

export type ChatStatus = "off" | "permission" | "waiting" | "watching";

export interface Diag {
  claude?: ChatStatus;
  chatgpt?: ChatStatus;
  version: string;
  uptime: string;
  state: {
    kind: string;
    unread?: number;
    outstanding?: number;
    since: string | null;
    events: AgentEvent[];
  };
  sources: Record<string, string>;
  device: {
    connected: boolean;
    reason?: string;
    device_id?: string;
    warning?: string;
    last_error?: string;
  } | null;
}

export interface Frame {
  w: number;
  h: number;
  /** 每格 rrggbb，行优先 */
  pix: string;
  connected: boolean;
}

/** 6x6 画板上的一格 [x, y]。数组顺序就是「画出来」时点亮的顺序。 */
export type Cell = [number, number];

/** 一个点阵效果的内容，不带 id 和名字。POST /v1/preview 收的就是这个。 */
export interface MatrixEffect {
  effect: string;
  color: string;
  period_ms?: number;
  /** 逐帧动画的各帧：每帧六组十六进制数字，一组一行、一位一格，0 是灭、f 是最亮 */
  frames?: string[];
  /** 每帧（点阵）或每步（背光的自己选键）停多少毫秒 */
  frame_ms?: number;
  /** 只播一遍，停在最后一帧 */
  once?: boolean;
}

/** 一个背光效果的内容，不带 id 和名字。 */
export interface KeysEffect {
  effect: string;
  color: string;
  period_ms?: number;
  /** 效果是 pick（自己选键）时的各步，每步是要点亮的键的 id */
  steps?: string[][];
  frame_ms?: number;
  /** 按位置算的效果反过来走 */
  reverse?: boolean;
  /** 光头或波长占整板宽度的比例，0 或不带表示默认 */
  width?: number;
}

/** 点阵效果库里的一项。 */
export interface MatrixLook extends MatrixEffect {
  id: string;
  name: string;
}

/** 背光效果库里的一项。 */
export interface KeysLook extends KeysEffect {
  id: string;
  name: string;
}

/** 场景：一个点阵效果加一个背光效果，空串表示那一块不显示。 */
export interface Scene {
  id: string;
  name: string;
  matrix: string;
  keys: string;
}

/** 事件表里的一条：来源 + 状态 → 场景。sources 为空表示任意来源。 */
export interface LookEvent {
  sources: string[];
  kind: string;
  scene: string;
}

/** 新建点阵效果时可以套用的模板。帧由后端给，界面不维护这张表。 */
export interface MatrixTemplate {
  name: string;
  effect: MatrixEffect;
}

/** 已知的来源。用户的事件里也可能有不在这张表里的 id。 */
export interface SourceInfo {
  id: string;
  name: string;
}

/** 三个库加事件，见 docs/decisions/0005-灯效拆成三个库加事件.md */
export interface LooksDoc {
  kinds: string[];
  matrix_effects: string[];
  keys_effects: string[];
  /** 画板边长 */
  grid: number;
  matrix_templates: MatrixTemplate[];
  /** 内置点阵效果出厂时的样子，键是 id；改坏了恢复用 */
  matrix_presets: Record<string, MatrixEffect>;
  sources: SourceInfo[];
  matrix: MatrixLook[];
  keys: KeysLook[];
  scenes: Scene[];
  events: LookEvent[];
  /** 默认场景的 id：什么都没触发时显示它，空串表示不显示 */
  idle: string;
}

/** PUT /v1/looks 收的部分：整份替换 */
export type LooksBody = Pick<
  LooksDoc,
  "matrix" | "keys" | "scenes" | "events" | "idle"
>;

/** 在键盘上演示：三选一 */
export type DemoTarget =
  { scene: string } | { matrix: string } | { keys: string };

export interface Preview {
  w: number;
  h: number;
  interval_ms: number;
  frames: string[];
}

export interface Settings {
  brightness: number;
  warning?: string;
}

export interface Binding {
  /** 触发键，F13–F24 */
  key: string;
  action: "hold" | "tap" | "run" | "none";
  /** 快捷键，例如 Ctrl+Shift+Space；hold 和 tap 用 */
  keys?: string;
  /** 要运行的命令；run 用 */
  command?: string;
}

export interface KeysDoc {
  bindings: Binding[];
  live: {
    supported: boolean;
    backlight_supported: boolean;
    reason?: string;
    last_error?: string;
    keys: Record<
      string,
      { pressed: boolean; last: string | null; count: number }
    >;
  };
  triggers: string[];
  actions: string[];
}

// ---- 键盘文件和多个面，见 docs/decisions/0004-键盘拆成面和控件.md 第 3、4、6 节 ----

/** 键盘文件里的一个按键。坐标单位是一个键宽，沿用 QMK info.json 的写法。 */
export interface KeyDef {
  id: string;
  label: string;
  x: number;
  y: number;
  w: number;
  h: number;
  /** 这个键在 keys 面里的灯下标；没有灯就不出现 */
  led?: number;
}

/** 键盘上除按键以外的部件。种类以后可能变多，不认识的种类画成一个空框。 */
export interface ModuleDef {
  id: string;
  type: "matrix" | "knob" | "macro" | (string & {});
  x: number;
  y: number;
  w: number;
  h: number;
  /** 只有点阵屏用 */
  cols?: number;
  rows?: number;
  /** 只有宏键用：这一组有几个键 */
  count?: number;
}

/** 一份键盘文件。 */
export interface Profile {
  id: string;
  name: string;
  /** device 是适配过的具体键盘（自动匹配），template 是通用配列模板（用户手选） */
  kind: "device" | "template";
  driver?: string;
  /** 灯下标在真机上核对过没有 */
  led_verified: boolean;
  keys: KeyDef[];
  modules?: ModuleDef[];
}

/** 支持档位：native 已适配、generic 走通用通道、preview 只能在界面上看 */
export type Tier = "native" | "generic" | "preview";

/** 设备上的一块能发光的面。live 为 false 表示只在界面上预览，键盘上这块不会亮。 */
export interface SurfaceInfo {
  id: string;
  kind: "matrix" | "keys" | "lighting";
  w?: number;
  h?: number;
  count?: number;
  live: boolean;
}

/** 电脑上插着的一把像键盘的设备，不管 tally 会不会控制它。 */
export interface KeyboardDevice {
  /** "vid:pid"，四位小写十六进制 */
  id: string;
  /** 设备自己报的名字，可能是空的 */
  name: string;
  /** tally 真的在控制的那把 */
  held: boolean;
  hidden: boolean;
  /** 有专门的键盘文件 */
  adapted: boolean;
  /** 现在用的键盘文件名字；没适配也没选过时是空串 */
  profile: string;
}

export interface KeyboardInfo {
  /** 界面正在看的那把；一把都没插、或者后端较旧时没有 */
  device?: KeyboardDevice | null;
  profile: Profile;
  connected: boolean;
  tier: Tier;
  surfaces: SurfaceInfo[];
}

export interface KeyboardList {
  profiles: { id: string; name: string; kind: "device" | "template" }[];
  selected: string;
  /** 旧版后端没有下面两个 */
  devices?: KeyboardDevice[];
  viewing?: string;
}

/** 一个面的一帧。matrix 面有 w、h，按行优先；keys 面有 count，按灯下标排。 */
export interface SurfaceFrame {
  w?: number;
  h?: number;
  count?: number;
  /** 每格 rrggbb 连在一起 */
  pix: string;
}

/** 整把键盘的预览：每一帧就是 KeyboardFrame 的 surfaces。 */
export interface KeyboardPreview {
  interval_ms: number;
  frames: Record<string, SurfaceFrame>[];
}

export interface KeyboardFrame {
  connected: boolean;
  /** 键是面的 id */
  surfaces: Record<string, SurfaceFrame>;
}

/** 带 HTTP 状态码的错误。status 为 0 表示根本没连上。界面靠 404 判断后端版本过旧。 */
export class ApiError extends Error {
  status: number;
  constructor(message: string, status: number) {
    super(message);
    this.status = status;
  }
}

async function call<T>(
  method: string,
  path: string,
  body?: unknown,
): Promise<T> {
  let res: Response;
  try {
    res = await fetch(path, {
      method,
      headers: {
        Authorization: `Bearer ${token}`,
        ...(body ? { "Content-Type": "application/json" } : {}),
      },
      body: body ? JSON.stringify(body) : undefined,
    });
  } catch {
    throw new ApiError(
      "连不上 tally，它可能已经退出了。重新打开 tally 后这里会自己恢复。",
      0,
    );
  }
  if (res.status === 204) return undefined as T;
  const data = await res.json().catch(() => null);
  if (!res.ok)
    throw new ApiError(data?.error ?? `请求失败（${res.status}）`, res.status);
  return data as T;
}

/** 后端没有这个接口：旧版 tally 把不认识的路径交给静态文件服务，回 404。 */
export const isMissingEndpoint = (e: unknown) =>
  e instanceof ApiError && (e.status === 404 || e.status === 405);

export const api = {
  desktopChat: (app: "chatgpt" | "claude", enabled: boolean) =>
    call<void>("PUT", `/v1/${app}`, { enabled }),
  diag: () => call<Diag>("GET", "/v1/diag"),
  frame: () => call<Frame>("GET", "/v1/frame"),
  looks: () => call<LooksDoc>("GET", "/v1/looks"),
  saveLooks: (b: LooksBody) => call<LooksDoc>("PUT", "/v1/looks", b),
  demo: (t: DemoTarget) => call<void>("POST", "/v1/demo", { ...t, seconds: 4 }),
  settings: () => call<Settings>("GET", "/v1/settings"),
  saveSettings: (brightness: number) =>
    call<Settings>("PUT", "/v1/settings", { brightness }),
  keys: () => call<KeysDoc>("GET", "/v1/keys"),
  saveKeys: (b: Binding[]) => call<KeysDoc>("PUT", "/v1/keys", b),
  preview: (e: MatrixEffect) => call<Preview>("POST", "/v1/preview", e),
  previewKeyboard: (b: {
    matrix: MatrixEffect | null;
    keys: KeysEffect | null;
  }) => call<KeyboardPreview>("POST", "/v1/preview/keyboard", b),
  keyboards: () => call<KeyboardList>("GET", "/v1/keyboards"),
  keyboard: () => call<KeyboardInfo>("GET", "/v1/keyboard"),
  selectKeyboard: (profile: string) =>
    call<KeyboardInfo>("PUT", "/v1/keyboard", { profile }),
  viewKeyboard: (device: string) =>
    call<KeyboardInfo>("PUT", "/v1/keyboard", { device }),
  hideKeyboard: (id: string, hidden: boolean) =>
    call<KeyboardList>("PUT", `/v1/keyboards/${id}`, { hidden }),
  keyboardFrame: () => call<KeyboardFrame>("GET", "/v1/keyboard/frame"),
  /** 校准灯位：键盘上只点亮这一颗灯；null 表示结束校准 */
  calibrate: (led: number | null) =>
    call<{ count: number }>("POST", "/v1/keyboard/calibrate", { led }),
  /** 保存校准结果：键 id → 灯号，没出现的键记成没有灯 */
  saveLEDs: (leds: Record<string, number>) =>
    call<KeyboardInfo>("PUT", "/v1/keyboard/leds", { leds }),
};
