import { ChevronDown } from "lucide-react";
import { useState } from "react";
import { t } from "../../i18n";
import type { Block } from "../../md";
import { resourceIntro, resourceRows, type ResourceRow } from "../../resourceRows";

// 资源标题可能来自外部索引站。整行只显示纯文本，不从回复里的编号或链接发起下载。
function ResourceTable({ rows }: { rows: ResourceRow[] }) {
  const [showIDs, setShowIDs] = useState(false);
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
            </tr>
          </thead>
          <tbody>
            {rows.map((r, i) => (
              <tr key={i}>
                <th scope="row">{r.rank}</th>
                <td className="res-name">
                  <bdi>{r.name}</bdi>
                  {r.note && <small>{r.note}</small>}
                  {showIDs && r.id && <small className="res-id">{r.id}</small>}
                </td>
                <td className="res-seeds"><bdi>{r.seeds}</bdi></td>
                <td className="res-size"><bdi>{r.size}</bdi></td>
                <td className="res-source"><bdi>{r.source}</bdi></td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {rows.some((row) => row.id) && (
        <button type="button" aria-expanded={showIDs} onClick={() => setShowIDs(!showIDs)}>
          {showIDs ? t("隐藏候选编号") : t("显示候选编号")}<ChevronDown size={14} aria-hidden />
        </button>
      )}
    </div>
  );
}

export function renderResourceTable(block: Block, key: string, next?: Block) {
  if (block.kind === "p") {
    const intro = resourceIntro(block.text, next);
    return intro && <p key={key}>{intro}</p>;
  }
  if (block.kind !== "list" && block.kind !== "table") return null;
  const rows = resourceRows(block, {
    rank: t("序号"), name: t("名称"), seeds: t("做种"), size: t("大小"), source: t("来源"), id: t("候选编号"), note: t("备注"),
  });
  return rows && <ResourceTable key={key} rows={rows} />;
}
