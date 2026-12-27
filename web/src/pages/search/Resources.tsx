import { Bot, Check, ChevronRight, CloudDownload, PackageSearch, TriangleAlert } from "lucide-react";
import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { useBoot, useGet } from "../../api";
import { setHandoff } from "../../companion/talk";
import { SaveSheet, breakable } from "../../components/SaveSheet";
import type { SaveItem } from "../../components/SaveSheet";
import { LibraryBadge, type LibraryStatus, useLibraryStatus } from "../../components/LibraryStatus";
import { FollowButton } from "../downloads/FollowButton";
import { Chips, Empty } from "../../components/ui";
import { humanSize } from "../../files";
import { ago, t } from "../../i18n";
import type { Guess } from "../../saving";

interface Resource {
  recommended?: string;
  id: string;
  title: string;
  size: number;
  seeders: number;
  source: string;
  at: number;
  guess: Guess;
}

const step = 40;
type Sort = "seeders" | "size" | "at";

// AskAgent 把要找的东西先放进 Agent 的输入框，发不发由你。
function AskAgent({ q }: { q: string }) {
  const navigate = useNavigate();
  const { boot } = useBoot();
  const s = boot?.services;
  if (!s || !(s.hermes || s.openclaw || s.codex || s.hostower_chats)) return null;
  return (
    <div className="card list">
      <button
        type="button"
        className="file-row"
        onClick={() => {
          setHandoff(t("请用 Aleph 搜索“{q}”，用表格列出候选的序号、名称、做种数、大小和来源，等我选择。没有搜索权限就告诉我。我要下载时，先说明资源类型和推荐目录，让我也能改选。", { q }));
          navigate("/agent?c=new");
        }}
      >
        <span className="file-icon">
          <Bot size={20} strokeWidth={1.7} aria-hidden />
        </span>
        <span className="file-text">
          <strong>{t("让 Agent 帮忙找")}</strong>
          <span>{t("为已接入 Aleph 的助手起草搜索请求，由你发送。保存权限取决于助手的授权。")}</span>
        </span>
        <ChevronRight className="file-tail" size={18} strokeWidth={1.8} aria-hidden />
      </button>
    </div>
  );
}

function ResourceRow({ r, got, status, onGet }: { r: Resource; got: boolean; status?: LibraryStatus; onGet: () => void }) {
  const facts = [r.size > 0 && humanSize(r.size), t("{n} 人做种", { n: r.seeders }), r.source, ago(r.at)].filter(Boolean).join(" · ");
  const label = got ? t("已交给 Lumibox") : t("存到 Lumibox：{name}", { name: r.title });
  return (
    <div className="file-row res-row">
      <span className="file-text">
        <strong>{breakable(r.title)}</strong>
        <span>{facts}</span>
        <LibraryBadge status={status} />
      </span>
      <button type="button" className={got ? "res-get res-got" : "res-get"} disabled={got} aria-label={label} title={label} aria-haspopup="dialog" onClick={onGet}>
        {got ? <Check size={19} strokeWidth={2.2} aria-hidden /> : <CloudDownload size={19} strokeWidth={1.8} aria-hidden />}
      </button>
    </div>
  );
}

// Resources 是搜索页的“网上的资源”：在你接的资源索引里找，看中哪条点一下，在弹窗里看清楚名字和目录，再让 Lumibox 去下载。
export function Resources({ q }: { q: string }) {
  const { data, error } = useGet<{ state: "ok" | "off"; tidy?: SaveItem["tidy"]; items?: Resource[] }>(`/resources?q=${encodeURIComponent(q)}`);
  const [sort, setSort] = useState<Sort>("seeders");
  const [max, setMax] = useState(step);
  const [open, setOpen] = useState<Resource | null>(null); // 正在哪一条的下载弹窗里
  const [got, setGot] = useState<string[]>([]); // 已经交给 Lumibox 的
  const [revision, refresh] = useState(0);
  const items = [...(data?.items ?? [])].sort((a, b) => b[sort] - a[sort]);
  const statuses = useLibraryStatus(items.slice(0, max).map((item) => item.id), got.length + revision);
  if (error) {
    return (
      <>
        <div className="card card-note card-note-icon alert" role="alert">
          <TriangleAlert size={18} strokeWidth={1.8} aria-hidden />
          <span>{error}</span>
        </div>
        <AskAgent q={q} />
      </>
    );
  }
  if (!data) return <p className="note" role="status">{t("正在各个资源站里找，可能要十几秒…")}</p>;
  if (data.state === "off") {
    return (
      <>
        <Empty icon={PackageSearch} title={t("还没有接资源搜索")} hint={t("接上你自己的 Prowlarr 或 Jackett，就能在这里找资源，点一下存到 Lumibox。")} to="/settings/indexer" />
        <AskAgent q={q} />
      </>
    );
  }
  if (items.length === 0) {
    return (
      <>
        <div className="card card-note">{t("没有找到“{q}”。换个名字，或者用原名再试一次。", { q })}</div>
        <FollowButton title={q} />
        <AskAgent q={q} />
      </>
    );
  }
  // 只有全部结果指向同类作品和同一目录时才带入推荐，换排序不会改变订阅的默认值。
  const first = items[0];
  const common = first.recommended && first.guess.kind !== "other" &&
    items.every((r) => r.guess.kind === first.guess.kind && r.recommended === first.recommended);
  return (
    <>
      <div className="resource-sort">
        <Chips<Sort>
          value={sort}
          onChange={setSort}
          options={[
            { key: "seeders", label: t("做种最多") },
            { key: "at", label: t("最新") },
            { key: "size", label: t("最大") },
          ]}
        />
        <FollowButton title={q} kind={common ? first.guess.kind : undefined} dst={common ? first.recommended : undefined} />
      </div>
      <div className="card list">
        {items.slice(0, max).map((r) => (
          <ResourceRow key={r.id} r={r} got={got.includes(r.id)} status={statuses[r.id]} onGet={() => setOpen(r)} />
        ))}
      </div>
      {items.length > max && (
        <button type="button" className="btn btn-soft btn-block" onClick={() => setMax(max + step)}>
          {t("再显示 {n} 条", { n: Math.min(step, items.length - max) })}
        </button>
      )}
      <AskAgent q={q} />
      {open && (
        <SaveSheet
          item={{ id: open.id, title: open.title, recommended: open.recommended, guess: open.guess, tidy: data.tidy ?? "" }}
          onClose={() => setOpen(null)}
          onCorrection={() => refresh((n) => n + 1)}
          onSaved={() => {
            setGot((l) => [...l, open.id]);
            setOpen(null);
          }}
        />
      )}
    </>
  );
}
