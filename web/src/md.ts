// 把 Agent 回答里的 Markdown 拆成一块一块；怎么画在 components/Markdown.tsx。

export type Block =
  | { kind: "p"; text: string }
  | { kind: "h"; level: number; text: string }
  | { kind: "code"; lang: string; text: string }
  | { kind: "quote"; text: string }
  | { kind: "list"; ordered: boolean; start: number; items: string[] } // 每一条是它自己的内容，里面可以再有段落、列表和代码
  | { kind: "table"; head: string[]; rows: string[][] }
  | { kind: "hr" };

const rowRe = /^\s*\|.*\|\s*$/;
const itemRe = /^(\s*)([-*+]|\d{1,9}[.)])\s+(.*)$/;
const ruleRe = /^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)*\|?\s*$/;

function cells(line: string): string[] {
  const body = line.trim().replace(/^\|/, "").replace(/\|$/, "");
  const out: string[] = [];
  let start = 0, slashes = 0;
  // 奇数个反斜线会转义竖线，偶数个后面的竖线仍然是分隔符。
  for (let i = 0; i < body.length; i++) {
    if (body[i] === "|" && slashes % 2 === 0) {
      out.push(body.slice(start, i).trim().replace(/\\\|/g, "|"));
      start = i + 1;
    }
    slashes = body[i] === "\\" ? slashes + 1 : 0;
  }
  out.push(body.slice(start).trim().replace(/\\\|/g, "|"));
  return out;
}

export function blocks(src: string): Block[] {
  const lines = src.replace(/\r\n?/g, "\n").split("\n");
  const out: Block[] = [];
  let para: string[] = [];
  const flush = () => {
    if (para.length) out.push({ kind: "p", text: para.join("\n") });
    para = [];
  };
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    const fence = /^\s*(`{3,}|~{3,})\s*([\w+#.-]*)/.exec(line); // 结束的要至少一样长：四个反引号里可以套三个的
    if (fence) {
      flush();
      const body: string[] = [];
      i++;
      while (i < lines.length && !lines[i].trimStart().startsWith(fence[1])) body.push(lines[i++]);
      out.push({ kind: "code", lang: fence[2], text: body.join("\n") });
      continue;
    }
    if (!line.trim()) {
      flush();
      continue;
    }
    // 表格：| a | b | 下面跟一行 | --- | --- |
    if (rowRe.test(line) && i + 1 < lines.length && ruleRe.test(lines[i + 1])) {
      flush();
      const head = cells(line);
      const rows: string[][] = [];
      i += 2;
      while (i < lines.length && rowRe.test(lines[i])) rows.push(cells(lines[i++]));
      i--;
      out.push({ kind: "table", head, rows });
      continue;
    }
    const h = /^(#{1,6})\s+(.*)$/.exec(line);
    if (h) {
      flush();
      out.push({ kind: "h", level: h[1].length, text: h[2] });
      continue;
    }
    if (/^\s*([-*_])(\s*\1){2,}\s*$/.test(line)) {
      flush();
      out.push({ kind: "hr" });
      continue;
    }
    if (/^\s*>/.test(line)) {
      flush();
      const body: string[] = [];
      while (i < lines.length && /^\s*>/.test(lines[i])) body.push(lines[i++].replace(/^\s*>\s?/, ""));
      i--;
      out.push({ kind: "quote", text: body.join("\n") });
      continue;
    }
    const item = itemRe.exec(line);
    if (item) {
      flush();
      const indent = item[1].length;
      const ordered = /\d/.test(item[2]);
      const items = [[item[3]]];
      // 同一级的下一条：缩进差不多、同一种记号
      const next = (l: string) => {
        const m = itemRe.exec(l);
        return m && m[1].length < indent + 2 && /\d/.test(m[2]) === ordered ? m : null;
      };
      const inside = (l: string) => /^\s*/.exec(l)![0].length >= indent + 2;
      for (i++; i < lines.length; i++) {
        const l = lines[i];
        if (!l.trim()) {
          // 空行后面还是同一级的下一条，或者还缩进着，就没有断开
          let j = i + 1;
          while (j < lines.length && !lines[j].trim()) j++;
          if (j < lines.length && (next(lines[j]) || inside(lines[j]))) items[items.length - 1].push("");
          else break;
          i = j - 1;
          continue;
        }
        const m = next(l);
        if (m) items.push([m[3]]);
        else if (inside(l)) items[items.length - 1].push(l.slice(Math.min(/^\s*/.exec(l)![0].length, indent + item[2].length + 1)));
        else break;
      }
      i--;
      out.push({ kind: "list", ordered, start: ordered ? parseInt(item[2], 10) : 1, items: items.map((x) => x.join("\n")) });
      continue;
    }
    para.push(line);
  }
  flush();
  return out;
}
