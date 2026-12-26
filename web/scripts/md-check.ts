// Markdown 拆块的检查：构建时用 Node 直接跑（Node 自己去掉类型标注），不需要测试框架。
import { blocks } from "../src/md.ts";

let fail = 0;
const eq = (name: string, src: string, want: unknown) => {
  const g = JSON.stringify(blocks(src)), w = JSON.stringify(want);
  if (g !== w) { fail++; console.log("FAIL", name, "\n  got ", g, "\n  want", w); } else console.log("ok  ", name);
};
const ol = (start: number, ...items: string[]) => ({ kind: "list", ordered: true, start, items });
const ul = (...items: string[]) => ({ kind: "list", ordered: false, start: 1, items });
const p = (text: string) => ({ kind: "p", text });

eq("挨着的几条", "1. 甲\n2. 乙\n\n后面", [ol(1, "甲", "乙"), p("后面")]);
eq("中间有空行还是同一个列表", "1. 甲\n\n2. 乙\n\n\n3. 丙", [ol(1, "甲\n", "乙\n", "丙")]);
eq("下一级跟着上一级", "1. 甲\n\n2. 乙：\n   - 可以\n   - 不能\n3. 丙", [ol(1, "甲\n", "乙：\n- 可以\n- 不能", "丙")]);
eq("下一级自己再拆", "乙：\n- 可以\n- 不能", [p("乙："), ul("可以", "不能")]);
eq("缩进两格的下一级", "- 甲\n  - 子\n    - 孙\n- 乙", [ul("甲\n- 子\n  - 孙", "乙")]);
eq("被正文隔开的接着编号", "1. 甲\n\n说明\n\n2. 乙", [ol(1, "甲"), p("说明"), ol(2, "乙")]);
eq("没缩进的小点另起一个", "1. 甲\n- 点\n2. 乙", [ol(1, "甲"), ul("点"), ol(2, "乙")]);
eq("一条里的代码", "1. 运行：\n\n   ```sh\n   ls\n\n   pwd\n   ```\n2. 完成", [ol(1, "运行：\n\n```sh\nls\n\npwd\n```", "完成")]);
eq("接着写的一行", "- 甲\n  还是甲\n- 乙", [ul("甲\n还是甲", "乙")]);
const code = (lang: string, text: string) => ({ kind: "code", lang, text });
eq("四个反引号里套着三个的", "````md\n看：\n```sh\nls\n```\n````\n\n后面", [code("md", "看：\n```sh\nls\n```"), p("后面")]);
eq("波浪线里套着反引号", "~~~\n```\n~~~\n后面", [code("", "```"), p("后面")]);
eq("列表完了是正文", "- 甲\n\n正文", [ul("甲"), p("正文")]);

eq("表格内的竖线只在前面有奇数个反斜线时才转义", "| 名称 | 来源 |\n|---|---|\n|甲\\|乙|丙|\n|目录\\\\|丁|", [
  { kind: "table", head: ["名称", "来源"], rows: [["甲|乙", "丙"], ["目录\\\\", "丁"]] },
]);

if (fail) { console.log(fail + " 项不对"); process.exit(1); }
