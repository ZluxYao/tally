import { useCallback, useEffect, useState } from "react";
import {
  api,
  type Diag,
  type KeyboardList,
  type LooksBody,
  type LooksDoc,
} from "./api";
import { DeviceSwitch } from "./DeviceSwitch";
import { Effects } from "./Effects";
import { Events } from "./Events";
import { Keyboard } from "./Keyboard";
import { Keys } from "./Keys";
import { usePoll } from "./poll";
import { Sources } from "./Sources";

// 页面不放进 location.hash：hash 已经被桌面版拿来传接入结果（#codex=ready、#codexError=…）
const PAGES = [
  { id: "keyboard", name: "键盘" },
  { id: "effects", name: "灯效" },
  { id: "events", name: "事件" },
  { id: "keys", name: "按键" },
  { id: "sources", name: "来源" },
] as const;
type Page = (typeof PAGES)[number]["id"];

export function App() {
  const [page, setPage] = useState<Page>("keyboard");
  const [diag, diagError] = usePoll<Diag>(api.diag, 1000);
  const [doc, setDoc] = useState<LooksDoc | null>(null);
  // 侧栏顶上的设备选择要知道插着哪些、在看哪把；插拔要能跟上，所以轮询
  const [kbs, , setKbs] = usePoll<KeyboardList>(api.keyboards, 3000);
  const viewing = kbs?.viewing ?? "";
  const [notice, setNotice] = useState("");

  useEffect(() => {
    api.looks().then(setDoc, (e: Error) => setNotice(e.message));
  }, []);

  // 当前状态的灯光颜色就是界面的强调色：第一条状态对得上的事件 → 场景 → 点阵效果的颜色，没有点阵就用背光的。
  // 这里不管来源，只是给界面上个色，不必和后端的匹配一模一样
  const kind = diag?.state.kind ?? "idle";
  const stateColor = (() => {
    if (kind === "idle" || !doc) return undefined;
    const ev = doc.events.find((e) => e.kind === kind);
    const scene = ev && doc.scenes.find((s) => s.id === ev.scene);
    if (!scene) return undefined;
    return (
      doc.matrix.find((m) => m.id === scene.matrix)?.color ??
      doc.keys.find((k) => k.id === scene.keys)?.color
    );
  })();
  useEffect(() => {
    document.documentElement.style.setProperty(
      "--state",
      stateColor ?? "#171a21",
    );
  }, [stateColor]);

  const saveLooks = useCallback(
    async (next: LooksBody) => {
      if (!doc) return;
      setDoc({ ...doc, ...next });
      try {
        setDoc(await api.saveLooks(next));
        setNotice("");
      } catch (e) {
        setNotice((e as Error).message);
        api.looks().then(setDoc, () => {});
      }
    },
    [doc],
  );

  return (
    <div className="mx-auto flex min-h-screen max-w-6xl flex-col sm:flex-row">
      <nav
        aria-label="页面"
        className="sticky top-0 z-10 flex shrink-0 gap-1 border-b border-line bg-case/90 px-3 py-2 backdrop-blur sm:h-screen sm:w-40 sm:flex-col sm:border-r sm:border-b-0 sm:px-4 sm:py-8"
      >
        <span className="hidden px-3 pb-6 text-lg font-semibold tracking-tight sm:flex sm:items-center sm:gap-2">
          <span className="tally-dot size-2.5 rounded-full" aria-hidden />
          tally
        </span>
        <DeviceSwitch
          list={kbs}
          onChanged={() => api.keyboards().then(setKbs, () => {})}
          onError={setNotice}
        />
        {PAGES.map((p) => (
          <button
            key={p.id}
            aria-current={page === p.id ? "page" : undefined}
            onClick={() => setPage(p.id)}
            className={`flex-1 rounded-lg px-3 py-2 text-center text-sm sm:flex-none sm:text-left ${
              page === p.id
                ? "bg-white font-semibold shadow-sm"
                : "text-dim hover:bg-white/60 hover:text-ink"
            }`}
          >
            {p.name}
          </button>
        ))}
        <span className="mt-auto hidden px-3 text-xs leading-relaxed text-dim sm:block">
          tally {diag?.version}
          <br />
          已运行 {diag?.uptime}
        </span>
      </nav>

      <main className="min-w-0 flex-1 px-5 py-8 sm:px-10 sm:py-10">
        {notice && page !== "effects" && page !== "events" && (
          <p role="alert" className="mb-6 text-sm text-red-700">
            {notice}
          </p>
        )}
        {page === "keyboard" && (
          <Keyboard
            key={viewing}
            diag={diag}
            diagError={diagError}
            onNotice={setNotice}
          />
        )}
        {page === "effects" && (
          <Effects
            // 灯效页按在看的那把键盘决定显示哪几个库，换了一把要重新取
            key={viewing}
            doc={doc}
            notice={notice}
            onSave={saveLooks}
            onError={setNotice}
          />
        )}
        {page === "events" && (
          <Events doc={doc} notice={notice} onSave={saveLooks} />
        )}
        {page === "keys" && <Keys />}
        {page === "sources" && <Sources diag={diag} />}
      </main>
    </div>
  );
}
