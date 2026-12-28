import { useState } from "react";
import { useSearchParams } from "react-router-dom";
import { BookOpen, BookText, Clapperboard, Dices, GalleryHorizontal, LayoutGrid, BookSearch as SearchIcon, TriangleAlert } from "lucide-react";
import { noBox, useBoot, useGet } from "../api";
import type { Item, MediaData, MediaKind } from "../api";
import { CoverCard, WideCard } from "../components/Cover";
import { ItemActs } from "../components/ItemActs";
import { openRandom } from "../components/RandomPick";
import { Chips, Empty, Section } from "../components/ui";
import { BookBrowser } from "./settings/BookAccountSheet";
import { k, t } from "../i18n";

// 每一类媒体的文案都写成整句，翻译时才不用拼词。
const kinds = [
  {
    key: "video" as const,
    icon: Clapperboard,
    label: k("视频"),
    cont: k("继续看"),
    lib: k("片库"),
    count: k("{n} 部"),
    failed: k("读不到片库。"),
    noLibrary: k("还没有选视频的目录"),
    empty: k("片库是空的"),
    hint: k("文件夹和视频文件各算一部。封面取文件夹里的 cover 图片，或者视频旁边同名的图片。"),
  },
  {
    key: "comic" as const,
    icon: BookOpen,
    label: k("漫画"),
    cont: k("继续读"),
    lib: k("漫画库"),
    count: k("{n} 部"),
    failed: k("读不到漫画库。"),
    noLibrary: k("还没有选漫画的目录"),
    empty: k("漫画库是空的"),
    hint: k("漫画文件夹、CBZ、ZIP、PDF 和未加密的 AZW3、MOBI 各算一部。"),
  },
  {
    key: "novel" as const,
    icon: BookText,
    label: k("小说"),
    cont: k("继续读"),
    lib: k("书库"),
    count: k("{n} 本"),
    failed: k("读不到书库。"),
    noLibrary: k("还没有选小说的目录"),
    empty: k("书库是空的"),
    hint: k("小说文件夹、TXT、MD、EPUB、PDF 和未加密的 AZW3、MOBI 各算一本。"),
  },
];

type Filter = "all" | "unfinished" | "added" | "favorite";
type View = "wide" | "poster";

// 视频默认用横图，漫画和小说默认用竖封面；每一类各记各的。
function useView(kind: MediaKind): [View, () => void] {
  const store = `aleph.media.view.${kind}`;
  const initial = (): View => {
    const v = localStorage.getItem(store);
    return v === "wide" || v === "poster" ? v : kind === "video" ? "wide" : "poster";
  };
  const [state, setState] = useState<{ kind: MediaKind; view: View }>(() => ({ kind, view: initial() }));
  const view = state.kind === kind ? state.view : initial();
  const toggle = () => {
    const next: View = view === "wide" ? "poster" : "wide";
    localStorage.setItem(store, next);
    setState({ kind, view: next });
  };
  return [view, toggle];
}

