import { Bot, Check, ChevronRight, CloudDownload, LoaderCircle, PackageSearch, TriangleAlert } from "lucide-react";
import { useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { send, useBoot, useGet } from "../../api";
import { setHandoff } from "../../companion/talk";
import { Chips, Empty } from "../../components/ui";
import { humanSize } from "../../files";
import { haptic } from "../../haptics";
import { ago, t } from "../../i18n";
import { DstRow, useDst } from "./dst";

interface Resource {
  id: string;
  title: string;
  size: number;
  seeders: number;
  source: string;
  at: number;
}

// 资源名里点和下划线后面都能换行，不会把一个词从中间断开。
const breakable = (s: string) => s.replace(/[._]+/g, "$&\u200b");

const step = 40;
type Sort = "seeders" | "size" | "at";

// AskAgent 把要找的东西先放进 Agent 的输入框，发不发由你。
function AskAgent({ q }: { q: string }) {
  const navigate = useNavigate();
  const { boot } = useBoot();
  const s = boot?.services;
  if (!s || !(s.hermes || s.openclaw || s.codex)) return null;
  return (
    <div className="card list">
      <button
        type="button"
        className="file-row"
        onClick={() => {
          setHandoff(t("帮我找一找“{q}”能下载的资源，把合适的几个和它们的磁力链列给我。", { q }));
          navigate("/agent?c=new");
        }}
      >
        <span className="file-icon file-icon-dir">
          <Bot size={20} strokeWidth={1.7} aria-hidden />
        </span>
        <span className="file-text">
          <strong>{t("让 Agent 帮忙找")}</strong>
          <span>{t("先写好一句话放进输入框，由你来发")}</span>
        </span>
        <ChevronRight className="file-tail" size={18} strokeWidth={1.8} aria-hidden />
      </button>
    </div>
  );
}

function ResourceRow({ r, dst, ready, onSaved }: { r: Resource; dst: string; ready: boolean; onSaved: () => void }) {
  const [state, setState] = useState<"idle" | "busy" | "done">("idle");
  const [error, setError] = useState<string | null>(null);
  const save = async () => {
    setState("busy");
    setError(null);
    try {
      await send("POST", `/resources/${encodeURIComponent(r.id)}/download`, { dst });
      haptic("done");
      setState("done");
      onSaved();
    } catch (err) {
      setError((err as Error).message);
      setState("idle");
    }
  };
  const facts = [r.size > 0 && humanSize(r.size), t("{n} 人做种", { n: r.seeders }), r.source, ago(r.at)].filter(Boolean).join(" · ");
  const label = state === "done" ? t("已交给 Lumibox") : t("存到 Lumibox：{name}", { name: r.title });
  return (
    <div className="file-row res-row">
      <span className="file-text">
        <strong>{breakable(r.title)}</strong>
        <span className={error ? "upload-error" : undefined}>{error ?? facts}</span>
      </span>
      <button type="button" className={state === "done" ? "res-get res-got" : "res-get"} disabled={state !== "idle" || !ready} aria-label={label} title={label} onClick={save}>
        {state === "busy" ? <LoaderCircle size={19} className="spin" aria-hidden /> : state === "done" ? <Check size={19} strokeWidth={2.2} aria-hidden /> : <CloudDownload size={19} strokeWidth={1.8} aria-hidden />}
      </button>
    </div>
  );
}

// Resources 是搜索页的“网上的资源”：在你接的资源索引里找，看中哪条点一下，就让 Lumibox 去下载。
export function Resources({ q }: { q: string }) {
  const { data, error } = useGet<{ state: "ok" | "off"; items?: Resource[] }>(`/resources?q=${encodeURIComponent(q)}`);
  const [dst, setDst, keepDst, ready] = useDst();
  const [sort, setSort] = useState<Sort>("seeders");
  const [max, setMax] = useState(step);
  const [any, setAny] = useState(false); // 已经存过至少一条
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
  const items = [...(data.items ?? [])].sort((a, b) => b[sort] - a[sort]);
  if (items.length === 0) {
    return (
      <>
        <div className="card card-note">{t("没有找到“{q}”。换个名字，或者用原名再试一次。", { q })}</div>
        <AskAgent q={q} />
      </>
    );
  }
  return (
    <>
      <div className="card list">
        <DstRow dst={dst} onChange={setDst} />
      </div>
      <Chips<Sort>
        value={sort}
        onChange={setSort}
        options={[
          { key: "seeders", label: t("做种最多") },
          { key: "at", label: t("最新") },
          { key: "size", label: t("最大") },
        ]}
      />
      {any && (
        <p className="note" role="status">
          {t("Lumibox 已经开始下载，页面可以关掉。")} <Link to="/downloads" className="set-text-btn">
            {t("看下载任务")}
          </Link>
        </p>
      )}
      <div className="card list">
        {items.slice(0, max).map((r) => (
          <ResourceRow
            key={r.id}
            r={r}
            dst={dst}
            ready={ready}
            onSaved={() => {
              keepDst();
              setAny(true);
            }}
          />
        ))}
      </div>
      {items.length > max && (
        <button type="button" className="btn btn-soft btn-block" onClick={() => setMax(max + step)}>
          {t("再显示 {n} 条", { n: Math.min(step, items.length - max) })}
        </button>
      )}
      <AskAgent q={q} />
    </>
  );
}
