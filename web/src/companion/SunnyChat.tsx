import { ArrowUp, Ellipsis, Square, X } from "lucide-react";
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { useNavigate } from "react-router-dom";
import { get, send } from "../api";
import { haptic } from "../haptics";
import { k, t } from "../i18n";
import { ctl } from "./ctl";
import { setPref, usePref } from "./prefs";
import { drawn, sceneNow } from "./scene";
import type { Cat, Side } from "./spot";
import { ask, setHandoff } from "./talk";
import type { After, Said } from "./talk";

// 和小葵聊天的胶囊。她在哪就在哪说话：胶囊和回答的暖白卡片摆到她身边有地方的那一侧，短的就一句，长的能滚动。
// 只有手机上要打字时，胶囊贴着键盘或页签栏，她站到胶囊上面来。
// 回答只当纯文字显示。

const CHIPS: Record<Cat, string[]> = {
  video: [k("刚才说了啥？"), k("你觉得呢？")],
  novel: [k("这段在说什么？"), k("你觉得呢？")],
  comic: [k("这一页在演什么？"), k("你觉得呢？")],
  page: [],
};

export function SunnyChat({ ready, eye, side, kind }: { ready: boolean; eye: boolean; side: Side; kind: Cat }) {
  const navigate = useNavigate();
  const box = useRef<HTMLDivElement>(null);
  const row = useRef<HTMLDivElement>(null);
  const input = useRef<HTMLTextAreaElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const [text, setText] = useState("");
  const [said, setSaid] = useState<Said[]>([]);
  const [now, setNow] = useState<string | null>(null); // 正在说的这一句；null 是没在说
  const [error, setError] = useState<string | null>(null);
  const [all, setAll] = useState(false); // 展开看之前聊的
  const [menu, setMenu] = useState(false);
  const [after, setAfter] = useState<After>({}); // 刚记住了什么、要不要忘掉
  // 漫画的画面和字幕、正文分开问：画面会发给看图的那个模型
  const look = kind === "comic" ? "pages" : "context";
  const asked = kind === "comic" ? "aleph.sunny.asked.pages" : "aleph.sunny.asked";
  const eyes = usePref(look);
  const running = useRef<AbortController | null>(null);
  const canSee = kind === "video" || kind === "novel" || (kind === "comic" && eye && drawn(sceneNow(false)));
  // 第一次在看片、看书时打开聊天就问一次；答过以后不再主动问，想改点“没在看”
  const [consent, setConsent] = useState(() => ready && canSee && !eyes && !localStorage.getItem(asked));
  const answer = (ok: boolean) => {
    localStorage.setItem(asked, "1");
    if (ok) setPref(look, true);
    setConsent(false);
  };
  const scene = canSee ? sceneNow(false) : null;

  useEffect(() => {
    if (ready) get<{ messages: Said[] }>("/sunny/chat").then((r) => setSaid(r.messages), () => null);
    if (window.matchMedia("(min-width: 900px)").matches) input.current?.focus(); // 手机上不自动弹键盘
    return () => running.current?.abort();
  }, [ready]);

  // 摆到她身边；手机上要打字时贴着键盘，摆好以后告诉她站到哪
  const place = useCallback(() => {
    const vv = window.visualViewport;
    const el = box.current;
    if (!el) return;
    // 从 iPhone 主屏幕打开时 innerHeight 会少一截状态栏，量她自己这一层的底边才准
    const end = (el.offsetParent ?? document.documentElement).getBoundingClientRect().bottom;
    const W = window.innerWidth;
    if (!ready || W >= 900) {
      ctl.capsule(0);
      const { x, y, tall } = ctl.feet;
      const left = x < W / 2;
      const gap = tall * 0.68; // 她的中线到卡片边
      const room = (left ? W - x : x) - gap - 16;
      const css = (o: Record<string, string>) => Object.entries(o).forEach(([key, v]) => (key.startsWith("--") ? el.style.setProperty(key, v) : (el.style[key as "left"] = v)));
      if (room >= 240) {
        el.dataset.near = left ? "left" : "right"; // 她在卡片的哪一边
        // 她站得高、上面放不下长回答时，回答往下展开
        const down = ready && y < 350;
        el.toggleAttribute("data-down", down);
        const edge = `${Math.round(left ? x + gap : W - x + gap)}px`;
        css({ left: left ? edge : "auto", right: left ? "auto" : edge, top: "auto", bottom: `${Math.round(end - y)}px`, width: `${Math.round(Math.min(400, room))}px`, "--sunny-face": `${Math.round(tall * 0.5)}px`, "--sunny-room": `${Math.round((down ? end - y : y) - 170)}px` });
      } else {
        // 手机上她站在中间，两边都放不下：摆到她头顶上，头顶也不够就摆到脚下
        const w = Math.min(320, W - 24);
        const at = Math.max(12, Math.min(W - 12 - w, x - w / 2));
        const over = y - tall > 170;
        el.dataset.near = over ? "under" : "over";
        css({ left: `${Math.round(at)}px`, right: "auto", top: over ? "auto" : `${Math.round(y + 12)}px`, bottom: over ? `${Math.round(end - y + tall + 6)}px` : "auto", width: `${w}px`, "--sunny-tail": `${Math.round(Math.max(18, Math.min(w - 18, x - at)))}px` });
      }
      return;
    }
    if (el.dataset.near) {
      delete el.dataset.near;
      delete el.dataset.down;
      el.style.cssText = "";
    }
    const kb = vv ? Math.max(0, end - vv.offsetTop - vv.height) : 0;
    const bar = document.querySelector(".tabbar")?.getBoundingClientRect();
    const floor = bar && bar.height ? end - bar.top : 0;
    el.style.setProperty("--sunny-up", `${Math.round(Math.max(kb, floor))}px`);
    ctl.capsule(row.current?.getBoundingClientRect().top ?? 0);
  }, [ready]);
  useLayoutEffect(place);
  useEffect(() => {
    const vv = window.visualViewport;
    vv?.addEventListener("resize", place);
    vv?.addEventListener("scroll", place);
    window.addEventListener("resize", place);
    ctl.follow(place);
    return () => {
      ctl.follow(null);
      vv?.removeEventListener("resize", place);
      vv?.removeEventListener("scroll", place);
      window.removeEventListener("resize", place);
    };
  }, [place]);

  // 点外面、按 Esc 收起；正在打字或者她正在说的时候点外面不收
  const keep = !!text || now !== null;
  const keepRef = useRef(keep);
  keepRef.current = keep;
  useEffect(() => {
    const off = (e: PointerEvent) => {
      const el = e.target as Element;
      if (keepRef.current || el.closest(".sunny-chat, .sunny-hit")) return;
      ctl.closeChat();
    };
    const esc = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      e.stopPropagation();
      ctl.closeChat();
      document.querySelector<HTMLElement>(".sunny-hit")?.focus();
    };
    document.addEventListener("pointerdown", off);
    window.addEventListener("keydown", esc, true);
    return () => {
      document.removeEventListener("pointerdown", off);
      window.removeEventListener("keydown", esc, true);
    };
  }, []);

  useEffect(() => {
    list.current?.scrollTo({ top: list.current.scrollHeight });
  }, [now, said, all]);

  const go = async (q: string) => {
    q = q.trim();
    if (!q || running.current) return;
    haptic("tap");
    const ctlr = new AbortController();
    running.current = ctlr;
    setText("");
    setError(null);
    setAfter({});
    setMenu(false);
    setNow("");
    const at = Math.floor(Date.now() / 1000);
    setSaid((l) => [...l, { role: "user", text: q, at }]);
    // 很快就回的不摆姿势；等了一会儿才托腮想
    const think = window.setTimeout(() => ctl.mood("think"), 1200);
    let full = "";
    try {
      const end = await ask(q, ctlr.signal, (s) => {
        window.clearTimeout(think);
        if (!full) ctl.mood("talk");
        full += s;
        setNow(full);
      });
      if (!full) throw new Error(t("她没说话，再问一次试试。"));
      setSaid((l) => [...l, { role: "assistant", text: full, at }]);
      setAfter(end);
      ctl.mood("idle");
      ctl.smile();
    } catch (e) {
      if (full) setSaid((l) => [...l, { role: "assistant", text: full, at }]);
      if ((e as Error).name !== "AbortError") {
        setError((e as Error).message);
        if (!full) setText(q);
      }
      ctl.mood("idle");
    } finally {
      window.clearTimeout(think);
      running.current = null;
      setNow(null);
    }
  };

  const drop = (id: string) => send("DELETE", `/sunny/memory/${id}`).then(() => setAfter({}), (e: Error) => setError(e.message));
  const place2 = (mode: "stand" | "edge" | "tucked", s: Side) => () => ctl.place(mode, s);
  const shown = all ? said : said.slice(said.map((m) => m.role).lastIndexOf("user"));
  const lastAsk = [...said].reverse().find((m) => m.role === "user")?.text;
  const card = ready && (shown.length > 0 || now !== null || error);

  return (
    <div className="sunny-chat" data-side={side} data-kind={kind} ref={box} role="group" aria-label={t("和小葵说话")}>
      {consent ? (
        <div className="sunny-card" role="alertdialog" aria-label={t("让小葵看你正在看的内容？")}>
          <strong>{t("让小葵看你正在看的内容？")}</strong>
          <p>{kind === "comic" ? t("你和她聊天、她自己找话说的时候，你正翻到的这一页会发给你给她接的看图模型。后面的页不会发。") : t("你和她聊天时，刚放过的字幕或刚读过的正文（最多两分钟或 1500 字）会发给你给她接的模型。后面的情节不会发，设置、文件和主机里的内容也不会发。")}</p>
          <div className="sunny-card-acts">
            <button type="button" onClick={() => answer(false)}>
              {t("先不用")}
            </button>
            <button type="button" onClick={() => answer(true)}>
              {t("让她看")}
            </button>
          </div>
        </div>
      ) : !ready ? (
        <div className="sunny-card">
          <p>{t("我还不会聊天。给我接一个模型就会了，很便宜的。")}</p>
          <div className="sunny-card-acts">
            <button type="button" onClick={() => navigate("/settings/sunny")}>
              {t("去设置")}
            </button>
            <button type="button" onClick={() => ctl.closeChat()}>
              {t("知道了")}
            </button>
          </div>
        </div>
      ) : (
        card && (
          <div className="sunny-card" aria-live="polite" aria-busy={now !== null}>
            <div className="sunny-lines" ref={list}>
              {shown.map((m, i) => (
                <p key={`${m.at}-${i}`} className={m.role === "user" ? "sunny-you" : undefined}>
                  {m.text}
                </p>
              ))}
              {now !== null && <p className={now ? undefined : "sunny-dots"}>{now || "…"}</p>}
              {after.saved && (
                <p className="sunny-note">
                  {t("记住了：{text}", { text: after.saved.text })}
                  <button type="button" onClick={() => drop(after.saved!.id)}>
                    {t("撤销")}
                  </button>
                </p>
              )}
              {after.forget && (
                <p className="sunny-note">
                  {t("要忘掉这条吗：{text}", { text: after.forget.text })}
                  <button type="button" onClick={() => drop(after.forget!.id)}>
                    {t("忘掉")}
                  </button>
                  <button type="button" onClick={() => setAfter({})}>
                    {t("取消")}
                  </button>
                </p>
              )}
              {after.refused && <p className="sunny-note">{t("这句像是有密码、密钥或者联系方式，没有记。")}</p>}
              {error && <p className="sunny-err">{error}</p>}
            </div>
            {now === null && (
              <div className="sunny-card-acts">
                {said.length > 2 && (
                  <button type="button" onClick={() => setAll(!all)}>
                    {all ? t("只看刚才的") : t("看之前聊的")}
                  </button>
                )}
                {lastAsk && (
                  <button
                    type="button"
                    onClick={() => {
                      setHandoff(lastAsk);
                      ctl.closeChat();
                      navigate("/agent?c=new");
                    }}
                  >
                    {t("拿去问 Agent")}
                  </button>
                )}
              </div>
            )}
          </div>
        )
      )}
      <div className="sunny-row" ref={row}>
        {ready &&
          canSee &&
          eyes &&
          CHIPS[kind].map((c) => (
            <button key={c} type="button" className="sunny-chip" disabled={now !== null} onClick={() => go(t(c))}>
              {t(c)}
            </button>
          ))}
        {ready && canSee && (
          <button type="button" className={eyes ? "sunny-chip sunny-eye sunny-eye-on" : "sunny-chip sunny-eye"} aria-pressed={eyes} onClick={() => (eyes ? setPref(look, false) : setConsent(true))}>
            {eyes ? t("在看 {at}", { at: scene?.clock ?? "" }) : t("没在看")}
          </button>
        )}
      </div>
      {/* 没接模型时聊不了，不摆输入框 */}
      {ready && (
      <form
        className="sunny-cap"
        onSubmit={(e) => {
          e.preventDefault();
          go(text);
        }}
      >
        <button type="button" className="sunny-btn" aria-label={t("更多")} aria-haspopup="menu" aria-expanded={menu} onClick={() => setMenu(!menu)}>
          <Ellipsis size={20} aria-hidden />
        </button>
        <textarea
          ref={input}
          rows={1}
          maxLength={500}
          placeholder={t("跟小葵说点什么…")}
          aria-label={t("跟小葵说点什么…")}
          value={text}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            e.stopPropagation(); // 播放器和漫画的快捷键别跟着动
            if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
              e.preventDefault();
              go(text);
            }
          }}
        />
        {now !== null ? (
          <button type="button" className="sunny-go" aria-label={t("停下")} onClick={() => running.current?.abort()}>
            <Square size={13} fill="currentColor" aria-hidden />
          </button>
        ) : text.trim() ? (
          <button type="submit" className="sunny-go" aria-label={t("发送")}>
            <ArrowUp size={18} strokeWidth={2.4} aria-hidden />
          </button>
        ) : (
          <button type="button" className="sunny-btn" aria-label={t("关闭")} onClick={() => ctl.closeChat()}>
            <X size={19} aria-hidden />
          </button>
        )}
        {menu && (
          <div className="sunny-menu" role="menu" aria-label={t("更多")}>
            {(
              [
                [k("站在左边"), place2("stand", "left")],
                [k("站在右边"), place2("stand", "right")],
                [k("从左边探头"), place2("edge", "left")],
                [k("从右边探头"), place2("edge", "right")],
                [k("收起来"), place2("tucked", side)],
                [k("回到默认的位置"), () => (ctl.closeChat(), ctl.reset())],
              ] as [string, () => void][]
            ).map(([label, f]) => (
              <button key={label} type="button" role="menuitem" className="menu-item" onClick={f}>
                {t(label)}
              </button>
            ))}
            {said.length > 0 && (
              <button
                type="button"
                role="menuitem"
                className="menu-item"
                onClick={() => {
                  setMenu(false);
                  send("DELETE", "/sunny/chat").then(() => setSaid([]), () => null);
                }}
              >
                {t("清空这次聊天")}
              </button>
            )}
            <button type="button" role="menuitem" className="menu-item" onClick={() => navigate("/settings/memory")}>
              {t("记忆")}
            </button>
            <button type="button" role="menuitem" className="menu-item" onClick={() => navigate("/settings/sunny")}>
              {t("角色设置")}
            </button>
          </div>
        )}
      </form>
      )}
    </div>
  );
}
