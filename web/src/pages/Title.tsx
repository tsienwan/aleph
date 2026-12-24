import { Fragment, useEffect, useRef, useState } from "react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { CircleCheck, ImageUp, PencilLine, Play, Sparkles, Star, TriangleAlert } from "lucide-react";
import { get, send, useGet } from "../api";
import type { Item, ItemData, MediaKind, Person } from "../api";
import { PageBack } from "../components/Back";
import { Cover, detailPath, playPath } from "../components/Cover";
import { sourceName } from "../components/MetaPick";
import { MetaSheet, guessQuery } from "../components/MetaSheet";
import { RenameSheet, tell } from "../components/RenameSheet";
import type { Renamed } from "../components/RenameSheet";
import { SaveButton } from "../components/SaveButton";
import { Section } from "../components/ui";
import { countryName, fullTitle, lasts, mains, onlyIn } from "../episodes";
import type { Episode } from "../episodes";
import { useCoverColor, useTint } from "../color";
import { humanSize } from "../files";
import { haptic } from "../haptics";
import { Sheet, toast } from "../components/Sheet";
import { day, k, t, useLang } from "../i18n";
import { usePlayer } from "../player";
import { Desc } from "./play/parts";
import { EpisodeList } from "./play/Episodes";

const kindName = { video: k("视频"), comic: k("漫画"), novel: k("小说") } as const;
const partCount = { video: k("共 {n} 集"), comic: k("共 {n} 话"), novel: k("共 {n} 章") } as const;
const listTitle = { video: k("分集"), comic: k("目录"), novel: k("目录") } as const;
const startAction = { video: k("播放"), comic: k("开始看"), novel: k("开始读") } as const;
const resumeAction = { video: k("继续播放"), comic: k("接着看"), novel: k("接着读") } as const;
const peopleTitle = { video: k("演职人员"), comic: k("作者和角色"), novel: k("作者和角色") } as const;
const jobName: Record<string, string> = {
  director: k("导演"),
  creator: k("主创"),
  original: k("原作"),
  author: k("作者"),
  art: k("作画"),
  script: k("编剧"),
  character_design: k("人物设定"),
  illustration: k("插图"),
  music: k("音乐"),
  character: k("角色"),
};

// People 是演职人员一行：圆形照片、名字、角色或职务，横着滑。没有照片的用名字的第一个字。
function People({ list }: { list: Person[] }) {
  return (
    <ul className="people">
      {list.map((p, i) => (
        <li key={i} className="person">
          <span className="person-photo">{p.photo ? <img src={p.photo} alt="" loading="lazy" /> : <span aria-hidden>{Array.from(p.name)[0]}</span>}</span>
          <strong>{p.name}</strong>
          <small>{p.role ? p.role : p.job ? t(jobName[p.job] ?? p.job) : ""}</small>
        </li>
      ))}
    </ul>
  );
}

// EpisodeSheet 是点开一集的小按钮以后：标题、播出日期、片长和整段简介。
function EpisodeSheet({ title, ep, onClose }: { title: string; ep: Episode; onClose: () => void }) {
  const [y, m, d] = ep.date.split("-").map(Number);
  const sub = [ep.date ? day(new Date(y, m - 1, d).getTime() / 1000) || ep.date : "", lasts(ep.minutes)].filter(Boolean).join(" · ");
  return (
    <Sheet title={title} sub={sub} narrow onClose={onClose}>
      <p className="ep-story">{ep.about}</p>
    </Sheet>
  );
}

