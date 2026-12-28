import type { Block } from "./md";

// 只改变助手回复的排版。序号、标题、来源、编号都来自正文，不能拿来代替工具回执或授权。
export type ResourceRow = { rank: string; name: string; seeds: string; size: string; source: string; note?: string; ref?: string };
// 编号只用于校验旧回复格式，保留在可复制的原文中，不进入展示行。
type Field = keyof ResourceRow | "id";
type Labels = Partial<Record<Field, string>>;

const aliases: Record<Field, RegExp> = {
  rank: /^(?:#|序号|序號|排名|No\.?|Rank|Nummer|Numéro)$/i,
  name: /^(?:(?:资源|文件)?名称|文件名|标题|Name|Title|File(?:name)?)$/i,
  seeds: /^(?:做种(?:数|人数)?|做種(?:數|人數)?|Seed(?:er)?s?|Anzahl der Seeder|Nombre de seeders)$/i,
  size: /^(?:大小|文件大小|Size)$/i,
  source: /^(?:来源|索引站|Source|Indexer)$/i,
  id: /^(?:候选编号|编号|(?:Candidate )?ID)$/i,
  ref: /^(?:行标|行標|Row Ref|Ref)$/i,
  note: /^(?:备注|说明|Notes?)$/i,
};

function plain(s: string) {
  return s.trim().replace(/^(\*\*|`)(.+)\1$/, "$2");
}

// 模型可能将引导词写成大写，或将词间空格替换为不换行空格。只归一化表头，不改资源内容。
function heading(s: string) {
  return s.normalize("NFC").trim().replace(/\s+/g, " ").toUpperCase();
}

export function resourceRows(block: Block, labels: Labels = {}): ResourceRow[] | null {
  const rows: ResourceRow[] = [];
  if (block.kind === "table" && block.rows.length) {
    // 允许模型调换列顺序。多了不认识的列、数据不齐或尚未生成完，就继续按普通表格显示。
    const fields = Object.keys(aliases) as Field[];
    const columns = block.head.map((cell) => {
      const h = heading(plain(cell));
      return fields.find((key) => (labels[key] && h === heading(labels[key])) || aliases[key].test(h));
    });
    if (columns.includes(undefined) || new Set(columns).size !== columns.length) return null;
    for (const cells of block.rows) {
      if (cells.length !== columns.length) return null;
      const get = (key: Field) => plain(cells[columns.indexOf(key)] ?? "");
      const rank = columns.includes("rank") ? get("rank") : String(rows.length + 1);
      const name = get("name"), seeds = get("seeds"), size = get("size"), source = get("source");
      if (!/^\d+$/.test(rank) || !name || !seeds || !size || !source) return null;
      const id = get("id");
      if (id && !/^[a-f\d]{16}$/i.test(id)) return null;
      const row: ResourceRow = { rank, name, seeds, size, source, note: get("note") };
      // 行标只在本轮回执里查找，不显示也不当作动作参数。抄错或缺失时不能改走个人搜索。
      if (columns.includes("ref")) row.ref = /^R[0-9a-f]{16}$/.test(get("ref")) ? get("ref") : "";
      rows.push(row);
    }
  } else if (block.kind === "list" && block.ordered && block.items.length >= 2) {
    // 旧消息有时用全角竖线分隔。必须整组匹配，不能拆开命令、普通列表或子列表。
    for (const item of block.items) {
      const cells = item.trim().split(/[｜|]/).map(plain);
      if (cells.length !== 5 || item.trim().includes("\n")) return null;
      const [count, name, size, source, last] = cells;
      const seeds = /^(\d+(?:,\d{3})*)\s*人(?:做种)?$/.exec(count);
      const tail = /^`?([a-f\d]{16})`?\s*([（(].*[）)])?$/i.exec(last);
      if (!seeds || !name || !source || !/^(?:\d+(?:[,.]\d+)?\s*[KMGT]?i?B|大小不明)$/i.test(size) || !tail) return null;
      rows.push({ rank: String(block.start + rows.length), name, seeds: seeds[1], size, source, note: tail[2] });
    }
  }
  return rows.length ? rows : null;
}

// 旧列表的列说明与现在的表头顺序不同。仅收起紧邻已识别列表的这句说明，复制仍取原文。
export function resourceIntro(text: string, next?: Block): string | null {
  if (next?.kind !== "list" || !next.ordered) return null;
  const match = /^(按做种[\u4e00-\u9fa5]+)[（(]依次为[：:]\s*做种数、名称、大小、来源、候选编号[）)]([：:]?)$/.exec(text);
  return match && resourceRows(next) ? match[1] + match[2] : null;
}
