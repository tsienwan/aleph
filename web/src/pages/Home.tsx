import { useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { ChevronLeft, ChevronRight, Info, Play } from "lucide-react";
import { useBoot, useGet } from "../api";
import type { Footprints, HomeData, Item, MediaKind } from "../api";
import { CoverCard, VideoScene, WideCard, detailPath, kindIcon, playPath, sub, tone } from "../components/Cover";
import { ItemActs, ResumeRow } from "../components/ItemActs";
import { shelfCards } from "../components/BookVolumes";
import { WeekShelf } from "../components/WeekShelf";
import { Chips } from "../components/ui";
import { k, t } from "../i18n";

const resumeLabel = { video: k("继续观看"), comic: k("继续阅读"), novel: k("继续阅读") } as const;
const resumeAction = { video: k("继续播放"), comic: k("接着看"), novel: k("接着读") } as const;
const startAction = { video: k("播放"), comic: k("开始看"), novel: k("开始读") } as const;
const kindName = { video: k("视频"), comic: k("漫画"), novel: k("小说") } as const;

type Filter = "all" | MediaKind;
const key = (it: Item) => `${it.kind}\x00${it.dir}\x00${it.id}`;

// Billboard 是首页最上面的大展示（参考 Apple TV）：一幅一部，左右滑动或点箭头切换。
// 第一幅是最近在看的，后面几幅是新加的。只为滑到过的影片取横图，等图片解码好再替换封面。
function Billboard({ slides, resumeKey, onChange }: { slides: Item[]; resumeKey: string; onChange: () => void }) {
  const track = useRef<HTMLDivElement>(null);
  const [at, setAt] = useState(0);
  const [broken, setBroken] = useState<Record<string, true>>({});
  const [scenes, setScenes] = useState<Record<string, true>>({});
  const drop = (k: string) => () => setBroken((m) => (m[k] ? m : { ...m, [k]: true }));
  useEffect(() => {
    const el = track.current;
    if (!el) return;
    const onScroll = () => setAt(Math.round(el.scrollLeft / Math.max(1, el.clientWidth)));
    el.addEventListener("scroll", onScroll, { passive: true });
    return () => el.removeEventListener("scroll", onScroll);
  }, []);
  const go = (i: number) => {
    const el = track.current;
    if (el) el.scrollTo({ left: i * el.clientWidth, behavior: "smooth" });
  };
  return (
    <section className="bill" aria-roledescription={t("轮播")} aria-label={t("推荐")}>
      <div className="bill-track" ref={track}>
        {slides.map((it, i) => {
          const resume = key(it) === resumeKey;
          const film = it.kind === "video";
          const scene = film ? it.backdrop ?? "" : "";
          const wide = scene && scenes[scene];
          const cover = it.cover && !broken[it.cover] ? it.cover : "";
          const tn = tone(it.title);
          const Icon = kindIcon[it.kind];
          return (
            <div className={film ? "bill-slide bill-film" : "bill-slide bill-book"} key={key(it)} aria-hidden={i !== at}>
              {film && !wide && cover ? (
                <img className="bill-bg" src={cover} alt="" loading={i === 0 ? "eager" : "lazy"} decoding="async" onError={drop(cover)} />
              ) : (
                <div className={`bill-glow ptone-${tn}`} />
              )}
              {scene && (i === at || wide) && (
                <VideoScene key={scene} src={scene} className={wide ? "bill-scene ready" : "bill-scene"} priority="high"
                  onReady={() => setScenes((old) => old[scene] ? old : { ...old, [scene]: true })} />
              )}
              <div className={`bill-art tone-art-${i % 4}`} />
              {/* 默认海报总在下面：没有封面、封面还没加载好或取不到时露出来；封面加载好了盖在上面 */}
              {!wide && <div className={`bill-poster poster-default ptone-${tn}`} aria-hidden>
                <span className="poster-default-kind">{t(kindName[it.kind])}</span>
                <Icon className="poster-default-icon" strokeWidth={1.2} />
                <span className="poster-default-title">{it.title}</span>
              </div>}
              {!wide && cover && <img className="bill-poster" src={cover} alt="" loading={i === 0 ? "eager" : "lazy"} decoding="async" onError={drop(cover)} />}
              <div className="bill-text">
                <em>{resume ? t(resumeLabel[it.kind]) : t("新加入 · {kind}", { kind: t(kindName[it.kind]) })}</em>
                <strong>{it.title}</strong>
                <span>{it.next ? sub(it) : t(it.subtitle)}</span>
                <span className="bill-acts">
                  <Link to={playPath(it)} className="pill-btn pill-white" tabIndex={i === at ? 0 : -1}>
                    <Play size={16} fill="currentColor" strokeWidth={0} aria-hidden />
                    {t(resume ? resumeAction[it.kind] : startAction[it.kind])}
                  </Link>
                  <Link to={detailPath(it)} className="pill-btn pill-glass" tabIndex={i === at ? 0 : -1}>
                    <Info size={17} strokeWidth={1.9} aria-hidden />
                    {t("详情")}
                  </Link>
                  {resume && <ItemActs item={it} className="pill-btn pill-glass pill-icon" beside focusable={i === at} onDone={onChange} />}
                </span>
              </div>
              {resume && it.progress > 0 && <progress className="bill-progress" value={it.progress} max={1} aria-label={t("进度")} />}
            </div>
          );
        })}
      </div>
      {slides.length > 1 && (
        <>
          <div className="bill-dots">
            {slides.map((it, i) => (
              <button key={key(it)} type="button" className={i === at ? "on" : undefined} aria-label={t("第 {n} 幅", { n: i + 1 })} aria-current={i === at} onClick={() => go(i)} />
            ))}
          </div>
          {at > 0 && (
            <button type="button" className="bill-arrow bill-prev" aria-label={t("上一幅")} onClick={() => go(at - 1)}>
              <ChevronLeft size={20} strokeWidth={2} aria-hidden />
            </button>
          )}
          {at < slides.length - 1 && (
            <button type="button" className="bill-arrow bill-next" aria-label={t("下一幅")} onClick={() => go(at + 1)}>
              <ChevronRight size={20} strokeWidth={2} aria-hidden />
            </button>
          )}
        </>
      )}
    </section>
  );
}

function Shelf({ title, to, children }: { title: string; to?: string; children: React.ReactNode }) {
  return (
    <section className="shelf">
      {/* 标题和箭头挨着，整行都能点（参考 YouTube 的“历史记录 >”） */}
      {to ? (
        <Link to={to} className="shelf-head" aria-label={t("全部：{title}", { title })}>
          <h2>{title}</h2>
          <ChevronRight size={22} strokeWidth={2} aria-hidden />
        </Link>
      ) : (
        <div className="shelf-head">
          <h2>{title}</h2>
        </div>
      )}
      {children}
    </section>
  );
}

export default function Home() {
  const { boot } = useBoot();
  const [rev, setRev] = useState(0);
  const reload = () => setRev((n) => n + 1);
  const { data } = useGet<HomeData>("/home", rev);
  const week = useGet<Footprints>("/history");
  const [filter, setFilter] = useState<Filter>("all");
  const pass = (it: Item) => filter === "all" || it.kind === filter;

  // 每一项只出现一次：大展示用掉的，下面的几排就不再列。
  const recent = (data?.continue ?? []).filter(pass);
  const ids = new Set(recent.map(key));
  const added = (data?.added ?? []).filter(it => pass(it) && !ids.has(key(it)));
  const cards = shelfCards([...recent, ...added], recent);
  const cont = cards.filter(it => ids.has(key(it)));
  const resume = cont[0];
  const used = new Set<string>(resume ? [key(resume)] : []);
  const fresh = cards.filter(it => !ids.has(key(it)));
  const slides = [...(resume ? [resume] : []), ...fresh.slice(0, resume ? 3 : 4)];
  slides.forEach((it) => used.add(key(it)));
  const rest = cont.filter((it) => !used.has(key(it)));
  const reading = fresh.filter((it) => !used.has(key(it)) && it.kind !== "video");
  const videos = fresh.filter((it) => !used.has(key(it)) && it.kind === "video").slice(0, 8);
  const favs = shelfCards((data?.favorites ?? []).filter(pass), recent);

  return (
    <div className="page page-home">
      <Chips<Filter>
        className="chips-sticky only-mobile"
        value={filter}
        onChange={setFilter}
        options={[
          { key: "all", label: t("全部") },
          { key: "video", label: t("视频") },
          { key: "comic", label: t("漫画") },
          { key: "novel", label: t("小说") },
        ]}
      />
      {boot?.demo && <p className="demo-note">{t("正在显示演示数据，不是你的真实内容。")}</p>}
      {data && slides.length === 0 && (
        <div className="card card-note">
          {t("还没有内容。在设置里连接 Lumibox、选好媒体目录后，这里会出现在看的和新加的。")}{" "}
          <Link to="/settings/lumibox" className="link">
            {t("去设置")}
          </Link>
        </div>
      )}
      {slides.length > 0 && <Billboard key={slides.map(key).join("|")} slides={slides} resumeKey={resume ? key(resume) : ""} onChange={reload} />}
      {rest.length > 0 && (
        <Shelf title={rest.some((it) => it.kind === "video") ? t("继续看") : t("继续读")}>
          <ResumeRow items={rest} onDone={reload} />
        </Shelf>
      )}
      {slides.length > 0 && <WeekShelf data={week.data} error={week.error} />}
      {favs.length > 0 && (
        <Shelf title={t("收藏")} to={`/media?kind=${filter === "all" ? favs[0].kind : filter}&f=favorite`}>
          <div className="row-scroll row-poster">
            {favs.map((it) => (
              <CoverCard key={key(it)} item={it} />
            ))}
          </div>
        </Shelf>
      )}
      {reading.length > 0 && (
        <Shelf title={filter === "comic" ? t("新加的漫画") : filter === "novel" ? t("新加的小说") : t("漫画与小说")} to={`/media?kind=${filter === "novel" ? "novel" : "comic"}`}>
          <div className="row-scroll row-poster">
            {reading.map((it) => (
              <CoverCard key={key(it)} item={it} />
            ))}
          </div>
        </Shelf>
      )}
      {videos.length > 0 && (
        <Shelf title={t("最近添加")} to="/media?kind=video&sort=added">
          <div className="wide-grid">
            {videos.map((it) => (
              <WideCard key={key(it)} item={it} />
            ))}
          </div>
        </Shelf>
      )}
    </div>
  );
}
