// 检查多语言有没有漏：代码里用 t("…") 或 k("…") 写下的每个键，每本词典里都要有译文，占位符不能丢；
// 词典里也不能留着代码已经不用的键；error. 开头的是后端错误代码，每本词典都要有英文词典里的那些。
import { readdirSync, readFileSync, statSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

const root = new URL("../src/", import.meta.url);
const files = [];
(function walk(dir) {
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) {
      if (name !== "locales") walk(p);
    } else if (/\.tsx?$/.test(name)) files.push(p);
  }
})(fileURLToPath(root));

const used = new Set();
for (const f of files) {
  for (const m of readFileSync(f, "utf8").matchAll(/\b[tk]\(\s*"((?:[^"\\]|\\.)*)"/g)) used.add(m[1]);
}

const localeDir = new URL("locales/", root);
let failed = false;
const read = (name) => {
  const dict = new Map();
  for (const m of readFileSync(new URL(name, localeDir), "utf8").matchAll(/^\s*"((?:[^"\\]|\\.)*)":\s*"((?:[^"\\]|\\.)*)",?\s*$/gm)) dict.set(m[1], m[2]);
  return dict;
};
// 后端错误代码以英文词典为准：别的语言要有同样的 error. 键
const errorKeys = [...read("en.ts").keys()].filter((k) => k.startsWith("error."));
for (const name of readdirSync(localeDir)) {
  const dict = read(name);
  for (const key of errorKeys) {
    if (!dict.has(key)) {
      console.error(`${name}：缺错误说明 ${JSON.stringify(key)}`);
      failed = true;
    }
  }
  const holders = (s) => [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort().join(",");
  for (const key of used) {
    if (!dict.has(key)) {
      console.error(`${name}：缺译文 ${JSON.stringify(key)}`);
      failed = true;
    } else if (holders(key) !== holders(dict.get(key))) {
      console.error(`${name}：占位符对不上 ${JSON.stringify(key)}`);
      failed = true;
    }
  }
  for (const key of dict.keys()) {
    if (!used.has(key) && !key.startsWith("error.") && key !== "文件夹") {
      console.error(`${name}：代码里已经不用 ${JSON.stringify(key)}`);
      failed = true;
    }
  }
  console.log(`${name}：${dict.size} 条译文，代码里用到 ${used.size} 个键`);
}
process.exit(failed ? 1 : 0);
