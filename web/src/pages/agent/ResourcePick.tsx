import { ChevronRight, LoaderCircle } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { get } from "../../api";
import { LibraryBadge, useLibraryStatus } from "../../components/LibraryStatus";
import { breakable, SaveSheet, type SaveItem } from "../../components/SaveSheet";
import { Sheet } from "../../components/Sheet";
import { humanSize } from "../../files";
import { t } from "../../i18n";
import type { ResourceRow } from "../../resourceRows";
import { initialResourceQuery, matchResource, resourceQuery } from "./resourceMatch";

type Result = Pick<SaveItem, "title" | "guess" | "recommended"> & {
  id: string;
  size: number;
  source: string;
  seeders: number;
};

type Results = { state: "ok" | "off"; tidy?: SaveItem["tidy"]; items?: Result[] };

function facts(r: Result) {
  return [r.source?.trim() || t("来源不明"), r.size > 0 ? humanSize(r.size) : t("大小不明"),
    r.seeders >= 0 && t("{n} 人做种", { n: r.seeders })].filter(Boolean).join(" · ");
}

// 只用这一次网页搜索给出的编号和目录建议，不传入消息里的链接、助手凭据或候选编号。
function saveItem(r: Result, tidy: Results["tidy"]): SaveItem {
  return { id: r.id, title: r.title, facts: facts(r), guess: r.guess, recommended: r.recommended, tidy: tidy ?? "" };
}

export function ResourcePick({ row, cached, remember, onClose, onSaved }: {
  row: ResourceRow; cached?: SaveItem; remember: (item: SaveItem | null) => void;
  onClose: () => void; onSaved: (originalMatched: boolean) => void;
}) {
  // 锁定点击瞬间的内容，后续流式消息变化不能发起另一轮外部搜索。
  const [original] = useState(row);
  const [initial] = useState(() => initialResourceQuery(original.name));
  const [input, setInput] = useState(initial.q);
  const [request, setRequest] = useState(() => input && !cached ? { q: input, original: true } : null);
  const [results, setResults] = useState<Results | null>(null);
  const [error, setError] = useState("");
  const [selected, setSelected] = useState<SaveItem | null>(cached ?? null);
  const items = results?.items ?? [];
  const statuses = useLibraryStatus(selected ? [] : items.map((r) => r.id));
  const field = useRef<HTMLInputElement>(null);
  const pending = useRef<AbortController | null>(null);
  const query = resourceQuery(input);
  const loading = !!request && !results && !error;
  const checking = loading && request.original;
  useEffect(() => {
    if (!request) return;
    const ctl = new AbortController();
    pending.current = ctl;
    get<Results>(`/resources?q=${encodeURIComponent(request.q)}`, ctl.signal).then((data) => {
      if (ctl.signal.aborted) return;
      const items = data.state === "ok" ? (data.items ?? []).filter((r) =>
        typeof r.id === "string" && /^[a-zA-Z0-9_-]{1,128}$/.test(r.id) && !!r.title?.trim() && !!r.guess) : [];
      const exact = request.original && matchResource(original, items);
      if (exact) setSelected(saveItem(exact, data.tidy));
      else setResults({ ...data, items });
    }).catch((err: Error) => {
      if (!ctl.signal.aborted) setError(err.message);
    });
    return () => ctl.abort();
  }, [original, request]);

  // 只有直接核对成功时才能标记原行，手选的可能是另一个版本。
  if (selected) return <SaveSheet item={selected} onClose={results ? () => setSelected(null) : () => { remember(selected); onClose(); }}
    onSaved={() => onSaved(!results)}
    onExpired={() => {
      // 过期只重新搜索，必须再次选中、确认，不能替用户重试下载。
      remember(null);
      setSelected(null);
      setResults(null);
      setRequest(query ? { q: query, original: false } : null);
    }} />;
  return <Sheet title={t("核对下载资源")} onClose={onClose} quiet wide>
    <div className="resource-pick-original resource-pick-summary">
      <span>{t("会话中选中的资源")}</span>
      <strong><bdi>{breakable(original.name)}</bdi></strong>
      <span><bdi>{original.source}</bdi> · <bdi>{original.size}</bdi></span>
    </div>
    {checking ? <p className="resource-pick-note" role="status">
      <LoaderCircle className="spin" size={16} aria-hidden />{t("这条回复未关联原始结果，正在按名称重新查找下载资源…")}
    </p> : <form className="field resource-pick-search" role="search" onSubmit={(e) => {
      e.preventDefault();
      if (loading || !query) return;
      field.current?.blur();
      setError("");
      setResults(null);
      setRequest({ q: query, original: false });
    }}>
      <input type="search" ref={field} value={input} autoComplete="off" autoCapitalize="off" spellCheck={false}
        aria-label={t("名称")} placeholder={t("名称")} enterKeyHint="search" onChange={(e) => {
          pending.current?.abort();
          setInput(e.target.value);
          setRequest(null);
          setResults(null);
          setError("");
        }} />
      <button type="submit" className="btn btn-primary" disabled={!query || loading}>{t("搜索")}</button>
    </form>}
    {!query && <p className="resource-pick-note" role="status">
      {initial.needsTitle && !input.trim() ? t("这行缺少作品名。请输入作品名或完整资源标题再搜索。") : t("请只输入资源名，不含链接或隐私信息，最多 100 个字。")}
    </p>}
    {loading && !checking && <p className="resource-pick-note" role="status">
      <LoaderCircle className="spin" size={16} aria-hidden />{t("正在各个资源站里找，可能要十几秒…")}
    </p>}
    {error && <p role="alert" className="form-error">{error}</p>}
    {results?.state === "off" && <p className="resource-pick-note">
      {t("还没有接资源搜索")} <Link className="set-text-btn" to="/settings/indexer" onClick={onClose}>{t("去设置")}</Link>
    </p>}
    {results?.state === "ok" && (items.length ? <>
      {request?.original && <p className="resource-pick-note" role="status">{t("未找到唯一匹配的资源。请从当前结果中选择，再确认下载。")}</p>}
      <div className="resource-pick-list">
        {items.map((r) => <button type="button" key={r.id} aria-haspopup="dialog" onClick={() => setSelected(saveItem(r, results.tidy))}>
          <span className="resource-pick-summary">
            <strong><bdi>{breakable(r.title)}</bdi></strong>
            <span>{facts(r)}</span>
            <LibraryBadge status={statuses[r.id]} />
          </span>
          <ChevronRight size={17} aria-hidden />
        </button>)}
      </div>
    </> : <p className="resource-pick-note" role="status">{t("没有找到“{q}”。换个名字，或者用原名再试一次。", { q: query })}</p>)}
  </Sheet>;
}