export default function Media() {
  const [params, setParams] = useSearchParams();
  const kind = kinds.find((x) => x.key === params.get("kind")) ?? kinds[0];
  const f = params.get("f");
  const filter: Filter = params.get("sort") === "added" ? "added" : f === "unfinished" || f === "favorite" ? f : "all";
  const [books, setBooks] = useState(false);
  const [rev, setRev] = useState(0);
  const { data, error } = useGet<MediaData>(`/media?kind=${kind.key}`, rev);
  const { boot } = useBoot();
  const off = data ? data.state === "disconnected" : noBox(boot);
  const [view, toggleView] = useView(kind.key);

  // 手机把媒体类型和工具放在一起，筛选另起一行。电脑端从侧栏切换类型。
  const onChip = (v: string) => {
    const [what, val] = v.split(":");
    if (what === "k") return setParams({ kind: val }, { replace: true });
    const next: Record<string, string> = { kind: kind.key };
    if (val === "unfinished" || val === "favorite") next.f = val;
    if (val === "added") next.sort = "added";
    setParams(next, { replace: true });
  };
  const options = [
    { key: "f:all", label: t("全部") },
    { key: "f:unfinished", label: t("未看完") },
    { key: "f:added", label: t("最近添加") },
    { key: "f:favorite", label: t("收藏") },
  ];

  let items: Item[] = data?.items ?? [];
  if (filter === "unfinished") items = items.filter((x) => x.progress > 0);
  if (filter === "favorite") items = items.filter((x) => x.favorite);
  if (filter === "added") items = [...items].sort((a, b) => (b.added ?? 0) - (a.added ?? 0));
  const ViewIcon = view === "wide" ? LayoutGrid : GalleryHorizontal;
  const viewLabel = view === "wide" ? t("改成海报") : t("改成横图");

  return (
    <div className="page page-media">
      <h1 className="page-title only-desk">{t(kind.label)}</h1>
      <div className="chips-bar chips-sticky">
        <Chips<string> className="only-mobile media-kinds" value={`k:${kind.key}`} onChange={onChip}
          options={kinds.map(x => ({ key: `k:${x.key}`, label: t(x.label) }))} />
        <Chips<string> className="media-filters" value={`f:${filter}`} onChange={onChip} options={options} />
        {(kind.key !== "video" || !off) && (
          <div className="tool-set">
            {kind.key !== "video" && <button type="button" className="ib" onClick={() => setBooks(true)}
              aria-label={t("搜索图书和漫画")} title={t("搜索图书和漫画")} aria-haspopup="dialog">
              <SearchIcon size={20} strokeWidth={1.8} aria-hidden />
            </button>}
            {!off && <>
              <button type="button" className="ib" onClick={() => openRandom(kind.key)} aria-label={t("随便挑一部")} title={t("随便挑一部")} aria-haspopup="dialog">
                <Dices size={20} strokeWidth={1.8} aria-hidden />
              </button>
              <button type="button" className="ib" onClick={toggleView} aria-label={viewLabel} title={viewLabel}>
                <ViewIcon size={20} strokeWidth={1.8} aria-hidden />
              </button>
            </>}
          </div>
        )}
      </div>
      {books && kind.key !== "video" && <BookBrowser kind={kind.key} onClose={() => setBooks(false)} onSaved={() => setRev(x => x + 1)} />}
      {error && (
        <div className="card card-note card-note-icon alert" role="alert">
          <TriangleAlert size={18} strokeWidth={1.8} aria-hidden />
          <span>
            {t(kind.failed)} {error}
          </span>
        </div>
      )}
      {data && data.failed.length > 0 && (
        <div className="card card-note card-note-icon alert" role="status">
          <TriangleAlert size={18} strokeWidth={1.8} aria-hidden />
          <span>{t("这些目录这一次没读到，里面的内容暂时没有显示：{dirs}", { dirs: data.failed.join("、") })}</span>
        </div>
      )}
      {off && <Empty icon={kind.icon} title={t("还没有连接 Lumibox")} hint={t("在设置里填上 Lumibox 的地址和一个 API 令牌，媒体库就会显示在这里。")} />}
      {data?.state === "no_library" && <Empty icon={kind.icon} title={t(kind.noLibrary)} hint={`${t("在设置里选一个或几个 Lumibox 里的目录。")} ${t(kind.hint)}`} action={t("去选目录")} />}
      {data?.state === "ok" && data.items.length === 0 && <Empty icon={kind.icon} title={t(kind.empty)} hint={`${t("这个目录里没有认得出的内容。")} ${t(kind.hint)}`} action={t("换个目录")} />}
      {filter === "all" && data && data.continue.length > 0 && (
        <Section title={t(kind.cont)}>
          <div className="row-scroll row-wide">
            {data.continue.map((it) => (
              <WideCard key={`${it.dir}/${it.id}`} item={it} play more={<ItemActs item={it} className="ib wide-dots" onDone={() => setRev((n) => n + 1)} />} />
            ))}
          </div>
        </Section>
      )}
      {data && data.items.length > 0 && (
        <Section title={filter === "unfinished" ? t("未看完") : filter === "added" ? t("最近添加") : filter === "favorite" ? t("收藏") : t(kind.lib)} aside={t(kind.count, { n: items.length })}>
          {items.length === 0 ? (
            <div className="card card-note">{filter === "favorite" ? t("还没有收藏。在作品的详情页点“收藏”。") : t("没有看到一半的。")}</div>
          ) : view === "wide" ? (
            <div className="wide-grid">
              {items.map((it) => (
                <WideCard key={`${it.dir}/${it.id}`} item={it} />
              ))}
            </div>
          ) : (
            <div className="cover-grid">
              {items.map((it) => (
                <CoverCard key={`${it.dir}/${it.id}`} item={it} />
              ))}
            </div>
          )}
        </Section>
      )}
    </div>
  );
}
