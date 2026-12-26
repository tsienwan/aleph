import { CircleCheck, CloudDownload, Download, Globe } from "lucide-react";
import { useState } from "react";
import { createPortal } from "react-dom";
import { useSearchParams } from "react-router-dom";
import { t } from "../../i18n";
import type { Block } from "../../md";
import { resourceIntro, resourceRows, type ResourceRow } from "../../resourceRows";
import { ResourcePick } from "./ResourcePick";

type TableProps = { rows: ResourceRow[]; live: boolean };

// 切换会话、回复重新生成或调整排序时丢掉整表的临时选择和提交标记。流式回复只读。
function ResourceTable({ rows, live }: TableProps) {
  const [params] = useSearchParams();
  return <Results key={JSON.stringify([params.get("c"), live ? null : rows])} rows={rows} live={live} />;
}

// 回复只用于展示和选择。必须经 ResourcePick 重新核对候选，不能从正文里的编号或链接直接下载。
function Results({ rows, live }: TableProps) {
  const [pick, setPick] = useState<{ index: number; row: ResourceRow } | null>(null);
  const [saved, setSaved] = useState<Set<number>>(() => new Set());
  const download = t("下载");
  const action = (row: ResourceRow, index: number) => {
    const sent = saved.has(index);
    const label = sent ? t("已交给 Lumibox") : t("存到 Lumibox：{name}", { name: row.name });
    const Icon = sent ? CircleCheck : CloudDownload;
    return <button type="button" className={sent ? "res-download sent" : "res-download"} aria-label={label} title={label}
      aria-haspopup="dialog" disabled={live || sent || !!pick} onClick={() => setPick({ index, row })}>
      <Icon size={18} strokeWidth={1.8} aria-hidden />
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
        if (originalMatched) setSaved((previous) => new Set(previous).add(pick.index));
        setPick(null);
      }} />, document.body)}
    </div>
  );
}

export function renderResourceTable(block: Block, key: string, next?: Block, live = false) {
  if (block.kind === "p") {
    const intro = resourceIntro(block.text, next);
    return intro && <p key={key}>{intro}</p>;
  }
  if (block.kind !== "list" && block.kind !== "table") return null;
  const rows = resourceRows(block, {
    rank: t("序号"), name: t("名称"), seeds: t("做种"), size: t("大小"), source: t("来源"), id: t("候选编号"), note: t("备注"),
  });
  return rows && <ResourceTable key={key} rows={rows} live={live} />;
}