// Title 是一部作品的详情页：封面、标题、格式和大小这类信息、简介、剧集（目录），从这里开始播放或阅读，
// 也在这里收藏、存到本机、联网查封面和简介。
export default function Title() {
  const { kind = "", name = "" } = useParams();
  const dir = useSearchParams()[0].get("dir") ?? "";
  const navigate = useNavigate();
  const player = usePlayer();
  const [rev, setRev] = useState(0);
  const { data, error } = useGet<ItemData>(`/item?kind=${encodeURIComponent(kind)}&dir=${encodeURIComponent(dir)}&name=${encodeURIComponent(name)}`, rev);
  const [fav, setFav] = useState<{ key: string; on: boolean } | null>(null);
  const [meta, setMeta] = useState(false);
  const [rename, setRename] = useState(false);
  const [story, setStory] = useState<string | null>(null); // 点开了哪一集的简介
  const [moving, setMoving] = useState<string | null>(null); // 改得慢、还没改完的那一次
  const hero = useRef<HTMLElement>(null);
  useTint(hero, useCoverColor(data?.cover));

  // 资料还缺东西（以前存的没有编号、没有每集标题）：画出来以后让后台去补，这次不动，下次打开就有
  const lang = useLang();
  const lacks = !!data?.info?.fill;
  useEffect(() => {
    if (lacks) void send("POST", "/meta/fill", { kind, dir, name, lang }).catch(() => null);
  }, [lacks, kind, dir, name]); // eslint-disable-line react-hooks/exhaustive-deps

  // 改完了换到新名字的地址；名字没变（只换了标题）就再读一次
  const renamed = (r: Renamed) => {
    if (r.state === "running") return setMoving(r.id);
    setMoving(null);
    tell(r);
    if (r.state !== "failed" && r.name !== name) navigate(detailPath({ kind: kind as MediaKind, id: r.name, dir }), { replace: true });
    else setRev((n) => n + 1);
  };
  const settle = useRef(renamed);
  settle.current = renamed;
  useEffect(() => {
    if (!moving) return;
    const timer = window.setInterval(async () => {
      const r = await get<Renamed>(`/title/rename/${encodeURIComponent(moving)}`).catch(() => null); // 这次没问到，过会儿再问
      if (r && r.state !== "running") {
        window.clearInterval(timer);
        settle.current(r);
      }
    }, 3000);
    return () => window.clearInterval(timer);
  }, [moving]);

  if (error)
    return (
      <div className="page">
        <PageBack />
        <div className="card card-note card-note-icon alert" role="alert">
          <TriangleAlert size={18} strokeWidth={1.8} aria-hidden />
          <span>{error}</span>
        </div>
      </div>
    );
  if (!data)
    return (
      <div className="page">
        <PageBack />
      </div>
    );

  const k2 = data.kind as MediaKind;
  const parts = data.parts;
  const saved = data.progress && parts.some((p) => p.id === data.progress!.part) ? data.progress : null;
  const savedIndex = saved ? parts.findIndex((p) => p.id === saved.part) : -1;
  const item: Item = { id: data.name, dir: data.dir, kind: k2, title: data.title, subtitle: "", cover: data.cover, progress: 0 };
  const done = data.finished;
  const toggleDone = async () => {
    haptic("tap");
    try {
      await send("PUT", "/progress/mark", { kind: k2, dir: data.dir, name: data.name, state: done ? "none" : "done" });
      setRev((r) => r + 1);
    } catch (err) {
      toast.error((err as Error).message);
    }
  };
  const at = (part: string | null) => `${playPath(item)}${part === null ? "" : `&part=${encodeURIComponent(part)}`}`;
  const extOf = (n: string) => (n.includes(".") ? n.slice(n.lastIndexOf(".") + 1).toUpperCase() : "");
  const ext = data.is_dir ? "" : extOf(data.name);
  const alts = data.alts ?? [];
  const info = data.info;
  const count = mains(parts).length;
  const title = data.title;
  const facts = [
    info?.year ?? "",
    info?.genres.slice(0, 3).join(" / ") ?? "",
    lasts(info?.minutes ?? 0),
    info?.countries.slice(0, 3).map(countryName).join(" / ") ?? "",
    count > 1 ? t(partCount[k2], { n: count }) : "",
    alts.length ? "" : ext, // 有别的格式时格式写在下面那一排里
    !data.is_dir && data.size > 0 ? humanSize(data.size) : "",
    day(data.added) ? t("{date} 加入", { date: day(data.added) }) : "",
  ].filter(Boolean);
  const mine = player.now !== null && player.now.dir === data.dir && player.now.name === data.name;
  const favKey = `${data.dir}\x00${data.name}`;
  const isFav = fav?.key === favKey ? fav.on : data.favorite;
  const toggleFav = async () => {
    const on = !isFav;
    setFav({ key: favKey, on });
    haptic("tap");
    try {
      await send("PUT", "/favorites", { kind: k2, dir: data.dir, name: data.name, on });
    } catch (err) {
      setFav({ key: favKey, on: !on });
      toast.error((err as Error).message);
    }
  };

  return (
    <div className="page page-detail">
      <PageBack />
      <section className="detail-hero" ref={hero}>
        <div className="detail-poster">
          <Cover item={item} />
        </div>
        <div className="detail-text">
          <em>{t(kindName[k2])}</em>
          <h1>{data.title}</h1>
          {info?.original && info.original !== title && <p className="detail-file">{info.original}</p>}
          {info?.tagline && <p className="detail-tagline">{info.tagline}</p>}
          {/* 整理过的文件夹就叫“片名 (年份)”“书名 (作者)”，不再写一遍 */}
          {info && ![title, `${title} (${info.year})`, `${title} (${info.author})`].includes(data.file_title) && <p className="detail-file">{data.file_title}</p>}
          {(facts.length > 0 || !!data.info?.rating) && (
            <p className="detail-meta">
              {!!data.info?.rating && (
                <span className="detail-rating" title={t("{source} 上的评分", { source: sourceName[data.info.source] })}>
                  <Star size={13} strokeWidth={0} fill="currentColor" aria-hidden />
                  <b>{data.info.rating.toFixed(1)}</b>
                </span>
              )}
              {/* 一样东西尽量不拆成两行：先在点后面换行 */}
              {facts.map((x, i) => (
                <Fragment key={x}>
                  <span className="detail-fact">{i < facts.length - 1 ? `${x} ·` : x}</span>{" "}
                </Fragment>
              ))}
            </p>
          )}
          {alts.length > 0 && (
            <div className="detail-formats" role="group" aria-label={t("格式")}>
              <span>{t("格式")}</span>
              {ext && (
                <span className="detail-format" aria-current="true">
                  {ext}
                </span>
              )}
              {alts.map((a) => (
                <Link key={a} className="detail-format" to={detailPath({ kind: k2, id: a, dir: data.dir })} replace>
                  {extOf(a)}
                </Link>
              ))}
            </div>
          )}
          {parts.length > 0 ? (
            <div className="detail-acts">
              <Link to={at(null)} className="pill-btn pill-main">
                <Play size={16} fill="currentColor" strokeWidth={0} aria-hidden />
                {done ? t("再看一遍") : saved ? t(resumeAction[k2]) : t(startAction[k2])}
              </Link>
              {saved && !done && parts.length > 1 && <span className="detail-where">{t("上次看到：{part}", { part: fullTitle(parts[savedIndex].title, info?.episodes[parts[savedIndex].id]) })}</span>}
            </div>
          ) : (
            <p className="detail-meta">{t("这种格式暂时打不开。视频要是视频文件，漫画要是图片文件夹或 cbz、zip，小说要是 txt、md 或 epub。")}</p>
          )}
          <div className="detail-acts detail-tools">
            <button type="button" className={isFav ? "pill-btn pill-soft pill-fav" : "pill-btn pill-soft"} aria-pressed={isFav} onClick={toggleFav}>
              <Star size={16} strokeWidth={1.9} fill={isFav ? "currentColor" : "none"} aria-hidden />
              <span>{isFav ? t("已收藏") : t("收藏")}</span>
            </button>
            {parts.length > 0 && <SaveButton kind={k2} dir={data.dir} name={data.name} title={data.title} cover={data.cover} parts={parts} />}
            {parts.length > 0 && (
              <button type="button" className={done ? "pill-btn pill-soft pill-on" : "pill-btn pill-soft"} aria-pressed={done} onClick={toggleDone}>
                <CircleCheck size={16} strokeWidth={1.9} aria-hidden />
                <span>{done ? t("已看完") : t("标成看完")}</span>
              </button>
            )}
            <button type="button" className="pill-btn pill-soft" disabled={moving !== null} onClick={() => setRename(true)} aria-haspopup="dialog">
              <PencilLine size={16} strokeWidth={1.9} aria-hidden />
              <span>{moving ? t("正在改…") : t("改名")}</span>
            </button>
            {/* 没查过资料时，下面有一整块“联网查”，这里不再放一个一样的 */}
            {info && (
              <button type="button" className="pill-btn pill-soft" onClick={() => setMeta(true)} aria-haspopup="dialog">
                <ImageUp size={16} strokeWidth={1.9} aria-hidden />
                <span>{t("换封面和简介")}</span>
              </button>
            )}
          </div>
        </div>
      </section>
      {data.description && (
        <Section title={data.description_source ? t("简介 · 来自 {source}", { source: sourceName[data.description_source] }) : t("简介")} aside={onlyIn(info?.overview_lang ?? "")}>
          <Desc text={data.description} />
        </Section>
      )}
      {!data.info && (
        <button type="button" className="meta-prompt" onClick={() => setMeta(true)}>
          <Sparkles size={18} strokeWidth={1.8} aria-hidden />
          <span>
            <strong>{t("联网查简介、演职人员和封面")}</strong>
            <small>{k2 === "video" ? t("从 TMDB 或 Bangumi 找到这部作品，选定之后存在 Aleph 里。") : t("从 Bangumi 或 Open Library 找到这部作品，选定之后存在 Aleph 里。")}</small>
          </span>
        </button>
      )}
      {!!data.info?.people.length && (
        <Section title={t(peopleTitle[k2])}>
          <People list={data.info.people} />
        </Section>
      )}
      {parts.length > 1 && (
        <Section title={count > 1 ? t(listTitle[k2]) : k2 === "video" ? t("版本") : t("格式")} aside={count > 1 && t(partCount[k2], { n: count })}>
          <EpisodeList parts={parts} episodes={info?.episodes} onAbout={setStory} current={mine ? player.now!.part : null} savedIndex={savedIndex} onPick={(id) => navigate(at(id))} />
        </Section>
      )}
      {story !== null && info?.episodes[story] && (
        <EpisodeSheet title={fullTitle(parts.find((p) => p.id === story)?.title ?? "", info.episodes[story])} ep={info.episodes[story]} onClose={() => setStory(null)} />
      )}
      {rename && (
        <RenameSheet
          data={data}
          onClose={() => setRename(false)}
          onDone={(r) => {
            setRename(false);
            if (r.state === "running") toast.ok(t("还在改，大文件要久一点，改好了会自己更新。"));
            renamed(r);
          }}
        />
      )}
      {meta && (
        <MetaSheet
          kind={k2}
          dir={data.dir}
          name={data.name}
          query={guessQuery(data.file_title || data.title)}
          current={data.info?.source ?? null}
          onClose={() => setMeta(false)}
          onDone={(note) => {
            setMeta(false);
            if (note) toast.ok(note); // 说一声封面和资料有没有存进 Lumibox
            setRev((r) => r + 1);
          }}
        />
      )}
    </div>
  );
}
