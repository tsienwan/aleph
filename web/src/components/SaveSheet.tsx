import { useEffect, useId, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { ChevronDown, CloudDownload, File, Folder, LoaderCircle, Pencil } from "lucide-react";
import { send } from "../api";
import { iconOf } from "../files";
import { haptic } from "../haptics";
import { k, t, useLang } from "../i18n";
import { draft, isBook, mediaOf, nameOf, partsOf } from "../saving";
import type { Guess, Match, MatchWork, SaveAs, WorkKind } from "../saving";
import { DstRow, useDst } from "../pages/search/dst";
import { followSeed } from "../pages/downloads/followNaming";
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
  if (m.existing && m.state === "ok") return t("沿用已有资料");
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
      return m.save.folder_style ? t("已采用记住的片名和目录格式。") : t("已采用你记住的作品名。");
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

// 资源名、作品名和简介可就地展开，长文本只占用预览区。短文不显示无用的展开按钮。
function PreviewText({ text, className }: { text: string; className: string }) {
  const id = useId();
  const line = useRef<HTMLElement>(null);
  const Label = className === "save-title" ? "strong" : "span";
  const [open, setOpen] = useState(false);
  const [more, setMore] = useState(false);
  useEffect(() => {
    const el = line.current;
    if (!el || open) return;
    const resize = new ResizeObserver(() => setMore(el.scrollHeight > el.clientHeight + 1));
    resize.observe(el);
    return () => resize.disconnect();
  }, [text, open]);
  return <div className={"save-preview " + className} title={more ? text : undefined}>
    <Label id={id} ref={line} className={open ? "" : "save-clamp"}><bdi>{breakable(text)}</bdi></Label>
    {more && <button type="button" aria-expanded={open} aria-controls={id} aria-describedby={id} onClick={() => setOpen(!open)} aria-label={open ? t("收起") : t("展开")}>
      <ChevronDown size={17} aria-hidden />
    </button>}
  </div>;
}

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
  const [manual, setManual] = useState(false);
  const edit = (write: boolean) => {
    setManual(write);
    setPicking(null);
  };
  const how = useRef<How>({});
  const asked = useRef(""); // 已经按哪个目录算过
  const seq = useRef(0);
  const [again, setAgain] = useState(0);
  const preview = useRef<HTMLDivElement>(null);
  const what = item.id ? { id: item.id } : { name: item.link };

  useEffect(() => {
    preview.current?.scrollTo(0, 0);
  }, [view?.save.title, view?.save.folder, moved, failed]);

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
          setChecking(!m.existing && m.state !== "other" && m.state !== "remembered");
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
        if (m.existing || m.state !== "none" || !live()) return;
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
  const video = view?.save.kind === "series" || view?.save.kind === "movie";
  const title = view ? nameOf(view.save) || t("用原来的名字") : "";
  const Icon = iconOf(item.title, false);
  const maybe = !checking && now?.state === "maybe" ? now.results[0] : undefined;
  const canRemember = !item.fromFollow && view?.correction && (view.remembered || (view.state !== "taken" && (how.current.save || how.current.pick)));
  const change = maybe ? t("都不是") : moved || now?.state === "ok" ? t("换一部") : !checking && now?.state === "pick" ? t("选一部") : t("改一改");
  // 含完整片名或错误原因的提示可以很长，随预览滚动，不把下方的调整和下载按钮推走。
  const detail = !busy && (failed || (moved && view ? t("刚发现已经有这部，会放进“{name}”。再按一次下载。", { name: view.save.folder })
    : now && (maybe || canRemember || (now.joined && !now.existing)) ? stateText(now, checking) : ""));

  return (
    <Sheet title={t("下载")} quiet wide onClose={onClose}>
      <div className="save" ref={preview}>
        {(failed || moved) && detail && <p className="save-detail alert-text" role="alert">{detail}</p>}
        {item.title && <PreviewText text={item.title} className="save-original" />}
        {item.facts && <span className="save-facts">{item.facts}</span>}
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
                    <PreviewText key={title} text={title} className="save-title" />
                    <span>{partsOf(view.save)}</span>
                    {view.overview && <PreviewText key={"overview:" + view.overview} text={view.overview} className="save-overview" />}
                  </>
                ) : failed ? (
                  <PreviewText text={guess.titles?.[0] ?? t("用原来的名字")} className="save-title" />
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
            {!failed && !moved && detail && <p className="save-detail" role="status">{detail}</p>}
            {!failed && !busy && view && !other && <PreviewLibrary {...what} dst={d.dst} save={view.save} />}
            {!failed && (
              <section className="save-as" aria-busy={!view}>
                <div className="save-as-head">
                  <h4>{t("会存成")}</h4>
                  {video && <button type="button" className="set-text-btn save-edit" disabled={busy || sending} aria-haspopup="dialog" onClick={() => edit(true)}>
                    <Pencil size={14} aria-hidden />{t("修改片名和年份")}
                  </button>}
                </div>
                {view ? (
                  <>
                    {view.lines.length > 0 && (
                      <ul>
                        {view.lines.map((l, i) => (
                          <li key={i} style={{ paddingInlineStart: `${l.depth * 18}px` }}>
                            {l.dir ? <Folder size={16} aria-hidden /> : <File size={16} aria-hidden />}
                            <bdi>{breakable(l.text)}</bdi>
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
        {!plain && d.none && (
          <p className="form-hint save-none">
            {t(noLibrary[media])}{" "}
            <Link to="/settings/lumibox" className="set-text-btn">
              {t("去设置")}
            </Link>
          </p>
        )}
      </div>
      <div className="save-tools">
        {!plain && <div className="save-acts">
          {busy ? <span role="status"><LoaderCircle size={15} className="spin" aria-hidden /> {t("正在核对片名…")}</span>
            : failed ? null
            : maybe ? <button type="button" className="set-text-btn" disabled={sending} onClick={() => choose({ kind: maybe.kind || undefined, pick: { source: maybe.source, id: maybe.id } })}>
              {t("就是它")}
            </button>
            : canRemember && view ? <button type="button" className="set-text-btn save-remember" disabled={sending} onClick={remember}>
              {view.save.folder_style ? (view.remembered ? t("撤销片名和目录格式记忆") : t("记住片名和目录格式"))
                : view.remembered ? t("撤销作品名记忆") : t("记住这个作品名")}
            </button>
            : now && <span role="status">{detail ? partsOf(now.save) : stateText(now, checking)}</span>}
          {failed ? <button type="button" className="btn btn-soft" onClick={() => {
            asked.current = "";
            setFailed("");
            setAgain((n) => n + 1);
          }}>{t("再试一次")}</button> :
            <button type="button" className="btn btn-soft" disabled={busy || sending || !view} aria-haspopup="dialog" onClick={() => edit(!maybe && !moved && now?.state !== "ok" && now?.state !== "pick")}>
              <Pencil size={15} aria-hidden />{change}
            </button>}
        </div>}
        <DstRow value={d} disabled={sending} floating />
        <div className="sheet-actions save-go">
          {!item.fromFollow && <FollowButton
            {...followSeed(guess, item.title, view, !!(how.current.save || how.current.pick))}
            dst={d.dst}
            disabled={other || sending || busy || !d.ready}
          />}
          <button type="button" className="btn btn-primary" disabled={!ready || sending} aria-busy={sending} onClick={go}>
            <CloudDownload size={18} strokeWidth={1.9} aria-hidden />
            {sending ? t("正在提交…") : t("下载")}
          </button>
        </div>
      </div>
      {picking !== false && view && (
        <PickSheet
          save={view.save}
          manual={manual}
          existing={view.existing}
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
