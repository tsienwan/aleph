import { ChevronDown, ChevronRight, CircleCheck, Clock3, CloudDownload, Download, Globe, ListChecks, LoaderCircle } from "lucide-react";
import { createContext, useContext, useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { useSearchParams } from "react-router-dom";
import { send } from "../../api";
import { LibraryBadge, type LibraryStatus } from "../../components/LibraryStatus";
import type { SaveItem } from "../../components/SaveSheet";
import { Sheet, toast } from "../../components/Sheet";
import { humanSize } from "../../files";
import { t } from "../../i18n";
import type { Block } from "../../md";
import { resourceIntro, resourceRows, type ResourceRow } from "../../resourceRows";
import { ResourcePick } from "./ResourcePick";
import { linkedResource, matchResource, resourceChoices } from "./resourceMatch";

export type Candidate = {
  ref?: string; aliases?: string[];
  turn: string; card: string; name: string; title: string; source: string; size: number; seeders: number; expires: number; review?: string;
};
export const CandidateContext = createContext<{
  turns: Map<string, Candidate[]>; url: string; select: (candidate: Candidate) => void; busy?: string;
  ready: boolean; routed: Set<string>;
  settled: number; lastStarted: () => number; refresh: () => void; error: string;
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
  return <details ref={panel} className="res-candidates" data-nofind onToggle={(e) => setOpen(e.currentTarget.open)}>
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
  // 行标不能跨轮次。表里的名称、大小和来源都用原始记录，避免把助手改写的摘要当作下载目标。
  const linked = rows.map(row => items && row.ref ? linkedResource(row.ref, items) : null);
  const display = rows.map((row, i) => {
    const it = linked[i];
    return it ? { ...row, name: it.title, source: it.source || t("来源不明"),
      size: it.size > 0 ? humanSize(it.size) : t("大小不明"), seeds: String(it.seeders) } : row;
  });
  // 群聊仍需核对发言助手。旧表格没有行标时，只按本轮唯一的完整记录关联。
  const matched = rows.map((row, i) => items && !group
    ? row.ref === undefined ? matchResource(row, items) : linked[i]
    : null);
  const done = feed?.done.filter((item) => item.turn === turn) ?? [];
  const routed = turn && (items || feed?.routed.has(turn)) ? turn : undefined;
  return <Results key={JSON.stringify([feed?.url, params.get("c"), turn, live ? null : rows])} rows={display} live={live}
    matched={matched} routed={routed} done={rows.map((row) => row.ref === undefined && !!matchResource(row, done))} />;
}

// 保留点选时的顺序，轮询不能悄悄把别的候选换到手指下。
function CandidateChoice({ row, choices, onClose }: { row: ResourceRow; choices: Candidate[]; onClose: () => void }) {
  const feed = useContext(CandidateContext);
  return <Sheet title={t("核对下载资源")} onClose={onClose} quiet wide>
    <div className="resource-pick-original resource-pick-summary">
      <span>{t("会话中选中的资源")}</span>
      <strong><bdi>{row.name}</bdi></strong>
      <span><bdi>{row.source}</bdi> · <bdi>{row.size}</bdi></span>
    </div>
    <p className="resource-pick-note">{t("请核对助手和资源，选择后再确认下载。")}</p>
    <div className="resource-pick-list">
      {choices.map((it) => <button key={it.card} type="button" aria-haspopup="dialog" onClick={() => {
        const current = feed?.turns.get(it.turn)?.find((x) => x.card === it.card);
        onClose();
        if (current && feed?.ready) feed.select(current);
        else toast.error(t("这轮检索结果已失效，请让助手重新搜索。"));
      }}>
        <span className="resource-pick-summary">
          <strong><bdi>{it.title}</bdi></strong>
          <span><bdi>{it.name}</bdi> · <bdi>{it.source || t("来源不明")}</bdi> · {it.size > 0 ? humanSize(it.size) : t("大小不明")}</span>
          <span>{it.review ? t("待确认") : t("{n} 人做种", { n: it.seeders })}</span>
        </span>
        <ChevronRight size={17} aria-hidden />
      </button>)}
    </div>
  </Sheet>;
}

// 回答中的行只用于和本轮工具回执核对。正文里的编号和链接不能发起保存。
// 只有原始回执表能按行选取，普通回答须核对完整名称、来源、大小且只命中一条。
function Results({ rows, live, matched, library, routed, done }: TableProps & {
  matched: (Candidate | null | undefined)[]; library?: Record<string, LibraryStatus>; routed?: string; done?: boolean[];
}) {
  const feed = useContext(CandidateContext);
  const busy = feed?.busy ?? "";
  const [pick, setPick] = useState<{ key: string; row: ResourceRow; choices?: Candidate[]; after?: number; cached?: SaveItem } | null>(null);
  // 旧表格仅复用本页刚刚唯一核对成功的网页候选。关闭会话即清空，后端仍逐次检查有效期和连接。
  const verified = useRef(new Map<string, SaveItem>());
  const [saved, setSaved] = useState<Set<string>>(() => new Set());
  const download = t("下载");
  const expired = t("这轮检索结果已失效，请让助手重新搜索。");
  // 委派检索的回执可能比正文晚到。撤掉网页复查，切回本轮授权，不能留下锁住整张表的旧选择。
  useLayoutEffect(() => {
    if (!pick || pick.choices) return;
    if (pick.after !== undefined) {
      if (!feed || feed.settled <= pick.after) return;
      const candidate = matched[Number(pick.key)];
      if (!feed.ready || candidate) {
        setPick(null);
        if (candidate && feed.ready) feed.select(candidate);
        else toast.error(feed.error || expired);
        return;
      }
      if (!routed && pick.row.ref === undefined) {
        setPick({ key: pick.key, row: pick.row, cached: verified.current.get(pick.key) });
        return;
      }
    } else if (!routed) return;
    verified.current.clear();
    const choices = resourceChoices(pick.row, routed ? feed?.turns.get(routed) ?? [] : []);
    if (choices.length) setPick({ key: pick.key, row: pick.row, choices });
    else {
      setPick(null);
      toast.error(expired);
    }
  }, [pick, routed, feed, matched, expired]);
  const choose = (row: ResourceRow, index: number) => {
    const candidate = matched[index];
    if (busy || live || pick || feed && !feed.ready) return;
    if (candidate && feed) {
      feed.select(candidate);
      return;
    }
    if (routed || library) {
      const choices = resourceChoices(row, routed ? feed?.turns.get(routed) ?? [] : []);
      if (choices.length) {
        setPick({ key: String(index), row, choices });
        return;
      }
      // 同轮可能已有另一位助手的回执，当前行仍在路上。仅为有行标的那一行补读一次。
      if (!row.ref || library) {
        toast.error(expired);
        return;
      }
    }
    // 正文有时比回执先显示。先刷新本地会话记录，再决定是否需要访问外部索引。
    if (feed?.url) {
      setPick({ key: String(index), row, after: feed.lastStarted() });
      feed.refresh();
    } else if (row.ref !== undefined) toast.error(expired);
    else setPick({ key: String(index), row, cached: verified.current.get(String(index)) });
  };
  const action = (row: ResourceRow, index: number) => {
    const card = matched[index]?.card;
    const sent = saved.has(String(index)) || (!card && !!done?.[index]);
    const pending = !!matched[index]?.review;
    const label = sent ? t("已交给 Lumibox") : pending ? t("待确认") : t("存到 Lumibox：{name}", { name: row.name });
    const loading = busy === card || (pick?.after !== undefined && pick.key === String(index));
    const Icon = loading ? LoaderCircle : sent ? CircleCheck : pending ? Clock3 : CloudDownload;
    return <button type="button" className={sent ? "res-download sent" : "res-download"} aria-label={label} title={label}
      aria-haspopup="dialog" disabled={live || sent || !!pick || !!busy || feed?.ready === false} onClick={() => choose(row, index)}>
      <Icon size={18} strokeWidth={1.8} className={loading ? "spin" : undefined} aria-hidden />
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
      {pick?.choices && createPortal(<CandidateChoice row={pick.row} choices={pick.choices} onClose={() => setPick(null)} />, document.body)}
      {pick && pick.after === undefined && !pick.choices && !routed && !library && createPortal(<ResourcePick row={pick.row}
        cached={pick.cached} remember={item => item ? verified.current.set(pick.key, item) : verified.current.delete(pick.key)}
        onClose={() => setPick(null)} onSaved={(originalMatched) => {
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
