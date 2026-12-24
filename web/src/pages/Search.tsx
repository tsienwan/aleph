import { useEffect, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { ChevronRight, CloudDownload, Link2, Search as SearchIcon, TriangleAlert } from "lucide-react";
import { send, useGet } from "../api";
import type { Item, MediaKind } from "../api";
import { playPath } from "../components/Cover";
import { QuickList } from "../components/Quick";
import { Empty, Page, SearchBar, Section, Segments } from "../components/ui";
import { dateOf, filesLink, humanSize, iconOf } from "../files";
import { toast } from "../components/Sheet";
import { t } from "../i18n";
import { Resources } from "./search/Resources";
import { DstRow, useDst } from "./search/dst";

interface Hit {
  path: string;
  name: string;
  dir: string;
  is_dir: boolean;
  size: number;
  mtime: number;
  thumb?: string;
  play?: { kind: MediaKind; dir: string; name: string };
}

interface SearchData {
  state: "ok" | "disconnected";
  indexed: boolean;
  more?: boolean;
  items: Hit[];
}

const linkRe = /^(https?:\/\/\S+|magnet:\?\S+)$/i;

// sharedText 是手机上从别的应用“分享”过来的东西（见 manifest 的 share_target）：里面有链接就只留链接，没有就当作要搜的名字。
function sharedText(params: URLSearchParams): string {
  const all = [params.get("url"), params.get("text"), params.get("title")].map((s) => (s ?? "").trim()).filter(Boolean);
  const links = all.join("\n").match(/(https?:\/\/|magnet:\?)[^\s<>"'“”，。）】]+/gi) ?? [];
  return links.length > 0 ? [...new Set(links)].join(" ") : (all[0] ?? "").slice(0, 200);
}

// 输入里的每一段都是链接，就当作要离线下载。
function linksOf(q: string): string[] {
  const parts = q.split(/\s+/).filter(Boolean);
  return parts.length > 0 && parts.every((p) => linkRe.test(p)) ? parts : [];
}

function OfflineCard({ links }: { links: string[] }) {
  const navigate = useNavigate();
  const [dst, setDst, keepDst, ready] = useDst();
  const [busy, setBusy] = useState(false);

  const start = async () => {
    setBusy(true);
    try {
      await send("POST", "/offline", { urls: links, dst });
      keepDst();
      navigate("/downloads");
    } catch (err) {
      toast.error((err as Error).message);
      setBusy(false);
    }
  };

  return (
    <Section title={t("离线下载")}>
      <div className="card list">
        {links.map((l) => (
          <div key={l} className="file-row">
            <span className="file-icon file-icon-dir">
              <Link2 size={20} strokeWidth={1.7} aria-hidden />
            </span>
            <span className="file-text">
              <strong className="ellipsis">{l}</strong>
              <span>{l.toLowerCase().startsWith("magnet:") ? t("磁力链") : t("网址")}</span>
            </span>
          </div>
        ))}
        <DstRow dst={dst} onChange={setDst} />
      </div>
      <button type="button" className="btn btn-primary btn-block offline-go" disabled={busy || !ready} onClick={start}>
        <CloudDownload size={18} strokeWidth={1.8} aria-hidden />
        {busy ? t("正在提交…") : t("让 Lumibox 下载")}
      </button>
      <p className="note">{t("由 Lumibox 去下载，手机可以关掉页面。进度在“下载任务”里看。")}</p>
    </Section>
  );
}

function HitRow({ hit }: { hit: Hit }) {
  const Icon = iconOf(hit.name, hit.is_dir);
  const to = hit.is_dir ? filesLink(hit.path) : filesLink(hit.dir, hit.name);
  return (
    <Link to={to} className="file-row">
      <span className={hit.is_dir ? "file-icon file-icon-dir" : "file-icon"}>{hit.thumb ? <img src={hit.thumb} alt="" loading="lazy" decoding="async" /> : <Icon size={20} strokeWidth={1.7} aria-hidden />}</span>
      <span className="file-text">
        <strong className="ellipsis">{hit.name}</strong>
        <span className="ellipsis">
          {hit.dir}
          {!hit.is_dir && ` · ${humanSize(hit.size)}`}
          {hit.mtime > 0 && ` · ${dateOf(hit.mtime)}`}
        </span>
      </span>
      <ChevronRight className="file-tail" size={18} strokeWidth={1.8} aria-hidden />
    </Link>
  );
}

function Results({ q, onWeb }: { q: string; onWeb: () => void }) {
  const { data, error } = useGet<SearchData>(`/search?q=${encodeURIComponent(q)}`);
  if (error) {
    return (
      <div className="card card-note card-note-icon alert" role="alert">
        <TriangleAlert size={18} strokeWidth={1.8} aria-hidden />
        <span>{error}</span>
      </div>
    );
  }
  if (!data) return <p className="note">{t("正在搜索…")}</p>;
  if (data.state === "disconnected") return <Empty icon={SearchIcon} title={t("还没有连接 Lumibox")} hint={t("在设置里填上 Lumibox 的地址和一个 API 令牌，就能搜索里面的文件。")} />;
  const media = data.items.filter((h) => h.play);
  const files = data.items.filter((h) => !h.play);
  return (
    <>
      {!data.indexed && <p className="note">{t("Lumibox 还没有建搜索索引，结果可能不全。可以在 Lumibox 的管理页里建一次。")}</p>}
      {data.items.length === 0 && (
        <div className="card card-note">
          {t("没有找到“{q}”。", { q })}{" "}
          <button type="button" className="set-text-btn" onClick={onWeb}>
            {t("去网上找")}
          </button>
        </div>
      )}
      {media.length > 0 && (
        <Section title={t("媒体库")} aside={String(media.length)}>
          <div className="card list">
            {media.map((h) => {
              const p = h.play!;
              const item = { id: p.name, dir: p.dir, kind: p.kind } as Item;
              const Icon = iconOf(h.name, h.is_dir);
              return (
                <Link key={h.path} to={playPath(item)} className="file-row">
                  <span className="file-icon file-icon-dir">
                    <Icon size={20} strokeWidth={1.7} aria-hidden />
                  </span>
                  <span className="file-text">
                    <strong className="ellipsis">{h.name.replace(/\.[^.]+$/, "") || h.name}</strong>
                    <span className="ellipsis">{{ video: t("视频"), comic: t("漫画"), novel: t("小说") }[p.kind]}</span>
                  </span>
                  <ChevronRight className="file-tail" size={18} strokeWidth={1.8} aria-hidden />
                </Link>
              );
            })}
          </div>
        </Section>
      )}
      {files.length > 0 && (
        <Section title={t("文件")} aside={data.more ? t("只显示前 200 条") : String(files.length)}>
          <div className="card list">
            {files.map((h) => (
              <HitRow key={h.path} hit={h} />
            ))}
          </div>
        </Section>
      )}
    </>
  );
}

export default function SearchPage() {
  const [params, setParams] = useSearchParams();
  const q = (params.get("q") ?? "").trim();
  const web = params.get("in") === "web";
  const links = linksOf(q);
  const shared = params.has("q") ? "" : sharedText(params);
  // 从别的应用分享过来的：换成普通的搜索地址，返回、刷新都和自己输入的一样
  useEffect(() => {
    if (shared) setParams({ q: shared }, { replace: true });
  }, [shared, setParams]);
  const show = (key: "files" | "web") => setParams(key === "web" ? { q, in: "web" } : { q }, { replace: true });
  // 正在打的字还没提交：先列出能直接打开的
  const [typed, setTyped] = useState<{ on: string; text: string } | null>(null);
  const typing = typed?.on === q && typed.text.trim() !== q && typed.text.trim() !== "" && linksOf(typed.text).length === 0 ? typed.text : null;
  const navigate = useNavigate();
  if (shared) return null;
  const bar = (
    <div className="home-top">
      <SearchBar key={q} initial={q} web={web} autoFocus={q === ""} onType={(text) => setTyped({ on: q, text })} />
    </div>
  );
  if (typing !== null)
    return (
      <Page>
        {bar}
        <QuickList q={typing} onSearch={() => navigate(`/search?q=${encodeURIComponent(typing.trim())}${web ? "&in=web" : ""}`)} />
      </Page>
    );
  return (
    <Page>
      {bar}
      {q === "" && <Empty icon={SearchIcon} title={t("搜点什么")} hint={t("输入名字搜索 Lumibox 里的文件，或者去网上找资源；粘贴网址或磁力链，就让 Lumibox 离线下载。")} to="/downloads" action={t("看下载任务")} />}
      {links.length > 0 && <OfflineCard key={q} links={links} />}
      {q !== "" && links.length === 0 && (
        <div className="search-body">
          <Segments
            value={web ? "web" : "files"}
            options={[
              { key: "files", label: t("我的文件") },
              { key: "web", label: t("网上的资源") },
            ]}
            onChange={show}
          />
          {web ? <Resources key={q} q={q} /> : <Results q={q} onWeb={() => show("web")} />}
        </div>
      )}
    </Page>
  );
}
