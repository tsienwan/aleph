// 构建之后把文本类的文件预先压缩好：每个文件旁边放一份 .br（Brotli 最高档）和一份 .gz。
// 程序运行时按浏览器支持的方式直接发压缩好的那一份，不用现压，体积也比现压的小。
// 字体（woff2）和图片本身已经压缩过，不处理。
import { readdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { extname, join } from "node:path";
import { fileURLToPath } from "node:url";
import zlib from "node:zlib";

const dist = fileURLToPath(new URL("../dist", import.meta.url));
const types = new Set([".js", ".mjs", ".css", ".html", ".svg", ".json", ".webmanifest", ".glb", ".bin"]); // glb、bin 是小葵的模型和动作，压得动

let before = 0;
let br = 0;
let count = 0;
function walk(dir) {
  for (const name of readdirSync(dir)) {
    const file = join(dir, name);
    if (statSync(file).isDirectory()) {
      walk(file);
      continue;
    }
    if (!types.has(extname(name))) continue;
    const raw = readFileSync(file);
    if (raw.length < 1024) continue; // 太小的压了也省不了多少
    const b = zlib.brotliCompressSync(raw, { params: { [zlib.constants.BROTLI_PARAM_QUALITY]: 11, [zlib.constants.BROTLI_PARAM_SIZE_HINT]: raw.length } });
    const g = zlib.gzipSync(raw, { level: 9 });
    writeFileSync(`${file}.br`, b);
    writeFileSync(`${file}.gz`, g);
    before += raw.length;
    br += b.length;
    count++;
  }
}
walk(dist);
// 这一版有哪些带哈希的文件：service worker 升级后照着它清掉旧版的（public/sw.js）
writeFileSync(join(dist, "assets.json"), JSON.stringify(readdirSync(join(dist, "assets")).filter((n) => !/\.(br|gz)$/.test(n)).map((n) => "/assets/" + n)));
console.log(`预压缩 ${count} 个文件：${(before / 1024).toFixed(0)} kB → ${(br / 1024).toFixed(0)} kB（Brotli）`);
