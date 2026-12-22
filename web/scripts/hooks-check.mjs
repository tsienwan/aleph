// 检查 React 的 hook 有没有写在提前返回的后面：那样写平时看不出来，等到真的提前返回时整页就会出错。
// 用法：node scripts/hooks-check.mjs
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { parseAst } from "vite";

const files = readdirSync("src", { recursive: true })
  .map(String)
  .filter((f) => /\.tsx?$/.test(f) && !f.endsWith(".d.ts"))
  .map((f) => join("src", f));

const isFunction = (n) => n.type === "FunctionDeclaration" || n.type === "FunctionExpression" || n.type === "ArrowFunctionExpression";

const isHook = (n) => {
  if (n.type !== "CallExpression") return false;
  const c = n.callee;
  return /^use[A-Z]/.test(c.type === "Identifier" ? c.name : c.type === "MemberExpression" ? (c.property.name ?? "") : "");
};

// walk 走遍 node；visit 返回 false 时不再往里走。
function walk(node, visit) {
  if (!node || typeof node !== "object") return;
  if (Array.isArray(node)) return node.forEach((c) => walk(c, visit));
  if (typeof node.type === "string" && visit(node) === false) return;
  for (const k in node) if (k !== "type") walk(node[k], visit);
}

let bad = 0;
let hooks = 0;
for (const f of files) {
  const code = readFileSync(f, "utf8");
  const line = (n) => code.slice(0, n.start).split("\n").length;
  walk(parseAst(code, { lang: f.endsWith("x") ? "tsx" : "ts" }, f), (fn) => {
    if (!isFunction(fn) || fn.body?.type !== "BlockStatement") return;
    let left = 0; // 前面第几行可能已经返回了
    for (const s of fn.body.body) {
      let returned = 0;
      walk(s, (n) => {
        if (isFunction(n)) return false;
        if (isHook(n)) {
          hooks++;
          if (left) {
            console.error(`${f}:${line(n)}：hook 写在第 ${left} 行的提前返回后面，挪到它前面去`);
            bad++;
          }
        }
        if (n.type === "ReturnStatement") returned ||= line(n);
      });
      left ||= returned;
    }
  });
}
if (bad) process.exit(1);
if (!hooks) throw new Error("一个 hook 都没找到：检查脚本自己出了问题");
console.log(`✓ ${files.length} 个文件里的 ${hooks} 处 hook 都在提前返回之前`);
