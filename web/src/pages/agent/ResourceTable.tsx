import { ChevronDown, CircleCheck, CloudDownload, Download, Globe, ListChecks, LoaderCircle } from "lucide-react";
import { createContext, useContext, useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { useSearchParams } from "react-router-dom";
import { send } from "../../api";
import { LibraryBadge, type LibraryStatus } from "../../components/LibraryStatus";
import { toast } from "../../components/Sheet";
import { humanSize } from "../../files";
import { t } from "../../i18n";
import type { Block } from "../../md";
import { resourceIntro, resourceRows, type ResourceRow } from "../../resourceRows";
import { ResourcePick } from "./ResourcePick";
import { matchResource } from "./resourceMatch";

export type Candidate = {
  turn: string; card: string; name: string; title: string; source: string; size: number; seeders: number; expires: number;
};
export const CandidateContext = createContext<{
  turns: Map<string, Candidate[]>; url: string; review: (card: string) => void;
} | null>(null);

function endpoint(url: string, action: string) {
  return url.replace(/(?=\?|$)/, "/" + action);
}

// 即使助手只讲了推荐理由，也能展开这一轮的原始记录。查询媒体库仅发生在用户展开时。
export function CandidateTable({ items }: { items: Candidate[] }) {
  const panel = useRef<HTMLDetailsElement>(null);
  const [open, setOpen] = useState(false);
  const [library, setLibrary] = useState<Record<string, LibraryStatus>>({});
  const url = useContext(CandidateContext)?.url;
  const turn = items[0].turn;
  const keys = items.map((x) => x.card).join(",");
  useLayoutEffect(() => {
    if (open) panel.current?.scrollIntoView({ block: "start" });
  }, [open]);
  useEffect(() => {
    if (!open || !url) return;
    const ctl = new AbortController();
    send<Record<string, LibraryStatus>>("POST", endpoint(url, "library"), { turn, cards: keys.split(",") }, ctl.signal)
      .then((v) => { if (!ctl.signal.aborted) setLibrary(v ?? {}); })
      .catch(() => { if (!ctl.signal.aborted) setLibrary({}); });
    return () => ctl.abort();
  }, [open, url, turn, keys]);
  const rows = items.map((item, i) => ({
    rank: String(i + 1), name: item.title, source: item.source || t("来源不明"), note: item.name,
    seeds: String(item.seeders), size: item.size > 0 ? humanSize(item.size) : t("大小不明"),
  }));
  return <details ref={panel} className="res-candidates" data-nofind onToggle={(e) => setOpen(e.currentTarget.open)}>
    <summary><ListChecks size={17} aria-hidden />{t("本轮检索结果（{n}）", { n: items.length })}
      <ChevronDown size={16} aria-hidden />
    </summary>
    {open && <Results rows={rows} live={false} matched={items} library={library} />}
  </details>;
}

type TableProps = { rows: ResourceRow[]; live: boolean };

// 切换会话、回复重新生成或调整排序时丢掉整表的临时选择和提交标记。流式回复只读。
function ResourceTable({ rows, live, turn }: TableProps & { turn?: string }) {
  const [params] = useSearchParams();
  const feed = useContext(CandidateContext);
  const items = turn ? feed?.turns.get(turn) : undefined;
  const matched = rows.map((row) => items && matchResource(row, items));
  return <Results key={JSON.stringify([params.get("c"), turn, live ? null : rows])} rows={rows} live={live} matched={matched} />;
}

// 回答中的行只用于和本轮工具回执核对。正文里的编号和链接不能发起保存。
// 只有原始回执表能按行选取，普通回答须核对完整名称、来源、大小且只命中一条。
function Results({ rows, live, matched, library }: TableProps & {
  matched: (Candidate | null | undefined)[]; library?: Record<string, LibraryStatus>;
}) {
  const feed = useContext(CandidateContext);
  const [busy, setBusy] = useState("");
  const [pick, setPick] = useState<{ key: string; row: ResourceRow } | null>(null);
  const [saved, setSaved] = useState<Set<string>>(() => new Set());
  const download = t("下载");
  const choose = async (row: ResourceRow, index: number) => {
    const candidate = matched[index];
    if (busy || live || pick) return;
    if (!candidate || !feed) {
      setPick({ key: String(index), row });
      return;
    }
    setBusy(candidate.card);
    try {
      const { card } = await send<{ card: string }>("POST", endpoint(feed.url, "pick"),
        { card: candidate.card, turn: candidate.turn });
      feed.review(card);
    } catch (e) {
      if ((e as { code?: string }).code === "resource_gone") setPick({ key: library ? candidate.card : String(index), row });
      else toast.error((e as Error).message);
    } finally {
      setBusy("");
    }
  };
  const action = (row: ResourceRow, index: number) => {
    const card = matched[index]?.card;
    const sent = saved.has(library && card ? card : String(index));
    const label = sent ? t("已交给 Lumibox") : t("存到 Lumibox：{name}", { name: row.name });
    const Icon = busy === card ? LoaderCircle : sent ? CircleCheck : CloudDownload;
    return <button type="button" className={sent ? "res-download sent" : "res-download"} aria-label={label} title={label}
      aria-haspopup={card ? undefined : "dialog"} disabled={live || sent || !!pick || !!busy} onClick={() => void choose(row, index)}>
      <Icon size={18} strokeWidth={1.8} className={busy === card ? "spin" : undefined} aria-hidden />
    </button>;
  };
  return (
    <div className="res-compare">
      <div className="res-scroll">
        <table>
          <thead>
            <tr>
              <th scope="col" aria-label={t("序号")}>#</th>
              <th scope="col">{t("名称")}</th>
              <th scope="col">{t("做种")}</th>
              <th scope="col">{t("大小")}</th>
              <th scope="col">{t("来源")}</th>
              <th scope="col" className="res-action" aria-label={download}>
                {download.length > 3 ? <Download size={15} aria-hidden /> : download}
              </th>
            </tr>
          </thead>
          <tbody>
            {rows.map((r, i) => (
              <tr key={i}>
                <th scope="row">{r.rank}</th>
                <td className="res-name">
                  <bdi>{r.name}</bdi>
                  {r.note && <small>{r.note}</small>}
                  {matched[i] && !library && <small><bdi>{matched[i].name}</bdi></small>}
                  {library && matched[i] && <LibraryBadge status={library[matched[i].card]} />}
                </td>
                <td className="res-seeds"><bdi>{r.seeds}</bdi></td>
                <td className="res-size"><bdi>{r.size}</bdi></td>
                <td className="res-source"><Globe size={12} aria-hidden /><bdi>{r.source}</bdi></td>
                <td className="res-action" data-nofind>{action(r, i)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {pick && createPortal(<ResourcePick row={pick.row} onClose={() => setPick(null)} onSaved={(originalMatched) => {
        if (originalMatched) setSaved((previous) => new Set(previous).add(pick.key));
        setPick(null);
      }} />, document.body)}
    </div>
  );
}

export function renderResourceTable(block: Block, key: string, next?: Block, live = false, turn?: string) {
  if (block.kind === "p") {
    const intro = resourceIntro(block.text, next);
    return intro && <p key={key}>{intro}</p>;
  }
  if (block.kind !== "list" && block.kind !== "table") return null;
  const rows = resourceRows(block, {
    rank: t("序号"), name: t("名称"), seeds: t("做种"), size: t("大小"), source: t("来源"), id: t("候选编号"), note: t("备注"),
  });
  return rows && <ResourceTable key={key} rows={rows} live={live} turn={turn} />;
}
