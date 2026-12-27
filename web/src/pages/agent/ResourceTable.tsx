import { ChevronDown, CircleCheck, Clock3, CloudDownload, Download, Globe, ListChecks, LoaderCircle } from "lucide-react";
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
  turn: string; card: string; name: string; title: string; source: string; size: number; seeders: number; expires: number; review?: string;
};
export const CandidateContext = createContext<{
  turns: Map<string, Candidate[]>; url: string; review: (card: string) => void;
  ready: boolean; routed: Set<string>;
  done: Pick<Candidate, "turn" | "title" | "source" | "size">[];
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
  return <details ref={panel} id={"resource-candidates-" + turn} className="res-candidates" data-nofind onToggle={(e) => setOpen(e.currentTarget.open)}>
    <summary><ListChecks size={17} aria-hidden />{t("本轮检索结果（{n}）", { n: items.length })}
      <ChevronDown size={16} aria-hidden />
    </summary>
    {open && <Results rows={rows} live={false} matched={items} library={library} />}
  </details>;
}

type TableProps = { rows: ResourceRow[]; live: boolean };

// 切换会话、回复重新生成或调整排序时丢掉整表的临时选择和提交标记。流式回复只读。
function ResourceTable({ rows, live, turn, group }: TableProps & { turn?: string; group?: boolean }) {
  const [params] = useSearchParams();
  const feed = useContext(CandidateContext);
  const items = turn ? feed?.turns.get(turn) : undefined;
  // 群聊不能只按资源名推断是哪位发言者的授权，必须从带有助手名的检索表中选择。
  const matched = rows.map((row) => items && !group ? matchResource(row, items) : null);
  const done = feed?.done.filter((item) => item.turn === turn) ?? [];
  const routed = turn && (items || feed?.routed.has(turn)) ? turn : undefined;
  return <Results key={JSON.stringify([params.get("c"), turn, live ? null : rows])} rows={rows} live={live}
    matched={matched} routed={routed} done={rows.map((row) => !!matchResource(row, done))} />;
}

// 回答中的行只用于和本轮工具回执核对。正文里的编号和链接不能发起保存。
// 只有原始回执表能按行选取，普通回答须核对完整名称、来源、大小且只命中一条。
function Results({ rows, live, matched, library, routed, done }: TableProps & {
  matched: (Candidate | null | undefined)[]; library?: Record<string, LibraryStatus>; routed?: string; done?: boolean[];
}) {
  const feed = useContext(CandidateContext);
  const [busy, setBusy] = useState("");
  const [pick, setPick] = useState<{ key: string; row: ResourceRow } | null>(null);
  const [saved, setSaved] = useState<Set<string>>(() => new Set());
  const download = t("下载");
  const expired = t("这轮检索结果已失效，请让助手重新搜索。");
  const choose = async (row: ResourceRow, index: number) => {
    const candidate = matched[index];
    if (busy || live || pick || feed && !feed.ready) return;
    if (!candidate || !feed) {
      if (routed || library) {
        const panel = document.getElementById("resource-candidates-" + routed);
        if (panel instanceof HTMLDetailsElement) {
          if (panel.open) panel.scrollIntoView({ block: "start" });
          else panel.open = true;
        } else toast.error(expired);
        return;
      }
      // 仅从未收到过工具回执的旧消息允许手动核对。过期、已拒绝或撤权都不能改走个人下载。
      setPick({ key: String(index), row });
      return;
    }
    setBusy(candidate.card);
    try {
      const { card } = await send<{ card: string }>("POST", endpoint(feed.url, "pick"),
        { card: candidate.card, turn: candidate.turn });
      feed.review(card);
    } catch (e) {
      toast.error((e as { code?: string }).code === "resource_gone" ? expired : (e as Error).message);
    } finally {
      setBusy("");
    }
  };
  const action = (row: ResourceRow, index: number) => {
    const card = matched[index]?.card;
    const sent = saved.has(String(index)) || (!card && !!done?.[index]);
    const pending = !!matched[index]?.review;
    const label = sent ? t("已交给 Lumibox") : pending ? t("待确认") : t("存到 Lumibox：{name}", { name: row.name });
    const Icon = busy === card ? LoaderCircle : sent ? CircleCheck : pending ? Clock3 : CloudDownload;
    return <button type="button" className={sent ? "res-download sent" : "res-download"} aria-label={label} title={label}
      aria-haspopup={card || routed ? undefined : "dialog"} disabled={live || sent || !!pick || !!busy || feed?.ready === false} onClick={() => void choose(row, index)}>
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
      {pick && !routed && !library && createPortal(<ResourcePick row={pick.row} onClose={() => setPick(null)} onSaved={(originalMatched) => {
        if (originalMatched) setSaved((previous) => new Set(previous).add(pick.key));
        setPick(null);
      }} />, document.body)}
    </div>
  );
}

export function renderResourceTable(block: Block, key: string, next?: Block, live = false, turn?: string, group = false) {
  if (block.kind === "p") {
    const intro = resourceIntro(block.text, next);
    return intro && <p key={key}>{intro}</p>;
  }
  if (block.kind !== "list" && block.kind !== "table") return null;
  const rows = resourceRows(block, {
    rank: t("序号"), name: t("名称"), seeds: t("做种"), size: t("大小"), source: t("来源"), id: t("候选编号"), note: t("备注"),
  });
  return rows && <ResourceTable key={key} rows={rows} live={live} turn={turn} group={group} />;
}
