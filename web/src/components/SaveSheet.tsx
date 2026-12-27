import { useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { CloudDownload, LoaderCircle } from "lucide-react";
import { send } from "../api";
import { iconOf } from "../files";
import { haptic } from "../haptics";
import { k, t, useLang } from "../i18n";
import { draft, isBook, mediaOf, nameOf, partsOf } from "../saving";
import type { Guess, Match, MatchWork, SaveAs, WorkKind } from "../saving";
import { DstRow, useDst } from "../pages/search/dst";
import { FollowButton } from "../pages/downloads/FollowButton";
import { Cover } from "./Cover";
import { LibraryBadge, PreviewLibrary, useLibraryStatus } from "./LibraryStatus";
import { sourceName } from "./MetaPick";
import { PickSheet } from "./PickSheet";
import { Sheet, toast } from "./Sheet";

// SaveItem 是要下载的那一条：搜到的资源带编号，粘贴的链接带网址。tidy 是 old 时 Lumibox 还不会整理名字。
export interface SaveItem {
  fromFollow?: boolean;
  recommended?: string;
  facts?: string; // 从会话打开时，展示本次手动搜索返回的来源和大小。
  id?: string;
  link?: string;
  title: string; // 资源原来的名字；磁力链没带名字时是空的
  guess: Guess;
  tidy: "ok" | "old" | "";
}

// How 是名字怎么定的：都没有就去核对，pick 是点中了哪一部，save 是自己写的。换了目录时照它再算一次。
interface How {
  kind?: WorkKind;
  pick?: { source: string; id: string };
  save?: SaveAs;
}

const wait = 2500; // 核对这么久还没回来，就先按资源名里的写（连同问一次后端，三秒内画得出来）
const downloads = "/downloads";

// 资源名里点和下划线后面、目录的斜杠后面都能换行，不会把一个词从中间断开。
export const breakable = (s: string) => s.replace(/[._/]+/g, "$&\u200b");

const maybeText = (w: MatchWork) =>
  isBook(w.kind) && w.author ? t("可能是《{title}》（{author}）。", { title: w.title, author: w.author }) : w.year ? t("可能是《{title}》({year})。", { title: w.title, year: w.year }) : t("可能是《{title}》。", { title: w.title });

// stateText 是状态行：名字对上了没有。checking 是先画了资源名里的，资料库还没回来。
function stateText(m: Match, checking: boolean): string {
  if (checking) return t("先按资源名里的写，还在核对…");
  const source = m.save.source ? sourceName[m.save.source] : "";
  switch (m.state) {
    case "ok":
      return m.joined ? t("和 {source} 对上了，放进已有的“{name}”。", { source, name: m.save.folder }) : t("和 {source} 对上了。", { source });
    case "maybe":
      return maybeText(m.results[0]);
    case "pick":
      return isBook(m.save.kind) ? t("有 {n} 本同名的。", { n: m.results.length }) : t("有 {n} 部同名的。", { n: m.results.length });
    case "down":
      return t("资料库连不上，先按资源名里的写。");
    case "taken":
      return t("已经有一部同名的，换个名字再存。");
    case "own":
      return t("按你写的来。");
    case "remembered":
      return t("已采用你记住的作品名。");
    case "other":
      return m.save.title ? t("按你写的来。") : t("没看出是影片还是书，照原样存。");
    default:
      return t("没对上资料库，先按资源名里的写。");
  }
}

// restText 说没列出来的那些文件会怎样。
function restText(m: Match): string {
  if (m.rest === "keep") return t("里面的文件保持原来的名字。");
  if (m.rest === "unread") return isBook(m.save.kind) ? t("认不出第几卷第几话的，保持原来的名字。") : t("认不出第几集的，保持原来的名字。");
  return m.rest === "raw" ? t("原样存进去，不另建文件夹。") : "";
}

const same = (a: Match, b: Match) => a.save.kind === b.save.kind && nameOf(a.save) === nameOf(b.save) && JSON.stringify(a.lines) === JSON.stringify(b.lines);

// suggest 把晚到的“对上了”变成一个候选：名字已经画出来了，换不换由你点。
function suggest(m: Match): Match {
  const { source, id, kind, title, author, year } = m.save;
  return m.state === "ok" && source ? { ...m, state: "maybe", results: [{ source, id, kind, title, original: "", author, year, poster: m.poster }] } : m;
}

const noLibrary: Record<string, string> = { comic: k("还没有选漫画的目录，存好以后在“文件”里看。"), novel: k("还没有选小说的目录，存好以后在“文件”里看。") };

// SaveSheet 是按“下载”之前的那个弹窗：先核对是哪一部，看清楚会存成什么、存到哪里，再交给 Lumibox。
// 名字只画一次：三秒内核对好了直接画结果，没回来就先画资源名里的，之后到的只改状态行。
export function SaveSheet({ item, onClose, onSaved, onExpired, onCorrection }: {
  item: SaveItem; onClose: () => void; onSaved: () => void; onExpired?: () => void; onCorrection?: () => void;
}) {
  const lang = useLang();
  const plain = item.tidy === "old";
  const plainStatus = useLibraryStatus(plain && item.id ? [item.id] : []);
  const [work, setWork] = useState(item.guess.kind);
  const media = mediaOf(work);
  const d = useDst(media, work === item.guess.kind ? item.recommended : undefined, item.fromFollow ? item.recommended : undefined);
  const [view, setView] = useState<Match | null>(null); // 画出来的，按“下载”就存成它
  const [late, setLate] = useState<Match | null>(null); // 画好以后才到的，只用来写状态行
  const [checking, setChecking] = useState(false);
  const [busy, setBusy] = useState(!plain);
  const [failed, setFailed] = useState("");
  const [moved, setMoved] = useState(false); // 提交时发现文件夹变了，已经换成新的
  const [sending, setSending] = useState(false);
  const [picking, setPicking] = useState<string | null | false>(false); // 第二个弹窗：开着时是正在处理的那一条，没有在处理是 null
  const how = useRef<How>({});
  const asked = useRef(""); // 已经按哪个目录算过
  const seq = useRef(0);
  const [again, setAgain] = useState(0);
  const what = item.id ? { id: item.id } : { name: item.link };

  const show = (m: Match) => {
    setView(m);
    setLate(null);
    setChecking(false);
    setBusy(false);
    setFailed("");
    setMoved(false);
  };

  // 打开时、换了目录时算一次。
  useEffect(() => {
    if (plain || !d.ready || !d.dst || asked.current === d.dst) return;
    asked.current = d.dst;
    const n = ++seq.current;
    const live = () => seq.current === n;
    const body = { ...what, dst: d.dst, lang, ...how.current };
    let shown: Match | null = null;
    setBusy(true);
    setLate(null);
    const timer = window.setTimeout(() => {
      if (how.current.pick || how.current.save) return;
      send<Match>("POST", "/names/match", { ...body, quick: true }).then(
        (m) => {
          if (!live() || shown) return;
          shown = m;
          show(m);
          setChecking(m.state !== "other" && m.state !== "remembered");
        },
        () => null, // 核对的那个会说为什么
      );
    }, wait);
    const arrive = (m: Match) => {
      if (!live()) return;
      window.clearTimeout(timer);
      if (!shown || same(shown, m)) show(m);
      else {
        setLate(suggest(m));
        setChecking(false);
      }
      shown = shown ?? m;
    };
    (async () => {
      try {
        const m = await send<Match>("POST", "/names/match", body);
        arrive(m);
        if (m.state !== "none" || !live()) return;
        const m2 = await send<Match>("POST", "/names/ask", body).catch(() => null); // 接了模型的再问它一次
        if (m2 && m2.state !== "none") arrive(m2);
      } catch (err) {
        if (!live()) return;
        window.clearTimeout(timer);
        const e = err as Error & { code?: string };
        if (e.code === "resource_gone") {
          toast.error(e.message);
          return (onExpired ?? onClose)();
        }
        setBusy(false);
        setChecking(false);
        if (!shown || e.code === "dst_gone") setFailed(e.message);
      }
    })();
    return () => window.clearTimeout(timer);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [d.dst, d.ready, again]);
  useEffect(() => () => {
    seq.current++;
    asked.current = "";
  }, []);

  // choose 换成选中的那一部；换了一类东西、又没自己选过目录时，目录也换成那一类的。
  const choose = async (next: How) => {
    const kind = next.save?.kind ?? next.kind ?? view?.save.kind ?? work;
    // 电影和剧集共用视频库。手动修正类型后，不能继续用原分类的推荐。
    const dst = d.at(mediaOf(kind), kind === item.guess.kind ? item.recommended : "");
    const n = ++seq.current;
    setBusy(true);
    try {
      const m = await send<Match>("POST", "/names/match", { ...what, dst, lang, ...next });
      if (seq.current !== n) return;
      how.current = next;
      asked.current = dst;
      setWork(m.save.kind);
      show(m);
      setPicking(false);
    } catch (err) {
      if (seq.current !== n) return;
      setBusy(false);
      setChecking(false);
      setPicking((p) => p !== false && null);
      const e = err as Error & { code?: string };
      toast.error(e.message);
      if (e.code === "resource_gone") onExpired?.();
    }
  };

  const now = late ?? view;
  const remember = async () => {
    if (busy || !view?.correction || sending) return;
    const forget = view.remembered;
    const n = ++seq.current;
    setBusy(true);
    try {
      const { stamp } = await send<{ stamp: string }>("POST", "/names/correction", {
        ...what, dst: d.dst, save: view.save, stamp: view.correction, forget,
      });
      if (seq.current !== n) return;
      how.current = {};
      onCorrection?.();
      if (forget) {
        setView(null);
        asked.current = "";
        setAgain((v) => v + 1);
      } else {
        show({ ...view, state: "remembered", correction: stamp, remembered: true });
      }
    } catch (err) {
      if (seq.current !== n) return;
      setBusy(false);
      toast.error((err as Error).message);
    }
  };
  const ready = plain ? d.ready && !!d.dst : !!view && !busy && !failed && now?.state !== "taken";
  const go = async () => {
    if (!ready || sending) return;
    setSending(true);
    const n = seq.current;
    const save = plain ? undefined : view!.save;
    try {
      if (item.id) await send("POST", `/resources/${encodeURIComponent(item.id)}/download`, { dst: d.dst, save });
      else await send("POST", "/offline", { urls: [item.link], dst: d.dst, save });
      haptic("done");
      d.keep();
      toast.ok(t("已交给 Lumibox，存到“{name}”。", { name: save?.folder || d.dst }), item.id ? { label: t("看下载任务"), to: downloads } : undefined);
      onSaved();
    } catch (err) {
      const e = err as Error & { code?: string; match?: Match };
      setSending(false);
      if (e.code === "resource_gone" && onExpired) {
        toast.error(e.message);
        if (seq.current === n) onExpired();
        return;
      }
      if (e.match) {
        show(e.match);
        setMoved(e.code === "folder_changed");
        if (e.code === "folder_changed") return;
      }
      toast.error(e.message, e.code === "lumibox_silent" ? { label: t("看下载任务"), to: downloads } : undefined);
    }
  };

  // 回车等于“下载”；焦点在别的按钮、链接上时是按它。
  const enter = useRef(go);
  enter.current = go;
  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      if (e.key !== "Enter" || e.isComposing || document.querySelector(".pop-cover[open]") || (e.target as Element | null)?.closest?.("button, a, input")) return;
      e.preventDefault();
      void enter.current();
    };
    document.addEventListener("keydown", on);
    return () => document.removeEventListener("keydown", on);
  }, []);

  const guess = item.guess;
  const other = view?.save.kind === "other";
  const title = view ? nameOf(view.save) || t("用原来的名字") : "";
  const Icon = iconOf(item.title, false);
  const change = (label: string, small = false) => (
    <button type="button" className={small ? "set-text-btn" : "btn btn-soft"} aria-haspopup="dialog" onClick={() => setPicking(null)}>
      {label}
    </button>
  );
  const acts = now && !busy && (
    <>
      {!checking && now.state === "maybe" && (
        <button type="button" className="btn btn-soft" onClick={() => choose({ kind: now.results[0].kind || undefined, pick: { source: now.results[0].source, id: now.results[0].id } })}>
          {t("就是它")}
        </button>
      )}
      {!checking && now.state === "maybe" ? change(t("都不是"), true) : change(moved || now.state === "ok" ? t("换一部") : !checking && now.state === "pick" ? t("选一部") : t("改一改"))}
    </>
  );

  return (
    <Sheet title={t("下载")} sub={!item.facts && item.title ? breakable(item.title) : undefined} quiet wide onClose={onClose}>
      <div className="save">
        {item.facts && <div className="resource-pick-summary">
          <strong><bdi>{breakable(item.title)}</bdi></strong>
          <span>{item.facts}</span>
        </div>}
        {plain ? (
          <>
            <p className="save-old">{t("现在的 Lumibox 还不能整理名字，这次按原来的名字存。更新 Lumibox 后就能整理。")}</p>
            {item.id && <LibraryBadge status={plainStatus[item.id]} />}
          </>
        ) : (
          <>
            <div className="save-head">
              <div className="save-cover">
                {!view && !failed ? (
                  <span className="skel" />
                ) : !view || other ? (
                  <span className="save-file">
                    <Icon size={30} strokeWidth={1.5} aria-hidden />
                  </span>
                ) : (
                  <Cover item={{ id: "", dir: "", kind: mediaOf(view.save.kind), title: view.save.title, subtitle: "", cover: view.poster, progress: 0 }} />
                )}
              </div>
              <div className="save-name">
                {view ? (
                  <>
                    <strong>{title}</strong>
                    <span>{partsOf(view.save)}</span>
                  </>
                ) : failed ? (
                  <strong>{guess.titles?.[0] ?? t("用原来的名字")}</strong>
                ) : (
                  <>
                    <strong aria-hidden>
                      <span className="skel skel-text">{guess.titles?.[0] ? nameOf({ title: guess.titles[0], year: isBook(guess.kind) ? 0 : (guess.year ?? 0) }) : t("用原来的名字")}</span>
                    </strong>
                    <span className="skel skel-line skel-w30" />
                  </>
                )}
              </div>
            </div>
            <div className="save-state" role="status">
              <span>
                {busy ? (
                  <>
                    <LoaderCircle size={15} className="spin" aria-hidden /> {t("正在核对片名…")}
                  </>
                ) : failed ? (
                  failed
                ) : moved && view ? (
                  t("刚发现已经有这部，会放进“{name}”。再按一次下载。", { name: view.save.folder })
                ) : (
                  now && stateText(now, checking)
                )}
              </span>
              <span className="save-acts">
                {failed ? (
                  <button
                    type="button"
                    className="btn btn-soft"
                    onClick={() => {
                      asked.current = "";
                      setFailed("");
                      setAgain((n) => n + 1);
                    }}
                  >
                    {t("再试一次")}
                  </button>
                ) : (
                  acts
                )}
              </span>
            </div>
            {!failed && !busy && view?.correction && (view.remembered || (view.state !== "taken" && (how.current.save || how.current.pick))) && (
              <button type="button" className="set-text-btn save-remember" disabled={sending} onClick={remember}>
                {view.remembered ? t("撤销作品名记忆") : t("记住这个作品名")}
              </button>
            )}
            {!failed && !busy && view && !other && <PreviewLibrary {...what} dst={d.dst} save={view.save} />}
            {!failed && (
              <section className="save-as" aria-busy={!view}>
                <h4>{t("会存成")}</h4>
                {view ? (
                  <>
                    {view.lines.length > 0 && (
                      <ul>
                        {view.lines.map((l, i) => (
                          <li key={i} style={{ paddingInlineStart: `${l.depth * 18}px` }}>
                            {breakable(l.text)}
                            {l.dir && <span className="save-slash"> /</span>}
                          </li>
                        ))}
                      </ul>
                    )}
                    {other && view.save.title ? <p>{t("放在你选的目录里，名字是“{name}”。", { name: view.save.title })}</p> : restText(view) && <p>{restText(view)}</p>}
                  </>
                ) : (
                  <ul aria-hidden>
                    {draft(guess).map((line, i) => (
                      <li key={i} style={{ paddingInlineStart: `${Math.min(i, 2) * 18}px` }}>
                        <span className="skel skel-text">{line}</span>
                      </li>
                    ))}
                  </ul>
                )}
              </section>
            )}
          </>
        )}
        <DstRow value={d} disabled={sending} />
        {!plain && d.none && (
          <p className="form-hint save-none">
            {t(noLibrary[media])}{" "}
            <Link to="/settings/lumibox" className="set-text-btn">
              {t("去设置")}
            </Link>
          </p>
        )}
      </div>
      <div className="sheet-actions save-go">
        {!item.fromFollow && !other && <FollowButton
          title={view?.save.title || guess.titles?.[0] || item.title}
          kind={view?.save.kind ?? guess.kind}
          season={view?.save.season ?? guess.season}
          year={view?.save.year ?? guess.year}
          dst={d.dst}
          disabled={sending || busy || !d.ready}
        />}
        <button type="button" className="btn btn-primary" disabled={!ready || sending} aria-busy={sending} onClick={go}>
          <CloudDownload size={18} strokeWidth={1.9} aria-hidden />
          {sending ? t("正在提交…") : t("下载")}
        </button>
      </div>
      {picking !== false && view && (
        <PickSheet
          save={view.save}
          guess={guess}
          from={now?.results[0]?.source || view.save.source || undefined}
          busy={picking}
          onPick={(r, kind) => {
            setPicking(r.id);
            void choose({ kind, pick: { source: r.source, id: r.id } });
          }}
          onWrite={(save) => {
            setPicking("own");
            void choose({ save });
          }}
          onClose={() => setPicking(false)}
        />
      )}
    </Sheet>
  );
}
